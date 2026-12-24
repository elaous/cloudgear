package gcp

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func TestFactoryBuildsEveryGCPDriverWithoutCredentials(t *testing.T) {
	drivers, err := factory(context.Background(), apply.Env{Config: &config.Config{Project: "p"}, ConfigDir: t.TempDir(), Environment: "prod", Author: "Jo"})
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for typ := range drivers {
		types = append(types, typ)
	}
	sort.Strings(types)
	if strings.Join(types, ",") != "@gcp.ApiGateway,@gcp.Certificate,@gcp.CloudCdn,@gcp.CloudFunction,@gcp.GCS" {
		t.Fatalf("got %v", types)
	}
	if _, err := factory(context.Background(), apply.Env{Config: &config.Config{Project: "p"}, ExtraTags: map[string]string{"cloudgear:x": "1"}}); err == nil || !strings.Contains(err.Error(), "is reserved") {
		t.Fatalf("got %v", err)
	}
}

func TestRegisteredAsGCP(t *testing.T) {
	drivers, err := apply.BuildDrivers(context.Background(), []string{"gcp"}, apply.Env{Config: &config.Config{Project: "p"}})
	if err != nil || drivers["@gcp.GCS"] == nil {
		t.Fatalf("%v", err)
	}
}

func TestRegionPrecedence(t *testing.T) {
	t.Setenv("GOOGLE_CLOUD_REGION", "from-google")
	t.Setenv("CLOUDSDK_COMPUTE_REGION", "from-sdk")
	cfg := &config.Config{Region: "from-router"}
	cases := []struct {
		env  apply.Env
		want string
	}{
		{apply.Env{Config: cfg, Region: "from-flag"}, "from-router"},
		{apply.Env{Config: &config.Config{}, Region: "from-flag"}, "from-flag"},
		{apply.Env{Config: &config.Config{}}, "from-google"},
	}
	for _, c := range cases {
		if got := regionFor(c.env); got != c.want {
			t.Errorf("got %s, want %s", got, c.want)
		}
	}
	t.Setenv("GOOGLE_CLOUD_REGION", "")
	if got := regionFor(apply.Env{Config: &config.Config{}}); got != "from-sdk" {
		t.Errorf("got %s", got)
	}
}

func TestEdgeIDLowercasesLikeJavaScript(t *testing.T) {
	if got := edgeID("İstanbul.example.com", "-ip"); got != "cg-i-stanbul-example-com-8c76af75-ip" {
		t.Fatal(got)
	}
}

func TestResolveOutputReferencesRejectsAMalformedReference(t *testing.T) {
	_, err := resolveOutputReferences(jsonx.Object{{Key: "K", Value: jsonx.String("@output:no-hash")}}, noContext{})
	if err == nil || !strings.Contains(err.Error(), "is not an output reference") {
		t.Fatalf("got %v", err)
	}
}
