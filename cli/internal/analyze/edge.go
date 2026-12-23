package analyze

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/collate"
	"github.com/elaous/cloudgear/cli/internal/routes"
)

// Dns is the domain and zone a certificate is validated through.
type Dns struct {
	Provider, Domain, Zone string
	ManageZone             bool
	// Token is the secret the DNS API is called with.
	Token *SecretBinding
}

type Certificate struct {
	Provider string
	Domain   string
	DNS      Dns
	Usage    string
	Region   string
	Options  []Option
}

type CDN struct {
	Provider    string
	Domain      string
	Certificate string
	Bucket      string
	Path        string
	Options     []Option
}

// API is the router's own domain: through API Gateway (Via empty) or through a CloudFront distribution.
type API struct {
	Provider      string
	Domain        string
	Certificate   string
	Via           string
	MethodRouting bool
	Options       []Option
}

var (
	hostnamePattern = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
	secondLevel     = map[string]bool{"co": true, "com": true, "org": true, "net": true, "gov": true, "edu": true, "ac": true, "ne": true, "or": true, "go": true}
	paramPattern    = regexp.MustCompile(`\{[A-Za-z_$][A-Za-z0-9_$]*\}`)
)

func asciiOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// trimASCII trims what String.prototype.trim does among ASCII characters.
func trimASCII(s string) string { return strings.Trim(s, " \t\n\v\f\r") }

// normalizeHostname is ts/packages/dns normalizeHostname. Text with non-ASCII characters is declined: JavaScript's
// case mapping and trimming differ from Go's there.
func normalizeHostname(name string) (string, error) {
	if !asciiOnly(name) {
		return "", unsupported("a non-ASCII domain name")
	}
	refs := envReferenceSyntax.FindAllString(name, -1)
	sentinel := "zzref"
	for strings.Contains(strings.ToLower(name), sentinel) {
		sentinel += "z"
	}
	masked := name
	for i, ref := range refs {
		masked = strings.Replace(masked, ref, fmt.Sprintf("%s%dz", sentinel, i), 1)
	}
	normalized := strings.TrimSuffix(strings.ToLower(trimASCII(masked)), ".")
	rest := normalized
	for i := range refs {
		rest = strings.Replace(rest, fmt.Sprintf("%s%dz", sentinel, i), "", 1)
	}
	lone := len(refs) > 0 && rest == ""
	if (!hostnamePattern.MatchString(normalized) && !lone) || len(normalized) > 253 {
		return "", fmt.Errorf(`Invalid domain name "%s"`, ShowEnvReferences(name))
	}
	for i, ref := range refs {
		normalized = strings.Replace(normalized, fmt.Sprintf("%s%dz", sentinel, i), ref, 1)
	}
	return normalized, nil
}

func normalizeCertDomain(name string) (string, error) {
	trimmed := trimASCII(name)
	if !strings.HasPrefix(trimmed, "*.") {
		return normalizeHostname(trimmed)
	}
	host, err := normalizeHostname(trimmed[2:])
	if err != nil {
		return "", err
	}
	return "*." + host, nil
}

func isWildcardDomain(domain string) bool { return strings.HasPrefix(domain, "*.") }

func wildcardCovers(pattern, host string) bool {
	if !isWildcardDomain(pattern) {
		return pattern == host
	}
	base := pattern[2:]
	return strings.HasSuffix(host, "."+base) && !strings.Contains(host[:len(host)-(len(base)+1)], ".") && len(host) > len(base)+1
}

func isWithinZone(name, zone string) bool { return name == zone || strings.HasSuffix(name, "."+zone) }

func defaultZone(domain string) string {
	labels := strings.Split(domain, ".")
	last := labels[len(labels)-1]
	three := false
	if len(labels) >= 3 && len(last) == 2 && secondLevel[labels[len(labels)-2]] {
		three = true
	}
	n := 2
	if three {
		n = 3
	}
	if len(labels) < n {
		n = len(labels)
	}
	return strings.Join(labels[len(labels)-n:], ".")
}

// newDNS is the DNS constructor's validation: the normalized domain and zone.
func newDNS(domain, zone string) (Dns, error) {
	d, err := normalizeCertDomain(domain)
	if err != nil {
		return Dns{}, err
	}
	base := d
	if isWildcardDomain(d) {
		base = d[2:]
	}
	if zone == "" {
		if envReferenceSyntax.MatchString(base) {
			return Dns{}, fmt.Errorf(`Domain "%s" uses an environment reference, so its zone must be given`, ShowEnvReferences(d))
		}
		zone = defaultZone(base)
	}
	z, err := normalizeHostname(zone)
	if err != nil {
		return Dns{}, err
	}
	deferred := envReferenceSyntax.MatchString(base) || envReferenceSyntax.MatchString(z)
	if !deferred && !isWithinZone(base, z) {
		return Dns{}, fmt.Errorf(`Domain "%s" is not inside zone "%s"`, d, z)
	}
	return Dns{Domain: d, Zone: z}, nil
}

func utf16Less(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

func sortUTF16(list []string) {
	sort.SliceStable(list, func(i, j int) bool { return utf16Less(list[i], list[j]) })
}

// mapRoutes turns the routes package's collation decline into the analyzer's.
func mapRoutes(err error) error {
	var declined *routes.Unsupported
	if errors.As(err, &declined) {
		return unsupported("a route path the collation order is not ported for (%q)", declined.Path)
	}
	return err
}

func isClassNew(p *tsfront.Project, n *tsfront.Node, pkg, name string) bool {
	id := p.NewIdentity(n)
	return id != nil && id.Package == pkg && id.Name == name && id.Kind == "ClassDeclaration"
}

// initializerOf is the `new ...(...)` a variable is initialized with.
func (a *Analyzer) initializerOf(b *tsfront.Binding, what, at string) (*tsfront.Node, error) {
	if b != nil && (b.Kind == "const" || b.Kind == "let" || b.Kind == "var") && b.Init != nil && b.Init.Type == "new_expression" {
		return b.Init, nil
	}
	return nil, fmt.Errorf("%s: %s must be a variable initialized with new ...(...)", at, what)
}

// bindingOfArg is what an argument names when it is a plain identifier.
func (a *Analyzer) bindingOfArg(n *tsfront.Node) *tsfront.Binding {
	if n == nil || n.Type != "identifier" {
		return nil
	}
	return a.P.Reference(n)
}

// valueBinding is what a property's value names: a shorthand's variable, or a plain identifier's.
func (a *Analyzer) valueBinding(prop *tsfront.Node) *tsfront.Binding {
	switch prop.Type {
	case "shorthand_property_identifier":
		return a.P.Reference(prop)
	case "pair":
		if v := prop.ChildByField("value"); v != nil && v.Type == "identifier" {
			return a.P.Reference(v)
		}
	}
	return nil
}

// readCertReference finds the router's `cert` option: the variable it names, if any.
func (a *Analyzer) readCertReference(options *tsfront.Node, at string) (*tsfront.Binding, bool, error) {
	if options == nil || options.Type != "object" {
		return nil, false, nil
	}
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" || prop.Type == "spread_element" {
			continue
		}
		if name, _ := propName(prop); name != "cert" {
			continue
		}
		b := a.valueBinding(prop)
		if b == nil {
			return nil, false, fmt.Errorf("%s: the router's cert must be a variable", at)
		}
		return b, true, nil
	}
	return nil, false, nil
}

// readCdnOptions reads options.options plus the typed webAcl and priceClass.
func (a *Analyzer) readCdnOptions(optionsArg *tsfront.Node, at string) ([]Option, error) {
	options, err := a.readOptionsMap(optionsArg, "options", at)
	if err != nil || optionsArg == nil || optionsArg.Type != "object" {
		return options, err
	}
	typed := []struct {
		field, option string
		allowTrue     bool
	}{{"webAcl", "web_acl", true}, {"priceClass", "price_class", false}}
	for _, t := range typed {
		var prop *tsfront.Node
		for _, p := range optionsArg.NamedChildren() {
			if p.Type == "comment" || p.Type == "spread_element" {
				continue
			}
			if name, _ := propName(p); name == t.field {
				prop = p
				break
			}
		}
		if prop == nil {
			continue
		}
		expected := "a string literal"
		if t.allowTrue {
			expected = "true or a string literal"
		}
		if prop.Type != "pair" {
			return nil, fmt.Errorf("%s: %s must be %s", at, t.field, expected)
		}
		value := prop.ChildByField("value")
		text, ok := "", false
		if t.allowTrue && value != nil && value.Type == "true" {
			text, ok = "true", true
		} else if value != nil {
			text, ok = value.StringValue()
		}
		if !ok {
			got := "undefined"
			if value != nil {
				got = value.Text()
			}
			return nil, fmt.Errorf("%s: %s must be %s, got: %s", at, t.field, expected, got)
		}
		for _, o := range options {
			if o.Key == t.option {
				return nil, fmt.Errorf("%s: give %s or options.%s, not both", at, t.field, t.option)
			}
		}
		options = append(options, Option{t.option, text})
	}
	return options, nil
}

// chainRoot follows `.method(...)` calls back to the expression they start from.
func chainRoot(n *tsfront.Node) *tsfront.Node {
	for n != nil && n.Type == "call_expression" {
		callee := n.ChildByField("function")
		if callee == nil || callee.Type != "member_expression" {
			return nil
		}
		n = callee.ChildByField("object")
	}
	return n
}

func hasProperty(options *tsfront.Node, name string) bool {
	if options == nil || options.Type != "object" {
		return false
	}
	for _, p := range options.NamedChildren() {
		if p.Type == "comment" || p.Type == "spread_element" {
			continue
		}
		if key, computed := propName(p); !computed && key == name {
			return true
		}
	}
	return false
}

type CertDecl struct {
	At, Provider string
	DNS          Dns
	Region       string
	Options      []Option
}

func (d *CertDecl) validate(earlier []*Certificate) (*Certificate, error) {
	if d.Provider != "aws" && d.Provider != "gcp" {
		return nil, fmt.Errorf(`%s: Cert provider must be "aws" or "gcp"`, d.At)
	}
	if d.Provider == "gcp" && d.Region != "" {
		return nil, fmt.Errorf("%s: a gcp Cert is global; remove its region", d.At)
	}
	for _, c := range earlier {
		if c.Domain == d.DNS.Domain {
			return nil, fmt.Errorf(`%s: a certificate for "%s" is already declared`, d.At, d.DNS.Domain)
		}
	}
	return &Certificate{Provider: d.Provider, Domain: d.DNS.Domain, DNS: d.DNS, Region: d.Region, Options: d.Options}, nil
}

// Cert and Bucket are the declarations the CDN names.
type CDNDecl struct {
	At, Provider string
	Cert         *Certificate
	Domain       OptionalString
	Bucket       *Store
	Options      []Option
}

type RouterCDNDecl struct {
	At, Provider string
	Cert         *Certificate
	Domain       OptionalString
	// NamesBucket: the options also name a bucket.
	NamesBucket bool
	// ServesAppRouter: the router option is the app's FunctionRouter.
	ServesAppRouter bool
	Resolver        OptionalString
	Options         []Option
}

type edgeValidator struct {
	model     *Model
	hostnames map[string]string
	cdnCerts  map[*Certificate]bool
}

func (v *edgeValidator) claimHost(host, at string) error {
	if earlier, ok := v.hostnames[host]; ok {
		return fmt.Errorf(`%s: "%s" is already served by the CDN at %s`, at, host, earlier)
	}
	v.hostnames[host] = at
	return nil
}

func (v *edgeValidator) claimCert(cert *Certificate, at string) error {
	if v.cdnCerts[cert] && !isWildcardDomain(cert.Domain) {
		return fmt.Errorf("%s: two CDNs cannot share a Cert unless it is a wildcard (*.example.com); give each its own domain", at)
	}
	v.cdnCerts[cert] = true
	return nil
}

func subdomain(domain string, cert *Certificate, at, what string) error {
	if domain == cert.DNS.Zone {
		return fmt.Errorf(`%s: "%s" is the zone apex, which cannot be a CNAME; serve %s from a subdomain`, at, domain, what)
	}
	return nil
}

func servedHost(cert *Certificate, given OptionalString, at string) (string, error) {
	host := cert.Domain
	if given.Set {
		var err error
		if host, err = normalizeHostname(given.Value); err != nil {
			if _, ok := err.(*Unsupported); ok {
				return "", err
			}
			return "", fmt.Errorf("%s: %s", at, err.Error())
		}
	}
	if isWildcardDomain(cert.Domain) {
		if !given.Set {
			return "", fmt.Errorf(`%s: the Cert is for "%s", so the CDN needs the hostname it serves: { domain: "files%s" }`, at, cert.Domain, cert.Domain[1:])
		}
		if !wildcardCovers(cert.Domain, host) {
			return "", fmt.Errorf(`%s: "%s" is not covered by "%s"; a wildcard covers exactly one label`, at, host, cert.Domain)
		}
	} else if given.Set && host != cert.Domain {
		return "", fmt.Errorf(`%s: the CDN's domain "%s" is not the Cert's "%s"; use a wildcard Cert to serve other hostnames`, at, host, cert.Domain)
	}
	return host, nil
}

func (d *CDNDecl) validate(v *edgeValidator) (*CDN, error) {
	at, model := d.At, v.model
	if d.Provider != "aws" && d.Provider != "gcp" {
		return nil, fmt.Errorf(`%s: CDN provider must be "aws" or "gcp"`, at)
	}
	if d.Cert.Provider != d.Provider {
		return nil, fmt.Errorf(`%s: the CDN uses provider "%s" but its Cert uses "%s"`, at, d.Provider, d.Cert.Provider)
	}
	if err := v.claimCert(d.Cert, at); err != nil {
		return nil, err
	}
	host, err := servedHost(d.Cert, d.Domain, at)
	if err != nil {
		return nil, err
	}
	if err := v.claimHost(host, at); err != nil {
		return nil, err
	}
	if err := subdomain(host, d.Cert, at, "the site"); err != nil {
		return nil, err
	}
	store := d.Bucket
	resource := store.Resource
	if resource.Provider != d.Provider {
		return nil, fmt.Errorf(`%s: the CDN's bucket must use provider "%s"`, at, d.Provider)
	}
	if d.Provider == "gcp" {
		public := false
		for _, o := range resource.Options {
			if o.Key == "public_read" && o.Value == "true" {
				public = true
			}
		}
		if !public {
			return nil, fmt.Errorf(`%s: a gcp CDN serves its bucket to anyone, so the bucket MUST say so: options: { public_read: "true" } makes every object in "%s" readable by everyone`, at, resource.Name)
		}
		indexed := false
		for _, o := range resource.Options {
			if o.Key == "index_document" && o.Value != "" {
				indexed = true
			}
		}
		if resource.SiteDir == "" && !indexed {
			model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: bucket "%s" is not a BlobStoreWebSite, so the CDN serves objects by exact path only`, at, resource.Name))
		}
	}
	if d.Provider == "aws" && strings.Contains(resource.Name, ".") {
		model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: bucket "%s" contains dots; CloudFront's HTTPS connection to its S3 endpoint may fail certificate checks`, at, resource.Name))
	}
	if resource.Dry {
		model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: bucket "%s" is dry, but the CDN adds one statement to its bucket policy`, at, resource.Name))
	}
	for _, fn := range model.Functions {
		for _, use := range fn.Uses {
			overlaps := strings.HasPrefix(use.Path, store.Path) || strings.HasPrefix(store.Path, use.Path)
			if use.Resource == resource.Name && overlaps {
				under := ""
				if use.Path != "" {
					under = fmt.Sprintf(` under "%s"`, use.Path)
				}
				model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: "%s" also uses the CDN's bucket "%s"%s; files there are public through the CDN`, at, fn.Name, use.Resource, under))
			}
		}
	}
	if d.Provider == "aws" && d.Cert.Region != "" && d.Cert.Region != "us-east-1" {
		return nil, fmt.Errorf("%s: a CDN needs its certificate in us-east-1, but the Cert says %s", at, d.Cert.Region)
	}
	d.Cert.Usage = "cdn"
	return &CDN{Provider: d.Provider, Domain: host, Certificate: d.Cert.Domain, Options: d.Options, Bucket: resource.Name, Path: store.Path}, nil
}

func (v *edgeValidator) validateRouterCert(cert *Certificate, routerAt string) (*API, error) {
	model := v.model
	if v.cdnCerts[cert] {
		return nil, fmt.Errorf("%s: the router and the CDN cannot share a Cert; give each its own domain", routerAt)
	}
	if isWildcardDomain(cert.Domain) {
		return nil, fmt.Errorf("%s: a wildcard Cert cannot serve the router through API Gateway; use a Cert for the exact domain, or serve the router through a CDN", routerAt)
	}
	if err := subdomain(cert.Domain, cert, routerAt, "the API"); err != nil {
		return nil, err
	}
	if err := v.claimHost(cert.Domain, routerAt); err != nil {
		return nil, err
	}
	if model.Provider != "aws" {
		return nil, fmt.Errorf(`%s: serving the router on a Cert's domain uses API Gateway, which needs provider "aws", but the router uses "%s"`, routerAt, model.Provider)
	}
	if cert.Region != "" && cert.Region != model.Region {
		where := model.Region
		if where == "" {
			where = "the deploy region"
		}
		return nil, fmt.Errorf("%s: the router's Cert must be in the function region (%s), but it says %s", routerAt, where, cert.Region)
	}
	if err := directCalls(model, routerAt, "a cert on the router", "drop the cert", "the cert's domain"); err != nil {
		return nil, err
	}
	cert.Usage = "api"
	return &API{Provider: "aws", Domain: cert.Domain}, nil
}

func (d *RouterCDNDecl) validate(v *edgeValidator, routerAt string) (*API, error) {
	at, model := d.At, v.model
	if d.Provider == "gcp" {
		return nil, fmt.Errorf("%s: a gcp CDN serves a bucket only; a router origin is not supported", at)
	}
	if d.Provider != "aws" {
		return nil, fmt.Errorf(`%s: CDN provider must be "aws"`, at)
	}
	cert := d.Cert
	if err := v.claimCert(cert, at); err != nil {
		return nil, err
	}
	host, err := servedHost(cert, d.Domain, at)
	if err != nil {
		return nil, err
	}
	if err := v.claimHost(host, at); err != nil {
		return nil, err
	}
	if err := subdomain(host, cert, at, "the API"); err != nil {
		return nil, err
	}
	if cert.Region != "" && cert.Region != "us-east-1" {
		return nil, fmt.Errorf("%s: a CDN needs its certificate in us-east-1, but the Cert says %s", at, cert.Region)
	}
	if d.NamesBucket {
		return nil, fmt.Errorf("%s: a CDN serves either a bucket or a router, not both", at)
	}
	if !d.ServesAppRouter {
		return nil, fmt.Errorf("%s: the CDN's router must be the app's FunctionRouter, passed as a variable", at)
	}
	if model.Authenticated != "iam" {
		return nil, fmt.Errorf(`%s: a CDN reaches functions through CloudFront origin access control, which needs authenticated: "iam"`, routerAt)
	}
	if model.jwt != nil && model.jwt.Header == "authorization" {
		return nil, fmt.Errorf(`%s: with a CDN, jwtAuth needs a header other than "authorization" (for example { header: "x-auth-token" }); CloudFront origin access control signs requests to functions with that header`, routerAt)
	}
	if err := directCalls(model, routerAt, "a CDN", "drop the CDN", "the CDN's domain"); err != nil {
		return nil, err
	}
	if d.Resolver.Set && d.Resolver.Value != "path" && d.Resolver.Value != "pnm" {
		return nil, fmt.Errorf(`%s: resolver must be "path" or "pnm"`, at)
	}
	routedByFunction := !(d.Resolver.Set && d.Resolver.Value == "path")
	var routeList []routes.Route
	for _, fn := range model.Functions {
		for _, r := range fn.Routes {
			routeList = append(routeList, routes.Route{Method: r.Method, Path: r.Path, Function: fn.Name})
		}
	}
	behaviors := 0
	if !routedByFunction {
		conflicts, err := routes.Conflicts(routeList)
		if err != nil {
			return nil, mapRoutes(err)
		}
		if len(conflicts) > 0 {
			lines := make([]string, len(conflicts))
			for i, g := range conflicts {
				names := make([]string, len(g.Functions))
				for j, f := range g.Functions {
					names[j] = `"` + f + `"`
				}
				lines[i] = fmt.Sprintf("  %s is served by %s (%s)", g.Pattern, strings.Join(names, " and "), strings.Join(g.Methods, ", "))
			}
			message := append([]string{fmt.Sprintf(`%s: resolver "path" routes by path only, but these paths reach different functions:`, at)}, lines...)
			message = append(message,
				"Choose one:",
				"  - give each of those paths one function that handles every method;",
				`  - use resolver: "pnm" (the default): a CloudFront Function picks the function by method and path on every request (about $0.10 per million invocations after 2 million free a month, plus a little latency; check current CloudFront pricing).`,
			)
			return nil, fmt.Errorf("%s", strings.Join(message, "\n"))
		}
		if behaviors, err = behaviorCount(routeList); err != nil {
			return nil, mapRoutes(err)
		}
	}
	functions := map[string]bool{}
	for _, r := range routeList {
		functions[r.Function] = true
	}
	if behaviors > 25 || len(functions) > 25 {
		model.Warnings = append(model.Warnings, fmt.Sprintf("%s: %d behaviors and %d origins; a CloudFront distribution allows 25 of each by default, so request a quota increase", at, behaviors, len(functions)))
	}
	bodied := map[string]bool{}
	for _, r := range routeList {
		if r.Method == "*" {
			bodied["POST"], bodied["PUT"] = true, true
		} else if r.Method == "POST" || r.Method == "PUT" {
			bodied[r.Method] = true
		}
	}
	if len(bodied) > 0 {
		var names []string
		for m := range bodied {
			names = append(names, m)
		}
		sort.Strings(names)
		model.Warnings = append(model.Warnings, fmt.Sprintf("%s: %s requests through the CDN MUST carry an x-amz-content-sha256 header holding the SHA-256 hex digest of the body (origin access control for Lambda requires it)", at, strings.Join(names, " and ")))
	}
	cert.Usage = "cdn"
	api := &API{Provider: "aws", Domain: host, Via: "cloudfront", MethodRouting: routedByFunction, Options: d.Options}
	if host != cert.Domain {
		api.Certificate = cert.Domain
	}
	return api, nil
}

// analyzeEdge reads the Cert, CDN and router-domain declarations.
func (a *Analyzer) analyzeEdge(model *Model, news []*tsfront.Node, router, routerOptions *tsfront.Node) error {
	var dnsExprs, certExprs, cdnExprs []*tsfront.Node
	for _, n := range news {
		switch {
		case isClassNew(a.P, n, "@cloudgear/dns", "DNS"):
			dnsExprs = append(dnsExprs, n)
		case isClassNew(a.P, n, "@cloudgear/cdn", "Cert"):
			certExprs = append(certExprs, n)
		case isClassNew(a.P, n, "@cloudgear/cdn", "CDN"):
			cdnExprs = append(cdnExprs, n)
		}
	}
	routerAt := a.where(router)
	routerCert, hasRouterCert, err := a.readCertReference(routerOptions, routerAt)
	if err != nil {
		return err
	}
	if len(certExprs) == 0 && len(cdnExprs) == 0 {
		if hasRouterCert {
			return fmt.Errorf("%s: the router's cert needs a Cert declared with new Cert(...)", routerAt)
		}
		return checkOpenRoutes(model, nil)
	}
	var siteCdns, routerCdns []*tsfront.Node
	for _, e := range cdnExprs {
		args := arguments(e)
		if len(args) > 2 {
			if err := a.rejectComputedKeys(args[2]); err != nil {
				return err
			}
		}
		if len(args) > 2 && hasProperty(args[2], "router") {
			routerCdns = append(routerCdns, e)
		} else {
			siteCdns = append(siteCdns, e)
		}
	}
	if len(routerCdns) > 1 {
		var places []string
		for _, e := range routerCdns {
			places = append(places, a.where(e))
		}
		return fmt.Errorf("Only one CDN per app can serve the router, found: %s", strings.Join(places, ", "))
	}
	isDNS := func(n *tsfront.Node) bool {
		for _, d := range dnsExprs {
			if d == n {
				return true
			}
		}
		return false
	}

	certificates := map[*tsfront.Node]*Certificate{}
	var certOrder []*Certificate
	for _, certExpr := range certExprs {
		d, err := a.readCertDecl(certExpr, isDNS)
		if err != nil {
			return err
		}
		c, err := d.validate(certOrder)
		if err != nil {
			return err
		}
		certificates[certExpr] = c
		certOrder = append(certOrder, c)
	}

	certOf := func(b *tsfront.Binding, what, at string) (*Certificate, error) {
		init, err := a.initializerOf(b, what, at)
		if err != nil {
			return nil, err
		}
		c := certificates[init]
		if c == nil {
			return nil, fmt.Errorf("%s: %s must be a Cert declared in your project", at, what)
		}
		return c, nil
	}
	v := &edgeValidator{model: model, hostnames: map[string]string{}, cdnCerts: map[*Certificate]bool{}}

	var cdns []*CDN
	for _, cdnExpr := range siteCdns {
		d, err := a.readCDNDecl(cdnExpr, certOf)
		if err != nil {
			return err
		}
		cdn, err := d.validate(v)
		if err != nil {
			return err
		}
		cdns = append(cdns, cdn)
	}

	var routerCdn *tsfront.Node
	if len(routerCdns) == 1 {
		routerCdn = routerCdns[0]
	}
	if hasRouterCert && routerCdn != nil {
		return fmt.Errorf("%s: serve the router through API Gateway (a cert) or through a CDN, not both", routerAt)
	}
	var api *API
	if hasRouterCert {
		cert, err := certOf(routerCert, "the router's cert", routerAt)
		if err != nil {
			return err
		}
		if api, err = v.validateRouterCert(cert, routerAt); err != nil {
			return err
		}
	}
	if routerCdn != nil {
		d, err := a.readRouterCDNDecl(routerCdn, router, certOf)
		if err != nil {
			return err
		}
		if api, err = d.validate(v, routerAt); err != nil {
			return err
		}
	}
	if err := checkOpenRoutes(model, api); err != nil {
		return err
	}
	model.Certificates, model.CDNs, model.API = certOrder, cdns, api
	return nil
}

func checkOpenRoutes(model *Model, api *API) error {
	for _, fn := range model.Functions {
		if fn.OpenURL && (api == nil || api.Via != "cloudfront") {
			return fmt.Errorf(`%s: "%s" has routes with authenticated "none", which need a CDN with the router; without one the function URL would only be public`, fn.File, fn.Name)
		}
	}
	return nil
}

func argAt(args []*tsfront.Node, i int) *tsfront.Node {
	if i < len(args) {
		return args[i]
	}
	return nil
}

func (a *Analyzer) readCertDecl(expr *tsfront.Node, isDNS func(*tsfront.Node) bool) (*CertDecl, error) {
	at := a.where(expr)
	args := arguments(expr)
	provider, err := stringLiteral(argAt(args, 0), at+": Cert provider")
	if err != nil {
		return nil, err
	}
	dnsExpr, err := a.initializerOf(a.bindingOfArg(argAt(args, 1)), "the Cert's DNS", at)
	if err != nil {
		return nil, err
	}
	if !isDNS(dnsExpr) {
		return nil, fmt.Errorf("%s: the Cert's DNS must be a new DNS(...) declared in your project", at)
	}
	dns, err := a.dnsDecl(dnsExpr)
	if err != nil {
		return nil, err
	}
	region, _, err := a.readRegion(argAt(args, 2), at+": Cert", "aws")
	if err != nil {
		return nil, err
	}
	options, err := a.readOptionsMap(argAt(args, 2), "options", at+": Cert")
	if err != nil {
		return nil, err
	}
	return &CertDecl{At: at, Provider: provider, DNS: dns, Region: region, Options: options}, nil
}

type certResolver func(b *tsfront.Binding, what, at string) (*Certificate, error)

func (a *Analyzer) readCDNDecl(expr *tsfront.Node, certOf certResolver) (*CDNDecl, error) {
	at := a.where(expr)
	args := arguments(expr)
	optionsArg := argAt(args, 2)
	provider, err := stringLiteral(argAt(args, 0), at+": CDN provider")
	if err != nil {
		return nil, err
	}
	cert, err := certOf(a.bindingOfArg(argAt(args, 1)), "the CDN's cert", at)
	if err != nil {
		return nil, err
	}
	d := &CDNDecl{At: at, Provider: provider, Cert: cert}
	if d.Domain.Value, d.Domain.Set, err = a.readStringOption(optionsArg, "domain", at+": CDN options"); err != nil {
		return nil, err
	}
	if optionsArg == nil || optionsArg.Type != "object" {
		return nil, fmt.Errorf("%s: CDN options must be an object literal with a bucket", at)
	}
	for _, prop := range optionsArg.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return nil, fmt.Errorf("%s: spread in CDN options cannot be analyzed", at)
		}
		if name, _ := propName(prop); name == "bucket" {
			d.Bucket = nil
			if b := a.valueBinding(prop); b != nil && b.Decl != nil {
				d.Bucket = a.stores[b.Decl]
			}
		}
	}
	if d.Bucket == nil {
		return nil, fmt.Errorf("%s: the CDN's bucket must be a BlobStore variable declared in your project", at)
	}
	if d.Options, err = a.readCdnOptions(optionsArg, at+": CDN"); err != nil {
		return nil, err
	}
	return d, nil
}

func (a *Analyzer) readRouterCDNDecl(expr, router *tsfront.Node, certOf certResolver) (*RouterCDNDecl, error) {
	at := a.where(expr)
	args := arguments(expr)
	optionsArg := argAt(args, 2)
	provider, err := stringLiteral(argAt(args, 0), at+": CDN provider")
	if err != nil {
		return nil, err
	}
	cert, err := certOf(a.bindingOfArg(argAt(args, 1)), "the CDN's cert", at)
	if err != nil {
		return nil, err
	}
	d := &RouterCDNDecl{At: at, Provider: provider, Cert: cert}
	if d.Domain.Value, d.Domain.Set, err = a.readStringOption(optionsArg, "domain", at+": CDN options"); err != nil {
		return nil, err
	}
	if optionsArg == nil || optionsArg.Type != "object" {
		return nil, fmt.Errorf("%s: CDN options must be an object literal with a router", at)
	}
	for _, prop := range optionsArg.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return nil, fmt.Errorf("%s: spread in CDN options cannot be analyzed", at)
		}
		switch name, _ := propName(prop); name {
		case "bucket":
			d.NamesBucket = true
		case "methodRouting":
			return nil, fmt.Errorf("%s: a CDN that serves a router already routes by method and path; remove methodRouting", at)
		case "router":
			b := a.valueBinding(prop)
			d.ServesAppRouter = b != nil && (b.Kind == "const" || b.Kind == "let" || b.Kind == "var") && b.Init != nil && chainRoot(b.Init) == router
		}
	}
	if d.Resolver.Value, d.Resolver.Set, err = a.readStringOption(optionsArg, "resolver", at+": CDN options"); err != nil {
		return nil, err
	}
	if d.Options, err = a.readCdnOptions(optionsArg, at+": CDN"); err != nil {
		return nil, err
	}
	return d, nil
}

// behaviorCount is how many CloudFront behaviors the routes need.
func behaviorCount(list []routes.Route) (int, error) {
	behaviors, err := routes.Behaviors(list)
	return len(behaviors), err
}

// rejectComputedKeys fails on the first computed key of an object literal, as propName does in the TypeScript.
func (a *Analyzer) rejectComputedKeys(options *tsfront.Node) error {
	if options == nil || options.Type != "object" {
		return nil
	}
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" || prop.Type == "spread_element" {
			continue
		}
		if _, computed := propName(prop); computed {
			return fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
	}
	return nil
}

// directCalls checks what changes when functions are called directly, with no router in front of them.
func directCalls(model *Model, at, how, advice, domainOf string) error {
	if model.hasAuthenticate && model.jwt == nil {
		for _, key := range model.publicOrder {
			if !model.publicOf[key] {
				return fmt.Errorf(`%s: with %s, functions are called directly and the router's authenticate hook does not run for "%s"; mark it { public: true }, use jwtAuth, or %s`, at, how, key, advice)
			}
		}
	}
	if model.hasRateLimit {
		model.Warnings = append(model.Warnings, fmt.Sprintf("%s: rateLimit does not apply to routes served on %s", at, domainOf))
	}
	return nil
}

// LocaleCompare orders ASCII text the way String.prototype.localeCompare does.
func LocaleCompare(a, b string) int { return collate.Compare(a, b) }

type DNSDecl struct {
	At, Provider, Domain string
	Zone                 OptionalString
	Token                *SecretBinding
	ManageZone           bool
}

func (d *DNSDecl) validate() (Dns, error) {
	if d.Provider != "gandi" && d.Provider != "aws" && d.Provider != "vercel" {
		return Dns{}, fmt.Errorf(`%s: DNS provider must be "gandi", "aws" or "vercel"`, d.At)
	}
	if d.ManageZone && d.Provider != "aws" {
		return Dns{}, fmt.Errorf(`%s: manageZone is only supported for the aws DNS provider, not "%s"`, d.At, d.Provider)
	}
	parsed, err := newDNS(d.Domain, d.Zone.Value)
	if err != nil {
		return Dns{}, wrapAt(d.At, err)
	}
	parsed.Provider = d.Provider
	parsed.Token = d.Token
	parsed.ManageZone = d.ManageZone
	return parsed, nil
}

func (a *Analyzer) readDNSDecl(expr *tsfront.Node) (*DNSDecl, error) {
	at := a.where(expr)
	args := arguments(expr)
	options := argAt(args, 2)
	provider, err := stringLiteral(argAt(args, 0), at+": DNS provider")
	if err != nil {
		return nil, err
	}
	d := &DNSDecl{At: at, Provider: provider}
	if d.Zone.Value, d.Zone.Set, err = a.readStringOption(options, "zone", at+": DNS options"); err != nil {
		return nil, err
	}
	if d.Token, err = a.readSecretToken(options, at); err != nil {
		return nil, err
	}
	if d.ManageZone, err = a.readManageZone(options, at); err != nil {
		return nil, err
	}
	if d.Domain, err = a.ConfigStringRef(argAt(args, 1), at+": DNS domain"); err != nil {
		return nil, wrapAt(at, err)
	}
	return d, nil
}

// dnsDecl also records the zone the project creates.
func (a *Analyzer) dnsDecl(expr *tsfront.Node) (Dns, error) {
	d, err := a.readDNSDecl(expr)
	if err != nil {
		return Dns{}, err
	}
	dns, err := d.validate()
	if err != nil {
		return Dns{}, err
	}
	if dns.ManageZone {
		if a.zones == nil {
			a.zones = map[string]Zone{}
		}
		a.zones[dns.Provider+" "+dns.Zone] = Zone{Provider: dns.Provider, Name: dns.Zone}
	}
	return dns, nil
}

// Zone is a hosted zone the project creates.
type Zone struct{ Provider, Name string }

func (a *Analyzer) readManageZone(options *tsfront.Node, at string) (bool, error) {
	if options == nil {
		return false, nil
	}
	if options.Type != "object" {
		return false, fmt.Errorf("%s: DNS options must be an object literal", at)
	}
	prop, err := a.findOption(options, "manageZone", at+": DNS options", false)
	if err != nil || prop == nil {
		return false, err
	}
	value := ""
	if prop.Type == "pair" {
		if v := prop.ChildByField("value"); v != nil {
			value = v.Text()
		}
	}
	if value != "true" && value != "false" {
		return false, fmt.Errorf("%s: DNS manageZone must be the literal true or false", at)
	}
	return value == "true", nil
}

func (a *Analyzer) zoneList() []Zone {
	out := make([]Zone, 0, len(a.zones))
	for _, z := range a.zones {
		out = append(out, z)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return utf16Less(out[i].Provider, out[j].Provider)
		}
		return utf16Less(out[i].Name, out[j].Name)
	})
	return out
}
