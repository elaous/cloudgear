package gcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

type call struct {
	method string
	// url is the host, path and query of the request.
	url  string
	body []byte
}

func (c call) String() string { return c.method + " " + c.url }

func (c call) json(t *testing.T) map[string]any {
	t.Helper()
	var out map[string]any
	if len(c.body) == 0 {
		return nil
	}
	if err := json.Unmarshal(c.body, &out); err != nil {
		t.Fatalf("%s: body is not JSON: %v\n%s", c, err, c.body)
	}
	return out
}

type reply struct {
	status int
	body   any
}

func ok(body any) reply { return reply{200, body} }

func failure(status int, message string) reply {
	return reply{status, map[string]any{"error": map[string]any{"message": message}}}
}

// fakeGoogle stands in for the Google REST APIs; respond decides each answer.
type fakeGoogle struct {
	t       *testing.T
	mu      sync.Mutex
	calls   []call
	respond func(c call) reply
}

type rewriteTransport struct{ target *url.URL }

func (r rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("X-Original-Host", req.URL.Host)
	clone.URL.Scheme = r.target.Scheme
	clone.URL.Host = r.target.Host
	clone.Host = r.target.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func newFake(t *testing.T, respond func(c call) reply) (*fakeGoogle, HTTP) {
	t.Helper()
	f := &fakeGoogle{t: t, respond: respond}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		c := call{method: r.Method, url: r.Header.Get("X-Original-Host") + r.URL.RequestURI(), body: body}
		f.mu.Lock()
		f.calls = append(f.calls, c)
		f.mu.Unlock()
		answer := f.respond(c)
		if answer.status == 0 {
			answer = failure(500, "unexpected call "+c.String())
			t.Errorf("unexpected call %s", c)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(answer.status)
		if answer.body != nil {
			_ = json.NewEncoder(w).Encode(answer.body)
		}
	}))
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	client := &http.Client{Transport: rewriteTransport{target}}
	return f, NewHTTP(client, client)
}

func (f *fakeGoogle) sequence() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.calls))
	for i, c := range f.calls {
		out[i] = c.String()
	}
	return out
}

func (f *fakeGoogle) find(prefix string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if strings.HasPrefix(c.String(), prefix) {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeGoogle) count(prefix string) int { return len(f.find(prefix)) }

// route answers calls by "METHOD host/path" prefix, the longest match first as listed.
type route struct {
	prefix string
	answer func(c call) reply
}

func router(routes ...route) func(c call) reply {
	return func(c call) reply {
		for _, r := range routes {
			if strings.HasPrefix(c.String(), r.prefix) {
				return r.answer(c)
			}
		}
		return reply{}
	}
}

func fixed(r reply) func(call) reply { return func(call) reply { return r } }

func noSleep(slept *time.Duration) func(context.Context, time.Duration) error {
	return func(_ context.Context, d time.Duration) error {
		*slept += d
		return nil
	}
}

func fromMap(pairs ...string) jsonx.Object {
	var o jsonx.Object
	for i := 0; i+1 < len(pairs); i += 2 {
		o = o.Set(pairs[i], jsonx.String(pairs[i+1]))
	}
	return o
}

func outputMap(o apply.Outputs) map[string]string { return stringMap(o) }

// memoryStorage is Cloud Storage kept in memory; every bucket exists once created or listed in buckets.
type memoryStorage struct {
	mu       sync.Mutex
	buckets  map[string]*memoryBucket
	created  map[string]map[string]any
	failPuts string
}

type memoryBucket struct {
	name     string
	policy   *Policy
	metadata map[string]any
	patches  []map[string]any
	objects  map[string]memoryObject
	deleted  bool
	policyOK bool
	conflict int
	store    *memoryStorage
	deletes  []string
}

type memoryObject struct {
	data                              []byte
	contentType, cacheControl, sha256 string
}

func newMemoryStorage(buckets ...string) *memoryStorage {
	s := &memoryStorage{buckets: map[string]*memoryBucket{}, created: map[string]map[string]any{}}
	for _, b := range buckets {
		s.bucket(b)
	}
	return s
}

func (s *memoryStorage) bucket(name string) *memoryBucket {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.buckets[name] == nil {
		s.buckets[name] = &memoryBucket{name: name, policy: &Policy{Version: 1, Extra: map[string]json.RawMessage{"etag": json.RawMessage(`"CAE="`)}}, metadata: map[string]any{}, objects: map[string]memoryObject{}, store: s}
	}
	return s.buckets[name]
}

func (s *memoryStorage) CreateBucket(_ context.Context, name string, metadata map[string]any) error {
	s.mu.Lock()
	_, exists := s.created[name]
	s.mu.Unlock()
	if exists {
		return &APIError{Status: 409, Message: "You already own this bucket (HTTP 409)"}
	}
	s.mu.Lock()
	s.created[name] = metadata
	s.mu.Unlock()
	b := s.bucket(name)
	b.deleted = false
	return nil
}

func (s *memoryStorage) Bucket(name string) Bucket { return s.bucket(name) }

func (b *memoryBucket) PutObject(_ context.Context, key string, data []byte, contentType, cacheControl, sha256 string) error {
	if b.store.failPuts != "" && key == b.store.failPuts {
		return &APIError{Status: 503, Message: "backend error (HTTP 503)"}
	}
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	b.objects[key] = memoryObject{data, contentType, cacheControl, sha256}
	return nil
}

func (b *memoryBucket) DeleteObject(_ context.Context, key string, ignoreNotFound bool) error {
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	b.deletes = append(b.deletes, key)
	delete(b.objects, key)
	return nil
}

func (b *memoryBucket) GetPolicy(context.Context) (*Policy, error) {
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	if b.deleted {
		return nil, &APIError{Status: 404, Message: "The specified bucket does not exist. (HTTP 404)"}
	}
	data, _ := json.Marshal(b.policy)
	var copy Policy
	_ = json.Unmarshal(data, &copy)
	return &copy, nil
}

func (b *memoryBucket) SetPolicy(_ context.Context, policy *Policy) error {
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	if b.conflict > 0 {
		b.conflict--
		return &APIError{Status: 412, Message: "Precondition Failed (HTTP 412)"}
	}
	b.policy = policy
	return nil
}

func (b *memoryBucket) Metadata(context.Context) (map[string]any, error) {
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	return b.metadata, nil
}

func (b *memoryBucket) SetMetadata(_ context.Context, patch map[string]any) error {
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	b.patches = append(b.patches, patch)
	return nil
}

func (b *memoryBucket) Delete(context.Context) error {
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	b.deleted = true
	return nil
}

func (b *memoryBucket) members(role string) []string {
	for _, binding := range b.policy.Bindings {
		if binding.Role == role && binding.Condition == nil {
			return binding.Members
		}
	}
	return nil
}
