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

// openAPIDocument routes every path to the function's URL; an ANY route fills the methods no route names.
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
			if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
				parameters = append(parameters, map[string]any{"name": part[1 : len(part)-1], "in": "path", "required": true, "type": "string"})
			}
		}
		operation := map[string]any{
			"operationId": method + strings.Trim(nonAlnum.ReplaceAllString(jsLower(path), "_"), "_"),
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

func (d *gatewayDriver) wait(ctx context.Context, base string, op gatewayOperation, what string) error {
	current := op
	for attempt := 0; !current.Done; attempt++ {
		if attempt >= operationAttempts || current.Name == "" {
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

func (d *gatewayDriver) call(ctx context.Context, method, target string, body any, what string) error {
	var op gatewayOperation
	if err := d.gw.HTTP.Do(ctx, method, target, body, &op); err != nil {
		return err
	}
	return d.wait(ctx, apiGatewayAPI, op, what)
}

func (d *gatewayDriver) enableServices(ctx context.Context, project string, services []string) error {
	var op gatewayOperation
	body := map[string]any{"serviceIds": services}
	if err := d.gw.HTTP.Do(ctx, http.MethodPost, fmt.Sprintf("%s/projects/%s/services:batchEnable", serviceUsage, project), body, &op); err != nil {
		return err
	}
	return d.wait(ctx, serviceUsage, op, "enabling the API Gateway services")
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

// invoker lets the gateway's account call a function: Cloud Functions 2nd gen checks Cloud Run as well.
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
	if err := setIAMMember(ctx, d.gw.HTTP, functionsAPI, function, "roles/cloudfunctions.invoker", member, add); err != nil {
		return err
	}
	if service := found.ServiceConfig.Service; service != "" {
		return setIAMMember(ctx, d.gw.HTTP, runAPI, service, "roles/run.invoker", member, add)
	}
	return nil
}

func (d *gatewayDriver) createConfig(ctx context.Context, project string, names gatewayNames, configID string, body map[string]any, email string) error {
	target := fmt.Sprintf("%s/%s/configs?apiConfigId=%s", apiGatewayAPI, apiPath(project, names.api), configID)
	for attempt := 0; ; attempt++ {
		err := d.call(ctx, http.MethodPost, target, body, "creating the API config")
		if err == nil {
			return nil
		}
		// A new service account is not visible to every service at once.
		status := statusOf(err)
		if attempt >= propagationAttempt || (status != 400 && status != 403 && status != 404) || !strings.Contains(err.Error(), email) {
			return err
		}
		if err := d.sleep(ctx, propagationWait); err != nil {
			return err
		}
	}
}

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
			return fmt.Errorf("The API config %s failed to build; its OpenAPI document may be invalid", name)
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

func (d *gatewayDriver) converge(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext, out *outputs, previous []string) error {
	spec := parseGatewaySpec(entry.Spec)
	if !slices.Contains(providers.APIGatewayRegions, spec.Region) {
		return fmt.Errorf("API Gateway is not available in %q", spec.Region)
	}
	project, err := d.projectFor(ctx, entry.Spec, spec.Domain)
	if err != nil {
		return err
	}
	names := gatewayNamesFor(spec.Domain)
	email := names.email(project)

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

	d.deps.log("enabling the API Gateway services")
	if err := d.enableServices(ctx, project, gatewayServices); err != nil {
		return err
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
	if api != nil && api.ManagedService != "" {
		if err := d.enableServices(ctx, project, []string{api.ManagedService}); err != nil {
			return err
		}
	}

	accountCreated, err := d.ensureAccount(ctx, project, names, spec.Domain)
	if err != nil {
		return err
	}
	if accountCreated || out.get("service_account_created") == "" {
		out.set("service_account_created", fmt.Sprint(accountCreated))
	}
	out.set("service_account", email)

	sum := sha256.Sum256(append(append([]byte{}, document...), email...))
	configID := "cg-" + hex.EncodeToString(sum[:])[:16]
	configName := apiName + "/configs/" + configID
	config, err := d.get(ctx, configName)
	if err != nil {
		return err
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
	granted := []string{}
	for _, r := range spec.Routes {
		name := functionNames[r.Function]
		if slices.Contains(granted, name) {
			continue
		}
		granted = append(granted, name)
		if err := d.invoker(ctx, name, email, true); err != nil {
			return err
		}
	}
	slices.Sort(granted)
	encoded, _ := json.Marshal(granted)
	out.set("invoker_functions", string(encoded))
	for _, gone := range previous {
		if !slices.Contains(granted, gone) {
			if err := d.invoker(ctx, gone, email, false); err != nil {
				return err
			}
		}
	}

	gatewayName := gatewayPath(project, spec.Region, names.gateway)
	gateway, err := d.get(ctx, gatewayName)
	if err != nil {
		return err
	}
	switch {
	case gateway == nil:
		d.deps.log("creating the gateway for " + spec.Domain)
		target := fmt.Sprintf("%s/projects/%s/locations/%s/gateways?gatewayId=%s", apiGatewayAPI, project, spec.Region, names.gateway)
		if err := d.call(ctx, http.MethodPost, target, map[string]any{"apiConfig": configName, "displayName": "cloudgear-" + spec.Domain, "labels": labels}, "creating the gateway"); err != nil {
			return err
		}
	case gateway.APIConfig != configName:
		d.deps.log("pointing the gateway at the new API config")
		target := fmt.Sprintf("%s/%s?updateMask=apiConfig", apiGatewayAPI, gatewayName)
		if err := d.call(ctx, http.MethodPatch, target, map[string]any{"apiConfig": configName}, "updating the gateway"); err != nil {
			return err
		}
	}
	out.set("gateway_id", names.gateway)
	out.set("config_id", configID)
	if gateway, err = d.get(ctx, gatewayName); err != nil {
		return err
	}
	if gateway == nil || gateway.DefaultHostname == "" {
		return fmt.Errorf("API Gateway returned no hostname for the gateway %s", names.gateway)
	}
	out.set("hostname", gateway.DefaultHostname)
	out.set("url", "https://"+gateway.DefaultHostname)
	return d.removeStaleConfigs(ctx, project, names, configID)
}

type configList struct {
	APIConfigs []struct {
		Name   string            `json:"name"`
		Labels map[string]string `json:"labels"`
	} `json:"apiConfigs"`
	NextPageToken string `json:"nextPageToken"`
}

func (d *gatewayDriver) listConfigs(ctx context.Context, project string, names gatewayNames) ([]string, error) {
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
			if c.Labels["cloudgear_managed-by"] == "cloudgear" {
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

func (d *gatewayDriver) removeStaleConfigs(ctx context.Context, project string, names gatewayNames, keep string) error {
	configs, err := d.listConfigs(ctx, project, names)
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
	if err := d.converge(ctx, entry, dc, out, nil); err != nil {
		if out.len() > 0 {
			return nil, &apply.PartialError{Cause: err, Outputs: out.object()}
		}
		return nil, err
	}
	return out.object(), nil
}

func (d *gatewayDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, dc apply.DriverContext) (apply.Outputs, error) {
	out := newOutputs(current.Outputs)
	if err := d.converge(ctx, entry, dc, out, invokerFunctions(current.Outputs)); err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: out.object()}
	}
	return out.object(), nil
}

func (d *gatewayDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	project, region, apiID := text(current.Outputs, "project"), text(current.Outputs, "region"), text(current.Outputs, "api_id")
	if project == "" || apiID == "" {
		return nil
	}
	names := gatewayNames{api: apiID, gateway: text(current.Outputs, "gateway_id"), account: strings.SplitN(text(current.Outputs, "service_account"), "@", 2)[0]}
	if names.gateway != "" {
		err := d.call(ctx, http.MethodDelete, apiGatewayAPI+"/"+gatewayPath(project, region, names.gateway), nil, "deleting the gateway")
		if err != nil && statusOf(err) != http.StatusNotFound {
			return err
		}
	}
	configs, err := d.listConfigs(ctx, project, names)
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
	email := text(current.Outputs, "service_account")
	for _, function := range invokerFunctions(current.Outputs) {
		if err := d.invoker(ctx, function, email, false); err != nil {
			return err
		}
	}
	if text(current.Outputs, "service_account_created") == "true" && email != "" {
		err := d.gw.HTTP.Do(ctx, http.MethodDelete, fmt.Sprintf("%s/projects/%s/serviceAccounts/%s", iamAPI, project, email), nil, nil)
		if err != nil && statusOf(err) != http.StatusNotFound {
			return err
		}
	}
	return nil
}

// Adopt records a gateway under the name cloudgear derives for the domain; its config is replaced on apply.
func (d *gatewayDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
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
	account := ""
	if config, err := d.get(ctx, gateway.APIConfig); err == nil && config != nil {
		account = config.ServiceAccount
		account = account[strings.LastIndex(account, "/")+1:]
	}
	return &apply.Adopted{
		Outputs: apply.Out("api_id", names.api, "gateway_id", names.gateway, "project", project, "region", spec.Region, "hostname", gateway.DefaultHostname, "url", "https://"+gateway.DefaultHostname, "service_account", account, "service_account_created", "false"),
		Notes:   []string{"its API config is replaced by the routes of the config; it keeps its service account " + account},
	}, nil
}
