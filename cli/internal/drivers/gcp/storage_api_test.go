package gcp

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRESTStorageUsesTheJSONAPI(t *testing.T) {
	fake, h := newFake(t, router(
		route{"POST storage.googleapis.com/storage/v1/b?", fixed(ok(map[string]any{}))},
		route{"POST storage.googleapis.com/upload/", fixed(ok(map[string]any{}))},
		route{"GET storage.googleapis.com/storage/v1/b/bkt/iam", fixed(ok(map[string]any{"bindings": []any{map[string]any{"role": "roles/x", "members": []string{"allUsers"}}}, "etag": "CAE=", "version": 1}))},
		route{"PUT storage.googleapis.com/storage/v1/b/bkt/iam", fixed(ok(map[string]any{}))},
		route{"GET storage.googleapis.com/storage/v1/b/bkt", fixed(ok(map[string]any{"location": "US"}))},
		route{"PATCH storage.googleapis.com/storage/v1/b/bkt", fixed(ok(map[string]any{}))},
		route{"DELETE storage.googleapis.com/storage/v1/b/bkt/o/a%2Fb.txt", fixed(failure(404, "No such object"))},
		route{"DELETE storage.googleapis.com/storage/v1/b/bkt", fixed(ok(nil))},
	))
	ctx := context.Background()
	storage := NewStorage(h, "proj")
	if err := storage.CreateBucket(ctx, "bkt", map[string]any{"location": "EU"}); err != nil {
		t.Fatal(err)
	}
	create := fake.calls[0]
	if create.url != "storage.googleapis.com/storage/v1/b?project=proj" || create.json(t)["name"] != "bkt" || create.json(t)["location"] != "EU" {
		t.Fatalf("%s %s", create, create.body)
	}
	bucket := storage.Bucket("bkt")
	if err := bucket.PutObject(ctx, "a/b.txt", []byte("hello"), "text/plain", "max-age=60", "abc"); err != nil {
		t.Fatal(err)
	}
	put := fake.calls[1]
	if put.url != "storage.googleapis.com/upload/storage/v1/b/bkt/o?uploadType=multipart" {
		t.Fatal(put.url)
	}
	assertMultipart(t, put.body, "multipart/related; boundary=", map[string]string{"name": "a/b.txt", "contentType": "text/plain", "cacheControl": "max-age=60"}, "hello")

	policy, err := bucket.GetPolicy(ctx)
	if err != nil || len(policy.Bindings) != 1 || policy.Version != 1 {
		t.Fatalf("%+v %v", policy, err)
	}
	if err := bucket.SetPolicy(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if body := fake.calls[3].json(t); body["etag"] != "CAE=" || body["version"] != float64(1) {
		t.Fatalf("policy fields were not kept: %s", fake.calls[3].body)
	}
	if fake.calls[2].url != "storage.googleapis.com/storage/v1/b/bkt/iam?optionsRequestedPolicyVersion=3" {
		t.Fatal(fake.calls[2].url)
	}
	metadata, err := bucket.Metadata(ctx)
	if err != nil || metadata["location"] != "US" {
		t.Fatalf("%v %v", metadata, err)
	}
	if err := bucket.SetMetadata(ctx, map[string]any{"website": nil}); err != nil || string(fake.calls[5].body) != `{"website":null}` {
		t.Fatalf("%v %s", err, fake.calls[5].body)
	}
	if err := bucket.DeleteObject(ctx, "a/b.txt", true); err != nil {
		t.Fatalf("ignoreNotFound failed: %v", err)
	}
	if err := bucket.DeleteObject(ctx, "a/b.txt", false); statusOf(err) != 404 {
		t.Fatalf("got %v", err)
	}
	if err := bucket.Delete(ctx); err != nil {
		t.Fatal(err)
	}
}

func assertMultipart(t *testing.T, body []byte, contentTypePrefix string, metadata map[string]string, content string) {
	t.Helper()
	// The boundary is in the request's content type, which the fake does not keep; it is the first line of the body.
	boundary := strings.TrimPrefix(strings.SplitN(string(body), "\r\n", 2)[0], "--")
	reader := multipart.NewReader(strings.NewReader(string(body)), boundary)
	head, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if mt, _, _ := mime.ParseMediaType(head.Header.Get("Content-Type")); mt != "application/json" {
		t.Fatalf("metadata part is %s", mt)
	}
	text, _ := io.ReadAll(head)
	var parsed map[string]any
	if err := jsonUnmarshal(text, &parsed); err != nil {
		t.Fatal(err)
	}
	for key, want := range metadata {
		if parsed[key] != want {
			t.Errorf("metadata %s = %v, want %s", key, parsed[key], want)
		}
	}
	if parsed["metadata"].(map[string]any)["sha256"] != "abc" {
		t.Errorf("sha256 metadata missing: %s", text)
	}
	data, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(data)
	if string(got) != content {
		t.Fatalf("content %q", got)
	}
}

func TestRESTStorageRetriesPassingErrors(t *testing.T) {
	attempts := 0
	_, h := newFake(t, func(c call) reply {
		attempts++
		if attempts < 3 {
			return failure(503, "try again")
		}
		return ok(map[string]any{"location": "US"})
	})
	rest := NewStorage(h, "p").(*restStorage)
	var slept []time.Duration
	rest.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	if _, err := rest.Bucket("b").Metadata(context.Background()); err != nil || attempts != 3 {
		t.Fatalf("%d %v", attempts, err)
	}
	if len(slept) != 2 || slept[0] != time.Second || slept[1] != 2*time.Second {
		t.Fatalf("slept %v", slept)
	}
	attempts = 0
	_, h = newFake(t, func(call) reply { attempts++; return failure(404, "missing") })
	rest = NewStorage(h, "p").(*restStorage)
	rest.sleep = func(context.Context, time.Duration) error { t.Fatal("a 404 must not be retried"); return nil }
	if _, err := rest.Bucket("b").Metadata(context.Background()); statusOf(err) != 404 || attempts != 1 {
		t.Fatalf("%d %v", attempts, err)
	}
}

func TestAPIErrorKeepsStatusAndMessage(t *testing.T) {
	_, h := newFake(t, fixed(failure(403, "Permission denied")))
	err := h.Do(context.Background(), http.MethodGet, "https://example.googleapis.com/x", nil, nil)
	if statusOf(err) != 403 || err.Error() != "Permission denied (HTTP 403)" {
		t.Fatalf("got %v", err)
	}
}

func TestRESTStorageRetriesTransportErrorsUntilCancelled(t *testing.T) {
	calls := 0
	rest := &restStorage{http: failingHTTP{func() error { calls++; return &APIError{Message: "connection reset"} }}, project: "p"}
	ctx, cancel := context.WithCancel(context.Background())
	rest.sleep = func(c context.Context, d time.Duration) error {
		if calls == 2 {
			cancel()
		}
		return c.Err()
	}
	err := rest.Bucket("b").Delete(ctx)
	if calls != 2 || !errors.Is(err, context.Canceled) {
		t.Fatalf("calls %d err %v", calls, err)
	}
	calls = 0
	rest.sleep = func(context.Context, time.Duration) error { return nil }
	if err := rest.Bucket("b").Delete(context.Background()); calls != storageRetries+1 || err == nil {
		t.Fatalf("calls %d err %v", calls, err)
	}
}

type failingHTTP struct{ fail func() error }

func (f failingHTTP) Do(context.Context, string, string, any, any) error { return f.fail() }
func (f failingHTTP) Send(context.Context, string, string, string, []byte, any) error {
	return f.fail()
}
func (f failingHTTP) Upload(context.Context, string, []byte, map[string]string) error {
	return f.fail()
}
