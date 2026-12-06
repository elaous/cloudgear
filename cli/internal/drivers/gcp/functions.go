package gcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/bundles"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// BundleReader gives a function's verified code and included files.
type BundleReader interface {
	ReadBundle(fn *config.Function) ([]byte, error)
	ReadIncluded(fn *config.Function) ([]bundles.File, error)
}

// FunctionDeps is what the function driver needs besides the Google APIs.
type FunctionDeps struct {
	HTTP    HTTP
	Region  string
	Bundles BundleReader
	Sleep   func(ctx context.Context, d time.Duration) error
}

const (
	functionsAPI       = "https://cloudfunctions.googleapis.com/v2"
	runAPI             = "https://run.googleapis.com/v2"
	iamAPI             = "https://iam.googleapis.com/v1"
	propagationAttempt = 10
	propagationWait    = 4 * time.Second
	serviceAccountTag  = "cloudgear_service_account"
)

// grantsFailed means some grants were made and one failed; recorded is what is held so far.
type grantsFailed struct {
	original error
	recorded string
}

func (e *grantsFailed) Error() string { return e.original.Error() }
func (e *grantsFailed) Unwrap() error { return e.original }

// operationFailed is a long-running operation that finished with an error: the work definitely did not happen.
type operationFailed struct{ message string }

func (e *operationFailed) Error() string { return e.message }

type inspected struct {
	State, URL, Email, Service string
	Labels                     map[string]string
	Messages                   string
}

type operation struct {
	Name  string `json:"name"`
	Done  bool   `json:"done"`
	Error *struct {
		Message *string `json:"message"`
	} `json:"error"`
}

// fitName shortens a name to max characters, keeping a hash of the whole so shortened names stay apart.
func fitName(name string, max int) string {
	runes := []rune(name)
	if len(runes) <= max {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	hash := hex.EncodeToString(sum[:])[:8]
	return string(runes[:max-len(hash)-1]) + "-" + hash
}

var (
	repeatedHyphens = regexp.MustCompile(`-{2,}`)
	alreadyExists   = regexp.MustCompile(`(?i)already exists`)
)

// serviceAccountIdFor is 6 to 30 characters, lowercase letters, digits and hyphens.
func serviceAccountIdFor(functionID string) string {
	id := repeatedHyphens.ReplaceAllString(fitName("cg-"+functionID, 30), "-")
	return strings.TrimRight(id, "-")
}

type functionDriver struct {
	deps Deps
	fns  FunctionDeps
}

func newFunctionDriver(deps Deps, fns FunctionDeps) *functionDriver {
	return &functionDriver{deps: deps, fns: fns}
}

func (d *functionDriver) sleep(ctx context.Context, wait time.Duration) error {
	if d.fns.Sleep != nil {
		return d.fns.Sleep(ctx, wait)
	}
	return sleepContext(ctx, wait)
}

func (d *functionDriver) region() (string, error) {
	if d.fns.Region == "" {
		return "", errors.New("Set the router's region option, --region or GOOGLE_CLOUD_REGION to deploy to GCP")
	}
	return d.fns.Region, nil
}

func (d *functionDriver) nameOf(project, id string) (string, error) {
	region, err := d.region()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("projects/%s/locations/%s/functions/%s", project, region, id), nil
}

func (d *functionDriver) projectFor(ctx context.Context, spec jsonx.Object, id string) (string, error) {
	return resolveProject(ctx, d.deps, optionsOf(spec)["project"], fmt.Sprintf(`Function "%s"`, id))
}

// poll reads an operation; a passing server error should not abandon a build that is still running.
func (d *functionDriver) poll(ctx context.Context, operationName string) (operation, error) {
	for attempt := 0; ; attempt++ {
		var current operation
		err := d.fns.HTTP.Do(ctx, http.MethodGet, functionsAPI+"/"+operationName, nil, &current)
		if err == nil {
			return current, nil
		}
		status := statusOf(err)
		if attempt >= 2 || status == 0 || status < 500 {
			return operation{}, err
		}
		if err := d.sleep(ctx, operationWait); err != nil {
			return operation{}, err
		}
	}
}

func (d *functionDriver) waitFor(ctx context.Context, op operation, what string) error {
	current := op
	for attempt := 0; attempt < operationAttempts; attempt++ {
		if current.Done {
			if current.Error != nil {
				message := "unknown error"
				if current.Error.Message != nil {
					message = *current.Error.Message
				}
				return &operationFailed{fmt.Sprintf("%s failed: %s", what, message)}
			}
			return nil
		}
		if err := d.sleep(ctx, operationWait); err != nil {
			return err
		}
		next, err := d.poll(ctx, op.Name)
		if err != nil {
			return err
		}
		current = next
	}
	return fmt.Errorf("%s is still running after %d minutes; it is left running, so run apply again", what, int(operationAttempts*operationWait/time.Minute))
}

// retried runs a call again while a new service account has not become usable yet.
func retried[T any](ctx context.Context, d *functionDriver, email string, run func() (T, error)) (T, error) {
	for attempt := 0; ; attempt++ {
		value, err := run()
		if err == nil {
			return value, nil
		}
		status := statusOf(err)
		if attempt >= propagationAttempt || (status != 400 && status != 403 && status != 404) || email == "" || !strings.Contains(err.Error(), email) {
			return value, err
		}
		if err := d.sleep(ctx, propagationWait); err != nil {
			return value, err
		}
	}
}

func (d *functionDriver) upload(ctx context.Context, project string, source *config.Function) (json.RawMessage, error) {
	region, err := d.region()
	if err != nil {
		return nil, err
	}
	var grant struct {
		UploadURL     string          `json:"uploadUrl"`
		StorageSource json.RawMessage `json:"storageSource"`
	}
	if err := d.fns.HTTP.Do(ctx, http.MethodPost, fmt.Sprintf("%s/projects/%s/locations/%s/functions:generateUploadUrl", functionsAPI, project, region), map[string]any{}, &grant); err != nil {
		return nil, err
	}
	code, err := d.fns.Bundles.ReadBundle(source)
	if err != nil {
		return nil, err
	}
	included, err := d.fns.Bundles.ReadIncluded(source)
	if err != nil {
		return nil, err
	}
	files := append([]bundles.File{{Name: "index.mjs", Data: code}, {Name: "package.json", Data: []byte(`{"type":"module","main":"index.mjs"}`)}}, included...)
	archive, err := bundles.Zip(files)
	if err != nil {
		return nil, err
	}
	if err := d.fns.HTTP.Upload(ctx, grant.UploadURL, archive, map[string]string{"content-type": "application/zip"}); err != nil {
		return nil, err
	}
	return grant.StorageSource, nil
}

func (d *functionDriver) serviceConfig(spec jsonx.Object, dc apply.DriverContext, email string) (map[string]any, error) {
	options := optionsOf(spec)
	env, err := resolveOutputReferences(object(spec, "env"), dc)
	if err != nil {
		return nil, err
	}
	for key, value := range environmentOptions(options) {
		env[key] = value
	}
	cfg := map[string]any{
		"availableMemory":      fmt.Sprintf("%dMi", number(spec, "memory_mb")),
		"timeoutSeconds":       number(spec, "timeout_s"),
		"environmentVariables": env,
	}
	if options["max_instances"] != "" {
		n, _ := strconv.Atoi(options["max_instances"])
		cfg["maxInstanceCount"] = n
	}
	if email != "" {
		cfg["serviceAccountEmail"] = email
		cfg["ingressSettings"] = "ALLOW_ALL"
		cfg["allTrafficOnLatestRevision"] = true
	}
	return cfg, nil
}

// setInvoker adds or removes allUsers on one resource's invoker role, leaving conditional bindings alone.
func (d *functionDriver) setInvoker(ctx context.Context, base, resource, role string, open bool) error {
	for attempt := 0; ; attempt++ {
		var policy Policy
		if err := d.fns.HTTP.Do(ctx, http.MethodGet, fmt.Sprintf("%s/%s:getIamPolicy?options.requestedPolicyVersion=3", base, resource), nil, &policy); err != nil {
			return err
		}
		bindings := make([]Binding, len(policy.Bindings))
		for i, b := range policy.Bindings {
			bindings[i] = Binding{Role: b.Role, Members: slices.Clone(b.Members), Condition: b.Condition}
		}
		var existing *Binding
		for i := range bindings {
			if bindings[i].Role == role && bindings[i].Condition == nil {
				existing = &bindings[i]
				break
			}
		}
		has := existing != nil && slices.Contains(existing.Members, "allUsers")
		if open == has {
			return nil
		}
		if open {
			if existing != nil {
				existing.Members = append(existing.Members, "allUsers")
			} else {
				bindings = append(bindings, Binding{Role: role, Members: []string{"allUsers"}})
			}
		} else if existing != nil {
			existing.Members = slices.DeleteFunc(existing.Members, func(m string) bool { return m == "allUsers" })
		}
		kept := []Binding{}
		for _, b := range bindings {
			if len(b.Members) > 0 {
				kept = append(kept, b)
			}
		}
		next := Policy{Bindings: kept, Version: policy.Version, Extra: policy.Extra}
		err := d.fns.HTTP.Do(ctx, http.MethodPost, fmt.Sprintf("%s/%s:setIamPolicy", base, resource), map[string]any{"policy": next}, nil)
		if err == nil {
			return nil
		}
		// Someone else changed the policy between the read and the write.
		if status := statusOf(err); attempt >= 1 || (status != http.StatusConflict && status != http.StatusPreconditionFailed) {
			return err
		}
	}
}

// setPublic sets access on both resources, as 2nd gen functions run on Cloud Run.
func (d *functionDriver) setPublic(ctx context.Context, name, service string, open bool) error {
	if err := d.setInvoker(ctx, functionsAPI, name, "roles/cloudfunctions.invoker", open); err != nil {
		return err
	}
	if service != "" {
		return d.setInvoker(ctx, runAPI, service, "roles/run.invoker", open)
	}
	return nil
}

func (d *functionDriver) inspect(ctx context.Context, name string) (*inspected, error) {
	var found struct {
		State         string                                             `json:"state"`
		URL           string                                             `json:"url"`
		ServiceConfig struct{ URI, ServiceAccountEmail, Service string } `json:"serviceConfig"`
		Labels        map[string]string                                  `json:"labels"`
		StateMessages []struct{ Message string }                         `json:"stateMessages"`
	}
	if err := d.fns.HTTP.Do(ctx, http.MethodGet, functionsAPI+"/"+name, nil, &found); err != nil {
		if statusOf(err) == http.StatusNotFound {
			return nil, nil
		}
		return nil, err
	}
	live := &inspected{State: found.State, URL: found.URL, Email: found.ServiceConfig.ServiceAccountEmail, Service: found.ServiceConfig.Service, Labels: found.Labels}
	if live.State == "" {
		live.State = "ACTIVE"
	}
	if live.URL == "" {
		live.URL = found.ServiceConfig.URI
	}
	if live.Labels == nil {
		live.Labels = map[string]string{}
	}
	var messages []string
	for _, m := range found.StateMessages {
		if m.Message != "" {
			messages = append(messages, m.Message)
		}
	}
	live.Messages = strings.Join(messages, "; ")
	return live, nil
}

func (d *functionDriver) ensureServiceAccount(ctx context.Context, project, id, label string) (email string, created bool, err error) {
	accountID := serviceAccountIdFor(id)
	email = fmt.Sprintf("%s@%s.iam.gserviceaccount.com", accountID, project)
	display := []rune("cloudgear: " + label)
	if len(display) > 100 {
		display = display[:100]
	}
	body := map[string]any{"accountId": accountID, "serviceAccount": map[string]any{"displayName": string(display)}}
	err = d.fns.HTTP.Do(ctx, http.MethodPost, fmt.Sprintf("%s/projects/%s/serviceAccounts", iamAPI, project), body, nil)
	if err == nil {
		return email, true, nil
	}
	if statusOf(err) == http.StatusConflict {
		return email, false, nil
	}
	return email, false, err
}

func (d *functionDriver) removeServiceAccount(ctx context.Context, project, email string) error {
	err := d.fns.HTTP.Do(ctx, http.MethodDelete, fmt.Sprintf("%s/projects/%s/serviceAccounts/%s", iamAPI, project, email), nil, nil)
	if err != nil && statusOf(err) != http.StatusNotFound {
		return err
	}
	return nil
}

func (d *functionDriver) removeFunction(ctx context.Context, name string) error {
	var op operation
	err := d.fns.HTTP.Do(ctx, http.MethodDelete, functionsAPI+"/"+name, nil, &op)
	if err == nil {
		err = d.waitFor(ctx, op, "deleting "+name)
	}
	if err != nil && statusOf(err) != http.StatusNotFound {
		return err
	}
	return nil
}

// settled waits out a deploy that is still running; a function that is not ACTIVE afterwards is an error.
func (d *functionDriver) settled(ctx context.Context, name string) (*inspected, error) {
	for attempt := 0; attempt < operationAttempts; attempt++ {
		live, err := d.inspect(ctx, name)
		if err != nil {
			return nil, err
		}
		if live == nil {
			return nil, fmt.Errorf("Function %s disappeared while waiting for it", name)
		}
		if live.State == "ACTIVE" {
			return live, nil
		}
		if live.State != "DEPLOYING" {
			suffix := ""
			if live.Messages != "" {
				suffix = ": " + live.Messages
			}
			return nil, fmt.Errorf("Function %s is %s%s", name, live.State, suffix)
		}
		if err := d.sleep(ctx, operationWait); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("Function %s is still deploying after %d minutes; run apply again", name, int(operationAttempts*operationWait/time.Minute))
}

func grantsJSON(ids []string) string {
	sorted := slices.Clone(ids)
	sort.Slice(sorted, func(i, j int) bool { return utf16Less(sorted[i], sorted[j]) })
	list := make(jsonx.Array, len(sorted))
	for i, id := range sorted {
		list[i] = jsonx.String(id)
	}
	return jsonx.MarshalCompact(list)
}

func previousGrants(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// reconcileGrants gives the function's service account the bucket access its permissions ask for, and takes back what it
// no longer needs. Only grants cloudgear itself added are recorded, so only those are ever removed.
func (d *functionDriver) reconcileGrants(ctx context.Context, project, email string, permissions jsonx.Array, previous, id string) (string, error) {
	want, err := desiredGrants(permissions)
	if err != nil {
		return "", err
	}
	had, err := previousGrants(previous)
	if err != nil {
		return "", err
	}
	if len(want) == 0 && len(had) == 0 {
		return grantsJSON(nil), nil
	}
	if len(want) > 0 && email == "" {
		return "", fmt.Errorf(`Function "%s" runs as the project's default service account, and cloudgear will not give that shared account bucket access; deploy it with its own service account instead`, id)
	}
	storage := d.deps.Storage(project)
	member := "serviceAccount:" + email
	wantIDs := map[string]bool{}
	for _, g := range want {
		wantIDs[g.id()] = true
	}
	held := map[string]bool{}
	for _, h := range had {
		held[h] = true
	}
	heldList := func() []string {
		var out []string
		for h := range held {
			out = append(out, h)
		}
		return out
	}
	failed := func(err error) error {
		return &grantsFailed{original: err, recorded: grantsJSON(heldList())}
	}
	for _, grant := range want {
		changed, err := retried(ctx, d, email, func() (bool, error) { return changeGrant(ctx, storage, grant, member, true) })
		if err != nil {
			return "", failed(err)
		}
		if changed {
			held[grant.id()] = true
		}
	}
	for _, old := range had {
		if wantIDs[old] {
			continue
		}
		if _, err := changeGrant(ctx, storage, parseGrant(old), member, false); err != nil {
			return "", failed(err)
		}
		delete(held, old)
	}
	var kept []string
	for h := range held {
		if wantIDs[h] {
			kept = append(kept, h)
		}
	}
	return grantsJSON(kept), nil
}

func (d *functionDriver) ownedBy(live *inspected, entryName string) (bool, error) {
	labels, err := labelsFrom(nil, entryName)
	if err != nil {
		return false, err
	}
	return live.Labels["cloudgear_resource"] == labels["cloudgear_resource"] && live.Labels["cloudgear_managed-by"] == "cloudgear", nil
}

func (d *functionDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	spec := entry.Spec
	source, _ := entry.Source.(*config.Function)
	id := entry.PhysicalName
	permissions, _ := spec.MustGet("permissions").(jsonx.Array)
	auth := text(spec, "auth")
	// Checked first, so a bad permission fails before anything is deployed.
	if _, err := desiredGrants(permissions); err != nil {
		return nil, err
	}
	project, err := d.projectFor(ctx, spec, id)
	if err != nil {
		return nil, err
	}
	name, err := d.nameOf(project, id)
	if err != nil {
		return nil, err
	}
	region := d.fns.Region
	serviceAccountCreatedBefore := false

	existing, err := d.inspect(ctx, name)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		owned, err := d.ownedBy(existing, entry.Name)
		if err != nil {
			return nil, err
		}
		if !owned {
			return nil, fmt.Errorf("A function named \"%s\" exists that cloudgear did not deploy; run `cloudgear import` to adopt it, or use another name", id)
		}
		serviceAccountCreatedBefore = existing.Labels[serviceAccountTag] == "created"
		if existing.State == "FAILED" || existing.State == "UNKNOWN" {
			// A deploy that failed earlier; remove it and start again.
			if err := d.removeFunction(ctx, name); err != nil {
				return nil, err
			}
		} else {
			// Left running by an earlier apply that gave up waiting.
			live, err := d.settled(ctx, name)
			if err != nil {
				return nil, err
			}
			if err := d.setPublic(ctx, name, live.Service, auth == "none"); err != nil {
				return nil, err
			}
			resumed := apply.Out("name", name, "url", live.URL, "project", project, "region", region, "service_account", live.Email, "service_account_created", strconv.FormatBool(serviceAccountCreatedBefore))
			grants, err := d.reconcileGrants(ctx, project, live.Email, permissions, "", id)
			if err != nil {
				var failed *grantsFailed
				if errors.As(err, &failed) {
					return nil, &apply.PartialError{Cause: failed.original, Outputs: with(resumed, "bucket_grants", failed.recorded)}
				}
				return nil, err
			}
			d.deps.log(fmt.Sprintf("adopted function %s, which an earlier apply left deploying", id))
			return with(resumed, "bucket_grants", grants), nil
		}
	}

	email, accountCreated, err := d.ensureServiceAccount(ctx, project, id, entry.Name)
	if err != nil {
		return nil, err
	}
	serviceAccountCreated := accountCreated || serviceAccountCreatedBefore
	started := false
	out, err := func() (apply.Outputs, error) {
		storageSource, err := d.upload(ctx, project, source)
		if err != nil {
			return nil, err
		}
		labels, err := labelsFrom(d.deps.Labels, entry.Name)
		if err != nil {
			return nil, err
		}
		if serviceAccountCreated {
			labels[serviceAccountTag] = "created"
		} else {
			labels[serviceAccountTag] = "existing"
		}
		serviceConfig, err := d.serviceConfig(spec, dc, email)
		if err != nil {
			return nil, err
		}
		body := map[string]any{
			"environment":   "GEN_2",
			"labels":        labels,
			"buildConfig":   map[string]any{"runtime": text(spec, "runtime"), "entryPoint": "handler", "source": map[string]any{"storageSource": storageSource}},
			"serviceConfig": serviceConfig,
		}
		op, err := retried(ctx, d, email, func() (operation, error) {
			var op operation
			err := d.fns.HTTP.Do(ctx, http.MethodPost, fmt.Sprintf("%s/projects/%s/locations/%s/functions?functionId=%s", functionsAPI, project, region, id), body, &op)
			return op, err
		})
		if err != nil {
			return nil, err
		}
		started = true
		if err := d.waitFor(ctx, op, "deploying "+id); err != nil {
			return nil, err
		}
		live, err := d.settled(ctx, name)
		if err != nil {
			return nil, err
		}
		// A new function is private; only a public one needs a binding.
		if auth == "none" {
			if err := d.setPublic(ctx, name, live.Service, true); err != nil {
				return nil, err
			}
		}
		created := apply.Out("name", name, "url", live.URL, "project", project, "region", region, "service_account", email, "service_account_created", strconv.FormatBool(serviceAccountCreated))
		grants, err := d.reconcileGrants(ctx, project, email, permissions, "", id)
		if err != nil {
			// The function is deployed; state keeps it and the grants made so far, and the next apply finishes the rest.
			var failed *grantsFailed
			if errors.As(err, &failed) {
				return nil, &apply.PartialError{Cause: failed.original, Outputs: with(created, "bucket_grants", failed.recorded)}
			}
			return nil, err
		}
		d.deps.log("deployed function " + id)
		return with(created, "bucket_grants", grants), nil
	}()
	if err == nil {
		return out, nil
	}
	// Clean up only after a definite failure. A timeout or a passing error leaves the deploy running for the next apply to pick up.
	cleanup := context.WithoutCancel(ctx)
	var failedOp *operationFailed
	isOpFailure := errors.As(err, &failedOp)
	definite := !started || isOpFailure
	someoneElses := isOpFailure && alreadyExists.MatchString(failedOp.message)
	if definite && !someoneElses {
		removed := true
		if started {
			removed = d.removeFunction(cleanup, name) == nil
		}
		// The account is deleted only when nothing uses it any more.
		if removed && serviceAccountCreated {
			_ = d.removeServiceAccount(cleanup, project, email)
		}
	} else if definite && accountCreated {
		_ = d.removeServiceAccount(cleanup, project, email)
	}
	return nil, err
}

func (d *functionDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, changes []string, dc apply.DriverContext) (apply.Outputs, error) {
	spec := entry.Spec
	source, _ := entry.Source.(*config.Function)
	id := entry.PhysicalName
	permissions, _ := spec.MustGet("permissions").(jsonx.Array)
	if _, err := desiredGrants(permissions); err != nil {
		return nil, err
	}
	project := text(current.Outputs, "project")
	if project == "" {
		var err error
		if project, err = d.projectFor(ctx, spec, id); err != nil {
			return nil, err
		}
	}
	if wanted, recorded := optionsOf(spec)["project"], text(current.Outputs, "project"); wanted != "" && recorded != "" && wanted != recorded {
		return nil, fmt.Errorf(`Function "%s" is in project %s and cannot move to %s`, id, recorded, wanted)
	}
	if recorded := text(current.Outputs, "region"); recorded != "" {
		region, err := d.region()
		if err != nil {
			return nil, err
		}
		if recorded != region {
			return nil, fmt.Errorf(`Function "%s" is in %s and cannot move to %s; destroy it and apply again`, id, recorded, region)
		}
	}
	name := text(current.Outputs, "name")
	if name == "" {
		var err error
		if name, err = d.nameOf(project, id); err != nil {
			return nil, err
		}
	}
	live, err := d.inspect(ctx, name)
	if err != nil {
		return nil, err
	}
	gone := fmt.Errorf(`Function "%s" no longer exists; remove its entry from .cloudgear/state.json to deploy it again`, id)
	if live == nil {
		return nil, gone
	}
	if live.State == "DEPLOYING" || live.State == "DELETING" {
		return nil, fmt.Errorf(`Function "%s" is %s; run apply again once it has finished`, id, live.State)
	}

	var mask []string
	buildConfig := map[string]any{}
	patch := map[string]any{}
	if slices.Contains(changes, "code") {
		mask = append(mask, "buildConfig.source")
		storageSource, err := d.upload(ctx, project, source)
		if err != nil {
			return nil, err
		}
		buildConfig["source"] = map[string]any{"storageSource": storageSource}
	}
	refreshed := false
	if slices.Contains(changes, "dependencies") {
		for _, m := range object(spec, "env") {
			if v, _ := m.Value.(jsonx.String); strings.HasPrefix(string(v), outputReference) {
				refreshed = true
			}
		}
	}
	if slices.Contains(changes, "config") || refreshed {
		mask = append(mask, "serviceConfig.availableMemory", "serviceConfig.timeoutSeconds", "serviceConfig.environmentVariables")
		serviceConfig, err := d.serviceConfig(spec, dc, "")
		if err != nil {
			return nil, err
		}
		patch["serviceConfig"] = serviceConfig
		had := optionsOf(current.Spec)["max_instances"]
		if optionsOf(spec)["max_instances"] != "" {
			mask = append(mask, "serviceConfig.maxInstanceCount")
		} else if had != "" {
			return nil, fmt.Errorf(`Function "%s": max_instances cannot be removed once set; give it a value instead`, id)
		}
		if previous, ok := current.Spec.Get("runtime"); ok && text(spec, "runtime") != string(jsonStringOf(previous)) {
			mask = append(mask, "buildConfig.runtime")
			buildConfig["runtime"] = text(spec, "runtime")
		}
	}
	if len(buildConfig) > 0 {
		patch["buildConfig"] = buildConfig
	}
	url := text(current.Outputs, "url")
	if len(mask) > 0 {
		body := map[string]any{"name": name}
		for key, value := range patch {
			body[key] = value
		}
		var op operation
		err := d.fns.HTTP.Do(ctx, http.MethodPatch, fmt.Sprintf("%s/%s?updateMask=%s", functionsAPI, name, strings.Join(mask, ",")), body, &op)
		if err == nil {
			err = d.waitFor(ctx, op, "updating "+id)
		}
		if err != nil {
			if statusOf(err) == http.StatusNotFound {
				return nil, gone
			}
			return nil, err
		}
		settled, err := d.settled(ctx, name)
		if err != nil {
			return nil, err
		}
		if settled.URL != "" {
			url = settled.URL
		}
	}
	if slices.Contains(changes, "auth") {
		if err := d.setPublic(ctx, name, live.Service, text(spec, "auth") == "none"); err != nil {
			return nil, err
		}
	}
	// Always reconciled: it is idempotent, and after a partial failure the saved spec already holds the permissions that were not all granted.
	email := live.Email
	if recorded, ok := current.Outputs.Get("service_account"); ok {
		email = string(jsonStringOf(recorded))
	}
	grants, err := d.reconcileGrants(ctx, project, email, permissions, text(current.Outputs, "bucket_grants"), id)
	if err != nil {
		var failed *grantsFailed
		if errors.As(err, &failed) {
			return nil, &apply.PartialError{Cause: failed.original, Outputs: with(current.Outputs, "url", url, "bucket_grants", failed.recorded)}
		}
		return nil, err
	}
	return apply.Out("url", url, "bucket_grants", grants), nil
}

func jsonStringOf(v jsonx.Value) jsonx.String {
	s, _ := v.(jsonx.String)
	return s
}

func (d *functionDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	id := current.PhysicalName
	project := text(current.Outputs, "project")
	if project == "" {
		var err error
		if project, err = d.projectFor(ctx, current.Spec, id); err != nil {
			return err
		}
	}
	name := text(current.Outputs, "name")
	if name == "" {
		var err error
		if name, err = d.nameOf(project, id); err != nil {
			return err
		}
	}
	if err := d.removeFunction(ctx, name); err != nil {
		return err
	}
	// The bucket access goes before the account, so no binding is left pointing at a deleted account.
	email := text(current.Outputs, "service_account")
	granted, err := previousGrants(text(current.Outputs, "bucket_grants"))
	if err != nil {
		return err
	}
	if email != "" && len(granted) > 0 {
		storage := d.deps.Storage(project)
		for _, grantText := range granted {
			if _, err := changeGrant(ctx, storage, parseGrant(grantText), "serviceAccount:"+email, false); err != nil {
				// The function is already gone; do not leave its account behind for a binding that cannot be edited.
				d.deps.log(fmt.Sprintf("could not remove %s from %s (%s); remove it by hand", email, parseGrant(grantText).Bucket, err))
			}
		}
	}
	if text(current.Outputs, "service_account_created") == "true" && email != "" {
		if err := d.removeServiceAccount(ctx, project, email); err != nil {
			return err
		}
	}
	d.deps.log("deleted function " + id)
	return nil
}
