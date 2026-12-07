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

// readMailerDecls reads every `new Mailer(...)`, which must be assigned to a variable so its sends can be traced.
func (a *Analyzer) readMailerDecls(model *Model, news []*tsfront.Node) error {
	a.mailers = map[*tsfront.Node]*Mailer{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/mail", "Mailer") {
			continue
		}
		at := a.where(expr)
		decl := expr.Parent
		if decl == nil || decl.Type != "variable_declarator" || decl.ChildByField("value") != expr {
			return fmt.Errorf("%s: assign new Mailer(...) to a variable so the functions that use it can be traced", at)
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
			return err
		}
		if provider != "aws" {
			return fmt.Errorf(`%s: Mailer provider must be "aws"`, at)
		}
		dnsExpr, err := a.initializerOf(a.bindingOfArg(arg(1)), "the Mailer's DNS", at)
		if err != nil {
			return err
		}
		if !isClassNew(a.P, dnsExpr, "@cloudgear/dns", "DNS") {
			return fmt.Errorf("%s: the Mailer's DNS must be a new DNS(...) declared in your project", at)
		}
		dns, err := a.dnsDecl(dnsExpr)
		if err != nil {
			return err
		}
		if isWildcardDomain(dns.Domain) {
			return fmt.Errorf(`%s: a wildcard domain cannot send mail; use "%s"`, at, dns.Domain[2:])
		}
		options := arg(2)
		if options != nil && options.Type != "object" {
			return fmt.Errorf("%s: Mailer options must be an object literal", at)
		}
		if err := a.checkOptionKeys(options, "Mailer", at, mailerOptions); err != nil {
			return err
		}
		mailer := &Mailer{Provider: provider, Domain: dns.Domain, DNS: dns, File: a.rel(expr.File.Path), Line: expr.Line()}
		from, hasFrom, err := a.readStringOption(options, "from", at+": Mailer options")
		if err != nil {
			return err
		}
		if hasFrom {
			ok, err := onDomain(from, dns.Domain)
			if err != nil {
				return fmt.Errorf("%s: %s", at, err.Error())
			}
			if !ok {
				return fmt.Errorf(`%s: the sender "%s" is not on the domain %s`, at, from, dns.Domain)
			}
			mailer.From = from
		} else {
			mailer.From = "noreply@" + dns.Domain
		}
		region, _, err := a.readRegion(options, at+": Mailer", "aws")
		if err != nil {
			return err
		}
		mailer.Region = region
		sub, hasSub, err := a.readStringOption(options, "mailFromSubdomain", at+": Mailer options")
		if err != nil {
			return err
		}
		if hasSub {
			if !mailSubdomain.MatchString(sub) {
				return fmt.Errorf(`%s: Invalid mail-from subdomain "%s": use one label of lower case letters, digits and "-"`, at, sub)
			}
			mailer.MailFromSubdomain = sub
		}
		policy, hasPolicy, err := a.readStringOption(options, "dmarcPolicy", at+": Mailer options")
		if err != nil {
			return err
		}
		if hasPolicy {
			if !contains2(dmarcPolicies, policy) {
				return fmt.Errorf(`%s: Invalid DMARC policy "%s": use %s`, at, policy, strings.Join(dmarcPolicies, ", "))
			}
			mailer.DmarcPolicy = policy
		}
		set, hasSet, err := a.readStringOption(options, "configurationSet", at+": Mailer options")
		if err != nil {
			return err
		}
		if hasSet {
			if !mailConfigSet.MatchString(set) {
				return fmt.Errorf(`%s: Invalid configuration set "%s": use letters, digits, "_" and "-", up to 64`, at, set)
			}
			mailer.ConfigurationSet = set
		}
		for _, earlier := range model.Mailers {
			if earlier.Domain == mailer.Domain {
				return fmt.Errorf(`%s: a Mailer for "%s" is already declared at %s:%d; declare each domain once and import it`, at, mailer.Domain, earlier.File, earlier.Line)
			}
		}
		model.Mailers = append(model.Mailers, mailer)
		a.mailers[decl] = mailer
	}
	return nil
}
