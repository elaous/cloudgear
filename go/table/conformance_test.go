package table

import (
	"context"
	"fmt"
	"testing"

	"github.com/elaous/cloudgear/go/internal/conformance"
)

type noopDriver struct{}

func (noopDriver) Get(context.Context, Key) (Item, bool, error)           { return nil, false, nil }
func (noopDriver) Put(context.Context, Item, bool) (bool, error)          { return true, nil }
func (noopDriver) Delete(context.Context, Key) error                      { return nil }
func (noopDriver) Query(context.Context, QueryInput) (QueryResult, error) { return QueryResult{}, nil }

func schemaOf(c map[string]any) Schema {
	text := func(key string) string {
		value, _ := c[key].(string)
		return value
	}
	return Schema{
		PartitionKey: text("partitionKey"), PartitionKeyType: KeyType(text("partitionKeyType")),
		SortKey: text("sortKey"), SortKeyType: KeyType(text("sortKeyType")), TTLAttribute: text("ttlAttribute"),
	}
}

func keyOf(value any) Key {
	raw, _ := value.(map[string]any)
	return Key{Partition: raw["partition"], Sort: raw["sort"]}
}

func TestConformance(t *testing.T) {
	cases := conformance.Load(t, "table", "declaration", "envVar", "tableName", "operation")

	for _, c := range cases["declaration"] {
		_, err := New(c["provider"].(string), c["name"].(string), schemaOf(c))
		c.Check(t, fmt.Sprintf("%.60v", c), err)
	}

	for _, c := range cases["envVar"] {
		if got := EnvVarFor(c["in"].(string)); got != c["out"] {
			t.Errorf("EnvVarFor(%q) = %q, want %q", c["in"], got, c["out"])
		}
	}

	for i, c := range cases["tableName"] {
		t.Run(fmt.Sprintf("tableName-%d", i), func(t *testing.T) {
			name := c["name"].(string)
			table, err := New("aws", name, Schema{PartitionKey: "id"})
			if err != nil {
				t.Fatal(err)
			}
			conformance.SetEnv(t, EnvVarFor(name), c["env"])
			got, err := table.Name()
			if c.Check(t, name, err) && got != c["out"] {
				t.Errorf("got %q, want %q", got, c["out"])
			}
		})
	}

	ctx := context.Background()
	for _, c := range cases["operation"] {
		table, err := New("aws", "orders", schemaOf(c["schema"].(map[string]any)), WithDriver(noopDriver{}))
		if err != nil {
			t.Fatal(err)
		}
		label := fmt.Sprintf("%v %.120v", c["op"], c)
		switch c["op"] {
		case "get":
			_, _, err = table.Get(ctx, keyOf(c["key"]))
		case "delete":
			err = table.Delete(ctx, keyOf(c["key"]))
		case "put":
			_, err = table.Put(ctx, c["item"].(map[string]any), false)
		case "query":
			input := QueryInput{Partition: c["partition"]}
			input.SortBeginsWith, _ = c["sortBeginsWith"].(string)
			if limit, ok := c["limit"].(float64); ok {
				input.Limit = int(limit)
			}
			if after, ok := c["startAfter"]; ok {
				key := keyOf(after)
				input.StartAfter = &key
			}
			_, err = table.Query(ctx, input)
		default:
			t.Fatalf("unknown op %v", c["op"])
		}
		c.Check(t, label, err)
	}
}
