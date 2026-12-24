package apply

import (
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func TestEndpointsListTheGCPGatewayAsTheAPI(t *testing.T) {
	cfg := &config.Config{Provider: "gcp", API: &config.API{Provider: "gcp", Domain: "api.example.com"}}
	st := state.New("proj", "gcp")
	if Endpoints(cfg, st) != nil {
		t.Fatal("nothing is deployed yet")
	}
	st.Put(state.Entry{Key: state.Key("@gcp.ApiGateway", "api.example.com"), Type: "@gcp.ApiGateway", Name: "api.example.com", Outputs: jsonx.Object{}.Set("url", jsonx.String("https://gw.uc.gateway.dev")).Set("gateway_id", jsonx.String("cg-gw"))})
	api, _ := Endpoints(cfg, st).MustGet("api").(jsonx.Object)
	if got := jsonx.MarshalCompact(api); got != `{"domain":"api.example.com","url":"https://gw.uc.gateway.dev","id":"cg-gw"}` {
		t.Fatalf("got %s", got)
	}
}
