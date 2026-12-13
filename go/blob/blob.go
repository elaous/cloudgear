// Package blob reads and writes objects in a bucket. On aws it is S3; the bucket name is in CLOUDGEAR_BLOB_<NAME>.
// Import blob/gcs for Google Cloud Storage.
package blob

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

// Provider schemes of a blob URI.
var uriSchemes = map[string]string{"aws": "s3", "gcp": "gs", "azure": "az"}

// Driver is the provider behind a Store.
type Driver interface {
	// Get reports false for a missing object; that is never an error.
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Delete(ctx context.Context, key string) error
	List(ctx context.Context, prefix string) ([]string, error)
	Exists(ctx context.Context, key string) (bool, error)
}

// Client is implemented by a driver that wraps the provider's own client (an *s3.Client for aws).
type Client interface {
	Client() any
}

// DriverOptions say how a driver reaches its provider.
type DriverOptions struct {
	Region string
}

// DriverFactory makes the driver of a provider for a bucket.
type DriverFactory func(ctx context.Context, bucket string, options DriverOptions) (Driver, error)

var (
	factoriesMu sync.RWMutex
	factories   = map[string]DriverFactory{"aws": newS3Driver}
)

// Register sets the driver factory of a provider.
func Register(provider string, factory DriverFactory) {
	factoriesMu.Lock()
	defer factoriesMu.Unlock()
	factories[provider] = factory
}

func factoryOf(provider string) (DriverFactory, bool) {
	factoriesMu.RLock()
	defer factoriesMu.RUnlock()
	factory, ok := factories[provider]
	return factory, ok
}

// Option changes a Store.
type Option func(*Store)

// WithPath keeps every key of the store under a path prefix.
func WithPath(path string) Option { return func(s *Store) { s.rawPath = path } }

// WithRegion sets the region of the provider's client.
func WithRegion(region string) Option { return func(s *Store) { s.region = region } }

// WithDriver uses the given driver instead of the provider's.
func WithDriver(driver Driver) Option { return func(s *Store) { s.driver = driver } }

// Store is a handle on a bucket, or a path in one; it does nothing until it is used.
type Store struct {
	provider string
	name     string
	path     string
	rawPath  string
	region   string
	mu       sync.Mutex
	driver   Driver
	opened   bool
}

var (
	s3BucketName    = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	uriPattern      = regexp.MustCompile(`^([a-z0-9]*)://([^/]+)$`)
	nonAlphanumeric = regexp.MustCompile(`[^A-Z0-9]`)
	pathWildcards   = regexp.MustCompile(`[*?$]`)
)

// CheckS3BucketName reports why an S3 bucket name is not allowed.
func CheckS3BucketName(name string) error {
	if !s3BucketName.MatchString(name) {
		return fmt.Errorf(`Invalid S3 bucket name %q: use 3-63 lowercase letters, digits, dots and hyphens`, name)
	}
	return nil
}

// ParseURI returns the bucket name of "scheme://name" or "://name".
func ParseURI(provider, uri string) (string, error) {
	scheme, known := uriSchemes[provider]
	match := uriPattern.FindStringSubmatch(uri)
	if match == nil {
		expected := ""
		if known {
			expected = scheme
		}
		return "", fmt.Errorf(`Invalid blob URI %q, expected "://name" or "%s://name"`, uri, expected)
	}
	if match[1] != "" && match[1] != scheme {
		return "", fmt.Errorf(`Blob URI %q uses scheme %q, provider %q expects %q`, uri, match[1], provider, scheme)
	}
	if provider == "aws" {
		if err := CheckS3BucketName(match[2]); err != nil {
			return "", err
		}
	}
	return match[2], nil
}

// NormalizePath gives a path a trailing slash; the bucket root is an empty string.
func NormalizePath(path string) (string, error) {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return "", nil
	}
	for _, segment := range strings.Split(trimmed, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf(`Invalid blob path %q: empty, "." and ".." segments are not allowed`, path)
		}
	}
	if pathWildcards.MatchString(trimmed) {
		return "", fmt.Errorf(`Invalid blob path %q: "*", "?" and "$" are not allowed`, path)
	}
	return trimmed + "/", nil
}

// New checks the declaration the way the TypeScript BlobStore does.
func New(provider, uri string, options ...Option) (*Store, error) {
	name, err := ParseURI(provider, uri)
	if err != nil {
		return nil, err
	}
	s := &Store{provider: provider, name: name}
	for _, option := range options {
		option(s)
	}
	if s.path, err = NormalizePath(s.rawPath); err != nil {
		return nil, err
	}
	return s, nil
}

// EnvVarFor is the variable that holds the physical bucket name.
func EnvVarFor(name string) string {
	return "CLOUDGEAR_BLOB_" + nonAlphanumeric.ReplaceAllString(strings.ToUpper(name), "_")
}

// Name is the bucket name as declared.
func (s *Store) Name() string { return s.name }

// Provider is the cloud the bucket belongs to.
func (s *Store) Provider() string { return s.provider }

// Path is the key prefix, with a trailing slash; empty for the bucket root.
func (s *Store) Path() string { return s.path }

// Location is the physical bucket name; cloudgear sets it in functions that use the store.
func (s *Store) Location() string {
	if value := os.Getenv(EnvVarFor(s.name)); value != "" {
		return value
	}
	return s.name
}

// encodeComponent is encodeURIComponent.
func encodeComponent(value string) string {
	const unreserved = "-_.!~*'()"
	var out strings.Builder
	for _, b := range []byte(value) {
		switch {
		case b >= 'A' && b <= 'Z', b >= 'a' && b <= 'z', b >= '0' && b <= '9', strings.IndexByte(unreserved, b) >= 0:
			out.WriteByte(b)
		default:
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}

// URL is the https address of a key.
func (s *Store) URL(key string) string {
	parts := strings.Split(key, "/")
	for i, part := range parts {
		parts[i] = encodeComponent(part)
	}
	return "https://" + s.Location() + "/" + s.path + strings.Join(parts, "/")
}

// Get reads an object; the bool is false when there is none.
func (s *Store) Get(ctx context.Context, key string) ([]byte, bool, error) {
	driver, err := s.open(ctx)
	if err != nil {
		return nil, false, err
	}
	return driver.Get(ctx, s.path+key)
}

// GetText reads an object as text.
func (s *Store) GetText(ctx context.Context, key string) (string, bool, error) {
	data, ok, err := s.Get(ctx, key)
	return decodeLossy(bytes.TrimPrefix(data, byteOrderMark)), ok, err
}

// decodeLossy replaces each maximal invalid subpart with U+FFFD, as TextDecoder does.
func decodeLossy(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var out strings.Builder
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r != utf8.RuneError || size > 1 {
			out.WriteString(string(data[:size]))
			data = data[size:]
			continue
		}
		out.WriteRune(utf8.RuneError)
		data = data[invalidPrefixLength(data):]
	}
	return out.String()
}

func invalidPrefixLength(data []byte) int {
	lead := data[0]
	need, low, high := 0, byte(0x80), byte(0xBF)
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		need = 2
	case lead >= 0xE0 && lead <= 0xEF:
		need = 3
		if lead == 0xE0 {
			low = 0xA0
		} else if lead == 0xED {
			high = 0x9F
		}
	case lead >= 0xF0 && lead <= 0xF4:
		need = 4
		if lead == 0xF0 {
			low = 0x90
		} else if lead == 0xF4 {
			high = 0x8F
		}
	default:
		return 1
	}
	length := 1
	for length < need && length < len(data) {
		if data[length] < low || data[length] > high {
			break
		}
		low, high = 0x80, 0xBF
		length++
	}
	return length
}

var byteOrderMark = []byte("\xef\xbb\xbf")

// GetJSON reads an object into v; the bool is false when there is none.
func (s *Store) GetJSON(ctx context.Context, key string, v any) (bool, error) {
	data, ok, err := s.Get(ctx, key)
	if err != nil || !ok {
		return false, err
	}
	return true, json.Unmarshal(bytes.TrimPrefix(data, byteOrderMark), v)
}

// Exists reports whether an object is there.
func (s *Store) Exists(ctx context.Context, key string) (bool, error) {
	driver, err := s.open(ctx)
	if err != nil {
		return false, err
	}
	return driver.Exists(ctx, s.path+key)
}

// Put writes bytes; contentType may be empty.
func (s *Store) Put(ctx context.Context, key string, data []byte, contentType string) error {
	driver, err := s.open(ctx)
	if err != nil {
		return err
	}
	return driver.Put(ctx, s.path+key, data, contentType)
}

// PutText writes text; the content type defaults to text/plain.
func (s *Store) PutText(ctx context.Context, key, text, contentType string) error {
	if contentType == "" {
		contentType = "text/plain"
	}
	return s.Put(ctx, key, []byte(text), contentType)
}

// PutJSON writes the JSON of v; the content type defaults to application/json.
func (s *Store) PutJSON(ctx context.Context, key string, v any, contentType string) error {
	if contentType == "" {
		contentType = "application/json"
	}
	data, err := marshal(v)
	if err != nil {
		return err
	}
	return s.Put(ctx, key, data, contentType)
}

// Delete removes an object; a missing object is not an error.
func (s *Store) Delete(ctx context.Context, key string) error {
	driver, err := s.open(ctx)
	if err != nil {
		return err
	}
	return driver.Delete(ctx, s.path+key)
}

// List returns the keys under a prefix, relative to the store's path.
func (s *Store) List(ctx context.Context, prefix string) ([]string, error) {
	driver, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := driver.List(ctx, s.path+prefix)
	if err != nil {
		return nil, err
	}
	for i, key := range keys {
		keys[i] = strings.TrimPrefix(key, s.path)
	}
	return keys, nil
}

// ProviderClient is the provider's own client, such as an *s3.Client. Calls through it are not analyzed.
func (s *Store) ProviderClient(ctx context.Context) (any, error) {
	driver, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	withClient, ok := driver.(Client)
	if !ok {
		return nil, fmt.Errorf("The %s blob driver in use has no client (the in-memory driver, used when CLOUDGEAR_BLOB_DRIVER=memory, never has one)", s.provider)
	}
	return withClient.Client(), nil
}

func (s *Store) open(ctx context.Context) (Driver, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.driver != nil {
		return s.driver, nil
	}
	var (
		driver Driver
		err    error
	)
	if os.Getenv("CLOUDGEAR_BLOB_DRIVER") == "memory" {
		driver = NewMemoryDriver(s.Location())
	} else {
		factory, ok := factoryOf(s.provider)
		if !ok {
			hint := ""
			if s.provider == "gcp" {
				hint = "; for gcp, import github.com/elaous/cloudgear/go/blob/gcs"
			}
			return nil, fmt.Errorf("No blob driver for provider %q; register one with blob.Register()%s", s.provider, hint)
		}
		driver, err = factory(ctx, s.Location(), DriverOptions{Region: s.region})
	}
	if err != nil {
		return nil, err
	}
	s.driver, s.opened = driver, true
	return driver, nil
}

// Close releases the provider client the store opened; a driver given with WithDriver is left to its owner.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return nil
	}
	driver := s.driver
	s.driver, s.opened = nil, false
	if closer, ok := driver.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}
