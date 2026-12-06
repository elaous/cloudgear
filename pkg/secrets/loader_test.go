package secrets

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestLoaderFillsEnvWithoutOverwriting(t *testing.T) {
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "memory")
	for _, name := range []string{"LD_TOKEN", "LD_KEEP", "LD_ALL_ONE", "LD_ALL_TWO"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	ctx := context.Background()
	driver := NewMemoryDriver()
	for name, value := range map[string]string{"/app/token": "t", "/app/keep": "stored", "/all/LD_ALL_ONE": "1", "/all/LD_ALL_TWO": "2", "/all/bad-name": "x"} {
		if err := driver.Put(ctx, name, value); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("LD_KEEP", "local")
	load := Loader([]Binding{
		{Provider: "aws", Service: SSM, Path: "/app", Name: "token", Env: "LD_TOKEN"},
		{Provider: "aws", Service: SSM, Path: "/app", Name: "keep", Env: "LD_KEEP"},
		{Provider: "aws", Service: SSM, Path: "/all", All: true},
	}, map[string]DriverFactory{SSM: func(context.Context, DriverOptions) (Driver, error) { return driver, nil }})
	if err := load(ctx); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("LD_TOKEN") != "t" || os.Getenv("LD_KEEP") != "local" || os.Getenv("LD_ALL_ONE") != "1" || os.Getenv("LD_ALL_TWO") != "2" {
		t.Fatal(os.Environ())
	}
	if _, set := os.LookupEnv("bad-name"); set {
		t.Fatal("invalid env name set")
	}
	os.Setenv("LD_TOKEN", "changed")
	if err := load(ctx); err != nil || os.Getenv("LD_TOKEN") != "changed" {
		t.Fatal("loader ran twice")
	}
}

func TestLoaderReportsMissingAndRetries(t *testing.T) {
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "")
	os.Unsetenv("LD_MISSING")
	ctx := context.Background()
	driver := NewMemoryDriver()
	load := Loader([]Binding{{Provider: "aws", Service: SSM, Path: "/app", Name: "missing", Env: "LD_MISSING"}},
		map[string]DriverFactory{SSM: func(context.Context, DriverOptions) (Driver, error) { return driver, nil }})
	if err := load(ctx); err == nil || !strings.Contains(err.Error(), "Secrets not found: /app/missing") {
		t.Fatal(err)
	}
	_ = driver.Put(ctx, "/app/missing", "now")
	if err := load(ctx); err != nil || os.Getenv("LD_MISSING") != "now" {
		t.Fatal(err, os.Getenv("LD_MISSING"))
	}
	os.Unsetenv("LD_MISSING")
}

func TestHydratedValueOnlyServesItsOwnPath(t *testing.T) {
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "memory")
	ctx := context.Background()
	store, _ := New("aws")
	a, _ := store.Path("/a")
	b, _ := store.Path("/b")
	driver, _ := store.open(ctx)
	_ = driver.Put(ctx, "/a/HY_SHARED", "from-a")
	_ = driver.Put(ctx, "/b/HY_SHARED", "from-b")
	os.Unsetenv("HY_SHARED")
	defer os.Unsetenv("HY_SHARED")
	load := Loader([]Binding{{Provider: "aws", Service: SSM, Path: "/a", Name: "HY_SHARED", Env: "HY_SHARED"}}, nil)
	if err := load(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.Get(ctx, "HY_SHARED"); got != "from-a" {
		t.Fatal(got)
	}
	if got, _ := b.Get(ctx, "HY_SHARED"); got != "from-b" {
		t.Fatal(got)
	}
}

func TestPathEnvValidatesNames(t *testing.T) {
	store, _ := New("aws")
	path, _ := store.Path("/app/*")
	bindings, err := path.Env(map[string]string{"B": "b", "A": "a"})
	if err != nil || len(bindings) != 2 || bindings[0].Env != "A" || !bindings[0].All || bindings[0].Path != "/app" {
		t.Fatalf("%+v %v", bindings, err)
	}
	if _, err := path.Env(map[string]string{"1X": "a"}); err == nil {
		t.Fatal("bad env accepted")
	}
	if _, err := path.Env(map[string]string{"X": "a/b"}); err == nil {
		t.Fatal("bad name accepted")
	}
}

type countingDriver struct {
	Driver
	getMany [][]string
}

func (c *countingDriver) GetMany(ctx context.Context, names []string) (map[string]string, error) {
	c.getMany = append(c.getMany, names)
	return c.Driver.GetMany(ctx, names)
}

func TestLoaderKeepsEmptyEnvAndDedupes(t *testing.T) {
	ctx := context.Background()
	inner := NewMemoryDriver()
	_ = inner.Put(ctx, "/app/shared", "v")
	driver := &countingDriver{Driver: inner}
	t.Setenv("LD_EMPTY", "")
	os.Unsetenv("LD_ONE")
	os.Unsetenv("LD_TWO")
	defer os.Unsetenv("LD_ONE")
	defer os.Unsetenv("LD_TWO")
	load := Loader([]Binding{
		{Provider: "aws", Service: SSM, Path: "/app", Name: "shared", Env: "LD_EMPTY"},
		{Provider: "aws", Service: SSM, Path: "/app", Name: "shared", Env: "LD_ONE"},
		{Provider: "aws", Service: SSM, Path: "/app", Name: "shared", Env: "LD_TWO"},
	}, map[string]DriverFactory{SSM: func(context.Context, DriverOptions) (Driver, error) { return driver, nil }})
	if err := load(ctx); err != nil {
		t.Fatal(err)
	}
	if v, set := os.LookupEnv("LD_EMPTY"); !set || v != "" {
		t.Fatal("empty variable overwritten")
	}
	if len(driver.getMany) != 1 || len(driver.getMany[0]) != 1 || os.Getenv("LD_ONE") != "v" || os.Getenv("LD_TWO") != "v" {
		t.Fatalf("%v", driver.getMany)
	}
}

func TestLoaderUnknownServiceAndFactoryError(t *testing.T) {
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "")
	ctx := context.Background()
	if err := Loader([]Binding{{Provider: "aws", Service: "nope", Path: "/a", Name: "n", Env: "LD_NOPE"}}, nil)(ctx); err == nil || !strings.Contains(err.Error(), `No secret driver for "aws/nope"`) {
		t.Fatal(err)
	}
	boom := func(context.Context, DriverOptions) (Driver, error) { return nil, os.ErrPermission }
	if err := Loader([]Binding{{Provider: "aws", Service: SSM, Path: "/a", Name: "n", Env: "LD_NOPE"}}, map[string]DriverFactory{SSM: boom})(ctx); err == nil {
		t.Fatal("factory error swallowed")
	}
}
