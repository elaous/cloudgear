package analyze

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// Dns is the domain and zone a certificate is validated through.
type Dns struct {
	Provider, Domain, Zone string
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

// normalizeHostname is packages/dns normalizeHostname. Text with non-ASCII characters is declined: JavaScript's
// case mapping and trimming differ from Go's there.
func normalizeHostname(name string) (string, error) {
	if !asciiOnly(name) {
		return "", unsupported("a non-ASCII domain name")
	}
	normalized := strings.TrimSuffix(strings.ToLower(trimASCII(name)), ".")
	if !hostnamePattern.MatchString(normalized) || len(normalized) > 253 {
		return "", fmt.Errorf(`Invalid domain name "%s"`, name)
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
		zone = defaultZone(base)
	}
	z, err := normalizeHostname(zone)
	if err != nil {
		return Dns{}, err
	}
	if !isWithinZone(base, z) {
		return Dns{}, fmt.Errorf(`Domain "%s" is not inside zone "%s"`, d, z)
	}
	return Dns{Domain: d, Zone: z}, nil
}

type edgeRoute struct{ method, path, function string }

type routeGroup struct {
	shape, pattern     string
	methods, functions []string
}

func routeShape(path string) string {
	shape := paramPattern.ReplaceAllString(path, "{}")
	if len(shape) > 1 {
		return strings.TrimSuffix(shape, "/")
	}
	return shape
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

// icuOrder is the root collation's order of ASCII punctuation, which sorts before digits and letters.
const icuOrder = "_-,;:!?.'\"()[]{}@*/\\&#%`^+<=>|~$0123456789abcdefghijklmnopqrstuvwxyz"

func icuWeights(s string) ([]int, bool) {
	var out []int
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		w := strings.IndexByte(icuOrder, c)
		if w < 0 {
			return nil, false
		}
		out = append(out, w)
	}
	return out, true
}

// icuCompare approximates String.prototype.localeCompare for ASCII text: letters ignoring case first, then lower
// case before upper case.
func icuCompare(a, b string) int {
	x, _ := icuWeights(a)
	y, _ := icuWeights(b)
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			if x[i] < y[i] {
				return -1
			}
			return 1
		}
	}
	if len(x) != len(y) {
		if len(x) < len(y) {
			return -1
		}
		return 1
	}
	for i := 0; i < len(a); i++ {
		if a[i] != b[i] {
			if a[i] > b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func groupRoutes(routes []edgeRoute) ([]*routeGroup, error) {
	var order []*routeGroup
	byShape := map[string]*routeGroup{}
	for _, r := range routes {
		shape := routeShape(r.path)
		if _, ok := icuWeights(shape); !ok {
			return nil, unsupported("a route path the collation order is not ported for (%q)", r.path)
		}
		g := byShape[shape]
		if g == nil {
			g = &routeGroup{shape: shape, pattern: strings.ReplaceAll(shape, "{}", "*")}
			byShape[shape] = g
			order = append(order, g)
		}
		g.methods = addUnique(g.methods, r.method)
		g.functions = addUnique(g.functions, r.function)
	}
	for _, g := range order {
		sortUTF16(g.methods)
		sortUTF16(g.functions)
	}
	sort.SliceStable(order, func(i, j int) bool { return icuCompare(order[i].shape, order[j].shape) < 0 })
	return order, nil
}

func acceptsMethod(methods []string, method string) bool {
	for _, m := range methods {
		if m == "*" || m == method {
			return true
		}
	}
	return false
}

func coversShape(general, specific string) bool {
	g, s := strings.Split(general, "/"), strings.Split(specific, "/")
	if len(g) != len(s) || general == specific {
		return false
	}
	for i := range g {
		if g[i] != "{}" && g[i] != s[i] {
			return false
		}
	}
	return true
}

// conflictingGroups lists the paths CloudFront cannot route: shared by functions, or with methods one hides.
func conflictingGroups(routes []edgeRoute) ([]*routeGroup, error) {
	groups, err := groupRoutes(routes)
	if err != nil {
		return nil, err
	}
	var conflicts []*routeGroup
	for _, g := range groups {
		if len(g.functions) > 1 {
			conflicts = append(conflicts, g)
		}
	}
	for _, general := range groups {
		for _, specific := range groups {
			if !coversShape(general.shape, specific.shape) {
				continue
			}
			same := len(general.functions) == 1 && len(specific.functions) == 1 && general.functions[0] == specific.functions[0]
			if same {
				continue
			}
			hidden := true
			for _, m := range general.methods {
				if !acceptsMethod(specific.methods, m) {
					hidden = false
				}
			}
			if hidden {
				continue
			}
			merged := &routeGroup{shape: general.shape, pattern: general.pattern + " and " + specific.pattern}
			merged.methods = addUnique(append([]string{}, general.methods...), specific.methods...)
			merged.functions = addUnique(append([]string{}, general.functions...), specific.functions...)
			sortUTF16(merged.methods)
			sortUTF16(merged.functions)
			conflicts = append(conflicts, merged)
		}
	}
	return conflicts, nil
}

// behaviorCount is how many CloudFront behaviors the routes need.
func behaviorCount(routes []edgeRoute) (int, error) {
	groups, err := groupRoutes(routes)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, g := range groups {
		n++
		if !(strings.HasSuffix(g.shape, "{}") || g.shape == "/") {
			n++
		}
	}
	return n, nil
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

// analyzeEdge reads the Cert, CDN and router-domain declarations, as analyzeEdge does in src/analyze/app.ts.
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
		return nil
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
	arg := func(args []*tsfront.Node, i int) *tsfront.Node {
		if i < len(args) {
			return args[i]
		}
		return nil
	}
	isDNS := func(n *tsfront.Node) bool {
		for _, d := range dnsExprs {
			if d == n {
				return true
			}
		}
		return false
	}

	dnsOf := func(expr *tsfront.Node) (Dns, error) {
		at := a.where(expr)
		args := arguments(expr)
		providerName, err := stringLiteral(arg(args, 0), at+": DNS provider")
		if err != nil {
			return Dns{}, err
		}
		if providerName != "gandi" && providerName != "aws" {
			return Dns{}, fmt.Errorf(`%s: DNS provider must be "gandi" or "aws"`, at)
		}
		zone, _, err := a.readStringOption(arg(args, 2), "zone", at+": DNS options")
		if err != nil {
			return Dns{}, err
		}
		token, err := a.readSecretToken(arg(args, 2), at)
		if err != nil {
			return Dns{}, err
		}
		domain, err := a.ConfigString(arg(args, 1), at+": DNS domain")
		if err == nil {
			var parsed Dns
			if parsed, err = newDNS(domain, zone); err == nil {
				parsed.Provider = providerName
				parsed.Token = token
				return parsed, nil
			}
		}
		if _, ok := err.(*Unsupported); ok {
			return Dns{}, err
		}
		return Dns{}, fmt.Errorf("%s: %s", at, err.Error())
	}

	certificates := map[*tsfront.Node]*Certificate{}
	var certOrder []*Certificate
	for _, certExpr := range certExprs {
		at := a.where(certExpr)
		args := arguments(certExpr)
		certProvider, err := stringLiteral(arg(args, 0), at+": Cert provider")
		if err != nil {
			return err
		}
		if certProvider != "aws" && certProvider != "gcp" {
			return fmt.Errorf(`%s: Cert provider must be "aws" or "gcp"`, at)
		}
		dnsExpr, err := a.initializerOf(a.bindingOfArg(arg(args, 1)), "the Cert's DNS", at)
		if err != nil {
			return err
		}
		if !isDNS(dnsExpr) {
			return fmt.Errorf("%s: the Cert's DNS must be a new DNS(...) declared in your project", at)
		}
		dns, err := dnsOf(dnsExpr)
		if err != nil {
			return err
		}
		region, _, err := a.readRegion(arg(args, 2), at+": Cert", "aws")
		if err != nil {
			return err
		}
		if certProvider == "gcp" && region != "" {
			return fmt.Errorf("%s: a gcp Cert is global; remove its region", at)
		}
		for _, c := range certOrder {
			if c.Domain == dns.Domain {
				return fmt.Errorf(`%s: a certificate for "%s" is already declared`, at, dns.Domain)
			}
		}
		options, err := a.readOptionsMap(arg(args, 2), "options", at+": Cert")
		if err != nil {
			return err
		}
		c := &Certificate{Provider: certProvider, Domain: dns.Domain, DNS: dns, Region: region, Options: options}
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
	subdomain := func(domain string, cert *Certificate, at, what string) error {
		if domain == cert.DNS.Zone {
			return fmt.Errorf(`%s: "%s" is the zone apex, which cannot be a CNAME; serve %s from a subdomain`, at, domain, what)
		}
		return nil
	}
	servedHost := func(cert *Certificate, optionsArg *tsfront.Node, at string) (string, error) {
		given, hasGiven, err := a.readStringOption(optionsArg, "domain", at+": CDN options")
		if err != nil {
			return "", err
		}
		host := cert.Domain
		if hasGiven {
			if host, err = normalizeHostname(given); err != nil {
				if _, ok := err.(*Unsupported); ok {
					return "", err
				}
				return "", fmt.Errorf("%s: %s", at, err.Error())
			}
		}
		if isWildcardDomain(cert.Domain) {
			if !hasGiven {
				return "", fmt.Errorf(`%s: the Cert is for "%s", so the CDN needs the hostname it serves: { domain: "files%s" }`, at, cert.Domain, cert.Domain[1:])
			}
			if !wildcardCovers(cert.Domain, host) {
				return "", fmt.Errorf(`%s: "%s" is not covered by "%s"; a wildcard covers exactly one label`, at, host, cert.Domain)
			}
		} else if hasGiven && host != cert.Domain {
			return "", fmt.Errorf(`%s: the CDN's domain "%s" is not the Cert's "%s"; use a wildcard Cert to serve other hostnames`, at, host, cert.Domain)
		}
		return host, nil
	}
	hostnames := map[string]string{}
	claimHost := func(host, at string) error {
		if earlier, ok := hostnames[host]; ok {
			return fmt.Errorf(`%s: "%s" is already served by the CDN at %s`, at, host, earlier)
		}
		hostnames[host] = at
		return nil
	}
	cdnCerts := map[*Certificate]bool{}

	var cdns []*CDN
	for _, cdnExpr := range siteCdns {
		at := a.where(cdnExpr)
		args := arguments(cdnExpr)
		optionsArg := arg(args, 2)
		cdnProvider, err := stringLiteral(arg(args, 0), at+": CDN provider")
		if err != nil {
			return err
		}
		if cdnProvider != "aws" && cdnProvider != "gcp" {
			return fmt.Errorf(`%s: CDN provider must be "aws" or "gcp"`, at)
		}
		cdnCert, err := certOf(a.bindingOfArg(arg(args, 1)), "the CDN's cert", at)
		if err != nil {
			return err
		}
		if cdnCert.Provider != cdnProvider {
			return fmt.Errorf(`%s: the CDN uses provider "%s" but its Cert uses "%s"`, at, cdnProvider, cdnCert.Provider)
		}
		if cdnCerts[cdnCert] && !isWildcardDomain(cdnCert.Domain) {
			return fmt.Errorf("%s: two CDNs cannot share a Cert unless it is a wildcard (*.example.com); give each its own domain", at)
		}
		cdnCerts[cdnCert] = true
		host, err := servedHost(cdnCert, optionsArg, at)
		if err != nil {
			return err
		}
		if err := claimHost(host, at); err != nil {
			return err
		}
		if err := subdomain(host, cdnCert, at, "the site"); err != nil {
			return err
		}
		if optionsArg == nil || optionsArg.Type != "object" {
			return fmt.Errorf("%s: CDN options must be an object literal with a bucket", at)
		}
		var store *Store
		for _, prop := range optionsArg.NamedChildren() {
			if prop.Type == "comment" {
				continue
			}
			if prop.Type == "spread_element" {
				return fmt.Errorf("%s: spread in CDN options cannot be analyzed", at)
			}
			if name, _ := propName(prop); name == "bucket" {
				store = nil
				if b := a.valueBinding(prop); b != nil && b.Decl != nil {
					store = a.stores[b.Decl]
				}
			}
		}
		if store == nil {
			return fmt.Errorf("%s: the CDN's bucket must be a BlobStore variable declared in your project", at)
		}
		resource := store.Resource
		if resource.Provider != cdnProvider {
			return fmt.Errorf(`%s: the CDN's bucket must use provider "%s"`, at, cdnProvider)
		}
		if cdnProvider == "gcp" {
			public := false
			for _, o := range resource.Options {
				if o.Key == "public_read" && o.Value == "true" {
					public = true
				}
			}
			if !public {
				return fmt.Errorf(`%s: a gcp CDN serves its bucket to anyone, so the bucket MUST say so: options: { public_read: "true" } makes every object in "%s" readable by everyone`, at, resource.Name)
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
		if cdnProvider == "aws" && strings.Contains(resource.Name, ".") {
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
		if cdnProvider == "aws" && cdnCert.Region != "" && cdnCert.Region != "us-east-1" {
			return fmt.Errorf("%s: a CDN needs its certificate in us-east-1, but the Cert says %s", at, cdnCert.Region)
		}
		cdnCert.Usage = "cdn"
		options, err := a.readCdnOptions(optionsArg, at+": CDN")
		if err != nil {
			return err
		}
		cdns = append(cdns, &CDN{Provider: cdnProvider, Domain: host, Certificate: cdnCert.Domain, Options: options, Bucket: resource.Name, Path: store.Path})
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
		if cdnCerts[cert] {
			return fmt.Errorf("%s: the router and the CDN cannot share a Cert; give each its own domain", routerAt)
		}
		if isWildcardDomain(cert.Domain) {
			return fmt.Errorf("%s: a wildcard Cert cannot serve the router through API Gateway; use a Cert for the exact domain, or serve the router through a CDN", routerAt)
		}
		if err := subdomain(cert.Domain, cert, routerAt, "the API"); err != nil {
			return err
		}
		if err := claimHost(cert.Domain, routerAt); err != nil {
			return err
		}
		if model.Provider != "aws" {
			return fmt.Errorf(`%s: serving the router on a Cert's domain uses API Gateway, which needs provider "aws", but the router uses "%s"`, routerAt, model.Provider)
		}
		if cert.Region != "" && cert.Region != model.Region {
			where := model.Region
			if where == "" {
				where = "the deploy region"
			}
			return fmt.Errorf("%s: the router's Cert must be in the function region (%s), but it says %s", routerAt, where, cert.Region)
		}
		if err := a.directCalls(model, routerAt, "a cert on the router", "drop the cert", "the cert's domain"); err != nil {
			return err
		}
		cert.Usage = "api"
		api = &API{Provider: "aws", Domain: cert.Domain}
	}
	if routerCdn != nil {
		at := a.where(routerCdn)
		args := arguments(routerCdn)
		optionsArg := arg(args, 2)
		provider, err := stringLiteral(arg(args, 0), at+": CDN provider")
		if err != nil {
			return err
		}
		if provider == "gcp" {
			return fmt.Errorf("%s: a gcp CDN serves a bucket only; a router origin is not supported", at)
		}
		if provider != "aws" {
			return fmt.Errorf(`%s: CDN provider must be "aws"`, at)
		}
		cert, err := certOf(a.bindingOfArg(arg(args, 1)), "the CDN's cert", at)
		if err != nil {
			return err
		}
		if cdnCerts[cert] && !isWildcardDomain(cert.Domain) {
			return fmt.Errorf("%s: two CDNs cannot share a Cert unless it is a wildcard (*.example.com); give each its own domain", at)
		}
		cdnCerts[cert] = true
		host, err := servedHost(cert, optionsArg, at)
		if err != nil {
			return err
		}
		if err := claimHost(host, at); err != nil {
			return err
		}
		if err := subdomain(host, cert, at, "the API"); err != nil {
			return err
		}
		if cert.Region != "" && cert.Region != "us-east-1" {
			return fmt.Errorf("%s: a CDN needs its certificate in us-east-1, but the Cert says %s", at, cert.Region)
		}
		if optionsArg == nil || optionsArg.Type != "object" {
			return fmt.Errorf("%s: CDN options must be an object literal with a router", at)
		}
		routerOK := false
		for _, prop := range optionsArg.NamedChildren() {
			if prop.Type == "comment" {
				continue
			}
			if prop.Type == "spread_element" {
				return fmt.Errorf("%s: spread in CDN options cannot be analyzed", at)
			}
			switch name, _ := propName(prop); name {
			case "bucket":
				return fmt.Errorf("%s: a CDN serves either a bucket or a router, not both", at)
			case "router":
				b := a.valueBinding(prop)
				routerOK = b != nil && (b.Kind == "const" || b.Kind == "let" || b.Kind == "var") && b.Init != nil && chainRoot(b.Init) == router
			}
		}
		if !routerOK {
			return fmt.Errorf("%s: the CDN's router must be the app's FunctionRouter, passed as a variable", at)
		}
		methodRouting, hasMethodRouting, err := a.readStringOption(optionsArg, "methodRouting", at+": CDN options")
		if err != nil {
			return err
		}
		if hasMethodRouting && methodRouting != "function" {
			return fmt.Errorf(`%s: methodRouting must be "function"`, at)
		}
		if model.Authenticated != "iam" {
			return fmt.Errorf(`%s: a CDN reaches functions through CloudFront origin access control, which needs authenticated: "iam"`, routerAt)
		}
		if model.jwt != nil && model.jwt.Header == "authorization" {
			return fmt.Errorf(`%s: with a CDN, jwtAuth needs a header other than "authorization" (for example { header: "x-auth-token" }); CloudFront origin access control signs requests to functions with that header`, routerAt)
		}
		if err := a.directCalls(model, routerAt, "a CDN", "drop the CDN", "the CDN's domain"); err != nil {
			return err
		}
		var routes []edgeRoute
		for _, fn := range model.Functions {
			for _, r := range fn.Routes {
				routes = append(routes, edgeRoute{r.Method, r.Path, fn.Name})
			}
		}
		conflicts, err := conflictingGroups(routes)
		if err != nil {
			return err
		}
		if len(conflicts) > 0 && !(hasMethodRouting && methodRouting == "function") {
			lines := make([]string, len(conflicts))
			for i, g := range conflicts {
				names := make([]string, len(g.functions))
				for j, f := range g.functions {
					names[j] = `"` + f + `"`
				}
				lines[i] = fmt.Sprintf("  %s is served by %s (%s)", g.pattern, strings.Join(names, " and "), strings.Join(g.methods, ", "))
			}
			message := append([]string{fmt.Sprintf("%s: CloudFront routes by path only, but these paths reach different functions:", at)}, lines...)
			message = append(message,
				"Choose one:",
				"  - serve the router through API Gateway: pass { cert } to the router instead of a CDN (about $1 per million requests, no extra charge for method routing);",
				"  - give each of those paths one function that handles every method;",
				`  - set methodRouting: "function" on the CDN: a CloudFront Function picks the function by method and path on every request (about $0.10 per million invocations after 2 million free a month, plus a little latency; check current CloudFront pricing).`,
			)
			return fmt.Errorf("%s", strings.Join(message, "\n"))
		}
		routedByFunction := hasMethodRouting && methodRouting == "function"
		behaviors := 0
		if !routedByFunction {
			if behaviors, err = behaviorCount(routes); err != nil {
				return err
			}
		}
		functions := map[string]bool{}
		for _, r := range routes {
			functions[r.function] = true
		}
		if behaviors > 25 || len(functions) > 25 {
			model.Warnings = append(model.Warnings, fmt.Sprintf("%s: %d behaviors and %d origins; a CloudFront distribution allows 25 of each by default, so request a quota increase", at, behaviors, len(functions)))
		}
		bodied := map[string]bool{}
		for _, r := range routes {
			if r.method == "*" {
				bodied["POST"], bodied["PUT"] = true, true
			} else if r.method == "POST" || r.method == "PUT" {
				bodied[r.method] = true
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
		options, err := a.readCdnOptions(optionsArg, at+": CDN")
		if err != nil {
			return err
		}
		api = &API{Provider: "aws", Domain: host, Via: "cloudfront", MethodRouting: routedByFunction, Options: options}
		if host != cert.Domain {
			api.Certificate = cert.Domain
		}
	}
	model.Certificates, model.CDNs, model.API = certOrder, cdns, api
	return nil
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
func (a *Analyzer) directCalls(model *Model, at, how, advice, domainOf string) error {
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
func LocaleCompare(a, b string) int { return icuCompare(a, b) }
