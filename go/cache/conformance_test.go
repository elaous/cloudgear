package cache

import (
	"fmt"
	"testing"

	"github.com/elaous/cloudgear/go/internal/conformance"
)

func TestConformance(t *testing.T) {
	cases := conformance.Load(t, "cache", "declaration", "envVar", "address")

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
			conformance.SetEnv(t, EnvVarFor(name), c["env"])
			host, hostErr := cache.Host()
			port, portErr := cache.Port()
			if !c.Check(t, fmt.Sprint(c["env"]), hostErr) {
				return
			}
			if portErr != nil || host != c["host"] || float64(port) != c["port"] {
				t.Errorf("%v: got %q %d %v, want %v %v", c["env"], host, port, portErr, c["host"], c["port"])
			}
		})
	}
}
