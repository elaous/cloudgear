package mail

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
)

func newMailer(t *testing.T, options ...Option) *Mailer {
	t.Helper()
	t.Setenv("CLOUDGEAR_MAIL_DRIVER", "memory")
	ResetMemory()
	m, err := New("aws", "example.com", options...)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSendUsesTheDefaultSender(t *testing.T) {
	m := newMailer(t)
	id, err := m.Send(context.Background(), Message{To: []string{"a@x.org"}, Subject: "hi", Text: "body", Tags: map[string]string{"k": "v"}})
	if err != nil || id != "memory-1" {
		t.Fatalf("id %q err %v", id, err)
	}
	sent := MemorySent()
	if len(sent) != 1 || sent[0].From != "noreply@example.com" || sent[0].Tags["k"] != "v" {
		t.Fatalf("sent %+v", sent)
	}
}

func TestSenderPrecedence(t *testing.T) {
	m := newMailer(t, WithFrom("team@example.com"))
	if m.From() != "team@example.com" {
		t.Fatal(m.From())
	}
	t.Setenv(EnvVarFor("example.com"), "env@sub.example.com")
	if m.From() != "env@sub.example.com" {
		t.Fatal(m.From())
	}
	t.Setenv(EnvVarFor("example.com"), "env@other.org")
	_, err := m.Send(context.Background(), Message{To: []string{"a@x.org"}, Subject: "s", Text: "t"})
	if err == nil || !strings.Contains(err.Error(), "(from CLOUDGEAR_MAILER_EXAMPLE_COM)") {
		t.Fatal(err)
	}
}

func TestMessagesAreChecked(t *testing.T) {
	m := newMailer(t)
	many := make([]string, MaxRecipients+1)
	for i := range many {
		many[i] = "a@x.org"
	}
	cases := map[string]struct {
		message Message
		want    string
	}{
		"no recipient":  {Message{Subject: "s", Text: "t"}, "at least one recipient"},
		"too many":      {Message{To: many, Subject: "s", Text: "t"}, "at most 50"},
		"bad address":   {Message{To: []string{"nope"}, Subject: "s", Text: "t"}, "Invalid email address"},
		"display name":  {Message{To: []string{"Bob! <b@x.org>"}, Subject: "s", Text: "t"}, "display name is plain words"},
		"other sender":  {Message{To: []string{"a@x.org"}, From: "me@other.org", Subject: "s", Text: "t"}, "not on the domain"},
		"subject lines": {Message{To: []string{"a@x.org"}, Subject: "a\nb", Text: "t"}, "one line"},
		"no body":       {Message{To: []string{"a@x.org"}, Subject: "s"}, "`Text` or an `HTML`"},
		"bad tag":       {Message{To: []string{"a@x.org"}, Subject: "s", Text: "t", Tags: map[string]string{"a b": "v"}}, "Invalid tag"},
		"too big":       {Message{To: []string{"a@x.org"}, Subject: "s", Text: strings.Repeat("x", MaxBodyBytes)}, "over"},
	}
	for name, c := range cases {
		if _, err := m.Send(context.Background(), c.message); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := m.Send(context.Background(), Message{To: []string{"Bob <b@x.org>"}, From: "Team <t@news.example.com>", Subject: "s", HTML: "<p>x</p>"}); err != nil {
		t.Fatal(err)
	}
}

func TestDeclarationsAreChecked(t *testing.T) {
	cases := map[string]struct {
		provider, domain string
		options          []Option
		want             string
	}{
		"provider":  {"gcp", "example.com", nil, "not supported yet"},
		"wildcard":  {"aws", "*.example.com", nil, "wildcard domain"},
		"from":      {"aws", "example.com", []Option{WithFrom("a@other.org")}, "not on the domain"},
		"subdomain": {"aws", "example.com", []Option{WithMailFromSubdomain("Bad.Label")}, "mail-from subdomain"},
		"dmarc":     {"aws", "example.com", []Option{WithDMARCPolicy("allow")}, "DMARC policy"},
		"set":       {"aws", "example.com", []Option{WithConfigurationSet("a b")}, "configuration set"},
	}
	for name, c := range cases {
		if _, err := New(c.provider, c.domain, c.options...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

type fakeSES struct {
	in  *sesv2.SendEmailInput
	out *sesv2.SendEmailOutput
}

func (f *fakeSES) SendEmail(_ context.Context, in *sesv2.SendEmailInput, _ ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error) {
	f.in = in
	return f.out, nil
}

func TestSESRequest(t *testing.T) {
	fake := &fakeSES{out: &sesv2.SendEmailOutput{MessageId: aws.String("id-1")}}
	m, err := New("aws", "example.com", WithDriver(NewSESDriver(fake)), WithConfigurationSet("cs"))
	if err != nil {
		t.Fatal(err)
	}
	id, err := m.Send(context.Background(), Message{To: []string{"a@x.org"}, Cc: []string{"c@x.org"}, ReplyTo: []string{"r@x.org"}, Subject: "s", Text: "t", Tags: map[string]string{"b": "2", "a": "1"}})
	if err != nil || id != "id-1" {
		t.Fatalf("%q %v", id, err)
	}
	in := fake.in
	if *in.FromEmailAddress != "noreply@example.com" || in.Destination.CcAddresses[0] != "c@x.org" || in.Destination.BccAddresses != nil ||
		in.ReplyToAddresses[0] != "r@x.org" || *in.ConfigurationSetName != "cs" || *in.EmailTags[0].Name != "a" || in.Content.Simple.Body.Html != nil {
		t.Fatalf("%+v", in)
	}
	fake.out = &sesv2.SendEmailOutput{}
	if _, err := m.Send(context.Background(), Message{To: []string{"a@x.org"}, Subject: "s", Text: "t"}); err == nil || !strings.Contains(err.Error(), "no message id") {
		t.Fatal(err)
	}
}

func TestSubjectLengthCountsUTF16Units(t *testing.T) {
	m := newMailer(t)
	if _, err := m.Send(context.Background(), Message{To: []string{"a@x.org"}, Subject: strings.Repeat("é", 998), Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Send(context.Background(), Message{To: []string{"a@x.org"}, Subject: strings.Repeat("😀", 500), Text: "t"}); err == nil {
		t.Fatal("1000 UTF-16 units pass")
	}
}
