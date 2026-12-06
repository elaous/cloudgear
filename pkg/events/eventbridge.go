package events

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
)

// EventBridgeAPI is the part of the EventBridge client the driver uses.
type EventBridgeAPI interface {
	PutEvents(ctx context.Context, in *eventbridge.PutEventsInput, opts ...func(*eventbridge.Options)) (*eventbridge.PutEventsOutput, error)
}

type eventBridgeDriver struct{ client EventBridgeAPI }

// NewEventBridgeDriver publishes through the given client.
func NewEventBridgeDriver(client EventBridgeAPI) Driver { return &eventBridgeDriver{client: client} }

func newEventBridgeDriver(ctx context.Context, options DriverOptions) (Driver, error) {
	var loaders []func(*config.LoadOptions) error
	if options.Region != "" {
		loaders = append(loaders, config.WithRegion(options.Region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, loaders...)
	if err != nil {
		return nil, err
	}
	return NewEventBridgeDriver(eventbridge.NewFromConfig(cfg)), nil
}

func (d *eventBridgeDriver) Publish(ctx context.Context, event Event) (string, error) {
	out, err := d.client.PutEvents(ctx, &eventbridge.PutEventsInput{Entries: []types.PutEventsRequestEntry{{
		EventBusName: aws.String(event.Bus), Source: aws.String(event.Source), DetailType: aws.String(event.Type), Detail: aws.String(event.Detail),
	}}})
	if err != nil {
		return "", err
	}
	var entry types.PutEventsResultEntry
	if len(out.Entries) > 0 {
		entry = out.Entries[0]
	}
	if out.FailedEntryCount > 0 || entry.EventId == nil {
		reason := "no event id returned"
		if entry.ErrorMessage != nil {
			reason = *entry.ErrorMessage
		}
		return "", fmt.Errorf("EventBridge rejected the event %s: %s", event.Type, reason)
	}
	return *entry.EventId, nil
}
