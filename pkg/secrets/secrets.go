// Package secrets reads secrets from a store. On aws it is SSM Parameter Store (default) or Secrets Manager.
package secrets

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
)

// Services of the aws provider.
const (
	SSM            = "ssm"
	SecretsManager = "secretsmanager"
)

const maxDepth = 15

// Driver is the service behind a Store.
type Driver interface {
	// Get reports false for a missing secret; that is never an error.
	Get(ctx context.Context, name string) (string, bool, error)
	GetMany(ctx context.Context, names []string) (map[string]string, error)
	// List returns the secrets directly under prefix.
	List(ctx context.Context, prefix string) (map[string]string, error)
	Names(ctx context.Context, prefix string) ([]string, error)
	Put(ctx context.Context, name, value string) error
}

// DriverOptions say how a driver reaches its service.
type DriverOptions struct {
	Service string
	Region  string
	KMSKey  string
}

// DriverFactory makes the driver of a provider and service.
type DriverFactory func(ctx context.Context, options DriverOptions) (Driver, error)

var (
	factoriesMu sync.RWMutex
	factories   = map[string]DriverFactory{"aws/" + SSM: newSSMDriver, "aws/" + SecretsManager: newSecretsManagerDriver}
)

// Register sets the driver factory of a provider and service.
func Register(provider, service string, factory DriverFactory) {
	factoriesMu.Lock()
	defer factoriesMu.Unlock()
	factories[provider+"/"+service] = factory
}

func factoryOf(provider, service string) (DriverFactory, bool) {
	factoriesMu.RLock()
	defer factoriesMu.RUnlock()
	factory, ok := factories[provider+"/"+service]
	return factory, ok
}

// Option changes a Store.
type Option func(*Store)

// WithService picks "ssm" (the default) or "secretsmanager".
func WithService(service string) Option { return func(s *Store) { s.service = service } }

// WithRegion sets the region of the service's client.
func WithRegion(region string) Option { return func(s *Store) { s.region = region } }

// WithKMSKey names the KMS key that encrypts written secrets.
func WithKMSKey(key string) Option { return func(s *Store) { s.kmsKey = key } }

// WithDriver uses the given driver instead of the service's.
func WithDriver(driver Driver) Option { return func(s *Store) { s.driver = driver } }

// Store is a handle on a secret store; it does nothing until it is used.
type Store struct {
	provider string
	service  string
	region   string
	kmsKey   string
	mu       sync.Mutex
	driver   Driver
}

// New checks the declaration the way the TypeScript SecretStore does.
func New(provider string, options ...Option) (*Store, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Secret provider %q is not supported yet (supported: aws)", provider)
	}
	s := &Store{provider: provider, service: SSM}
	for _, option := range options {
		option(s)
	}
	if _, ok := factoryOf(provider, s.service); !ok && s.driver == nil && os.Getenv("CLOUDGEAR_SECRETS_DRIVER") != "memory" {
		return nil, fmt.Errorf("No secret driver for %q; register one with secrets.Register()", provider+"/"+s.service)
	}
	return s, nil
}

var (
	segment = regexp.MustCompile(`^(?:[A-Za-z0-9_.-]+)$`)
	dots    = regexp.MustCompile(`^\.+$`)
	envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

func validSegment(value string) bool { return segment.MatchString(value) && !dots.MatchString(value) }

// ParsePath splits "/app/prod" or "/app/prod/*" into its prefix and whether it ends in the wildcard.
func ParsePath(path string) (prefix string, all bool, err error) {
	all = strings.HasSuffix(path, "/*")
	prefix = path
	if all {
		prefix = path[:len(path)-2]
	}
	prefix = strings.TrimRight(prefix, "/")
	segments := strings.Split(prefix, "/")
	if !strings.HasPrefix(prefix, "/") || len(segments) < 2 || len(segments)-1 > maxDepth-1 {
		return "", false, invalidPath(path)
	}
	for _, s := range segments[1:] {
		if !validSegment(s) {
			return "", false, invalidPath(path)
		}
	}
	return prefix, all, nil
}

func invalidPath(path string) error {
	return fmt.Errorf(`Invalid secret path %q: expected "/segment/segment" using letters, digits, "_", "." and "-"`, path)
}

// CheckName reports why a secret name is not allowed.
func CheckName(name string) error {
	if !validSegment(name) {
		return fmt.Errorf(`Invalid secret name %q: use letters, digits, "_", "." and "-"`, name)
	}
	return nil
}

// CheckEnvName reports why an environment variable name is not allowed.
func CheckEnvName(name string) error {
	if !envName.MatchString(name) {
		return fmt.Errorf("Invalid environment variable name %q", name)
	}
	return nil
}

// Path is a store path such as "/app/prod".
type Path struct {
	store  *Store
	prefix string
	all    bool
}

// Path binds a path of the store.
func (s *Store) Path(path string) (*Path, error) {
	prefix, all, err := ParsePath(path)
	if err != nil {
		return nil, err
	}
	return &Path{store: s, prefix: prefix, all: all}, nil
}

// Prefix is the path without a trailing wildcard.
func (p *Path) Prefix() string { return p.prefix }

// All reports whether the path ended in "/*".
func (p *Path) All() bool { return p.all }

// FullName is the stored name of a secret under the path.
func (p *Path) FullName(name string) string { return p.prefix + "/" + name }

// Get reads a secret: an environment variable of that name first, then the store.
func (p *Path) Get(ctx context.Context, name string) (string, error) {
	if err := CheckName(name); err != nil {
		return "", err
	}
	if local, ok := os.LookupEnv(name); ok && hydratedMatches(name, p.FullName(name)) {
		return local, nil
	}
	driver, err := p.store.open(ctx)
	if err != nil {
		return "", err
	}
	value, found, err := driver.Get(ctx, p.FullName(name))
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("Secret %s was not found; set it with `cloudgear secrets set`", p.FullName(name))
	}
	return value, nil
}

func (s *Store) open(ctx context.Context) (Driver, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.driver != nil {
		return s.driver, nil
	}
	driver, err := createDriver(ctx, s.provider, DriverOptions{Service: s.service, Region: s.region, KMSKey: s.kmsKey})
	if err != nil {
		return nil, err
	}
	s.driver = driver
	return driver, nil
}

func createDriver(ctx context.Context, provider string, options DriverOptions) (Driver, error) {
	if os.Getenv("CLOUDGEAR_SECRETS_DRIVER") == "memory" {
		return NewMemoryDriver(), nil
	}
	factory, ok := factoryOf(provider, options.Service)
	if !ok {
		return nil, fmt.Errorf("No secret driver for %q; register one with secrets.Register()", provider+"/"+options.Service)
	}
	return factory(ctx, options)
}
