package gcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	gwBase    = "apigateway.googleapis.com/v1/projects/proj"
	gwFnName  = "projects/proj/locations/us-central1/functions/proj-fn"
	gwService = "projects/proj/locations/us-central1/services/proj-fn"
)

type gatewayWorld struct {
	apiLabels map[string]string
	hasAPI    bool
	configs   map[string]map[string]string
	gateway   string
}

func gatewayEntry(routes ...string) plan.DesiredEntry {
	list := jsonx.Array{}
	for i := 0; i+1 < len(routes); i += 2 {
		list = append(list, fromMap("key", routes[i], "function", routes[i+1]))
	}
	spec := jsonx.Object{}.Set("domain", str("api.example.com")).Set("region", str("us-central1")).Set("routes", list)
	return plan.DesiredEntry{Kind: "resource", Type: "@gcp.ApiGateway", Name: "api.example.com", PhysicalName: "api.example.com", Spec: spec, Deps: []string{state.Key("@gcp.CloudFunction", "fn")}}
}

func gatewayContext() noContext {
	fn := state.Entry{Type: "@gcp.CloudFunction", PhysicalName: "proj-fn", Outputs: fromMap("name", gwFnName, "url", "https://proj-fn-abc-uc.a.run.app")}
	return noContext{entries: map[string]state.Entry{state.Key("@gcp.CloudFunction", "fn"): fn}}
}

func gatewayFake(t *testing.T, world *gatewayWorld) (*fakeGoogle, *gatewayDriver) {
	names := gatewayNamesFor("api.example.com")
	apiName := "projects/proj/locations/global/apis/" + names.api
	gatewayName := "projects/proj/locations/us-central1/gateways/" + names.gateway
	done := fixed(ok(map[string]any{"name": "operations/op", "done": true}))
	fake, h := newFake(t, router(
		route{"POST serviceusage.googleapis.com/v1/projects/proj/services:batchEnable", done},
		route{"GET cloudfunctions.googleapis.com/v2/" + gwFnName + ":getIamPolicy", fixed(ok(map[string]any{}))},
		route{"POST cloudfunctions.googleapis.com/v2/" + gwFnName + ":setIamPolicy", fixed(ok(map[string]any{}))},
		route{"GET cloudfunctions.googleapis.com/v2/" + gwFnName, fixed(ok(map[string]any{"serviceConfig": map[string]any{"service": gwService}}))},
		route{"GET run.googleapis.com/v2/" + gwService + ":getIamPolicy", fixed(ok(map[string]any{}))},
		route{"POST run.googleapis.com/v2/" + gwService + ":setIamPolicy", fixed(ok(map[string]any{}))},
		route{"POST iam.googleapis.com/v1/projects/proj/serviceAccounts", fixed(ok(map[string]any{}))},
		route{"DELETE iam.googleapis.com/v1/projects/proj/serviceAccounts/", fixed(ok(map[string]any{}))},
		route{"GET apigateway.googleapis.com/v1/" + apiName + "/configs/", func(c call) reply {
			id := c.url[strings.LastIndex(c.url, "/")+1:]
			if _, ok := world.configs[id]; !ok {
				return failure(404, "not found")
			}
			return ok(map[string]any{"state": "ACTIVE"})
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
			world.configs[id] = map[string]string{"cloudgear_managed-by": "cloudgear"}
			return ok(map[string]any{"name": "operations/op", "done": true})
		}},
		route{"DELETE apigateway.googleapis.com/v1/" + apiName + "/configs/", func(c call) reply {
			delete(world.configs, c.url[strings.LastIndex(c.url, "/")+1:])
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
		route{"GET apigateway.googleapis.com/v1/" + gatewayName, func(call) reply {
			if world.gateway == "" {
				return failure(404, "not found")
			}
			return ok(map[string]any{"apiConfig": world.gateway, "defaultHostname": "gw-hash.uc.gateway.dev", "state": "ACTIVE"})
		}},
		route{"POST apigateway.googleapis.com/v1/projects/proj/locations/us-central1/gateways?gatewayId=" + names.gateway, func(c call) reply {
			world.gateway = c.json(t)["apiConfig"].(string)
			return ok(map[string]any{"name": "operations/op", "done": true})
		}},
		route{"PATCH apigateway.googleapis.com/v1/" + gatewayName + "?updateMask=apiConfig", func(c call) reply {
			world.gateway = c.json(t)["apiConfig"].(string)
			return ok(map[string]any{"name": "operations/op", "done": true})
		}},
		route{"DELETE apigateway.googleapis.com/v1/" + gatewayName, func(call) reply { world.gateway = ""; return ok(map[string]any{"name": "operations/op", "done": true}) }},
	))
	var slept time.Duration
	return fake, &gatewayDriver{deps: baseDeps(nil), gw: GatewayDeps{HTTP: h, Sleep: noSleep(&slept)}}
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

func TestGatewayCreateBuildsTheChainAndUpdateSwapsTheConfig(t *testing.T) {
	world := &gatewayWorld{configs: map[string]map[string]string{}}
	fake, driver := gatewayFake(t, world)
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	got := outputMap(out)
	names := gatewayNamesFor("api.example.com")
	if got["url"] != "https://gw-hash.uc.gateway.dev" || got["api_id"] != names.api || got["gateway_id"] != names.gateway || got["service_account"] != names.email("proj") || got["service_account_created"] != "true" || got["invoker_functions"] != `["`+gwFnName+`"]` {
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
	if fake.count("POST run.googleapis.com/v2/"+gwService+":setIamPolicy") != 1 || fake.count("POST cloudfunctions.googleapis.com/v2/"+gwFnName+":setIamPolicy") != 1 {
		t.Fatalf("invoker grants: %v", fake.sequence())
	}
	first := world.gateway

	again, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn"), state.Entry{Outputs: out}, nil, gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	if world.gateway != first || fake.count("PATCH ") != 0 || fake.count("POST "+gwBase+"/locations/global/apis/"+names.api+"/configs") != 1 {
		t.Fatalf("an unchanged update must not touch the gateway: %v", fake.sequence())
	}

	if _, err := driver.Update(context.Background(), gatewayEntry("GET /a", "proj-fn", "POST /b", "proj-fn"), state.Entry{Outputs: again}, nil, gatewayContext()); err != nil {
		t.Fatal(err)
	}
	if world.gateway == first || fake.count("PATCH ") != 1 || len(world.configs) != 1 {
		t.Fatalf("the gateway must move to the new config and the old one go: %v %v", world.configs, fake.sequence())
	}
}

func TestGatewayCreateRefusesAnAPIItDidNotDeploy(t *testing.T) {
	world := &gatewayWorld{hasAPI: true, apiLabels: map[string]string{}, configs: map[string]map[string]string{}}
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
	world := &gatewayWorld{configs: map[string]map[string]string{}}
	fake, driver := gatewayFake(t, world)
	out, err := driver.Create(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext())
	if err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.calls = nil
	fake.mu.Unlock()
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
	if strings.Join(order, ",") != "gateway,config,api,account" || world.hasAPI || world.gateway != "" || len(world.configs) != 0 {
		t.Fatalf("got %v", order)
	}
	if fake.count("POST cloudfunctions.googleapis.com/v2/"+gwFnName+":setIamPolicy") != 0 {
		t.Fatal("nothing was granted at the start of the delete, so nothing is written")
	}
}

func TestGatewayAdoptRecordsAnExistingGateway(t *testing.T) {
	world := &gatewayWorld{configs: map[string]map[string]string{}}
	_, driver := gatewayFake(t, world)
	adopted, err := driver.Adopt(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext(), apply.AdoptHint{})
	if err != nil || adopted != nil {
		t.Fatalf("a missing gateway adopts nothing: %v %v", adopted, err)
	}
	world.gateway = apiPath("proj", gatewayNamesFor("api.example.com").api) + "/configs/c"
	world.configs["c"] = map[string]string{}
	adopted, err = driver.Adopt(context.Background(), gatewayEntry("GET /a", "proj-fn"), gatewayContext(), apply.AdoptHint{})
	if err != nil || adopted == nil || outputMap(adopted.Outputs)["url"] != "https://gw-hash.uc.gateway.dev" {
		t.Fatalf("%v %v", adopted, err)
	}
}
