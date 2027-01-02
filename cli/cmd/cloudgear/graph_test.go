package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/appmap"
)

func TestGraphJoinsTheLinkedSampleApps(t *testing.T) {
	binary := build(t)
	examples, err := filepath.Abs("../../../examples/linked-apps")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		if text, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("cloudgear %v: %v\n%s", args, err, text)
		}
	}
	for _, app := range []string{"uploads", "reports"} {
		run(filepath.Join(examples, app), "generate", "main.ts", "--config", filepath.Join(out, app, "cloudgear.prototxt"),
			"--bundler", `printf x > "$CLOUDGEAR_OUTFILE"`)
	}
	run(out, "graph", "uploads", filepath.Join("reports", "cloudgear.prototxt"), "--dir", "map")

	raw, err := os.ReadFile(filepath.Join(out, "map", "cloudgear.map.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m appmap.Map
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	const bucket = "blob:aws:cloudgear-example-uploads"
	var shared []string
	for _, r := range m.Resources {
		if len(r.Apps) > 1 {
			shared = append(shared, r.ID)
		}
	}
	if !slices.Equal(shared, []string{bucket}) {
		t.Errorf("shared = %v", shared)
	}
	var got []string
	for _, l := range m.Links {
		got = append(got, l.From+" > "+l.To+" "+string(l.Via))
	}
	for _, want := range []string{
		"function:uploads/save > " + bucket + " code",
		"function:reports/summary > " + bucket + " code",
		"function:reports/summary > api:uploads.example.com setting",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, strings.Join(got, "\n"))
		}
	}
	for _, name := range []string{"cloudgear.map.svg", "cloudgear.map.html"} {
		if _, err := os.Stat(filepath.Join(out, "map", name)); err != nil {
			t.Error(err)
		}
	}
}
