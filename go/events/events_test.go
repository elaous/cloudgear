package events

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
)

func memoryBus(t *testing.T, options ...Option) *Bus {
	t.Helper()
	t.Setenv("CLOUDGEAR_EVENTS_DRIVER", "memory")
	ResetMemory()
	b, err := New("aws", options...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPublishRecordsTheEvent(t *testing.T) {
	b := memoryBus(t, WithName("orders"))
	t.Setenv("CLOUDGEAR_EVENTBUS_ORDERS", "app-orders")
	id, err := b.Publish(context.Background(), "order.created", map[string]int{"n": 1})
	if err != nil || id != "memory-1" {
		t.Fatalf("%q %v", id, err)
	}
	got := MemoryPublished()[0]
	if got.Bus != "app-orders" || got.Source != "cloudgear" || got.Type != "order.created" || got.Detail != `{"n":1}` {
		t.Fatalf("%+v", got)
	}
	if _, err := b.Publish(context.Background(), "x", nil, WithSource("shop")); err != nil || MemoryPublished()[1].Source != "shop" || MemoryPublished()[1].Detail != "null" {
		t.Fatal(err, MemoryPublished())
	}
}

func TestDefaultBusLocation(t *testing.T) {
	if got := memoryBus(t).Location(); got != "default" {
		t.Fatal(got)
	}
}

func TestChecks(t *testing.T) {
	b := memoryBus(t)
	cases := map[string]error{}
	_, cases["type"] = b.Publish(context.Background(), "bad!", nil)
	_, cases["source"] = b.Publish(context.Background(), "t", nil, WithSource("aws.s3"))
	_, cases["json"] = b.Publish(context.Background(), "t", func() {})
	_, cases["size"] = b.Publish(context.Background(), "t", strings.Repeat("x", 250_000))
	want := map[string]string{"type": "Invalid event type", "source": "reserved", "json": "not JSON", "size": "over 250000"}
	for name, err := range cases {
		if err == nil || !strings.Contains(err.Error(), want[name]) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := New("aws", WithName("default")); err == nil || !strings.Contains(err.Error(), "omit the name") {
		t.Fatal(err)
	}
	if _, err := New("aws", WithName("a b")); err == nil || !strings.Contains(err.Error(), "Invalid bus name") {
		t.Fatal(err)
	}
	if _, err := New("gcp"); err == nil {
		t.Fatal("provider")
	}
}

type fakeBridge struct {
	in  *eventbridge.PutEventsInput
	out *eventbridge.PutEventsOutput
}

func (f *fakeBridge) PutEvents(_ context.Context, in *eventbridge.PutEventsInput, _ ...func(*eventbridge.Options)) (*eventbridge.PutEventsOutput, error) {
	f.in = in
	return f.out, nil
}

func TestEventBridgeRequest(t *testing.T) {
	fake := &fakeBridge{out: &eventbridge.PutEventsOutput{Entries: []types.PutEventsResultEntry{{EventId: aws.String("e-1")}}}}
	b, _ := New("aws", WithDriver(NewEventBridgeDriver(fake)))
	id, err := b.Publish(context.Background(), "t", []int{1})
	entry := fake.in.Entries[0]
	if err != nil || id != "e-1" || *entry.EventBusName != "default" || *entry.DetailType != "t" || *entry.Detail != "[1]" {
		t.Fatalf("%q %v %+v", id, err, entry)
	}
	fake.out = &eventbridge.PutEventsOutput{FailedEntryCount: 1, Entries: []types.PutEventsResultEntry{{ErrorMessage: aws.String("denied")}}}
	if _, err := b.Publish(context.Background(), "t", nil); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatal(err)
	}
}

func TestDetailIsNotHTMLEscaped(t *testing.T) {
	b := memoryBus(t)
	if _, err := b.Publish(context.Background(), "t", map[string]string{"q": "a<b&c>d"}); err != nil {
		t.Fatal(err)
	}
	if got := MemoryPublished()[0].Detail; got != `{"q":"a<b&c>d"}` {
		t.Fatal(got)
	}
	if _, err := b.Publish(context.Background(), "t", strings.Repeat("&", 100_000)); err != nil {
		t.Fatal(err)
	}
}
