// Package table is a key-value table with one partition key and an optional sort key.
// On aws it is a DynamoDB table named by CLOUDGEAR_TABLE_<NAME>.
package table

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strings"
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
}

// QueryInput reads one partition in sort order.
type QueryInput struct {
	Partition      any
	SortBeginsWith string
	Limit          int
	Descending     bool
	StartAfter     *Key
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
	driver   Driver
}

var (
	tableName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,254}$`)
	attribute = regexp.MustCompile(`^[^\s.#:\[\]]{1,255}$`)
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
	return "CLOUDGEAR_TABLE_" + strings.ToUpper(regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(name, "_"))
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
	switch kind {
	case Number:
		article = "a finite number"
		switch v := value.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
			ok = true
		case float32:
			ok = !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
		case float64:
			ok = !math.IsNaN(v) && !math.IsInf(v, 0)
		}
	case Binary:
		article = "a non-empty binary value"
		v, isBytes := value.([]byte)
		ok = isBytes && len(v) > 0
	default:
		v, isString := value.(string)
		ok = isString && v != ""
	}
	if !ok {
		return fmt.Errorf("The %s key of table %q must be %s", which, t.name, article)
	}
	return nil
}

// itemBytes estimates the size DynamoDB counts: names and values, binary at its length.
func itemBytes(value any) int {
	switch v := value.(type) {
	case nil, bool:
		return 1
	case string:
		return len(v)
	case []byte:
		return len(v)
	case Item:
		return mapBytes(v)
	case []any:
		total := 3
		for _, e := range v {
			total += itemBytes(e) + 1
		}
		return total
	}
	return 21
}

func mapBytes(m map[string]any) int {
	total := 3
	for k, v := range m {
		total += len(k) + itemBytes(v)
	}
	return total
}
