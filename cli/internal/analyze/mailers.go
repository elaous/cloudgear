package analyze

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// Mailer is a declared Mailer: mail sent from a domain verified through the records of its DNS zone.
type Mailer struct {
	Provider string
	Domain   string
	DNS      Dns
	// From is the default sender, an address on the domain.
	From              string
	Region            string
	MailFromSubdomain string
	DmarcPolicy       string
	ConfigurationSet  string
	File              string
	Line              int
}

var (
	mailAtom      = `[A-Za-z0-9!#$%&'*+/=?^_` + "`" + `{|}~-]+`
	mailAddress   = regexp.MustCompile(`^(` + mailAtom + `(?:\.` + mailAtom + `)*)@((?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+(?:[A-Za-z]{2,63}|xn--[A-Za-z0-9-]{1,59}))$`)
	mailNamed     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .'_-]{0,77} <([^<>\s]+)>$`)
	mailSubdomain = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	mailConfigSet = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	mailerOptions = []string{"from", "region", "mailFromSubdomain", "dmarcPolicy", "configurationSet", "driver"}
	dmarcPolicies = []string{"none", "quarantine", "reject"}
)

// mailAddressDomain is addressDomain in ts/packages/mail: the domain of an address or of "Name <address>".
func mailAddressDomain(address string) (string, error) {
	bare := address
	if m := mailNamed.FindStringSubmatch(address); m != nil {
		bare = m[1]
	}
	m := mailAddress.FindStringSubmatch(bare)
	if len(bare) > 254 || m == nil || len(m[1]) > 64 {
		hint := ""
		if strings.Contains(address, "<") && !mailNamed.MatchString(address) {
			hint = ": a display name is plain words, letters, digits, spaces and . _ ' -"
		}
		return "", fmt.Errorf(`Invalid email address "%s"%s`, address, hint)
	}
	return strings.ToLower(m[2]), nil
}

func onDomain(address, domain string) (bool, error) {
	d, err := mailAddressDomain(address)
	if err != nil {
		return false, err
	}
	return d == domain || strings.HasSuffix(d, "."+domain), nil
}

// MailerDecl is a Mailer declaration as written.
type MailerDecl struct {
	At                                                             string
	Provider                                                       string
	DNS                                                            Dns
	From, Region, MailFromSubdomain, DmarcPolicy, ConfigurationSet OptionalString
	File                                                           string
	Line                                                           int
}

// OptionalString is a string option and whether it was given.
type OptionalString struct {
	Value string
	Set   bool
}

func (d *MailerDecl) validate(model *Model) (*Mailer, error) {
	at := d.At
	if d.Provider != "aws" {
		return nil, fmt.Errorf(`%s: Mailer provider must be "aws"`, at)
	}
	if isWildcardDomain(d.DNS.Domain) {
		return nil, fmt.Errorf(`%s: a wildcard domain cannot send mail; use "%s"`, at, d.DNS.Domain[2:])
	}
	mailer := &Mailer{Provider: d.Provider, Domain: d.DNS.Domain, DNS: d.DNS, File: d.File, Line: d.Line}
	if d.From.Set {
		ok, err := onDomain(d.From.Value, d.DNS.Domain)
		if err != nil {
			return nil, fmt.Errorf("%s: %s", at, err.Error())
		}
		if !ok {
			return nil, fmt.Errorf(`%s: the sender "%s" is not on the domain %s`, at, d.From.Value, d.DNS.Domain)
		}
		mailer.From = d.From.Value
	} else {
		mailer.From = "noreply@" + d.DNS.Domain
	}
	if d.Region.Set {
		if !awsRegion.MatchString(d.Region.Value) {
			return nil, fmt.Errorf(`%s: Mailer: "%s" is not an AWS region such as "eu-west-1"`, at, d.Region.Value)
		}
		mailer.Region = d.Region.Value
	}
	if d.MailFromSubdomain.Set {
		if !mailSubdomain.MatchString(d.MailFromSubdomain.Value) {
			return nil, fmt.Errorf(`%s: Invalid mail-from subdomain "%s": use one label of lower case letters, digits and "-"`, at, d.MailFromSubdomain.Value)
		}
		mailer.MailFromSubdomain = d.MailFromSubdomain.Value
	}
	if d.DmarcPolicy.Set {
		if !contains2(dmarcPolicies, d.DmarcPolicy.Value) {
			return nil, fmt.Errorf(`%s: Invalid DMARC policy "%s": use %s`, at, d.DmarcPolicy.Value, strings.Join(dmarcPolicies, ", "))
		}
		mailer.DmarcPolicy = d.DmarcPolicy.Value
	}
	if d.ConfigurationSet.Set {
		if !mailConfigSet.MatchString(d.ConfigurationSet.Value) {
			return nil, fmt.Errorf(`%s: Invalid configuration set "%s": use letters, digits, "_" and "-", up to 64`, at, d.ConfigurationSet.Value)
		}
		mailer.ConfigurationSet = d.ConfigurationSet.Value
	}
	for _, earlier := range model.Mailers {
		if earlier.Domain == mailer.Domain {
			return nil, fmt.Errorf(`%s: a Mailer for "%s" is already declared at %s:%d; declare each domain once and import it`, at, mailer.Domain, earlier.File, earlier.Line)
		}
	}
	return mailer, nil
}

// readMailerDecl reads one `new Mailer(...)`, which must be assigned to a variable so its sends can be traced.
func (a *Analyzer) readMailerDecl(expr *tsfront.Node, at string) (*MailerDecl, error) {
	decl := expr.Parent
	if decl == nil || decl.Type != "variable_declarator" || decl.ChildByField("value") != expr {
		return nil, fmt.Errorf("%s: assign new Mailer(...) to a variable so the functions that use it can be traced", at)
	}
	args := arguments(expr)
	arg := func(i int) *tsfront.Node {
		if i < len(args) {
			return args[i]
		}
		return nil
	}
	provider, err := stringLiteral(arg(0), at+": Mailer provider")
	if err != nil {
		return nil, err
	}
	dnsExpr, err := a.initializerOf(a.bindingOfArg(arg(1)), "the Mailer's DNS", at)
	if err != nil {
		return nil, err
	}
	if !isClassNew(a.P, dnsExpr, "@cloudgear/dns", "DNS") {
		return nil, fmt.Errorf("%s: the Mailer's DNS must be a new DNS(...) declared in your project", at)
	}
	dns, err := a.dnsDecl(dnsExpr)
	if err != nil {
		return nil, err
	}
	options := arg(2)
	if options != nil && options.Type != "object" {
		return nil, fmt.Errorf("%s: Mailer options must be an object literal", at)
	}
	if err := a.checkOptionKeys(options, "Mailer", at, mailerOptions); err != nil {
		return nil, err
	}
	d := &MailerDecl{At: at, Provider: provider, DNS: dns, File: a.rel(expr.File.Path), Line: expr.Line()}
	for _, field := range []struct {
		name string
		into *OptionalString
	}{
		{"from", &d.From},
		{"region", &d.Region},
		{"mailFromSubdomain", &d.MailFromSubdomain},
		{"dmarcPolicy", &d.DmarcPolicy},
		{"configurationSet", &d.ConfigurationSet},
	} {
		value, set, err := a.readStringOption(options, field.name, at+": Mailer options")
		if err != nil {
			return nil, err
		}
		*field.into = OptionalString{Value: value, Set: set}
	}
	return d, nil
}

// readMailerDecls reads every `new Mailer(...)`.
func (a *Analyzer) readMailerDecls(model *Model, news []*tsfront.Node) error {
	a.mailers = map[*tsfront.Node]*Mailer{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/mail", "Mailer") {
			continue
		}
		d, err := a.readMailerDecl(expr, a.where(expr))
		if err != nil {
			return err
		}
		mailer, err := d.validate(model)
		if err != nil {
			return err
		}
		model.Mailers = append(model.Mailers, mailer)
		a.mailers[expr.Parent] = mailer
	}
	return nil
}
