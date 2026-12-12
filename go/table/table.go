// Package table is a key-value table with one partition key and an optional sort key.
// On aws it is a DynamoDB table named by CLOUDGEAR_TABLE_<NAME>.
package table

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"regexp"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// MaxItemBytes is the size of the largest item a table holds.
const MaxItemBytes = 400 * 1024

// KeyType is the type of a key attribute.
type KeyType string

const (
	String KeyType = "string"
	Number KeyType = "number"
	Binary KeyType = "binary"
)

// Item is a stored item. Numbers read back as float64.
type Item = map[string]any

// Key names one item; Sort is nil on a table without a sort key.
type Key struct {
	Partition any
	Sort      any
}

// Schema is the key layout of a table.
type Schema struct {
	PartitionKey     string
	PartitionKeyType KeyType
	SortKey          string
	SortKeyType      KeyType
	// TTLAttribute is a number attribute holding an expiry in epoch seconds.
	TTLAttribute string
}

// QueryInput reads one partition in sort order.
type QueryInput struct {
	Partition any
	// SortBeginsWith is ignored when empty.
	SortBeginsWith string
	// Limit is the page size; zero reads the whole partition.
	Limit      int
	Descending bool
	StartAfter *Key
}

// QueryResult is a page of items; Next is set when more may follow.
type QueryResult struct {
	Items []Item
	Next  *Key
}

// Driver is the provider behind a Table.
type Driver interface {
	Get(ctx context.Context, key Key) (Item, bool, error)
	// Put reports false, and writes nothing, when ifNotExists is set and the key is taken.
	Put(ctx context.Context, item Item, ifNotExists bool) (bool, error)
	Delete(ctx context.Context, key Key) error
	Query(ctx context.Context, input QueryInput) (QueryResult, error)
}

// DriverOptions say which table a driver talks to.
type DriverOptions struct {
	TableName string
	Schema    Schema
	Region    string
}

// DriverFactory makes the driver of a provider.
type DriverFactory func(ctx context.Context, options DriverOptions) (Driver, error)

var factories = map[string]DriverFactory{"aws": newDynamoDBDriver}

// Register sets the driver factory of a provider.
func Register(provider string, factory DriverFactory) { factories[provider] = factory }

// Option changes a Table.
type Option func(*Table)

// WithDriver uses the given driver instead of the provider's.
func WithDriver(driver Driver) Option { return func(t *Table) { t.driver = driver } }

// WithRegion sets the region of the provider's client.
func WithRegion(region string) Option { return func(t *Table) { t.region = region } }

// Table is a handle on a table; it does nothing until it is used.
type Table struct {
	provider string
	name     string
	schema   Schema
	region   string
	mu       sync.Mutex
	driver   Driver
}

var (
	tableName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,254}$`)
	// Excludes the whitespace JavaScript matches, not just ASCII.
	attribute = regexp.MustCompile(`^[^\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}.#:\[\]]{1,255}$`)

	nonAlphanumeric = regexp.MustCompile(`[^A-Z0-9]`)
)

// New checks the declaration the way the TypeScript Table does.
func New(provider, name string, schema Schema, options ...Option) (*Table, error) {
	if _, ok := factories[provider]; !ok {
		return nil, fmt.Errorf("Table provider %q is not supported yet (supported: aws)", provider)
	}
	if !tableName.MatchString(name) {
		return nil, fmt.Errorf(`Invalid table name %q; start with a letter and use up to 255 letters, digits, "_" or "-"`, name)
	}
	if err := checkAttribute("partition key", schema.PartitionKey); err != nil {
		return nil, err
	}
	if schema.SortKey != "" {
		if err := checkAttribute("sort key", schema.SortKey); err != nil {
			return nil, err
		}
		if schema.SortKey == schema.PartitionKey {
			return nil, fmt.Errorf("The sort key %q is the partition key", schema.SortKey)
		}
	} else if schema.SortKeyType != "" {
		return nil, errors.New("SortKeyType needs a SortKey")
	}
	for _, kind := range []KeyType{schema.PartitionKeyType, schema.SortKeyType} {
		if kind != "" && kind != String && kind != Number && kind != Binary {
			return nil, fmt.Errorf("Unsupported key type %q (supported: string, number, binary)", kind)
		}
	}
	if schema.TTLAttribute != "" {
		if err := checkAttribute("ttl attribute", schema.TTLAttribute); err != nil {
			return nil, err
		}
		if schema.TTLAttribute == schema.PartitionKey || schema.TTLAttribute == schema.SortKey {
			return nil, fmt.Errorf("The ttl attribute %q is a key", schema.TTLAttribute)
		}
	}
	t := &Table{provider: provider, name: name, schema: schema}
	for _, option := range options {
		option(t)
	}
	return t, nil
}

func checkAttribute(what, name string) error {
	if !attribute.MatchString(name) {
		return fmt.Errorf("Invalid %s %q; use 1 to 255 characters without spaces or . # : [ ]", what, name)
	}
	return nil
}

// EnvVarFor is the variable that holds the physical name of the table.
func EnvVarFor(name string) string {
	return "CLOUDGEAR_TABLE_" + nonAlphanumeric.ReplaceAllString(strings.ToUpper(name), "_")
}

// Name is the physical table name; cloudgear sets it in functions that use the table.
func (t *Table) Name() (string, error) {
	value := os.Getenv(EnvVarFor(t.name))
	if value == "" {
		return "", fmt.Errorf("%s is not set; cloudgear sets it in deployed functions that use table %q", EnvVarFor(t.name), t.name)
	}
	return value, nil
}

// Get reads one item; the bool is false when there is none.
func (t *Table) Get(ctx context.Context, key Key) (Item, bool, error) {
	if err := t.checkKey(key); err != nil {
		return nil, false, err
	}
	driver, err := t.open(ctx)
	if err != nil {
		return nil, false, err
	}
	return driver.Get(ctx, key)
}

// Put writes an item; with ifNotExists it reports false and writes nothing when the key is taken.
func (t *Table) Put(ctx context.Context, item Item, ifNotExists bool) (bool, error) {
	if err := t.checkKey(t.keyOf(item)); err != nil {
		return false, err
	}
	if size := itemBytes(item); size > MaxItemBytes {
		return false, fmt.Errorf("The item is %d bytes; a table item is at most %d", size, MaxItemBytes)
	}
	driver, err := t.open(ctx)
	if err != nil {
		return false, err
	}
	return driver.Put(ctx, item, ifNotExists)
}

// Delete removes an item; a missing item is not an error.
func (t *Table) Delete(ctx context.Context, key Key) error {
	if err := t.checkKey(key); err != nil {
		return err
	}
	driver, err := t.open(ctx)
	if err != nil {
		return err
	}
	return driver.Delete(ctx, key)
}

// Query reads one partition; pass Next as StartAfter for the following page.
func (t *Table) Query(ctx context.Context, input QueryInput) (QueryResult, error) {
	if err := t.checkValue("partition", input.Partition); err != nil {
		return QueryResult{}, err
	}
	if input.SortBeginsWith != "" && t.schema.SortKey == "" {
		return QueryResult{}, fmt.Errorf("Table %q has no sort key", t.name)
	}
	if input.SortBeginsWith != "" && t.schema.SortKeyType == Number {
		return QueryResult{}, fmt.Errorf("SortBeginsWith needs a string or binary sort key; %q is a number", t.schema.SortKey)
	}
	if input.Limit < 0 {
		return QueryResult{}, fmt.Errorf("Invalid limit %d; use a whole number from 1", input.Limit)
	}
	if input.StartAfter != nil {
		if err := t.checkKey(*input.StartAfter); err != nil {
			return QueryResult{}, err
		}
		if keyText(input.StartAfter.Partition) != keyText(input.Partition) {
			return QueryResult{}, errors.New("StartAfter is in another partition than the query")
		}
	}
	driver, err := t.open(ctx)
	if err != nil {
		return QueryResult{}, err
	}
	return driver.Query(ctx, input)
}

func (t *Table) open(ctx context.Context) (Driver, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.driver != nil {
		return t.driver, nil
	}
	physical, err := t.Name()
	if err != nil {
		return nil, err
	}
	options := DriverOptions{TableName: physical, Schema: t.schema, Region: t.region}
	if os.Getenv("CLOUDGEAR_TABLE_DRIVER") == "memory" {
		t.driver = newMemoryDriver(options)
		return t.driver, nil
	}
	driver, err := factories[t.provider](ctx, options)
	if err != nil {
		return nil, err
	}
	t.driver = driver
	return driver, nil
}

func (t *Table) keyOf(item Item) Key {
	key := Key{Partition: item[t.schema.PartitionKey]}
	if t.schema.SortKey != "" {
		key.Sort = item[t.schema.SortKey]
	}
	return key
}

func (t *Table) checkKey(key Key) error {
	if err := t.checkValue("partition", key.Partition); err != nil {
		return err
	}
	if t.schema.SortKey != "" {
		return t.checkValue("sort", key.Sort)
	}
	if key.Sort != nil {
		return fmt.Errorf("Table %q has no sort key", t.name)
	}
	return nil
}

func (t *Table) checkValue(which string, value any) error {
	kind := t.schema.PartitionKeyType
	if which == "sort" {
		kind = t.schema.SortKeyType
	}
	ok, article := false, "a non-empty string"
	v := reflect.ValueOf(value)
	switch kind {
	case Number:
		article = "a finite number"
		switch v.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			ok = true
		case reflect.Float32, reflect.Float64:
			ok = !math.IsNaN(v.Float()) && !math.IsInf(v.Float(), 0)
		}
	case Binary:
		article = "a non-empty binary value"
		ok = v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 && v.Len() > 0
	default:
		ok = v.Kind() == reflect.String && v.Len() > 0
	}
	if !ok {
		return fmt.Errorf("The %s key of table %q must be %s", which, t.name, article)
	}
	return nil
}

// itemBytes estimates the size DynamoDB counts: names and values, binary at its length.
func itemBytes(item Item) int {
	attributes, err := attributevalue.MarshalMap(item)
	if err != nil {
		return 0
	}
	return valueBytes(&types.AttributeValueMemberM{Value: attributes})
}

func valueBytes(value types.AttributeValue) int {
	switch v := value.(type) {
	case *types.AttributeValueMemberS:
		return len(v.Value)
	case *types.AttributeValueMemberB:
		return len(v.Value)
	case *types.AttributeValueMemberN:
		return 21
	case *types.AttributeValueMemberSS:
		return sumStrings(v.Value)
	case *types.AttributeValueMemberNS:
		return 21 * len(v.Value)
	case *types.AttributeValueMemberBS:
		total := 0
		for _, b := range v.Value {
			total += len(b)
		}
		return total
	case *types.AttributeValueMemberL:
		total := 3
		for _, e := range v.Value {
			total += valueBytes(e) + 1
		}
		return total
	case *types.AttributeValueMemberM:
		total := 3
		for name, e := range v.Value {
			total += len(name) + valueBytes(e)
		}
		return total
	}
	return 1
}

func sumStrings(values []string) int {
	total := 0
	for _, s := range values {
		total += len(s)
	}
	return total
}
