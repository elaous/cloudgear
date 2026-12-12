// Package events publishes events to a bus. On aws it is EventBridge; the bus name is in CLOUDGEAR_EVENTBUS_<NAME>.
package events

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
)

// DefaultSource is the source of an event that names none.
const DefaultSource = "cloudgear"

// maxDetailBytes is the PutEvents limit of 256 KB per entry, envelope included.
const maxDetailBytes = 250_000

// Event is what a driver publishes.
type Event struct {
	Bus    string
	Source string
	Type   string
	// Detail is the JSON text of the detail.
	Detail string
}

// Driver is the provider behind a Bus.
type Driver interface {
	// Publish returns the provider's event id.
	Publish(ctx context.Context, event Event) (string, error)
}

// DriverOptions say how a driver reaches its provider.
type DriverOptions struct {
	Region string
}

// DriverFactory makes the driver of a provider.
type DriverFactory func(ctx context.Context, options DriverOptions) (Driver, error)

var (
	factoriesMu sync.RWMutex
	factories   = map[string]DriverFactory{"aws": newEventBridgeDriver}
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

// Option changes a Bus.
type Option func(*Bus)

// WithName names the bus; without it the bus is the account's default bus.
func WithName(name string) Option { return func(b *Bus) { b.name = name; b.named = true } }

// WithRegion sets the region of the provider's client.
func WithRegion(region string) Option { return func(b *Bus) { b.region = region } }

// WithDriver uses the given driver instead of the provider's.
func WithDriver(driver Driver) Option { return func(b *Bus) { b.driver = driver } }

// Bus is a handle on an event bus; it does nothing until it is used.
type Bus struct {
	provider string
	name     string
	named    bool
	region   string
	mu       sync.Mutex
	driver   Driver
}

var (
	busName         = regexp.MustCompile(`^[A-Za-z0-9._-]{1,200}$`)
	eventType       = regexp.MustCompile(`^[A-Za-z0-9._:/ -]{1,128}$`)
	nonAlphanumeric = regexp.MustCompile(`[^A-Z0-9]`)
)

// New checks the declaration the way the TypeScript EventBus does.
func New(provider string, options ...Option) (*Bus, error) {
	if _, ok := factoryOf(provider); !ok {
		return nil, fmt.Errorf("Event provider %q is not supported yet (supported: aws)", provider)
	}
	b := &Bus{provider: provider}
	for _, option := range options {
		option(b)
	}
	if b.named {
		if err := CheckBusName(b.name); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// CheckBusName reports why a bus name is not allowed.
func CheckBusName(name string) error {
	if name == "default" {
		return fmt.Errorf(`The bus name "default" is the account default bus; omit the name to use it`)
	}
	if !busName.MatchString(name) {
		return fmt.Errorf(`Invalid bus name %q: use letters, digits, "." "_" and "-"`, name)
	}
	return nil
}

// CheckType reports why an event type is not allowed.
func CheckType(value string) error {
	if !eventType.MatchString(value) {
		return fmt.Errorf("Invalid event type %q: use letters, digits, spaces and . _ : / -", value)
	}
	return nil
}

// CheckSource reports why an event source is not allowed.
func CheckSource(value string) error {
	if !eventType.MatchString(value) {
		return fmt.Errorf("Invalid event source %q: use letters, digits, spaces and . _ : / -", value)
	}
	if strings.HasPrefix(value, "aws.") {
		return fmt.Errorf(`Event source %q is reserved: "aws." sources come from AWS services`, value)
	}
	return nil
}

// Name is the bus name; "default" for the account default bus.
func (b *Bus) Name() string {
	if b.named {
		return b.name
	}
	return "default"
}

// EnvVarFor is the variable that holds the physical name of a bus.
func EnvVarFor(name string) string {
	return "CLOUDGEAR_EVENTBUS_" + nonAlphanumeric.ReplaceAllString(strings.ToUpper(name), "_")
}

// Location is the physical bus name; cloudgear sets it in functions that use the bus.
func (b *Bus) Location() string {
	if value := os.Getenv(EnvVarFor(b.Name())); value != "" {
		return value
	}
	return b.Name()
}

// PublishOption changes one Publish.
type PublishOption func(*string)

// WithSource sets the event source; the default is "cloudgear".
func WithSource(source string) PublishOption { return func(s *string) { *s = source } }

// Publish sends an event whose detail is marshalled to JSON, and returns the event id.
func (b *Bus) Publish(ctx context.Context, eventTypeName string, detail any, options ...PublishOption) (string, error) {
	if err := CheckType(eventTypeName); err != nil {
		return "", err
	}
	source := DefaultSource
	for _, option := range options {
		option(&source)
	}
	if err := CheckSource(source); err != nil {
		return "", err
	}
	text, err := marshalDetail(detail)
	if err != nil {
		return "", fmt.Errorf("The detail of %s is not JSON: %w", eventTypeName, err)
	}
	if len(text) > maxDetailBytes {
		return "", fmt.Errorf("The detail of %s is over %d bytes; EventBridge accepts events up to 256 KB", eventTypeName, maxDetailBytes)
	}
	driver, err := b.open(ctx)
	if err != nil {
		return "", err
	}
	return driver.Publish(ctx, Event{Bus: b.Location(), Source: source, Type: eventTypeName, Detail: string(text)})
}

// marshalDetail is json.Marshal without the HTML escaping, as JSON.stringify writes it.
func marshalDetail(detail any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(detail); err != nil {
		return nil, err
	}
	return unescapeLineSeparators(bytes.TrimRight(out.Bytes(), "\n")), nil
}

// unescapeLineSeparators writes U+2028 and U+2029 raw, which encoding/json always escapes.
func unescapeLineSeparators(encoded []byte) []byte {
	out := make([]byte, 0, len(encoded))
	for i := 0; i < len(encoded); i++ {
		if encoded[i] != '\\' || i+1 >= len(encoded) {
			out = append(out, encoded[i])
			continue
		}
		switch {
		case bytes.HasPrefix(encoded[i:], []byte(`\u2028`)):
			out = append(out, "\u2028"...)
			i += 5
		case bytes.HasPrefix(encoded[i:], []byte(`\u2029`)):
			out = append(out, "\u2029"...)
			i += 5
		default:
			out = append(out, encoded[i], encoded[i+1])
			i++
		}
	}
	return out
}

func (b *Bus) open(ctx context.Context) (Driver, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.driver != nil {
		return b.driver, nil
	}
	var (
		driver Driver
		err    error
	)
	if os.Getenv("CLOUDGEAR_EVENTS_DRIVER") == "memory" {
		driver = NewMemoryDriver()
	} else {
		factory, _ := factoryOf(b.provider)
		driver, err = factory(ctx, DriverOptions{Region: b.region})
	}
	if err != nil {
		return nil, err
	}
	b.driver = driver
	return driver, nil
}
