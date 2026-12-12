package mail

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/elaous/cloudgear/go/internal/conformance"
)

type recordingDriver struct{ sent []Checked }

func (d *recordingDriver) Send(_ context.Context, message Checked) (string, error) {
	d.sent = append(d.sent, message)
	return "id-1", nil
}

func optionsOf(c conformance.Case) []Option {
	given, _ := c["options"].(map[string]any)
	var options []Option
	if v, ok := given["from"].(string); ok {
		options = append(options, WithFrom(v))
	}
	if v, ok := given["mailFromSubdomain"].(string); ok {
		options = append(options, WithMailFromSubdomain(v))
	}
	if v, ok := given["dmarcPolicy"].(string); ok {
		options = append(options, WithDMARCPolicy(v))
	}
	if v, ok := given["configurationSet"].(string); ok {
		options = append(options, WithConfigurationSet(v))
	}
	return options
}

func providerOf(c conformance.Case) string {
	if p, ok := c["provider"].(string); ok {
		return p
	}
	return "aws"
}

func recipients(value any) []string {
	switch v := value.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, len(v))
		for i, e := range v {
			out[i] = e.(string)
		}
		return out
	}
	return nil
}

func messageOf(raw map[string]any) Message {
	m := Message{To: recipients(raw["to"]), Cc: recipients(raw["cc"]), Bcc: recipients(raw["bcc"]), ReplyTo: recipients(raw["replyTo"])}
	m.From, _ = raw["from"].(string)
	m.Subject, _ = raw["subject"].(string)
	m.Text, _ = raw["text"].(string)
	m.HTML, _ = raw["html"].(string)
	if tags, ok := raw["tags"].(map[string]any); ok {
		m.Tags = map[string]string{}
		for name, value := range tags {
			m.Tags[name] = value.(string)
		}
	}
	return m
}

func listOf(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func shape(c Checked) map[string]any {
	out := map[string]any{
		"from": c.From, "to": listOf(c.To), "cc": listOf(c.Cc), "bcc": listOf(c.Bcc), "replyTo": listOf(c.ReplyTo),
		"subject": c.Subject, "tags": map[string]any{},
	}
	for name, value := range c.Tags {
		out["tags"].(map[string]any)[name] = value
	}
	if c.Text != "" {
		out["text"] = c.Text
	}
	if c.HTML != "" {
		out["html"] = c.HTML
	}
	if c.ConfigurationSet != "" {
		out["configurationSet"] = c.ConfigurationSet
	}
	return out
}

func TestConformance(t *testing.T) {
	cases := conformance.Load(t, "mail", "addressDomain", "mailer", "envVar", "sender", "send")

	for _, c := range cases["addressDomain"] {
		in := c["in"].(string)
		got, err := AddressDomain(in)
		if c.Check(t, in, err) && got != c["out"] {
			t.Errorf("AddressDomain(%.60q) = %q, want %q", in, got, c["out"])
		}
	}

	for _, c := range cases["mailer"] {
		_, err := New(providerOf(c), c["domain"].(string), optionsOf(c)...)
		c.Check(t, fmt.Sprint(c["domain"], c["options"]), err)
	}

	for _, c := range cases["envVar"] {
		if got := EnvVarFor(c["in"].(string)); got != c["out"] {
			t.Errorf("EnvVarFor(%q) = %q, want %q", c["in"], got, c["out"])
		}
	}

	for i, c := range cases["sender"] {
		t.Run(fmt.Sprintf("sender-%d", i), func(t *testing.T) {
			domain := c["domain"].(string)
			mailer, err := New("aws", domain, optionsOf(c)...)
			if err != nil {
				t.Fatal(err)
			}
			conformance.SetEnv(t, EnvVarFor(domain), c["env"])
			if got := mailer.From(); got != c["out"] {
				t.Errorf("got %q, want %q", got, c["out"])
			}
		})
	}

	for i, c := range cases["send"] {
		t.Run(fmt.Sprintf("send-%d", i), func(t *testing.T) {
			domain := c["domain"].(string)
			driver := &recordingDriver{}
			mailer, err := New("aws", domain, append(optionsOf(c), WithDriver(driver))...)
			if err != nil {
				t.Fatal(err)
			}
			conformance.SetEnv(t, EnvVarFor(domain), c["env"])
			id, err := mailer.Send(context.Background(), messageOf(c["message"].(map[string]any)))
			if !c.Check(t, "send", err) {
				if len(driver.sent) != 0 {
					t.Error("a message was sent despite the error")
				}
				return
			}
			if id != "id-1" || len(driver.sent) != 1 {
				t.Fatalf("id %q, %d sent", id, len(driver.sent))
			}
			if want, ok := c["out"].(map[string]any); ok && !reflect.DeepEqual(shape(driver.sent[0]), want) {
				t.Errorf("got %v, want %v", shape(driver.sent[0]), want)
			}
		})
	}
}
