package gcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/providers"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	apiGatewayAPI = "https://apigateway.googleapis.com/v1"
	serviceUsage  = "https://serviceusage.googleapis.com/v1"
)

var gatewayServices = []string{"apigateway.googleapis.com", "servicemanagement.googleapis.com", "servicecontrol.googleapis.com"}

var openAPIMethods = []string{"get", "put", "post", "delete", "options", "head", "patch"}

type GatewayDeps struct {
	HTTP  HTTP
	Sleep func(ctx context.Context, d time.Duration) error
}

type gatewayDriver struct {
	deps Deps
	gw   GatewayDeps
}

func (d *gatewayDriver) sleep(ctx context.Context, wait time.Duration) error {
	if d.gw.Sleep != nil {
		return d.gw.Sleep(ctx, wait)
	}
	return sleepContext(ctx, wait)
}

type gatewayRoute struct{ Method, Path, Function string }

type gatewaySpec struct {
	Domain, Region, Project string
	Routes                  []gatewayRoute
}

func parseGatewaySpec(spec jsonx.Object) gatewaySpec {
	out := gatewaySpec{Domain: text(spec, "domain"), Region: text(spec, "region"), Project: optionsOf(spec)["project"]}
	list, _ := spec.MustGet("routes").(jsonx.Array)
	for _, item := range list {
		r, _ := item.(jsonx.Object)
		method, path, _ := strings.Cut(text(r, "key"), " ")
		out.Routes = append(out.Routes, gatewayRoute{Method: method, Path: path, Function: text(r, "function")})
	}
	return out
}

type gatewayNames struct{ api, gateway, account string }

func gatewayNamesFor(domain string) gatewayNames {
	sum := sha256.Sum256([]byte(jsLower(domain)))
	return gatewayNames{
		api:     edgeID(domain, "-api"),
		gateway: edgeID(domain, "-gw"),
		account: "cg-gw-" + hex.EncodeToString(sum[:])[:12],
	}
}

func (n gatewayNames) email(project string) string {
	return fmt.Sprintf("%s@%s.iam.gserviceaccount.com", n.account, project)
}

func apiPath(project, api string) string {
	return fmt.Sprintf("projects/%s/locations/global/apis/%s", project, api)
}

func gatewayPath(project, region, gateway string) string {
	return fmt.Sprintf("projects/%s/locations/%s/gateways/%s", project, region, gateway)
}

var pathSegment = regexp.MustCompile(`^\{([A-Za-z_][A-Za-z0-9_]*)\}$`)

// pathParameter reads a segment that is exactly one {name}.
func pathParameter(segment string) (string, bool) {
	m := pathSegment.FindStringSubmatch(segment)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// operationID stays unique for paths that sanitize alike.
func operationID(method, path string) string {
	sum := sha256.Sum256([]byte(method + " " + path))
	readable := strings.Trim(nonAlnum.ReplaceAllString(jsLower(path), "_"), "_")
	if len(readable) > 40 {
		readable = readable[:40]
	}
	return method + "_" + readable + "_" + hex.EncodeToString(sum[:])[:8]
}

// openAPIDocument maps routes to function URLs; ANY fills unnamed methods.
func openAPIDocument(domain string, routes []gatewayRoute, urls map[string]string) ([]byte, error) {
	paths := map[string]map[string]any{}
	add := func(method, path, function string, overwrite bool) error {
		address := urls[function]
		if address == "" {
			return fmt.Errorf(`Function "%s" has no URL yet; apply it first`, function)
		}
		if paths[path] == nil {
			paths[path] = map[string]any{}
		}
		if _, set := paths[path][method]; set && !overwrite {
			return nil
		}
		var parameters []map[string]any
		for _, part := range strings.Split(path, "/") {
			if name, ok := pathParameter(part); ok {
				parameters = append(parameters, map[string]any{"name": name, "in": "path", "required": true, "type": "string"})
			}
		}
		operation := map[string]any{
			"operationId": operationID(method, path),
			"x-google-backend": map[string]any{
				"address":          strings.TrimRight(address, "/"),
				"path_translation": "APPEND_PATH_TO_ADDRESS",
				"jwt_audience":     strings.TrimRight(address, "/"),
			},
			"responses": map[string]any{"default": map[string]any{"description": "The function's response"}},
		}
		if len(parameters) > 0 {
			operation["parameters"] = parameters
		}
		paths[path][method] = operation
		return nil
	}
	for _, r := range routes {
		if r.Method == "ANY" {
			continue
		}
		if err := add(strings.ToLower(r.Method), r.Path, r.Function, true); err != nil {
			return nil, err
		}
	}
	for _, r := range routes {
		if r.Method != "ANY" {
			continue
		}
		for _, method := range openAPIMethods {
			if err := add(method, r.Path, r.Function, false); err != nil {
				return nil, err
			}
		}
	}
	for path, operations := range paths {
		for method := range operations {
			if !slices.Contains(openAPIMethods, method) {
				return nil, fmt.Errorf("API Gateway cannot serve the method %s on %s", strings.ToUpper(method), path)
			}
		}
	}
	return json.Marshal(map[string]any{
		"swagger":  "2.0",
		"info":     map[string]any{"title": "cloudgear-" + domain, "version": "1.0.0"},
		"schemes":  []string{"https"},
		"produces": []string{"application/json"},
		"paths":    paths,
	})
}

type gatewayOperation struct {
	Name  string `json:"name"`
	Done  bool   `json:"done"`
	Error *struct {
		Message *string `json:"message"`
	} `json:"error"`
}

const gatewayAttempts = 240

func (d *gatewayDriver) wait(ctx context.Context, base string, op gatewayOperation, what string, attempts int) error {
	current := op
	for attempt := 0; !current.Done; attempt++ {
		if attempt >= attempts || current.Name == "" {
			return fmt.Errorf("Timed out waiting for %s", what)
		}
		if err := d.sleep(ctx, operationWait); err != nil {
			return err
		}
		next := gatewayOperation{}
		if err := d.gw.HTTP.Do(ctx, http.MethodGet, base+"/"+current.Name, nil, &next); err != nil {
			return err
		}
		current = next
	}
	if current.Error != nil {
		message := "unknown error"
		if current.Error.Message != nil {
			message = *current.Error.Message
		}
		return fmt.Errorf("%s failed: %s", what, message)
	}
	return nil
}

func (d *gatewayDriver) callFor(ctx context.Context, attempts int, method, target string, body any, what string) error {
	var op gatewayOperation
	if err := d.gw.HTTP.Do(ctx, method, target, body, &op); err != nil {
		return err
	}
	return d.wait(ctx, apiGatewayAPI, op, what, attempts)
}

func (d *gatewayDriver) call(ctx context.Context, method, target string, body any, what string) error {
	return d.callFor(ctx, operationAttempts, method, target, body, what)
}

func (d *gatewayDriver) enableServices(ctx context.Context, project string, services []string) error {
	var op gatewayOperation
	body := map[string]any{"serviceIds": services}
	if err := d.gw.HTTP.Do(ctx, http.MethodPost, fmt.Sprintf("%s/projects/%s/services:batchEnable", serviceUsage, project), body, &op); err != nil {
		return err
	}
	return d.wait(ctx, serviceUsage, op, "enabling the API Gateway services", operationAttempts)
}

type gatewayResource struct {
	State           string            `json:"state"`
	Labels          map[string]string `json:"labels"`
	ManagedService  string            `json:"managedService"`
	APIConfig       string            `json:"apiConfig"`
	DefaultHostname string            `json:"defaultHostname"`
	ServiceAccount  string            `json:"gatewayServiceAccount"`
}

func (d *gatewayDriver) get(ctx context.Context, name string) (*gatewayResource, error) {
	var found gatewayResource
	if err := d.gw.HTTP.Do(ctx, http.MethodGet, apiGatewayAPI+"/"+name, nil, &found); err != nil {
		if statusOf(err) == http.StatusNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &found, nil
}

func (d *gatewayDriver) owned(r *gatewayResource, entryName string) (bool, error) {
	labels, err := labelsFrom(nil, entryName)
	if err != nil {
		return false, err
	}
	return r.Labels["cloudgear_resource"] == labels["cloudgear_resource"] && r.Labels["cloudgear_managed-by"] == "cloudgear", nil
}

func (d *gatewayDriver) ensureAccount(ctx context.Context, project string, names gatewayNames, label string) (created bool, err error) {
	display := []rune("cloudgear: " + label)
	if len(display) > 100 {
		display = display[:100]
	}
	body := map[string]any{"accountId": names.account, "serviceAccount": map[string]any{"displayName": string(display)}}
	err = d.gw.HTTP.Do(ctx, http.MethodPost, fmt.Sprintf("%s/projects/%s/serviceAccounts", iamAPI, project), body, nil)
	switch {
	case err == nil:
		return true, nil
	case statusOf(err) == http.StatusConflict:
		return false, nil
	}
	return false, err
}

func (d *gatewayDriver) functionOf(entry plan.DesiredEntry, dc apply.DriverContext, function string) (name, address string, err error) {
	for _, key := range entry.Deps {
		e, ok := dc.Entry(key)
		if ok && e.Type == "@gcp.CloudFunction" && e.PhysicalName == function {
			return text(e.Outputs, "name"), text(e.Outputs, "url"), nil
		}
	}
	return "", "", fmt.Errorf(`Function "%s" has no URL yet; apply it first`, function)
}

func permissionError(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "actas") || strings.Contains(message, "permission")
}

// forNewAccount retries while a new service account propagates.
func (d *gatewayDriver) forNewAccount(ctx context.Context, email string, run func(attempt int) error) error {
	for attempt := 0; ; attempt++ {
		err := run(attempt)
		if err == nil {
			return nil
		}
		status := statusOf(err)
		if attempt >= propagationAttempt || (status != 0 && status != 400 && status != 403 && status != 404) || !strings.Contains(err.Error(), email) || (status == 0 && permissionError(err)) {
			return err
		}
		if err := d.sleep(ctx, propagationWait); err != nil {
			return err
		}
	}
}

func (d *gatewayDriver) holdsInvoker(ctx context.Context, function, email string) (bool, error) {
	var found struct {
		ServiceConfig struct{ Service string } `json:"serviceConfig"`
	}
	if err := d.gw.HTTP.Do(ctx, http.MethodGet, functionsAPI+"/"+function, nil, &found); err != nil {
		return false, err
	}
	has, err := d.hasBinding(ctx, functionsAPI, function, "roles/cloudfunctions.invoker", email)
	if err != nil || has || found.ServiceConfig.Service == "" {
		return has, err
	}
	return d.hasBinding(ctx, runAPI, found.ServiceConfig.Service, "roles/run.invoker", email)
}

// invoker also covers Cloud Run, which 2nd gen functions run on.
func (d *gatewayDriver) invoker(ctx context.Context, function, email string, add bool) error {
	member := "serviceAccount:" + email
	var found struct {
		ServiceConfig struct{ Service string } `json:"serviceConfig"`
	}
	if err := d.gw.HTTP.Do(ctx, http.MethodGet, functionsAPI+"/"+function, nil, &found); err != nil {
		if !add && statusOf(err) == http.StatusNotFound {
			return nil
		}
		return err
	}
	change := func(int) error {
		if err := setIAMMember(ctx, d.gw.HTTP, functionsAPI, function, "roles/cloudfunctions.invoker", member, add); err != nil {
			return err
		}
		if service := found.ServiceConfig.Service; service != "" {
			return setIAMMember(ctx, d.gw.HTTP, runAPI, service, "roles/run.invoker", member, add)
		}
		return nil
	}
	if !add {
		return change(0)
	}
	return d.forNewAccount(ctx, email, change)
}

// hasBinding ignores conditional bindings, which cloudgear never changes.
func (d *gatewayDriver) hasBinding(ctx context.Context, base, resource, role, email string) (bool, error) {
	var policy Policy
	if err := d.gw.HTTP.Do(ctx, http.MethodGet, fmt.Sprintf("%s/%s:getIamPolicy?options.requestedPolicyVersion=3", base, resource), nil, &policy); err != nil {
		return false, err
	}
	for _, b := range policy.Bindings {
		if b.Role == role && b.Condition == nil && slices.Contains(b.Members, "serviceAccount:"+email) {
			return true, nil
		}
	}
	return false, nil
}

func (d *gatewayDriver) createConfig(ctx context.Context, project string, names gatewayNames, configID string, body map[string]any, email string) error {
	target := fmt.Sprintf("%s/%s/configs?apiConfigId=%s", apiGatewayAPI, apiPath(project, names.api), configID)
	configName := apiPath(project, names.api) + "/configs/" + configID
	return d.forNewAccount(ctx, email, func(attempt int) error {
		if attempt > 0 {
			if err := d.removeConfig(ctx, configName); err != nil {
				return err
			}
		}
		return d.call(ctx, http.MethodPost, target, body, "creating the API config")
	})
}

// settleConfig deletes a config that failed to build.
func (d *gatewayDriver) settleConfig(ctx context.Context, name string) error {
	for attempt := 0; attempt < operationAttempts; attempt++ {
		config, err := d.get(ctx, name)
		if err != nil {
			return err
		}
		if config == nil {
			return fmt.Errorf("The API config %s disappeared", name)
		}
		switch config.State {
		case "", "ACTIVE":
			return nil
		case "FAILED":
			if err := d.removeConfig(ctx, name); err != nil {
				return err
			}
			return fmt.Errorf("The API config %s failed to build and was deleted; its OpenAPI document may be invalid", name)
		}
		if err := d.sleep(ctx, operationWait); err != nil {
			return err
		}
	}
	return fmt.Errorf("The API config %s is still being activated; run apply again", name)
}

func (d *gatewayDriver) projectFor(ctx context.Context, spec jsonx.Object, domain string) (string, error) {
	return resolveProject(ctx, d.deps, optionsOf(spec)["project"], fmt.Sprintf(`API "%s"`, domain))
}

func adoptedAccount(out *outputs, own string) string {
	if email := out.get("service_account"); email != own && out.get("service_account_created") == "false" {
		return email
	}
	return ""
}

func setGrants(out *outputs, held []string) {
	slices.Sort(held)
	encoded, _ := json.Marshal(held)
	out.set("invoker_functions", string(encoded))
}

func (d *gatewayDriver) converge(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext, out *outputs) error {
	spec := parseGatewaySpec(entry.Spec)
	if !slices.Contains(providers.APIGatewayRegions, spec.Region) {
		return fmt.Errorf("API Gateway is not available in %q", spec.Region)
	}
	project, err := d.projectFor(ctx, entry.Spec, spec.Domain)
	if err != nil {
		return err
	}
	names := gatewayNamesFor(spec.Domain)
	own := names.email(project)

	urls := map[string]string{}
	functionNames := map[string]string{}
	for _, r := range spec.Routes {
		name, address, err := d.functionOf(entry, dc, r.Function)
		if err != nil {
			return err
		}
		functionNames[r.Function], urls[r.Function] = name, address
	}
	document, err := openAPIDocument(spec.Domain, spec.Routes, urls)
	if err != nil {
		return err
	}
	labels, err := labelsFrom(d.deps.Labels, entry.Name)
	if err != nil {
		return err
	}

	if before := out.get("project"); before != "" && (before != project || out.get("region") != spec.Region) {
		d.deps.log("the project or region changed; removing the gateway from " + before)
		carried := ""
		if before == project {
			carried = adoptedAccount(out, own)
		}
		if err := d.teardown(ctx, out.object()); err != nil {
			return err
		}
		*out = *newOutputs(nil)
		if carried != "" {
			out.set("service_account", carried)
			out.set("service_account_created", "false")
		}
	}
	email := own
	adopted := adoptedAccount(out, own)
	if adopted != "" {
		email = adopted
	}

	if out.get("services_enabled") != "true" {
		d.deps.log("enabling the API Gateway services")
		if err := d.enableServices(ctx, project, gatewayServices); err != nil {
			return err
		}
		out.set("services_enabled", "true")
	}
	apiName := apiPath(project, names.api)
	api, err := d.get(ctx, apiName)
	if err != nil {
		return err
	}
	if api != nil {
		owned, err := d.owned(api, entry.Name)
		if err != nil {
			return err
		}
		if !owned && out.get("api_id") == "" {
			return fmt.Errorf(`An API named "%s" exists that cloudgear did not deploy; run `+"`cloudgear import`"+` to adopt it`, names.api)
		}
	} else {
		d.deps.log("creating the API for " + spec.Domain)
		if err := d.call(ctx, http.MethodPost, fmt.Sprintf("%s/projects/%s/locations/global/apis?apiId=%s", apiGatewayAPI, project, names.api), map[string]any{"displayName": "cloudgear-" + spec.Domain, "labels": labels}, "creating the API"); err != nil {
			return err
		}
		if api, err = d.get(ctx, apiName); err != nil {
			return err
		}
	}
	out.set("api_id", names.api)
	out.set("project", project)
	out.set("region", spec.Region)
	if api != nil && api.ManagedService != "" && out.get("managed_service") != api.ManagedService {
		if err := d.enableServices(ctx, project, []string{api.ManagedService}); err != nil {
			return err
		}
		out.set("managed_service", api.ManagedService)
	}

	if out.get("service_account") != email {
		accountCreated, err := d.ensureAccount(ctx, project, names, spec.Domain)
		if err != nil {
			return err
		}
		if accountCreated || out.get("service_account_created") == "" {
			out.set("service_account_created", fmt.Sprint(accountCreated))
		}
		out.set("service_account", email)
	}

	sum := sha256.Sum256(append(append([]byte{}, document...), email...))
	configID := "cg-" + hex.EncodeToString(sum[:])[:16]
	configName := apiName + "/configs/" + configID
	config, err := d.get(ctx, configName)
	if err != nil {
		return err
	}
	if config != nil && config.State == "FAILED" {
		if err := d.removeConfig(ctx, configName); err != nil {
			return err
		}
		config = nil
	}
	if config == nil {
		d.deps.log(fmt.Sprintf("creating the API config for %d route(s)", len(spec.Routes)))
		body := map[string]any{
			"displayName":           "cloudgear-" + spec.Domain,
			"labels":                labels,
			"gatewayServiceAccount": "projects/-/serviceAccounts/" + email,
			"openapiDocuments":      []any{map[string]any{"document": map[string]any{"path": "openapi.json", "contents": base64.StdEncoding.EncodeToString(document)}}},
		}
		if err := d.createConfig(ctx, project, names, configID, body, email); err != nil {
			return err
		}
	}
	if err := d.settleConfig(ctx, configName); err != nil {
		return err
	}

	d.deps.log("allowing API Gateway to invoke the functions")
	held := invokerFunctions(out.o)
	previous := slices.Clone(held)
	wanted := []string{}
	for _, r := range spec.Routes {
		if name := functionNames[r.Function]; !slices.Contains(wanted, name) {
			wanted = append(wanted, name)
		}
	}
	for _, name := range wanted {
		ours := true
		if adopted != "" && !slices.Contains(held, name) {
			has, err := d.holdsInvoker(ctx, name, email)
			if err != nil {
				return err
			}
			if ours = !has; ours {
				held = append(held, name)
				setGrants(out, held)
			}
		}
		if err := d.invoker(ctx, name, email, true); err != nil {
			return err
		}
		if ours && !slices.Contains(held, name) {
			held = append(held, name)
			setGrants(out, held)
		}
	}
	gatewayName := gatewayPath(project, spec.Region, names.gateway)
	gateway, err := d.get(ctx, gatewayName)
	if err != nil {
		return err
	}
	if gateway != nil && out.get("gateway_id") == "" {
		owned, err := d.owned(gateway, entry.Name)
		if err != nil {
			return err
		}
		if !owned {
			return fmt.Errorf(`A gateway named "%s" exists that cloudgear did not deploy; run `+"`cloudgear import`"+` to adopt it`, names.gateway)
		}
	}
	out.set("gateway_id", names.gateway)
	switch {
	case gateway == nil:
		d.deps.log("creating the gateway for " + spec.Domain)
		target := fmt.Sprintf("%s/projects/%s/locations/%s/gateways?gatewayId=%s", apiGatewayAPI, project, spec.Region, names.gateway)
		if err := d.callFor(ctx, gatewayAttempts, http.MethodPost, target, map[string]any{"apiConfig": configName, "displayName": "cloudgear-" + spec.Domain, "labels": labels}, "creating the gateway"); err != nil {
			return err
		}
	case !strings.HasSuffix(gateway.APIConfig, "/configs/"+configID):
		d.deps.log("pointing the gateway at the new API config")
		target := fmt.Sprintf("%s/%s?updateMask=apiConfig", apiGatewayAPI, gatewayName)
		if err := d.callFor(ctx, gatewayAttempts, http.MethodPatch, target, map[string]any{"apiConfig": configName}, "updating the gateway"); err != nil {
			return err
		}
	}
	out.set("config_id", configID)
	for _, gone := range previous {
		if slices.Contains(wanted, gone) {
			continue
		}
		if err := d.invoker(ctx, gone, email, false); err != nil {
			return err
		}
		held = slices.DeleteFunc(held, func(n string) bool { return n == gone })
		setGrants(out, held)
	}
	if gateway, err = d.get(ctx, gatewayName); err != nil {
		return err
	}
	if gateway == nil || gateway.DefaultHostname == "" {
		return fmt.Errorf("API Gateway returned no hostname for the gateway %s", names.gateway)
	}
	out.set("hostname", gateway.DefaultHostname)
	out.set("url", "https://"+gateway.DefaultHostname)
	if err := d.removeStaleConfigs(ctx, project, names, configID, out.get("adopted_config")); err != nil {
		return err
	}
	out.delete("adopted_config")
	return nil
}

type configList struct {
	APIConfigs []struct {
		Name   string            `json:"name"`
		Labels map[string]string `json:"labels"`
	} `json:"apiConfigs"`
	NextPageToken string `json:"nextPageToken"`
}

// listConfigs finds cloudgear's configs and one adopted config.
func (d *gatewayDriver) listConfigs(ctx context.Context, project string, names gatewayNames, adopted string) ([]string, error) {
	var found []string
	token := ""
	for {
		target := fmt.Sprintf("%s/%s/configs?pageSize=100", apiGatewayAPI, apiPath(project, names.api))
		if token != "" {
			target += "&pageToken=" + url.QueryEscape(token)
		}
		var page configList
		if err := d.gw.HTTP.Do(ctx, http.MethodGet, target, nil, &page); err != nil {
			if statusOf(err) == http.StatusNotFound {
				return found, nil
			}
			return nil, err
		}
		for _, c := range page.APIConfigs {
			if c.Labels["cloudgear_managed-by"] == "cloudgear" || (adopted != "" && configSuffix(c.Name) == configSuffix(adopted)) {
				found = append(found, c.Name)
			}
		}
		if page.NextPageToken == "" {
			return found, nil
		}
		token = page.NextPageToken
	}
}

func (d *gatewayDriver) removeConfig(ctx context.Context, name string) error {
	err := d.call(ctx, http.MethodDelete, apiGatewayAPI+"/"+name, nil, "deleting the API config")
	if err != nil && statusOf(err) != http.StatusNotFound {
		return err
	}
	return nil
}

func (d *gatewayDriver) removeStaleConfigs(ctx context.Context, project string, names gatewayNames, keep, adopted string) error {
	configs, err := d.listConfigs(ctx, project, names, adopted)
	if err != nil {
		return err
	}
	for _, name := range configs {
		if !strings.HasSuffix(name, "/configs/"+keep) {
			if err := d.removeConfig(ctx, name); err != nil {
				return err
			}
		}
	}
	return nil
}

func invokerFunctions(o jsonx.Object) []string {
	var list []string
	_ = json.Unmarshal([]byte(text(o, "invoker_functions")), &list)
	return list
}

func (d *gatewayDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	out := newOutputs(nil)
	if err := d.converge(ctx, entry, dc, out); err != nil {
		if out.len() > 0 {
			return nil, &apply.PartialError{Cause: err, Outputs: out.object()}
		}
		return nil, err
	}
	return out.object(), nil
}

func (d *gatewayDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, dc apply.DriverContext) (apply.Outputs, error) {
	out := newOutputs(current.Outputs)
	if err := d.converge(ctx, entry, dc, out); err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: out.object()}
	}
	return out.object(), nil
}

func (d *gatewayDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	return d.teardown(ctx, current.Outputs)
}

func (d *gatewayDriver) teardown(ctx context.Context, o jsonx.Object) error {
	project, region, apiID := text(o, "project"), text(o, "region"), text(o, "api_id")
	if project == "" || apiID == "" {
		return nil
	}
	email := text(o, "service_account")
	names := gatewayNames{api: apiID, gateway: text(o, "gateway_id"), account: strings.SplitN(email, "@", 2)[0]}
	if names.gateway != "" {
		err := d.callFor(ctx, gatewayAttempts, http.MethodDelete, apiGatewayAPI+"/"+gatewayPath(project, region, names.gateway), nil, "deleting the gateway")
		if err != nil && statusOf(err) != http.StatusNotFound {
			return err
		}
	}
	configs, err := d.listConfigs(ctx, project, names, text(o, "adopted_config"))
	if err != nil {
		return err
	}
	for _, name := range configs {
		if err := d.removeConfig(ctx, name); err != nil {
			return err
		}
	}
	err = d.call(ctx, http.MethodDelete, apiGatewayAPI+"/"+apiPath(project, apiID), nil, "deleting the API")
	if err != nil && statusOf(err) != http.StatusNotFound {
		return err
	}
	for _, function := range invokerFunctions(o) {
		if err := d.invoker(ctx, function, email, false); err != nil {
			return err
		}
	}
	if text(o, "service_account_created") == "true" && email != "" {
		err := d.gw.HTTP.Do(ctx, http.MethodDelete, fmt.Sprintf("%s/projects/%s/serviceAccounts/%s", iamAPI, project, email), nil, nil)
		if err != nil && statusOf(err) != http.StatusNotFound {
			return err
		}
	}
	return nil
}

// Adopt records the gateway and the invoker grants its account holds.
func (d *gatewayDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	spec := parseGatewaySpec(entry.Spec)
	project, err := d.projectFor(ctx, entry.Spec, spec.Domain)
	if err != nil {
		return nil, err
	}
	names := gatewayNamesFor(spec.Domain)
	gateway, err := d.get(ctx, gatewayPath(project, spec.Region, names.gateway))
	if err != nil || gateway == nil {
		return nil, err
	}
	if gateway.DefaultHostname == "" {
		return nil, fmt.Errorf("Gateway %s has no hostname yet (state %s)", names.gateway, gateway.State)
	}
	account, err := d.accountOf(ctx, gateway.APIConfig)
	if err != nil {
		return nil, fmt.Errorf("Cannot read the service account of gateway %s: %w", names.gateway, err)
	}
	out := newOutputs(apply.Out("api_id", names.api, "gateway_id", names.gateway, "project", project, "region", spec.Region, "hostname", gateway.DefaultHostname, "url", "https://"+gateway.DefaultHostname, "service_account", account, "service_account_created", "false", "adopted_config", gateway.APIConfig))
	note := "its API config is replaced by the routes of the config; "
	var notes []string
	switch account {
	case "":
		notes = []string{note + "its current config names no service account, so apply gives the gateway cloudgear's " + names.email(project)}
	case names.email(project):
		notes = []string{note + "it keeps its service account " + account}
		held := []string{}
		for _, r := range spec.Routes {
			name, _, err := d.functionOf(entry, dc, r.Function)
			if err != nil || slices.Contains(held, name) {
				continue
			}
			has, err := d.hasBinding(ctx, functionsAPI, name, "roles/cloudfunctions.invoker", account)
			if err != nil {
				return nil, err
			}
			if has {
				held = append(held, name)
			}
		}
		setGrants(out, held)
	default:
		notes = []string{note + "it keeps its service account " + account, "apply grants that account the invoker roles it lacks on the routed functions; grants it already holds are never removed"}
	}
	return &apply.Adopted{Outputs: out.object(), Notes: notes}, nil
}

func (d *gatewayDriver) accountOf(ctx context.Context, configName string) (string, error) {
	config, err := d.get(ctx, configName)
	if err != nil {
		return "", err
	}
	if config == nil {
		return "", fmt.Errorf("API config %q was not found", configName)
	}
	id := config.ServiceAccount[strings.LastIndex(config.ServiceAccount, "/")+1:]
	if id == "" || strings.Contains(id, "@") {
		return id, nil
	}
	var found struct{ Email string }
	if err := d.gw.HTTP.Do(ctx, http.MethodGet, iamAPI+"/projects/-/serviceAccounts/"+id, nil, &found); err != nil {
		return "", err
	}
	if found.Email == "" {
		return "", fmt.Errorf("service account %s has no email", id)
	}
	return found.Email, nil
}

// configSuffix drops the project, which Google may give as an ID or a number.
func configSuffix(name string) string {
	if i := strings.Index(name, "/locations/"); i >= 0 {
		return name[i:]
	}
	return name
}
