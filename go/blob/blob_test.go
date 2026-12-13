package blob

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

func memoryStore(t *testing.T, uri string, options ...Option) *Store {
	t.Helper()
	t.Setenv("CLOUDGEAR_BLOB_DRIVER", "memory")
	ResetMemory()
	s, err := New("aws", uri, options...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPutGetListDeleteUnderAPath(t *testing.T) {
	ctx := context.Background()
	s := memoryStore(t, "s3://my-bucket", WithPath("/uploads//"))
	if s.Path() != "uploads/" {
		t.Fatal(s.Path())
	}
	if err := s.PutText(ctx, "a/b.txt", "hi", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.PutJSON(ctx, "c.json", map[string]string{"q": "a<b"}, ""); err != nil {
		t.Fatal(err)
	}
	if text, ok, _ := s.GetText(ctx, "c.json"); !ok || text != `{"q":"a<b"}` {
		t.Fatal(text, ok)
	}
	var out map[string]string
	if ok, err := s.GetJSON(ctx, "c.json", &out); err != nil || !ok || out["q"] != "a<b" {
		t.Fatal(out, ok, err)
	}
	if ok, err := s.GetJSON(ctx, "missing.json", &out); err != nil || ok {
		t.Fatal(ok, err)
	}
	keys, _ := s.List(ctx, "")
	if strings.Join(keys, ",") != "a/b.txt,c.json" {
		t.Fatal(keys)
	}
	if ok, _ := s.Exists(ctx, "a/b.txt"); !ok {
		t.Fatal("exists")
	}
	_ = s.Delete(ctx, "a/b.txt")
	_ = s.Delete(ctx, "a/b.txt")
	if ok, _ := s.Exists(ctx, "a/b.txt"); ok {
		t.Fatal("deleted")
	}
	other, _ := New("aws", "s3://my-bucket")
	if keys, _ := other.List(ctx, ""); strings.Join(keys, ",") != "uploads/c.json" {
		t.Fatal(keys)
	}
	if _, err := s.ProviderClient(ctx); err == nil || !strings.Contains(err.Error(), "no client") {
		t.Fatal(err)
	}
}

func TestDeclarationsAreChecked(t *testing.T) {
	cases := map[string]string{
		"s3://AB":          "Invalid S3 bucket name",
		"gs://my-bucket":   "uses scheme",
		"my-bucket":        "Invalid blob URI",
		"s3://a/b":         "Invalid blob URI",
		"://my-bucket/key": "Invalid blob URI",
	}
	for uri, want := range cases {
		if _, err := New("aws", uri); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", uri, err)
		}
	}
	if _, err := New("aws", "://my-bucket"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"a/../b", "a//b/./c", "a*", "a$b", "a?"} {
		if _, err := New("aws", "s3://my-bucket", WithPath(path)); err == nil || !strings.Contains(err.Error(), "Invalid blob path") {
			t.Errorf("%q: %v", path, err)
		}
	}
}

func TestLocationAndURL(t *testing.T) {
	s := memoryStore(t, "s3://my-bucket", WithPath("p"))
	if s.URL("a b/é.txt") != "https://my-bucket/p/a%20b/%C3%A9.txt" {
		t.Fatal(s.URL("a b/é.txt"))
	}
	t.Setenv("CLOUDGEAR_BLOB_MY_BUCKET", "app-my-bucket-123")
	if s.Location() != "app-my-bucket-123" || s.URL("x") != "https://app-my-bucket-123/p/x" {
		t.Fatal(s.Location(), s.URL("x"))
	}
}

type fakeS3 struct {
	objects map[string][]byte
	puts    []*s3.PutObjectInput
	pages   int
	denied  bool
}

func (f *fakeS3) GetObject(_ context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	if f.denied {
		return nil, errors.New("AccessDenied")
	}
	data, ok := f.objects[*in.Key]
	if !ok {
		return nil, &types.NoSuchKey{}
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(data))}, nil
}

func (f *fakeS3) PutObject(_ context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	f.puts = append(f.puts, in)
	return &s3.PutObjectOutput{}, nil
}

func (f *fakeS3) DeleteObject(_ context.Context, _ *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	return &s3.DeleteObjectOutput{}, nil
}

func (f *fakeS3) ListObjectsV2(_ context.Context, in *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	f.pages++
	if in.ContinuationToken == nil {
		return &s3.ListObjectsV2Output{Contents: []types.Object{{Key: aws.String("p/a")}}, NextContinuationToken: aws.String("t")}, nil
	}
	return &s3.ListObjectsV2Output{Contents: []types.Object{{Key: aws.String("p/b")}}}, nil
}

func (f *fakeS3) HeadObject(_ context.Context, in *s3.HeadObjectInput, _ ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	if _, ok := f.objects[*in.Key]; !ok {
		return nil, &types.NotFound{}
	}
	return &s3.HeadObjectOutput{}, nil
}

func TestS3Driver(t *testing.T) {
	ctx := context.Background()
	f := &fakeS3{objects: map[string][]byte{"p/x": []byte("data")}}
	s, _ := New("aws", "s3://my-bucket", WithPath("p"), WithDriver(NewS3Driver(f, "my-bucket")))
	if data, ok, err := s.Get(ctx, "x"); err != nil || !ok || string(data) != "data" {
		t.Fatal(data, ok, err)
	}
	if _, ok, err := s.Get(ctx, "nope"); err != nil || ok {
		t.Fatal(ok, err)
	}
	if ok, err := s.Exists(ctx, "nope"); err != nil || ok {
		t.Fatal(ok, err)
	}
	if err := s.Put(ctx, "y", []byte("z"), "text/plain"); err != nil || *f.puts[0].Key != "p/y" || *f.puts[0].ContentType != "text/plain" {
		t.Fatal(err, f.puts)
	}
	if err := s.Put(ctx, "y", []byte("z"), ""); err != nil || f.puts[1].ContentType != nil {
		t.Fatal(err)
	}
	if keys, _ := s.List(ctx, ""); strings.Join(keys, ",") != "a,b" || f.pages != 2 {
		t.Fatal(keys, f.pages)
	}
	if client, err := s.ProviderClient(ctx); err != nil || client != any(f) {
		t.Fatal(client, err)
	}
}

func TestResetKeepsOpenStoresShared(t *testing.T) {
	ctx := context.Background()
	first := memoryStore(t, "s3://my-bucket")
	_ = first.PutText(ctx, "a", "1", "")
	ResetMemory()
	if _, ok, _ := first.Get(ctx, "a"); ok {
		t.Fatal("reset empties the store")
	}
	_ = first.PutText(ctx, "b", "2", "")
	second, _ := New("aws", "s3://my-bucket")
	if text, ok, _ := second.GetText(ctx, "b"); !ok || text != "2" {
		t.Fatal(text, ok)
	}
}

func TestTextDropsAByteOrderMark(t *testing.T) {
	ctx := context.Background()
	s := memoryStore(t, "s3://my-bucket")
	_ = s.Put(ctx, "j.json", []byte("\xef\xbb\xbf{\"a\":1}"), "")
	var out map[string]int
	if ok, err := s.GetJSON(ctx, "j.json", &out); err != nil || !ok || out["a"] != 1 {
		t.Fatal(out, ok, err)
	}
}

func TestMissingDriverHintOnlyForGCP(t *testing.T) {
	t.Setenv("CLOUDGEAR_BLOB_DRIVER", "")
	store, err := New("gcp", "gs://my-bucket")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Exists(context.Background(), "a"); err == nil || !strings.Contains(err.Error(), "go/blob/gcs") {
		t.Fatal(err)
	}
	other := &Store{provider: "azure", name: "x"}
	if _, err := other.Exists(context.Background(), "a"); err == nil || strings.Contains(err.Error(), "go/blob/gcs") {
		t.Fatal(err)
	}
}

type closingDriver struct {
	Driver
	closed int
}

func (c *closingDriver) Close() error { c.closed++; return nil }

func TestStoreCloseReleasesOnlyOpenedDrivers(t *testing.T) {
	made := &closingDriver{Driver: NewMemoryDriver("close-test")}
	Register("gcp", func(context.Context, string, DriverOptions) (Driver, error) { return made, nil })
	s, err := New("gcp", "gs://close-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exists(context.Background(), "k"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil || made.closed != 1 {
		t.Fatalf("%v %d", err, made.closed)
	}
	given := &closingDriver{Driver: NewMemoryDriver("given")}
	owned, _ := New("gcp", "gs://given", WithDriver(given))
	_ = owned.Close()
	if given.closed != 0 {
		t.Fatal("closed a driver the store did not open")
	}
}
