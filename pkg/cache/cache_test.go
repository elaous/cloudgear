package cache

import (
	"strings"
	"testing"
)

func TestLocationHostAndPort(t *testing.T) {
	c, err := New("aws", "sessions")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Location(); err == nil || !strings.Contains(err.Error(), "CLOUDGEAR_CACHE_SESSIONS is not set") {
		t.Fatal(err)
	}
	t.Setenv("CLOUDGEAR_CACHE_SESSIONS", "cache.example.internal:6379")
	host, _ := c.Host()
	port, _ := c.Port()
	if host != "cache.example.internal" || port != 6379 {
		t.Fatal(host, port)
	}
	t.Setenv("CLOUDGEAR_CACHE_SESSIONS", "nohost")
	if _, err := c.Port(); err == nil {
		t.Fatal("expected host:port error")
	}
}

func TestDeclarationIsChecked(t *testing.T) {
	if _, err := New("gcp", "c"); err == nil || !strings.Contains(err.Error(), "not supported yet") {
		t.Fatal(err)
	}
	if _, err := New("aws", "1c"); err == nil || !strings.Contains(err.Error(), "Invalid cache name") {
		t.Fatal(err)
	}
	if EnvVarFor("my-cache") != "CLOUDGEAR_CACHE_MY_CACHE" {
		t.Fatal(EnvVarFor("my-cache"))
	}
}
