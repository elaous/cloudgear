// Package mail sends email from a domain that cloudgear verified.
// On aws it sends through SES; the default sender is in CLOUDGEAR_MAILER_<DOMAIN>.
package mail

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"unicode/utf16"
)

const (
	// MaxRecipients is the most recipients one message goes to.
	MaxRecipients = 50
	// MaxBodyBytes is the most the subject, text and html hold together.
	MaxBodyBytes = 10_000_000
	maxTags      = 50
)

// Message is what Send takes. At least one of Text and HTML is needed; an empty string counts as unset.
type Message struct {
	To      []string
	Cc      []string
	Bcc     []string
	ReplyTo []string
	// From defaults to the mailer's sender.
	From    string
	Subject string
	Text    string
	HTML    string
	Tags    map[string]string
}

// Checked is a message ready to send: addresses and text are already checked.
type Checked struct {
	From             string
	To               []string
	Cc               []string
	Bcc              []string
	ReplyTo          []string
	Subject          string
	Text             string
	HTML             string
	Tags             map[string]string
	ConfigurationSet string
}

// Driver is the provider behind a Mailer.
type Driver interface {
	// Send returns the provider's message id.
	Send(ctx context.Context, message Checked) (string, error)
}

// DriverOptions say how a driver reaches its provider.
type DriverOptions struct {
	Region string
}

// DriverFactory makes the driver of a provider.
type DriverFactory func(ctx context.Context, options DriverOptions) (Driver, error)

var (
	factoriesMu sync.RWMutex
	factories   = map[string]DriverFactory{"aws": newSESDriver}
)

// Register sets the driver factory of a provider.
func Register(provider string, factory DriverFactory) {
	factoriesMu.Lock()
	defer factoriesMu.Unlock()
	factories[provider] = factory
}

func factoryOf(provider string) (DriverFactory, bool) {
	factoriesMu.RLock()
	defer factoriesMu.RUnlock()
	factory, ok := factories[provider]
	return factory, ok
}

// Option changes a Mailer.
type Option func(*Mailer)

// WithFrom sets the default sender, an address on the domain.
func WithFrom(from string) Option { return func(m *Mailer) { m.from = from } }

// WithRegion sets the region of the provider's client.
func WithRegion(region string) Option { return func(m *Mailer) { m.region = region } }

// WithMailFromSubdomain sets the subdomain used as the envelope sender.
func WithMailFromSubdomain(label string) Option {
	return func(m *Mailer) { m.mailFromSubdomain = label }
}

// WithDMARCPolicy sets the DMARC policy: none, quarantine or reject.
func WithDMARCPolicy(policy string) Option { return func(m *Mailer) { m.dmarcPolicy = policy } }

// WithConfigurationSet sends every message through the provider configuration set.
func WithConfigurationSet(name string) Option { return func(m *Mailer) { m.configurationSet = name } }

// WithDriver uses the given driver instead of the provider's.
func WithDriver(driver Driver) Option { return func(m *Mailer) { m.driver = driver } }

// Mailer sends mail from a domain; it does nothing until it is used.
type Mailer struct {
	provider          string
	domain            string
	from              string
	region            string
	mailFromSubdomain string
	dmarcPolicy       string
	configurationSet  string
	mu                sync.Mutex
	driver            Driver
}

const atom = "[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+"

var (
	address          = regexp.MustCompile(`^(` + atom + `(?:\.` + atom + `)*)@((?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+(?:[A-Za-z]{2,63}|xn--[A-Za-z0-9-]{1,59}))$`)
	named            = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .'_-]{0,77} <([^<>\s]+)>$`)
	tag              = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	configurationSet = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	subdomainLabel   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	nonAlphanumeric  = regexp.MustCompile(`[^A-Z0-9]`)
	lineBreak        = regexp.MustCompile(`[\r\n]`)
)

var dmarcPolicies = []string{"none", "quarantine", "reject"}

// AddressDomain is the lower-cased domain of "address" or "Name <address>".
func AddressDomain(value string) (string, error) {
	bare := value
	if m := named.FindStringSubmatch(value); m != nil {
		bare = m[1]
	}
	m := address.FindStringSubmatch(bare)
	if len(bare) > 254 || m == nil || len(m[1]) > 64 {
		hint := ""
		if strings.Contains(value, "<") && named.FindStringSubmatch(value) == nil {
			hint = ": a display name is plain words, letters, digits, spaces and . _ ' -"
		}
		return "", fmt.Errorf("Invalid email address %q%s", value, hint)
	}
	return strings.ToLower(m[2]), nil
}

// New checks the declaration the way the TypeScript Mailer does.
func New(provider, domain string, options ...Option) (*Mailer, error) {
	if _, ok := factoryOf(provider); !ok {
		return nil, fmt.Errorf("Mail provider %q is not supported yet (supported: aws)", provider)
	}
	if strings.HasPrefix(domain, "*.") {
		return nil, fmt.Errorf("A wildcard domain cannot send mail; use %q", domain[2:])
	}
	m := &Mailer{provider: provider, domain: domain}
	for _, option := range options {
		option(m)
	}
	if m.from != "" {
		onDomain, err := m.onDomain(m.from)
		if err != nil {
			return nil, err
		}
		if !onDomain {
			return nil, fmt.Errorf("The sender %q is not on the domain %s", m.from, domain)
		}
	}
	if m.mailFromSubdomain != "" && !subdomainLabel.MatchString(m.mailFromSubdomain) {
		return nil, fmt.Errorf(`Invalid mail-from subdomain %q: use one label of lower case letters, digits and "-"`, m.mailFromSubdomain)
	}
	if m.dmarcPolicy != "" && !contains(dmarcPolicies, m.dmarcPolicy) {
		return nil, fmt.Errorf("Invalid DMARC policy %q: use %s", m.dmarcPolicy, strings.Join(dmarcPolicies, ", "))
	}
	if m.configurationSet != "" && !configurationSet.MatchString(m.configurationSet) {
		return nil, fmt.Errorf(`Invalid configuration set %q: use letters, digits, "_" and "-", up to 64`, m.configurationSet)
	}
	return m, nil
}

func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

// EnvVarFor is the variable that holds the default sender of a domain.
func EnvVarFor(domain string) string {
	return "CLOUDGEAR_MAILER_" + nonAlphanumeric.ReplaceAllString(strings.ToUpper(domain), "_")
}

// From is the sender used when a message names none.
func (m *Mailer) From() string {
	if value := os.Getenv(EnvVarFor(m.domain)); value != "" {
		return value
	}
	if m.from != "" {
		return m.from
	}
	return "noreply@" + m.domain
}

func (m *Mailer) onDomain(value string) (bool, error) {
	domain, err := AddressDomain(value)
	if err != nil {
		return false, err
	}
	return domain == m.domain || strings.HasSuffix(domain, "."+m.domain), nil
}

func (m *Mailer) check(in Message) (Checked, error) {
	if len(in.To) == 0 {
		return Checked{}, errors.New("A message needs at least one recipient in `To`")
	}
	if len(in.To)+len(in.Cc)+len(in.Bcc) > MaxRecipients {
		return Checked{}, fmt.Errorf("A message goes to at most %d recipients", MaxRecipients)
	}
	for _, list := range [][]string{in.To, in.Cc, in.Bcc, in.ReplyTo} {
		for _, value := range list {
			if _, err := AddressDomain(value); err != nil {
				return Checked{}, err
			}
		}
	}
	from := in.From
	fromEnvironment := false
	if from == "" {
		from = m.From()
		fromEnvironment = os.Getenv(EnvVarFor(m.domain)) != ""
	}
	onDomain, err := m.onDomain(from)
	if err != nil {
		return Checked{}, err
	}
	if !onDomain {
		source := ""
		if fromEnvironment {
			source = " (from " + EnvVarFor(m.domain) + ")"
		}
		return Checked{}, fmt.Errorf("The sender %q%s is not on the domain %s, which is the one that is verified", from, source, m.domain)
	}
	if in.Subject == "" || len(utf16.Encode([]rune(in.Subject))) > 998 || lineBreak.MatchString(in.Subject) {
		return Checked{}, errors.New("The subject must be one line of 1 to 998 characters")
	}
	if in.Text == "" && in.HTML == "" {
		return Checked{}, errors.New("A message needs a `Text` or an `HTML` body")
	}
	if len(in.Subject)+len(in.Text)+len(in.HTML) > MaxBodyBytes {
		return Checked{}, fmt.Errorf("The message is over %d bytes", MaxBodyBytes)
	}
	if len(in.Tags) > maxTags {
		return Checked{}, fmt.Errorf("A message has at most %d tags", maxTags)
	}
	tags := make(map[string]string, len(in.Tags))
	for name, value := range in.Tags {
		if !tag.MatchString(name) || !tag.MatchString(value) {
			return Checked{}, fmt.Errorf(`Invalid tag %q: names and values use letters, digits, "_" and "-" (1 to 256 characters)`, name)
		}
		tags[name] = value
	}
	return Checked{
		From: from, To: append([]string{}, in.To...), Cc: append([]string{}, in.Cc...), Bcc: append([]string{}, in.Bcc...),
		ReplyTo: append([]string{}, in.ReplyTo...), Subject: in.Subject, Text: in.Text, HTML: in.HTML, Tags: tags,
		ConfigurationSet: m.configurationSet,
	}, nil
}

// Send checks the message and returns the provider's message id.
func (m *Mailer) Send(ctx context.Context, message Message) (string, error) {
	checked, err := m.check(message)
	if err != nil {
		return "", err
	}
	driver, err := m.open(ctx)
	if err != nil {
		return "", err
	}
	return driver.Send(ctx, checked)
}

func (m *Mailer) open(ctx context.Context) (Driver, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.driver != nil {
		return m.driver, nil
	}
	var (
		driver Driver
		err    error
	)
	if os.Getenv("CLOUDGEAR_MAIL_DRIVER") == "memory" {
		driver = NewMemoryDriver()
	} else {
		factory, _ := factoryOf(m.provider)
		driver, err = factory(ctx, DriverOptions{Region: m.region})
	}
	if err != nil {
		return nil, err
	}
	m.driver = driver
	return driver, nil
}
