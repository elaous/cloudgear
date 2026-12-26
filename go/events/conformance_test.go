package events

import (
	"context"
	"fmt"
	"testing"

	"github.com/elaous/cloudgear/go/internal/conformance"
)

type recordingDriver struct{ events []Event }

func (d *recordingDriver) Publish(_ context.Context, event Event) (string, error) {
	d.events = append(d.events, event)
	return "id-1", nil
}

func TestConformance(t *testing.T) {
	cases := conformance.Load(t, "events", "busName", "eventType", "eventSource", "bus", "envVar", "location", "publish")

	check := func(table string, validate func(string) error) {
		for _, c := range cases[table] {
			in := c["in"].(string)
			err := validate(in)
			if c.Check(t, table+" "+in, err) && c["out"] != in {
				t.Errorf("%s %q: out %v is not the name itself", table, in, c["out"])
			}
		}
	}
	check("busName", CheckBusName)
	check("eventType", CheckType)
	check("eventSource", CheckSource)

	publish := func(eventTypeName, source string) error {
		bus, err := New("aws", WithDriver(&recordingDriver{}))
		if err != nil {
			t.Fatal(err)
		}
		_, err = bus.Publish(context.Background(), eventTypeName, nil, WithSource(source))
		return err
	}
	check("eventType", func(value string) error { return publish(value, DefaultSource) })
	check("eventSource", func(value string) error { return publish("t", value) })

	for _, c := range cases["bus"] {
		var options []Option
		if name, ok := c["name"].(string); ok {
			options = append(options, WithName(name))
		}
		_, err := New(c["provider"].(string), options...)
		c.Check(t, "bus", err)
	}

	for _, c := range cases["envVar"] {
		if got := EnvVarFor(c["in"].(string)); got != c["out"] {
			t.Errorf("EnvVarFor(%q) = %q, want %q", c["in"], got, c["out"])
		}
	}

	for i, c := range cases["location"] {
		t.Run(fmt.Sprintf("location-%d", i), func(t *testing.T) {
			var options []Option
			if name, ok := c["name"].(string); ok {
				options = append(options, WithName(name))
			}
			bus, err := New("aws", options...)
			if err != nil {
				t.Fatal(err)
			}
			conformance.SetEnv(t, EnvVarFor(bus.Name()), c["env"])
			if got := bus.Location(); got != c["out"] {
				t.Errorf("got %q, want %q", got, c["out"])
			}
		})
	}

	for _, c := range cases["publish"] {
		driver := &recordingDriver{}
		bus, err := New("aws", WithDriver(driver))
		if err != nil {
			t.Fatal(err)
		}
		var options []PublishOption
		if source, ok := c["source"].(string); ok {
			options = append(options, WithSource(source))
		}
		typeName := c["type"].(string)
		id, err := bus.Publish(context.Background(), typeName, c["detail"], options...)
		if !c.Check(t, typeName, err) {
			if len(driver.events) != 0 {
				t.Errorf("%s: an event was sent despite the error", typeName)
			}
			continue
		}
		if id != "id-1" || len(driver.events) != 1 {
			t.Errorf("%s: id %q, %d events", typeName, id, len(driver.events))
			continue
		}
		event := driver.events[0]
		if event.Bus != "default" {
			t.Errorf("%s: bus %q", typeName, event.Bus)
		}
		if want, ok := c["out"].(map[string]any); ok {
			if event.Source != want["source"] || event.Type != want["type"] || event.Detail != want["detail"] {
				t.Errorf("%s: got %q %q %q, want %v", typeName, event.Source, event.Type, event.Detail, want)
			}
		}
	}
}
