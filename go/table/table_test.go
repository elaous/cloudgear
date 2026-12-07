package table

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func orders(t *testing.T, schema Schema, options ...Option) *Table {
	t.Helper()
	t.Setenv("CLOUDGEAR_TABLE_DRIVER", "memory")
	t.Setenv("CLOUDGEAR_TABLE_ORDERS", "orders-prod")
	t.Cleanup(ResetMemory)
	table, err := New("aws", "orders", schema, options...)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

var withSort = Schema{PartitionKey: "customer", SortKey: "id"}

func TestNewRefusesWhatCannotWork(t *testing.T) {
	cases := map[string]struct {
		provider, name string
		schema         Schema
		want           string
	}{
		"provider":     {"gcp", "t", Schema{PartitionKey: "id"}, `Table provider "gcp" is not supported yet`},
		"name":         {"aws", "1bad", Schema{PartitionKey: "id"}, `Invalid table name "1bad"`},
		"partition":    {"aws", "t", Schema{PartitionKey: "has space"}, `Invalid partition key "has space"`},
		"same keys":    {"aws", "t", Schema{PartitionKey: "id", SortKey: "id"}, `The sort key "id" is the partition key`},
		"sort type":    {"aws", "t", Schema{PartitionKey: "id", SortKeyType: Number}, "SortKeyType needs a SortKey"},
		"unknown type": {"aws", "t", Schema{PartitionKey: "id", PartitionKeyType: "date"}, `Unsupported key type "date"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := New(c.provider, c.name, c.schema); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestNameComesFromTheEnvironment(t *testing.T) {
	if got := EnvVarFor("my-orders"); got != "CLOUDGEAR_TABLE_MY_ORDERS" {
		t.Fatal(got)
	}
	table, _ := New("aws", "orders", withSort)
	if _, err := table.Name(); err == nil || !strings.Contains(err.Error(), "CLOUDGEAR_TABLE_ORDERS is not set") {
		t.Fatalf("got %v", err)
	}
	t.Setenv("CLOUDGEAR_TABLE_ORDERS", "orders-prod")
	if name, err := table.Name(); err != nil || name != "orders-prod" {
		t.Fatalf("got %q %v", name, err)
	}
}

func TestPutGetDelete(t *testing.T) {
	ctx, table := context.Background(), orders(t, withSort)
	key := Key{Partition: "ann", Sort: "1"}
	if _, found, _ := table.Get(ctx, key); found {
		t.Fatal("found an item in an empty table")
	}
	if _, err := table.Put(ctx, Item{"customer": "ann", "id": "1", "total": 5}, false); err != nil {
		t.Fatal(err)
	}
	item, found, err := table.Get(ctx, key)
	if err != nil || !found || item["total"] != 5 {
		t.Fatalf("got %v %v %v", item, found, err)
	}
	if err := table.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := table.Get(ctx, key); found {
		t.Fatal("the item was not deleted")
	}
}

func TestIfNotExistsKeepsTheFirstItem(t *testing.T) {
	ctx, table := context.Background(), orders(t, withSort)
	first, _ := table.Put(ctx, Item{"customer": "ann", "id": "1", "v": 1}, true)
	second, _ := table.Put(ctx, Item{"customer": "ann", "id": "1", "v": 2}, true)
	if !first || second {
		t.Fatalf("first %v, second %v", first, second)
	}
	if item, _, _ := table.Get(ctx, Key{Partition: "ann", Sort: "1"}); item["v"] != 1 {
		t.Fatalf("got %v", item)
	}
}

func ids(result QueryResult) []any {
	var out []any
	for _, item := range result.Items {
		out = append(out, item["id"])
	}
	return out
}

func TestQueryOrdersFiltersAndPages(t *testing.T) {
	ctx, table := context.Background(), orders(t, withSort)
	for _, id := range []string{"a1", "a2", "b1", "a3"} {
		table.Put(ctx, Item{"customer": "ann", "id": id}, false)
	}
	table.Put(ctx, Item{"customer": "bob", "id": "a1"}, false)
	check := func(input QueryInput, want ...any) QueryResult {
		t.Helper()
		result, err := table.Query(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		got := ids(result)
		if len(got) != len(want) {
			t.Fatalf("%+v: got %v, want %v", input, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%+v: got %v, want %v", input, got, want)
			}
		}
		return result
	}
	check(QueryInput{Partition: "ann"}, "a1", "a2", "a3", "b1")
	check(QueryInput{Partition: "ann", SortBeginsWith: "a"}, "a1", "a2", "a3")
	check(QueryInput{Partition: "ann", Descending: true, Limit: 2}, "b1", "a3")
	first := check(QueryInput{Partition: "ann", Limit: 3}, "a1", "a2", "a3")
	if first.Next == nil || first.Next.Sort != "a3" {
		t.Fatalf("next %+v", first.Next)
	}
	check(QueryInput{Partition: "ann", Limit: 3, StartAfter: first.Next}, "b1")
}

func TestAFullLastPageStillHasACursor(t *testing.T) {
	ctx, table := context.Background(), orders(t, withSort)
	table.Put(ctx, Item{"customer": "ann", "id": "a"}, false)
	table.Put(ctx, Item{"customer": "ann", "id": "b"}, false)
	page, _ := table.Query(ctx, QueryInput{Partition: "ann", Limit: 2})
	if page.Next == nil || page.Next.Sort != "b" {
		t.Fatalf("next %+v", page.Next)
	}
	after, _ := table.Query(ctx, QueryInput{Partition: "ann", Limit: 2, StartAfter: page.Next})
	if len(after.Items) != 0 {
		t.Fatalf("got %v", after.Items)
	}
}

func TestSortKeysOrderByUTF8Bytes(t *testing.T) {
	ctx, table := context.Background(), orders(t, withSort)
	for _, id := range []string{"\U0001F600", "～"} {
		table.Put(ctx, Item{"customer": "ann", "id": id}, false)
	}
	result, _ := table.Query(ctx, QueryInput{Partition: "ann"})
	if got := ids(result); got[0] != "～" {
		t.Fatalf("got %v", got)
	}
}

func TestInputsAreCheckedBeforeTheDriver(t *testing.T) {
	ctx, table := context.Background(), orders(t, withSort)
	checks := map[string]func() error{
		"partition key of table \"orders\" must be a non-empty string": func() error { _, _, err := table.Get(ctx, Key{Partition: "", Sort: "1"}); return err },
		"The sort key": func() error { _, _, err := table.Get(ctx, Key{Partition: "ann"}); return err },
		"another partition": func() error {
			_, err := table.Query(ctx, QueryInput{Partition: "ann", StartAfter: &Key{Partition: "bob", Sort: "x"}})
			return err
		},
		"Invalid limit -1": func() error { _, err := table.Query(ctx, QueryInput{Partition: "ann", Limit: -1}); return err },
		"at most": func() error {
			_, err := table.Put(ctx, Item{"customer": "a", "id": "1", "blob": make([]byte, MaxItemBytes)}, false)
			return err
		},
	}
	for want, run := range checks {
		if err := run(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	numeric, _ := New("aws", "orders", Schema{PartitionKey: "n", PartitionKeyType: Number, SortKey: "s", SortKeyType: Number}, WithDriver(newMemoryDriver(DriverOptions{TableName: "x"})))
	if _, err := numeric.Query(ctx, QueryInput{Partition: 1, SortBeginsWith: "a"}); err == nil || !strings.Contains(err.Error(), "needs a string or binary sort key") {
		t.Errorf("got %v", err)
	}
	if _, _, err := numeric.Get(ctx, Key{Partition: "x", Sort: 1}); err == nil || !strings.Contains(err.Error(), "finite number") {
		t.Errorf("got %v", err)
	}
}

type fakeDynamo struct {
	puts    []*dynamodb.PutItemInput
	gets    []*dynamodb.GetItemInput
	deletes []*dynamodb.DeleteItemInput
	queries []*dynamodb.QueryInput
	putErr  error
	query   dynamodb.QueryOutput
	item    map[string]types.AttributeValue
}

func (f *fakeDynamo) GetItem(_ context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	f.gets = append(f.gets, in)
	return &dynamodb.GetItemOutput{Item: f.item}, nil
}

func (f *fakeDynamo) PutItem(_ context.Context, in *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	f.puts = append(f.puts, in)
	return &dynamodb.PutItemOutput{}, f.putErr
}

func (f *fakeDynamo) DeleteItem(_ context.Context, in *dynamodb.DeleteItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	f.deletes = append(f.deletes, in)
	return &dynamodb.DeleteItemOutput{}, nil
}

func (f *fakeDynamo) Query(_ context.Context, in *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	f.queries = append(f.queries, in)
	return &f.query, nil
}

func TestDynamoDBDriver(t *testing.T) {
	ctx := context.Background()
	fake := &fakeDynamo{item: map[string]types.AttributeValue{"customer": &types.AttributeValueMemberS{Value: "ann"}, "id": &types.AttributeValueMemberS{Value: "1"}}}
	driver := NewDynamoDBDriver(fake, DriverOptions{TableName: "t", Schema: withSort})

	item, found, err := driver.Get(ctx, Key{Partition: "ann", Sort: "1"})
	if err != nil || !found || item["id"] != "1" || !*fake.gets[0].ConsistentRead {
		t.Fatalf("get: %v %v %v", item, found, err)
	}

	if _, err := driver.Put(ctx, Item{"customer": "ann", "id": "1"}, true); err != nil {
		t.Fatal(err)
	}
	if got := *fake.puts[0].ConditionExpression; got != "attribute_not_exists(#pk)" || fake.puts[0].ExpressionAttributeNames["#pk"] != "customer" {
		t.Fatalf("condition %q %v", got, fake.puts[0].ExpressionAttributeNames)
	}

	fake.putErr = &types.ConditionalCheckFailedException{}
	if ok, err := driver.Put(ctx, Item{"customer": "ann", "id": "1"}, true); ok || err != nil {
		t.Fatalf("a taken key is false, got %v %v", ok, err)
	}
	if _, err := driver.Put(ctx, Item{"customer": "ann", "id": "1"}, false); err == nil {
		t.Fatal("a failed condition without ifNotExists is an error")
	}
	fake.putErr = errors.New("throttled")
	if _, err := driver.Put(ctx, Item{"customer": "ann", "id": "1"}, true); err == nil {
		t.Fatal("other errors are raised")
	}

	fake.query = dynamodb.QueryOutput{
		Items:            []map[string]types.AttributeValue{fake.item},
		LastEvaluatedKey: fake.item,
	}
	result, err := driver.Query(ctx, QueryInput{Partition: "ann", SortBeginsWith: "a", Limit: 1, Descending: true, StartAfter: &Key{Partition: "ann", Sort: "z"}})
	if err != nil || len(result.Items) != 1 || result.Next == nil || result.Next.Sort != "1" {
		t.Fatalf("query: %+v %v", result, err)
	}
	q := fake.queries[0]
	if *q.KeyConditionExpression != "#pk = :pk AND begins_with(#sk, :prefix)" || *q.ScanIndexForward || *q.Limit != 1 || !*q.ConsistentRead || len(q.ExclusiveStartKey) != 2 {
		t.Fatalf("query input %+v", q)
	}

	if err := driver.Delete(ctx, Key{Partition: "ann", Sort: "1"}); err != nil || len(fake.deletes[0].Key) != 2 {
		t.Fatalf("delete %v", err)
	}
}

func TestConcurrentFirstUse(t *testing.T) {
	ctx, table := context.Background(), orders(t, withSort)
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			table.Put(ctx, Item{"customer": "ann", "id": "1"}, false)
			table.Get(ctx, Key{Partition: "ann", Sort: "1"})
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
}

func TestStoredItemsAreCopiesAndResetClearsOpenTables(t *testing.T) {
	ctx, table := context.Background(), orders(t, withSort)
	tags := []any{"x"}
	table.Put(ctx, Item{"customer": "ann", "id": "1", "tags": tags}, false)
	tags[0] = "y"
	item, _, _ := table.Get(ctx, Key{Partition: "ann", Sort: "1"})
	if item["tags"].([]any)[0] != "x" {
		t.Fatalf("the stored item changed: %v", item)
	}
	item["tags"].([]any)[0] = "z"
	again, _, _ := table.Get(ctx, Key{Partition: "ann", Sort: "1"})
	if again["tags"].([]any)[0] != "x" {
		t.Fatalf("a returned item changed the store: %v", again)
	}
	ResetMemory()
	if _, found, _ := table.Get(ctx, Key{Partition: "ann", Sort: "1"}); found {
		t.Fatal("an open table kept its items after ResetMemory")
	}
}

func TestSizeCountsTypedSlicesAndNamedKeys(t *testing.T) {
	ctx, table := context.Background(), orders(t, withSort)
	big := make([]string, 1000)
	for i := range big {
		big[i] = strings.Repeat("x", 1000)
	}
	if _, err := table.Put(ctx, Item{"customer": "a", "id": "1", "rows": big}, false); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("got %v", err)
	}
	type id string
	if _, err := table.Put(ctx, Item{"customer": id("a"), "id": id("1")}, false); err != nil {
		t.Fatalf("a named string type is a string key: %v", err)
	}
}

func TestTTLAttributeValidation(t *testing.T) {
	if _, err := New("aws", "events", Schema{PartitionKey: "id", SortKey: "at", TTLAttribute: "expires"}); err != nil {
		t.Fatal(err)
	}
	if _, err := New("aws", "events", Schema{PartitionKey: "id", TTLAttribute: "id"}); err == nil || err.Error() != `The ttl attribute "id" is a key` {
		t.Fatal(err)
	}
	if _, err := New("aws", "events", Schema{PartitionKey: "id", SortKey: "at", TTLAttribute: "at"}); err == nil || err.Error() != `The ttl attribute "at" is a key` {
		t.Fatal(err)
	}
	if _, err := New("aws", "events", Schema{PartitionKey: "id", TTLAttribute: "a b"}); err == nil || !strings.Contains(err.Error(), `Invalid ttl attribute "a b"`) {
		t.Fatal(err)
	}
}
