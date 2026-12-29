package gcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	gwBase   = "apigateway.googleapis.com/v1/projects/proj"
	gwPrefix = "projects/proj/locations/us-central1/"
)

func gwFn(name string) string { return gwPrefix + "functions/" + name }

type gatewayWorld struct {
	apiLabels     map[string]string
	hasAPI        bool
	configs       map[string]map[string]string
	failed        map[string]bool
	failNext      bool
	postErrors    int
	gateways      map[string]string
	gatewayLabels map[string]map[string]string
	failGateway   bool
	invokers      map[string]bool
	failSet       map[string]bool
	propagation   int
	numberPaths   bool
	accountExists bool
	opError       string
	members       map[string][]string
	configAccount string
	configError   int
}

func newWorld() *gatewayWorld {
	return &gatewayWorld{configs: map[string]map[string]string{}, failed: map[string]bool{}, gateways: map[string]string{}, gatewayLabels: map[string]map[string]string{}, invokers: map[string]bool{}, members: map[string][]string{}, failSet: map[string]bool{}}
}

func gatewayEntry(routes ...string) plan.DesiredEntry {
	list := jsonx.Array{}
	for i := 0; i+1 < len(routes); i += 2 {
		list = append(list, fromMap("key", routes[i], "function", routes[i+1]))
	}
	spec := jsonx.Object{}.Set("domain", str("api.example.com")).Set("region", str("us-central1")).Set("routes", list)
	return plan.DesiredEntry{Kind: "resource", Type: "@gcp.ApiGateway", Name: "api.example.com", PhysicalName: "api.example.com", Spec: spec, Deps: []string{state.Key("@gcp.CloudFunction", "fn"), state.Key("@gcp.CloudFunction", "fn2")}}
}

func gatewayContext() noContext {
	entries := map[string]state.Entry{}
	for _, id := range []string{"fn", "fn2"} {
		physical := "proj-" + id
		entries[state.Key("@gcp.CloudFunction", id)] = state.Entry{Type: "@gcp.CloudFunction", PhysicalName: physical, Outputs: fromMap("name", gwFn(physical), "url", "https://"+physical+"-abc-uc.a.run.app")}
	}
	return noContext{entries: entries}
}

func lastSegment(c call) string {
	path, _, _ := strings.Cut(c.url, "?")
	return path[strings.LastIndex(path, "/")+1:]
}

func gatewayFake(t *testing.T, world *gatewayWorld) (*fakeGoogle, *gatewayDriver) {
	names := gatewayNamesFor("api.example.com")
	apiName := "projects/proj/locations/global/apis/" + names.api
	done := fixed(ok(map[string]any{"name": "operations/op", "done": true}))
	region := func(c call) string {
		rest := c.url[strings.Index(c.url, "/locations/")+len("/locations/"):]
		return rest[:strings.Index(rest, "/")]
	}
	policyOf := func(c call) string {
		path, _, _ := strings.Cut(c.url, ":")
		return path[strings.Index(path, "/v2/")+len("/v2/"):]
	}
	roleOf := func(c call) string {
		if strings.Contains(c.url, "run.googleapis.com") {
			return "roles/run.invoker"
		}
		return "roles/cloudfunctions.invoker"
	}
	policyReply := func(c call) reply {
		members := world.members[policyOf(c)]
		if members == nil && world.invokers[policyOf(c)] {
			members = []string{"serviceAccount:" + names.email("proj")}
		}
		if len(members) == 0 {
			return ok(map[string]any{})
		}
		return ok(map[string]any{"bindings": []any{map[string]any{"role": roleOf(c), "members": members}}})
	}
	setPolicy := func(c call) reply {
		resource := policyOf(c)
		if world.failSet[strings.Replace(resource, "services/", "functions/", 1)] {
			return failure(500, "backend error")
		}
		if world.propagation > 0 {
			world.propagation--
			return failure(400, "Service account "+names.email("proj")+" does not exist.")
		}
		var body struct {
			Policy Policy `json:"policy"`
		}
		_ = json.Unmarshal(c.body, &body)
		members := []string{}
		for _, b := range body.Policy.Bindings {
			members = append(members, b.Members...)
		}
		world.members[resource], world.invokers[resource] = members, len(members) > 0
		return ok(map[string]any{})
	}
	general := router(
		route{"POST serviceusage.googleapis.com/v1/projects/proj/services:batchEnable", done},
		route{"GET cloudfunctions.googleapis.com/v2/" + gwPrefix + "functions/", func(c call) reply {
			if strings.Contains(c.url, ":getIamPolicy") {
				return policyReply(c)
			}
			return ok(map[string]any{"serviceConfig": map[string]any{"service": gwPrefix + "services/" + lastSegment(c)}})
		}},
		route{"GET run.googleapis.com/v2/", policyReply},
		route{"POST cloudfunctions.googleapis.com/v2/", setPolicy},
		route{"POST run.googleapis.com/v2/", setPolicy},
		route{"POST iam.googleapis.com/v1/projects/proj/serviceAccounts", func(call) reply {
			if world.accountExists {
				return failure(409, "already exists")
			}
			return ok(map[string]any{})
		}},
		route{"GET iam.googleapis.com/v1/projects/-/serviceAccounts/", fixed(ok(map[string]any{"email": foreignAccount}))},
		route{"DELETE iam.googleapis.com/v1/projects/proj/serviceAccounts/", fixed(ok(map[string]any{}))},
		route{"GET apigateway.googleapis.com/v1/" + apiName + "/configs/", func(c call) reply {
			id := lastSegment(c)
			if _, ok := world.configs[id]; !ok {
				return failure(404, "not found")
			}
			state := "ACTIVE"
			if world.failed[id] {
				state = "FAILED"
			}
			if world.configError != 0 {
				return failure(world.configError, "backend error")
			}
			account := world.configAccount
			if account == "" {
				account = names.email("proj")
			}
			if account == "none" {
				return ok(map[string]any{"state": state})
			}
			return ok(map[string]any{"state": state, "gatewayServiceAccount": "projects/-/serviceAccounts/" + account})
		}},
		route{"GET apigateway.googleapis.com/v1/" + apiName + "/configs?", func(call) reply {
			var list []map[string]any
			for id, labels := range world.configs {
				list = append(list, map[string]any{"name": apiName + "/configs/" + id, "labels": labels})
			}
			return ok(map[string]any{"apiConfigs": list})
		}},
		route{"POST apigateway.googleapis.com/v1/" + apiName + "/configs?apiConfigId=", func(c call) reply {
			id := c.url[strings.LastIndex(c.url, "=")+1:]
			if _, exists := world.configs[id]; exists {
				return failure(409, "config already exists")
			}
			world.configs[id] = map[string]string{"cloudgear_managed-by": "cloudgear"}
			if world.failNext {
				world.failed[id], world.failNext = true, false
			}
			if world.opError != "" {
				return ok(map[string]any{"name": "operations/op", "done": true, "error": map[string]any{"message": world.opError}})
			}
			if world.postErrors > 0 {
				world.postErrors--
				return failure(400, "Service account "+names.email("proj")+" does not exist.")
			}
			return ok(map[string]any{"name": "operations/op", "done": true})
		}},
		route{"DELETE apigateway.googleapis.com/v1/" + apiName + "/configs/", func(c call) reply {
			delete(world.configs, lastSegment(c))
			delete(world.failed, lastSegment(c))
			return ok(map[string]any{"name": "operations/op", "done": true})
		}},
		route{"GET apigateway.googleapis.com/v1/" + apiName, func(call) reply {
			if !world.hasAPI {
				return failure(404, "not found")
			}
			return ok(map[string]any{"labels": world.apiLabels, "managedService": "api-abc.apigateway.proj.cloud.goog"})
		}},
		route{"POST apigateway.googleapis.com/v1/projects/proj/locations/global/apis?apiId=" + names.api, func(call) reply {
			world.hasAPI, world.apiLabels = true, map[string]string{"cloudgear_managed-by": "cloudgear", "cloudgear_resource": "api_example_com"}
			return ok(map[string]any{"name": "operations/op", "done": true})
		}},
		route{"DELETE apigateway.googleapis.com/v1/" + apiName, func(call) reply {
			world.hasAPI = false
			return ok(map[string]any{"name": "operations/op", "done": true})
		}},
	)
	var fake *fakeGoogle
	var h HTTP
	fake, h = newFake(t, func(c call) reply {
		if !strings.Contains(c.url, "/gateways") {
			return general(c)
		}
		r := region(c)
		switch {
		case c.method == "GET":
			config, exists := world.gateways[r]
			if !exists {
				return failure(404, "not found")
			}
			if world.numberPaths {
				config = strings.Replace(config, "projects/proj/", "projects/123456/", 1)
			}
			return ok(map[string]any{"apiConfig": config, "defaultHostname": "gw-" + r + ".gateway.dev", "state": "ACTIVE", "labels": world.gatewayLabels[r]})
		case c.method == "POST" || c.method == "PATCH":
			if world.failGateway {
				return failure(500, "backend error")
			}
			world.gateways[r] = c.json(t)["apiConfig"].(string)
			if c.method == "POST" {
				world.gatewayLabels[r] = map[string]string{"cloudgear_managed-by": "cloudgear", "cloudgear_resource": "api_example_com"}
			}
		case c.method == "DELETE":
			delete(world.gateways, r)
		}
		return ok(map[string]any{"name": "operations/op", "done": true})
	})
	_ = fake
	var slept time.Duration
	return fake, &gatewayDriver{deps: baseDeps(nil), gw: GatewayDeps{HTTP: h, Sleep: noSleep(&slept)}}
}

func (f *fakeGoogle) reset() {
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
}

func (f *fakeGoogle) writes() []string {
	var out []string
	for _, c := range f.sequence() {
		if !strings.HasPrefix(c, "GET ") {
			out = append(out, c)
		}
	}
	return out
}

func TestOpenAPIDocumentRoutesPathsToFunctionURLs(t *testing.T) {
	routes := []gatewayRoute{{"ANY", "/items/{id}", "a"}, {"GET", "/items/{id}", "b"}, {"POST", "/", "a"}}
	raw, err := openAPIDocument("api.example.com", routes, map[string]string{"a": "https://a.run.app/", "b": "https://b.run.app"})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Swagger string
		Paths   map[string]map[string]struct {
			Backend    map[string]string `json:"x-google-backend"`
			Parameters []map[string]any
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	item := doc.Paths["/items/{id}"]
	if doc.Swagger != "2.0" || len(item) != 7 {
		t.Fatalf("got %s", raw)
	}
	if item["get"].Backend["address"] != "https://b.run.app" || item["delete"].Backend["address"] != "https://a.run.app" || item["delete"].Backend["jwt_audience"] != "https://a.run.app" {
		t.Fatalf("an explicit method must beat ANY: %s", raw)
	}
	if item["get"].Backend["path_translation"] != "APPEND_PATH_TO_ADDRESS" || len(item["get"].Parameters) != 1 {
		t.Fatalf("got %s", raw)
	}
	if _, ok := doc.Paths["/"]["post"]; !ok {
		t.Fatalf("got %s", raw)
	}
	if _, err := openAPIDocument("d", routes, map[string]string{}); err == nil || !strings.Contains(err.Error(), "has no URL yet") {
		t.Fatalf("got %v", err)
	}
}

func TestOpenAPIOperationIDsAreUnique(t *testing.T) {
	paths := []string{"/a-b", "/a/b", "/users/{id}", "/users/id", "/Users/Id", "/A-B"}
	var routes []gatewayRoute
	for _, p := range paths {
		routes = append(routes, gatewayRoute{"GET", p, "a"})
	}
	raw, err := openAPIDocument("d", routes, map[string]string{"a": "https://a.run.app"})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			ID string `json:"operationId"`
		}
	}
	_ = json.Unmarshal(raw, &doc)
	seen := map[string]string{}
	for path, ops := range doc.Paths {
		id := ops["get"].ID
		if other, dup := seen[id]; dup {
			t.Fatalf("%s and %s share %s", path, other, id)
		}
		seen[id] = path
	}
	if len(seen) != len(paths) {
		t.Fatalf("got %d ids", len(seen))
	}
}

func TestGatewayCreateBuildsTheChainAndUpdateSwapsTheConfig(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	got := outputMap(out)
	names := gatewayNamesFor("api.example.com")
	if got["url"] != "https://gw-us-central1.gateway.dev" || got["api_id"] != names.api || got["gateway_id"] != names.gateway || got["service_account"] != names.email("proj") || got["service_account_created"] != "true" || got["invoker_functions"] != `["`+gwFn("proj-fn")+`"]` {
		t.Fatalf("outputs %v", got)
	}
	create := fake.find("POST " + gwBase + "/locations/global/apis/" + names.api + "/configs")[0].json(t)
	if create["gatewayServiceAccount"] != "projects/-/serviceAccounts/"+names.email("proj") {
		t.Fatalf("config %v", create)
	}
	document, _ := base64.StdEncoding.DecodeString(create["openapiDocuments"].([]any)[0].(map[string]any)["document"].(map[string]any)["contents"].(string))
	if !strings.Contains(string(document), `"address":"https://proj-fn-abc-uc.a.run.app"`) {
		t.Fatalf("document %s", document)
	}
	first := world.gateways["us-central1"]

	fake.reset()
	again, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: out}, nil, gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	if writes := fake.writes(); len(writes) != 0 {
		t.Fatalf("an unchanged update must write nothing: %v", writes)
	}

	if _, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn", "POST /b", "proj-fn"), state.Entry{Outputs: again}, nil, gatewayContext()); err != nil {
		t.Fatal(err)
	}
	if world.gateways["us-central1"] == first || fake.count("PATCH ") != 1 || len(world.configs) != 1 {
		t.Fatalf("the gateway must move to the new config and the old one go: %v %v", world.configs, fake.sequence())
	}
}

func TestGatewayRecreatesAFailedConfig(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	world.failNext = true
	if _, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext()); err == nil || !strings.Contains(err.Error(), "failed to build and was deleted") {
		t.Fatalf("got %v", err)
	}
	if len(world.configs) != 0 {
		t.Fatalf("the failed config must go: %v", world.configs)
	}
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	if err != nil || len(world.configs) != 1 {
		t.Fatalf("%v %v", err, world.configs)
	}
	for id := range world.configs {
		world.failed[id] = true
	}
	fake.reset()
	if _, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: out}, nil, gatewayContext()); err != nil {
		t.Fatal(err)
	}
	if fake.count("DELETE "+gwBase+"/locations/global/apis/") != 1 || fake.count("POST "+gwBase+"/locations/global/apis/") != 1 || len(world.failed) != 0 {
		t.Fatalf("a failed config is deleted and made again: %v", fake.sequence())
	}
}

func TestGatewayConfigRetryDeletesTheConfigBeforeReposting(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	world.postErrors = 1
	if _, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext()); err != nil {
		t.Fatalf("got %v", err)
	}
	if fake.count("POST "+gwBase+"/locations/global/apis/") != 2 || fake.count("DELETE "+gwBase+"/locations/global/apis/") != 1 {
		t.Fatalf("got %v", fake.sequence())
	}
}

func TestGatewayGrantsStayRecordedWhenALaterStepFails(t *testing.T) {
	world := newWorld()
	_, driver := gatewayFake(t, world)
	world.failSet[gwFn("proj-fn2")] = true
	_, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn", "GET /b", "proj-fn2"), gatewayContext())
	var partial *apply.PartialError
	if err == nil || !asPartial(err, &partial) {
		t.Fatalf("got %v", err)
	}
	if got := outputMap(partial.Outputs)["invoker_functions"]; got != `["`+gwFn("proj-fn")+`"]` {
		t.Fatalf("the first grant must be recorded: %s", got)
	}
}

func TestGatewayRemovalShrinksTheRecordOnlyAfterItSucceeds(t *testing.T) {
	world := newWorld()
	_, driver := gatewayFake(t, world)
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn", "GET /b", "proj-fn2"), gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	world.failSet[gwFn("proj-fn2")] = true
	_, err = driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: out}, nil, gatewayContext())
	var partial *apply.PartialError
	if err == nil || !asPartial(err, &partial) {
		t.Fatalf("got %v", err)
	}
	if got := invokerFunctions(partial.Outputs); len(got) != 2 {
		t.Fatalf("a failed removal stays recorded: %v", got)
	}
	world.failSet[gwFn("proj-fn2")] = false
	out2, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: partial.Outputs}, nil, gatewayContext())
	if err != nil || len(invokerFunctions(out2)) != 1 || world.invokers[gwFn("proj-fn2")] {
		t.Fatalf("%v %v", err, invokerFunctions(out2))
	}
}

func TestGatewayGrantRetriesWhileTheNewAccountPropagates(t *testing.T) {
	world := newWorld()
	_, driver := gatewayFake(t, world)
	world.propagation = 2
	if _, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext()); err != nil {
		t.Fatalf("got %v", err)
	}
	if !world.invokers[gwFn("proj-fn")] {
		t.Fatal("the grant never landed")
	}
}

func TestGatewayRefusesAGatewayItDidNotDeployUnlessInState(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	world.gatewayLabels["us-central1"] = map[string]string{}
	if _, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn", "GET /b", "proj-fn"), gatewayContext()); err == nil || !strings.Contains(err.Error(), `gateway named`) {
		t.Fatalf("got %v", err)
	}
	if fake.count("PATCH ") != 0 {
		t.Fatal("a foreign gateway must not be patched")
	}
	if _, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn", "GET /b", "proj-fn"), state.Entry{Outputs: out}, nil, gatewayContext()); err != nil || fake.count("PATCH ") != 1 {
		t.Fatalf("a gateway in state is ours: %v", err)
	}
}

func TestGatewayRecordsItsIDBeforeCreatingSoATimeoutIsDeletable(t *testing.T) {
	world := newWorld()
	_, driver := gatewayFake(t, world)
	world.failGateway = true
	_, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	var partial *apply.PartialError
	if err == nil || !asPartial(err, &partial) || outputMap(partial.Outputs)["gateway_id"] == "" {
		t.Fatalf("got %v", err)
	}
}

func TestGatewayMovesWhenTheRegionChanges(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	moved := gatewayEntry("GET /a", "proj-fn")
	moved.Spec = moved.Spec.Set("region", str("us-east1"))
	fn := gatewayContext()
	if _, err := driver.Update(context.Background(), moved, state.Entry{Outputs: out}, nil, fn); err != nil {
		t.Fatal(err)
	}
	if _, old := world.gateways["us-central1"]; old || world.gateways["us-east1"] == "" {
		t.Fatalf("the old gateway must go: %v", world.gateways)
	}
	if fake.count("DELETE "+gwBase+"/locations/us-central1/gateways/") != 1 {
		t.Fatalf("got %v", fake.sequence())
	}
}

func TestGatewayCreateRefusesAnAPIItDidNotDeploy(t *testing.T) {
	world := newWorld()
	world.hasAPI, world.apiLabels = true, map[string]string{}
	_, driver := gatewayFake(t, world)
	_, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	if err == nil || !strings.Contains(err.Error(), "cloudgear did not deploy") {
		t.Fatalf("got %v", err)
	}
	if _, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), noContext{}); err == nil || !strings.Contains(err.Error(), "has no URL yet") {
		t.Fatalf("got %v", err)
	}
}

func TestGatewayDeleteRemovesGatewayConfigsAPIGrantsThenAccount(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	fake.reset()
	if err := driver.Delete(context.Background(), state.Entry{Outputs: out}, noContext{}); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, c := range fake.find("DELETE ") {
		switch {
		case strings.Contains(c.url, "/gateways/"):
			order = append(order, "gateway")
		case strings.Contains(c.url, "/configs/"):
			order = append(order, "config")
		case strings.Contains(c.url, "/apis/"):
			order = append(order, "api")
		case strings.Contains(c.url, "serviceAccounts"):
			order = append(order, "account")
		}
	}
	if strings.Join(order, ",") != "gateway,config,api,account" || world.hasAPI || len(world.gateways) != 0 || len(world.configs) != 0 || world.invokers[gwFn("proj-fn")] {
		t.Fatalf("got %v", order)
	}
}

func TestGatewayAdoptRecordsGrantsAndLaterRemovesTheUnlabeledConfig(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	names := gatewayNamesFor("api.example.com")
	adopted, err := driver.Adopt(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext(), apply.AdoptHint{})
	if err != nil || adopted != nil {
		t.Fatalf("a missing gateway adopts nothing: %v %v", adopted, err)
	}
	world.hasAPI, world.apiLabels = true, map[string]string{}
	oldConfig := "projects/proj/locations/global/apis/" + names.api + "/configs/old"
	world.configs["old"] = map[string]string{}
	world.gateways["us-central1"] = oldConfig
	world.invokers[gwFn("proj-fn")] = true
	fake.reset()
	adopted, err = driver.Adopt(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext(), apply.AdoptHint{})
	if err != nil || adopted == nil {
		t.Fatalf("%v %v", adopted, err)
	}
	got := outputMap(adopted.Outputs)
	if got["url"] != "https://gw-us-central1.gateway.dev" || got["adopted_config"] != oldConfig || got["invoker_functions"] != `["`+gwFn("proj-fn")+`"]` {
		t.Fatalf("%v", got)
	}
	out, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: adopted.Outputs}, nil, gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	cleared, kept := outputMap(out)["adopted_config"]
	if _, left := world.configs["old"]; left || len(world.configs) != 1 || !kept || cleared != "" {
		t.Fatalf("the adopted config goes after the swap: %v", world.configs)
	}
}

const foreignAccount = "mine@proj.iam.gserviceaccount.com"

func adoptWorld(t *testing.T, account string) (*gatewayWorld, *fakeGoogle, *gatewayDriver) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	names := gatewayNamesFor("api.example.com")
	world.hasAPI, world.apiLabels = true, map[string]string{}
	world.configs["old"] = map[string]string{}
	world.configAccount = account
	world.gateways["us-central1"] = "projects/proj/locations/global/apis/" + names.api + "/configs/old"
	return world, fake, driver
}

func adopt(t *testing.T, driver *gatewayDriver, routes ...string) *apply.Adopted {
	t.Helper()
	adopted, err := driver.Adopt(context.Background(), gatewayEntry(routes...), gatewayContext(), apply.AdoptHint{})
	if err != nil || adopted == nil {
		t.Fatalf("%v %v", adopted, err)
	}
	return adopted
}

func TestGatewayKeepsAnImportedAccountThroughApplyAndDelete(t *testing.T) {
	world, fake, driver := adoptWorld(t, foreignAccount)
	adopted := adopt(t, driver, "GET /a", "proj-fn")
	if !strings.Contains(strings.Join(adopted.Notes, "; "), "keeps its service account "+foreignAccount) {
		t.Fatalf("%v", adopted.Notes)
	}
	world.configAccount = ""
	fake.reset()
	out, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: adopted.Outputs}, nil, gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	got := outputMap(out)
	if got["service_account"] != foreignAccount || got["service_account_created"] != "false" || len(fake.find("POST iam.googleapis.com")) != 0 {
		t.Fatalf("%v", got)
	}
	posts := fake.find("POST apigateway.googleapis.com")
	if len(posts) != 1 || posts[0].json(t)["gatewayServiceAccount"] != "projects/-/serviceAccounts/"+foreignAccount {
		t.Fatalf("%v", posts)
	}
	member := "serviceAccount:" + foreignAccount
	if !slices.Contains(world.members[gwFn("proj-fn")], member) || got["invoker_functions"] != "" {
		t.Fatalf("%v %v", world.members, got)
	}
	fake.reset()
	if err := driver.Delete(context.Background(), state.Entry{Outputs: out}, gatewayContext()); err != nil {
		t.Fatal(err)
	}
	if len(fake.find("DELETE iam.googleapis.com")) != 0 || !slices.Contains(world.members[gwFn("proj-fn")], member) {
		t.Fatalf("the account and its grants stay: %v", world.members)
	}
}

func TestGatewayNeverRevokesFromTheImportedAccountWhenARouteLeaves(t *testing.T) {
	world, _, driver := adoptWorld(t, foreignAccount)
	adopted := adopt(t, driver, "GET /a", "proj-fn", "GET /b", "proj-fn2")
	out, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn", "GET /b", "proj-fn2"), state.Entry{Outputs: adopted.Outputs}, nil, gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: out}, nil, gatewayContext()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(world.members[gwFn("proj-fn2")], "serviceAccount:"+foreignAccount) {
		t.Fatalf("%v", world.members)
	}
}

func TestGatewayCarriedAccountStaysInItsProject(t *testing.T) {
	out := newOutputs(apply.Out("service_account", foreignAccount, "service_account_created", "false", "account_project", "proj"))
	own := gatewayNamesFor("api.example.com").email("proj")
	if got := adoptedAccount(out, own, "proj"); got != foreignAccount {
		t.Fatalf("%q", got)
	}
	if got := adoptedAccount(out, own, "other"); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestGatewayRegionMoveKeepsTheImportedAccount(t *testing.T) {
	_, fake, driver := adoptWorld(t, foreignAccount)
	adopted := adopt(t, driver, "GET /a", "proj-fn")
	moved := gatewayEntry("GET /a", "proj-fn")
	moved.Spec = moved.Spec.Set("region", str("europe-west1"))
	fake.reset()
	out, err := driver.Update(context.Background(), moved, state.Entry{Outputs: adopted.Outputs}, nil, gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	if got := outputMap(out); got["service_account"] != foreignAccount || got["region"] != "europe-west1" || len(fake.find("POST iam.googleapis.com")) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestGatewayAdoptResolvesAnAccountNamedByUniqueID(t *testing.T) {
	_, _, driver := adoptWorld(t, "123456789")
	if got := outputMap(adopt(t, driver, "GET /a", "proj-fn").Outputs)["service_account"]; got != foreignAccount {
		t.Fatalf("%v", got)
	}
}

func TestGatewayAdoptSaysWhenThereIsNoAccountToKeep(t *testing.T) {
	_, _, driver := adoptWorld(t, "none")
	adopted := adopt(t, driver, "GET /a", "proj-fn")
	note := strings.Join(adopted.Notes, "; ")
	if outputMap(adopted.Outputs)["service_account"] != "" || !strings.Contains(note, "names no service account") || strings.Contains(note, "keeps its service account") {
		t.Fatalf("%v", note)
	}
}

func TestGatewayAdoptFailsWhenTheAccountCannotBeRead(t *testing.T) {
	world, _, driver := adoptWorld(t, foreignAccount)
	world.configError = 500
	adopted, err := driver.Adopt(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext(), apply.AdoptHint{})
	if err == nil || adopted != nil {
		t.Fatalf("%v %v", adopted, err)
	}
	delete(world.configs, "old")
	world.configError = 0
	if _, err = driver.Adopt(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext(), apply.AdoptHint{}); err == nil {
		t.Fatal("a missing config must not adopt")
	}
}

func asPartial(err error, target **apply.PartialError) bool { return errors.As(err, target) }

func TestGatewayAcceptsAProjectNumberInTheConfigPath(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	world.numberPaths = true
	fake.reset()
	if _, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: out}, nil, gatewayContext()); err != nil {
		t.Fatal(err)
	}
	if writes := fake.writes(); len(writes) != 0 {
		t.Fatalf("got %v", writes)
	}
}

func TestGatewayKeepsTheAccountCreatedFlagOnAConflict(t *testing.T) {
	world := newWorld()
	world.accountExists = true
	_, driver := gatewayFake(t, world)
	out, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: fromMap("service_account_created", "true")}, nil, gatewayContext())
	if err != nil || outputMap(out)["service_account_created"] != "true" {
		t.Fatalf("%v %v", err, outputMap(out))
	}
}

func TestGatewayDoesNotRetryAPermissionError(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	world.opError = "Caller lacks iam.serviceAccounts.actAs on " + gatewayNamesFor("api.example.com").email("proj")
	if _, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext()); err == nil || !strings.Contains(err.Error(), "actAs") {
		t.Fatalf("got %v", err)
	}
	if n := fake.count("POST " + gwBase + "/locations/global/apis/"); n != 1 {
		t.Fatalf("a permission error is not retried: %d posts", n)
	}
}

func TestGatewayRevokesAfterThePointerMoves(t *testing.T) {
	world := newWorld()
	fake, driver := gatewayFake(t, world)
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn", "GET /b", "proj-fn2"), gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	fake.reset()
	if _, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: out}, nil, gatewayContext()); err != nil {
		t.Fatal(err)
	}
	patch, revoke := -1, -1
	for i, c := range fake.sequence() {
		if strings.HasPrefix(c, "PATCH ") {
			patch = i
		}
		if strings.Contains(c, "proj-fn2:setIamPolicy") {
			revoke = i
		}
	}
	if patch < 0 || revoke < patch {
		t.Fatalf("got %v", fake.sequence())
	}
}
