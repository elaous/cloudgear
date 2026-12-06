package dns

import (
	"context"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
)

type fakeStore map[string]string

func (f fakeStore) Get(_ context.Context, name string) (string, bool, error) {
	v, ok := f[name]
	return v, ok, nil
}

func useStore(t *testing.T, open func(service, region string) SecretStore) {
	t.Helper()
	previous := StoreFor
	t.Cleanup(func() { StoreFor = previous })
	StoreFor = func(_ context.Context, service, region string) (SecretStore, error) {
		return open(service, region), nil
	}
}

func TestReadSecretRefPrefersTheEnvironmentThenTheStore(t *testing.T) {
	var service, region string
	useStore(t, func(s, r string) SecretStore {
		service, region = s, r
		return fakeStore{"/app/GANDI_TOKEN": "stored"}
	})
	ref := config.SecretRef{Service: "ssm", Path: "/app", Name: "GANDI_TOKEN"}
	got, err := ReadSecretRef(context.Background(), ref, "eu-west-1")
	if err != nil || got != "stored" || service != "ssm" || region != "eu-west-1" {
		t.Fatalf("%q %v %s %s", got, err, service, region)
	}
	ref.Region = "us-east-2"
	_, _ = ReadSecretRef(context.Background(), ref, "eu-west-1")
	if region != "us-east-2" {
		t.Fatalf("the reference's region wins, got %s", region)
	}
	t.Setenv("GANDI_TOKEN", "local")
	if got, _ := ReadSecretRef(context.Background(), ref, ""); got != "local" {
		t.Fatalf("got %q", got)
	}
}

func TestReadSecretRefMissingSecretIsExplained(t *testing.T) {
	useStore(t, func(string, string) SecretStore { return fakeStore{} })
	_, err := ReadSecretRef(context.Background(), config.SecretRef{Service: "ssm", Path: "/app", Name: "MISSING_TOKEN_X"}, "")
	if err == nil || err.Error() != "Secret /app/MISSING_TOKEN_X was not found; set it with `cloudgear secrets set`" {
		t.Fatalf("got %v", err)
	}
}

func TestReadSecretRefHonoursTheMemoryDriver(t *testing.T) {
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "memory")
	useStore(t, func(string, string) SecretStore {
		t.Fatal("the memory driver must not open an AWS store")
		return nil
	})
	SetMemorySecret("/app/MEM_TOKEN_Y", "in-memory")
	got, err := ReadSecretRef(context.Background(), config.SecretRef{Service: "ssm", Path: "/app", Name: "MEM_TOKEN_Y"}, "")
	if err != nil || got != "in-memory" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := ReadSecretRef(context.Background(), config.SecretRef{Service: "ssm", Path: "/app", Name: "NOPE_Z"}, ""); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("got %v", err)
	}
}

func TestCreateForAnUnknownProviderFails(t *testing.T) {
	_, err := Create(context.Background(), "nosuch", "example.com", Options{})
	if err == nil || err.Error() != `No DNS driver for provider "nosuch"; register one with Register()` {
		t.Fatalf("got %v", err)
	}
}
