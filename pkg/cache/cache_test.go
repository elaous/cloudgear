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

func TestEngineAndSizeOptions(t *testing.T) {
	c, err := New("aws", "sessions")
	if err != nil || c.Engine() != DefaultEngine || c.Size() != DefaultSize {
		t.Fatalf("%v %v", c, err)
	}
	c, err = New("aws", "sessions", WithEngine("memcached"), WithSize("medium"))
	if err != nil || c.Engine() != "memcached" || c.Size() != "medium" {
		t.Fatalf("%v %v", c, err)
	}
	if _, err := New("aws", "sessions", WithEngine("dragonfly")); err == nil || err.Error() != `Unsupported cache engine "dragonfly" (supported: valkey, redis, memcached)` {
		t.Fatal(err)
	}
	if _, err := New("aws", "sessions", WithSize("huge")); err == nil || err.Error() != `Unsupported cache size "huge" (supported: micro, small, medium)` {
		t.Fatal(err)
	}
}

func TestCacheValidationOrderAndValues(t *testing.T) {
	if _, err := New("aws", "1bad", WithEngine("dragonfly")); err == nil || !strings.Contains(err.Error(), "Invalid cache name") {
		t.Fatal(err)
	}
	if _, err := New("aws", "ok", WithEngine("dragonfly"), WithSize("huge")); err == nil || !strings.Contains(err.Error(), "Unsupported cache engine") {
		t.Fatal(err)
	}
	if c, err := New("aws", "ok", WithEngine("redis"), WithSize("small")); err != nil || c.Engine() != "redis" || c.Size() != "small" {
		t.Fatal(c, err)
	}
	if _, err := New("aws", "ok", WithEngine("")); err == nil {
		t.Fatal("empty engine accepted")
	}
}
