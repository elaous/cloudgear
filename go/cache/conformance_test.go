package cache

import (
	"fmt"
	"testing"

	"github.com/elaous/cloudgear/go/internal/conformance"
)

func TestConformance(t *testing.T) {
	cases := conformance.Load(t, "cache")

	for _, c := range cases["declaration"] {
		var options []Option
		if engine, ok := c["engine"].(string); ok {
			options = append(options, WithEngine(engine))
		}
		if size, ok := c["size"].(string); ok {
			options = append(options, WithSize(size))
		}
		_, err := New(c["provider"].(string), c["name"].(string), options...)
		c.Check(t, c["name"].(string), err)
	}

	for _, c := range cases["envVar"] {
		if got := EnvVarFor(c["in"].(string)); got != c["out"] {
			t.Errorf("EnvVarFor(%q) = %q, want %q", c["in"], got, c["out"])
		}
	}

	for i, c := range cases["address"] {
		t.Run(fmt.Sprintf("address-%d", i), func(t *testing.T) {
			name := c["name"].(string)
			cache, err := New("aws", name)
			if err != nil {
				t.Fatal(err)
			}
			env, _ := c["env"].(string)
			t.Setenv(EnvVarFor(name), env)
			host, hostErr := cache.Host()
			port, portErr := cache.Port()
			if !c.Check(t, env, hostErr) {
				return
			}
			if portErr != nil || host != c["host"] || float64(port) != c["port"] {
				t.Errorf("%q: got %q %d %v, want %v %v", env, host, port, portErr, c["host"], c["port"])
			}
		})
	}
}
