package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

type recorder struct{ calls *[]string }

func (r recorder) Create(_ context.Context, e plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	*r.calls = append(*r.calls, "create "+e.Name)
	return apply.Out("id", e.PhysicalName), nil
}

func (r recorder) Update(_ context.Context, e plan.DesiredEntry, _ state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	*r.calls = append(*r.calls, "update "+e.Name)
	return nil, nil
}

func (r recorder) Delete(_ context.Context, c state.Entry, _ apply.DriverContext) error {
	*r.calls = append(*r.calls, "delete "+c.Name)
	return nil
}

func TestApplyThenDestroyWithFakeDriver(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "cloudgear.prototxt")
	text := "project: \"p\"\nprovider: \"aws\"\nresource { name: \"r\" type: \"@aws.S3\" physical_name: \"good-name\" source: \"x:1\" }\n"
	if err := os.WriteFile(config, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	var calls []string
	apply.Register("aws", func(context.Context, apply.Env) (apply.Drivers, error) {
		return apply.Drivers{"@aws.S3": recorder{&calls}}, nil
	})
	opts := options{config: config, autoApprove: true}
	if err := runApply(opts, "apply"); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(dir, ".cloudgear", "state.json"))
	if err != nil || !strings.Contains(string(saved), "good-name") {
		t.Fatalf("state not saved: %v %s", err, saved)
	}
	if err := runApply(opts, "apply"); err != nil {
		t.Fatal(err)
	}
	if err := runApply(opts, "destroy"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(calls, ","); got != "create r,delete r" {
		t.Fatalf("calls: %s", got)
	}
}

func TestApplyWithoutDriversSaysSo(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "cloudgear.prototxt")
	text := "project: \"p\"\nprovider: \"neon\"\nresource { name: \"r\" type: \"@neon.Database\" physical_name: \"good-name\" source: \"x:1\" }\n"
	if err := os.WriteFile(config, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	err := runApply(options{config: config, autoApprove: true}, "apply")
	if err == nil || !strings.Contains(err.Error(), "no deploy drivers yet") {
		t.Fatalf("err = %v", err)
	}
}
