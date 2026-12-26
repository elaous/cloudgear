// Package driversuite holds the behaviour every blob, secrets, table and DNS driver shares, as tests for a driver.
package driversuite

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/dns"
	"github.com/elaous/cloudgear/go/secrets"
	"github.com/elaous/cloudgear/go/table"
)

//go:embed drivers.json
var shared []byte

// TableSchema is the schema of the driver given to Table.
func TableSchema() table.Schema { return table.Schema{PartitionKey: "pk", SortKey: "sk"} }

type step map[string]json.RawMessage

type scenario struct {
	Name  string          `json:"name"`
	Steps json.RawMessage `json:"steps"`
}

func arg[T any](t *testing.T, s step, name string) T {
	t.Helper()
	var value T
	if raw, ok := s[name]; ok {
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	return value
}

func plain(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func run(t *testing.T, kind, zone string, perform func(t *testing.T, s step) (any, error)) {
	t.Helper()
	var scenarios map[string][]scenario
	if err := json.Unmarshal(shared, &scenarios); err != nil {
		t.Fatal(err)
	}
	for _, c := range scenarios[kind] {
		t.Run(c.Name, func(t *testing.T) {
			// Keys unique to each run repeat on persistent stores.
			token := "cgsuite-" + strings.ToLower(rand.Text()[:12])
			filled := strings.NewReplacer("{run}", token, "{zone}", zone).Replace(string(c.Steps))
			var steps []step
			if err := json.Unmarshal([]byte(filled), &steps); err != nil {
				t.Fatal(err)
			}
			for i, s := range steps {
				label := fmt.Sprintf("%s driver, step %d (%s)", kind, i+1, arg[string](t, s, "op"))
				got, err := perform(t, s)
				if err != nil {
					t.Fatalf("%s: %v", label, err)
				}
				if _, ok := s["out"]; !ok {
					continue
				}
				if want, got := arg[any](t, s, "out"), plain(t, got); !reflect.DeepEqual(got, want) {
					t.Fatalf("%s: expected %v, got %v", label, want, got)
				}
			}
		})
	}
}

func unknownOp(s step) error { return fmt.Errorf("unknown step %s", s["op"]) }

type body struct{ bytes []byte }

func (b *body) UnmarshalJSON(data []byte) error {
	var encoded struct {
		Hex string `json:"$hex"`
	}
	if json.Unmarshal(data, &encoded) == nil {
		decoded, err := hex.DecodeString(encoded.Hex)
		b.bytes = decoded
		return err
	}
	var text string
	err := json.Unmarshal(data, &text)
	b.bytes = []byte(text)
	return err
}

// Blob runs the blob scenarios against a driver.
func Blob(t *testing.T, driver blob.Driver) {
	t.Helper()
	run(t, "blob", "", func(t *testing.T, s step) (any, error) {
		ctx, key := t.Context(), arg[string](t, s, "key")
		switch arg[string](t, s, "op") {
		case "put":
			return nil, driver.Put(ctx, key, arg[body](t, s, "data").bytes, "")
		case "get":
			data, found, err := driver.Get(ctx, key)
			if err != nil || !found {
				return nil, err
			}
			if want := arg[*body](t, s, "out"); want != nil && slices.Equal(want.bytes, data) {
				return s["out"], nil
			}
			return map[string]string{"$hex": hex.EncodeToString(data)}, nil
		case "exists":
			return result(driver.Exists(ctx, key))
		case "delete":
			return nil, driver.Delete(ctx, key)
		case "list":
			keys, err := driver.List(ctx, arg[string](t, s, "prefix"))
			return append([]string{}, keys...), err
		}
		return nil, unknownOp(s)
	})
}

func result[T any](value T, err error) (any, error) { return value, err }

func stringMap(values map[string]string, err error) (any, error) {
	if values == nil {
		values = map[string]string{}
	}
	return values, err
}

// Secrets runs the secrets scenarios against a driver.
func Secrets(t *testing.T, driver secrets.Driver) {
	t.Helper()
	run(t, "secrets", "", func(t *testing.T, s step) (any, error) {
		ctx, name, prefix := t.Context(), arg[string](t, s, "name"), arg[string](t, s, "prefix")
		switch arg[string](t, s, "op") {
		case "put":
			return nil, driver.Put(ctx, name, arg[string](t, s, "value"))
		case "get":
			value, found, err := driver.Get(ctx, name)
			if err != nil || !found {
				return nil, err
			}
			return value, nil
		case "getMany":
			return stringMap(driver.GetMany(ctx, arg[[]string](t, s, "names")))
		case "list":
			return stringMap(driver.List(ctx, prefix))
		case "names":
			names, err := driver.Names(ctx, prefix)
			return append([]string{}, names...), err
		}
		return nil, unknownOp(s)
	})
}

// Table runs the table scenarios against a driver made for TableSchema.
func Table(t *testing.T, driver table.Driver) {
	t.Helper()
	run(t, "table", "", func(t *testing.T, s step) (any, error) {
		ctx := t.Context()
		switch arg[string](t, s, "op") {
		case "put":
			return result(driver.Put(ctx, arg[table.Item](t, s, "item"), arg[bool](t, s, "ifNotExists")))
		case "get":
			item, found, err := driver.Get(ctx, arg[table.Key](t, s, "key"))
			if err != nil || !found {
				return nil, err
			}
			return item, nil
		case "delete":
			return nil, driver.Delete(ctx, arg[table.Key](t, s, "key"))
		case "query":
			return query(ctx, driver, arg[table.QueryInput](t, s, "input"))
		}
		return nil, unknownOp(s)
	})
}

func query(ctx context.Context, driver table.Driver, input table.QueryInput) (any, error) {
	page, err := driver.Query(ctx, input)
	if err != nil {
		return nil, err
	}
	var next any
	if page.Next != nil {
		next = map[string]any{"partition": page.Next.Partition, "sort": page.Next.Sort}
	}
	return map[string]any{"items": append([]table.Item{}, page.Items...), "next": next}, nil
}

// DNS runs the DNS scenarios against a driver of the zone.
func DNS(t *testing.T, zone string, driver dns.Driver) {
	t.Helper()
	run(t, "dns", zone, func(t *testing.T, s step) (any, error) {
		ctx, name, kind := t.Context(), arg[string](t, s, "name"), dns.RecordType(arg[string](t, s, "type"))
		switch arg[string](t, s, "op") {
		case "upsert":
			return nil, driver.Upsert(ctx, arg[dns.Record](t, s, "record"))
		case "get":
			record, err := driver.Get(ctx, name, kind)
			if err != nil || record == nil {
				return nil, err
			}
			// Providers may return the values in any order.
			values := slices.Sorted(slices.Values(record.Values))
			return map[string]any{"name": record.Name, "type": record.Type, "values": values, "ttl": record.TTL}, nil
		case "remove":
			return nil, driver.Remove(ctx, name, kind)
		}
		return nil, unknownOp(s)
	})
}
