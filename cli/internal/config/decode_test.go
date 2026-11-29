package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const decodeOracle = "../../../tests/oracle-decode"

// Decode must accept and reject exactly what the TypeScript decodeConfig does, with the same message.
func TestDecodeMatchesTypeScript(t *testing.T) {
	inputs, err := filepath.Glob(filepath.Join(decodeOracle, "*.prototxt"))
	if err != nil || len(inputs) == 0 {
		t.Fatalf("no cases: %v", err)
	}
	for _, in := range inputs {
		name := strings.TrimSuffix(filepath.Base(in), ".prototxt")
		t.Run(name, func(t *testing.T) {
			text, _ := os.ReadFile(in)
			want, err := os.ReadFile(strings.TrimSuffix(in, ".prototxt") + ".result")
			if err != nil {
				t.Fatal(err)
			}
			got := "ok"
			if _, err := Decode(string(text)); err != nil {
				got = "error: " + err.Error()
			}
			if got+"\n" != string(want) {
				t.Fatalf("got  %s\nwant %s", got, strings.TrimSpace(string(want)))
			}
		})
	}
}

func TestDecodeShape(t *testing.T) {
	text, _ := os.ReadFile(filepath.Join(decodeOracle, "env-forms.prototxt"))
	cfg, err := Decode(string(text))
	if err != nil {
		t.Fatal(err)
	}
	f := cfg.Function[0]
	if f.MemoryMB != 128 || f.TimeoutS != 10 {
		t.Fatalf("defaults: %+v", f)
	}
	if len(f.Env) != 3 || !f.Env[1].FromEntry || f.Env[1].Output != "arn" || f.Env[2].Value != "" || f.Env[2].FromEntry {
		t.Fatalf("env: %+v", f.Env)
	}
	text, _ = os.ReadFile(filepath.Join(decodeOracle, "options-order.prototxt"))
	cfg, _ = Decode(string(text))
	if got := cfg.Resource[0].Options; len(got) != 2 || got[0] != (KV{"b", "3"}) || got[1] != (KV{"a", "2"}) {
		t.Fatalf("options: %+v", got)
	}
}
