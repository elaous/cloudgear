package cdn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/dns"
	"github.com/elaous/cloudgear/go/functions"
	"github.com/elaous/cloudgear/go/internal/httpx"
)

type State string

const (
	StateNone      State = "none"
	StateDeploying State = "deploying"
	StateDeployed  State = "deployed"
)

// Info is what a provider reports about the CDN of a domain.
type Info struct {
	State State
	ID    string
	URL   string
}

// Driver looks up the CDN of a domain.
type Driver interface {
	Describe(ctx context.Context, domain string) (Info, error)
}

// DriverFactory makes the driver of a provider.
type DriverFactory func(ctx context.Context) (Driver, error)

var (
	driverMu  sync.RWMutex
	factories = map[string]DriverFactory{"aws": newCloudFrontDriver, "gcp": newGcpDriver}
)

// RegisterDriver sets the driver factory of a provider.
func RegisterDriver(provider string, factory DriverFactory) {
	driverMu.Lock()
	defer driverMu.Unlock()
	factories[provider] = factory
}

func createDriver(ctx context.Context, provider string) (Driver, error) {
	if os.Getenv("CLOUDGEAR_CDN_DRIVER") == "memory" {
		return NewMemoryDriver(), nil
	}
	driverMu.RLock()
	factory := factories[provider]
	driverMu.RUnlock()
	if factory == nil {
		return nil, fmt.Errorf("No CDN driver for provider %q; register one with RegisterDriver()", provider)
	}
	return factory(ctx)
}

// Price classes of a CloudFront distribution.
const (
	PriceClass100 = "PriceClass_100"
	PriceClass200 = "PriceClass_200"
	PriceClassAll = "PriceClass_All"
)

// KeepWebACL keeps the web ACL the distribution already has.
const KeepWebACL = "true"

// Options say what a CDN serves; exactly one of Bucket and Router.
type Options struct {
	Bucket *blob.Store
	Router *functions.Router
	// Hostname on a wildcard Cert.
	Domain string
	// KeepWebACL, or a WAFv2 web ACL ARN in us-east-1.
	WebACL     string
	PriceClass string
	// Resolver is "pnm" (the default) or "path"; routers only.
	Resolver string
	Driver   Driver
}

// CDN does nothing at runtime; it reports what cloudgear apply deployed.
type CDN struct {
	Provider string
	Cert     *Cert
	Options  Options

	mu     sync.Mutex
	driver Driver
}

// New declares a CDN and checks that its parts agree.
func New(provider string, cert *Cert, options Options) (*CDN, error) {
	if cert == nil {
		return nil, errors.New("A CDN needs a Cert")
	}
	if !supported(provider) {
		return nil, fmt.Errorf("CDN provider %q is not supported yet (supported: %s)", provider, supportedProviders)
	}
	if cert.Provider != provider {
		return nil, fmt.Errorf("The CDN uses provider %q but its certificate uses %q", provider, cert.Provider)
	}
	if (options.Bucket == nil) == (options.Router == nil) {
		return nil, errors.New("A CDN serves either a bucket or a router: give exactly one of `Bucket` and `Router`")
	}
	if options.Bucket != nil && options.Bucket.Provider() != provider {
		return nil, fmt.Errorf("The CDN uses provider %q but its bucket uses %q", provider, options.Bucket.Provider())
	}
	if options.Router != nil && options.Router.Provider != provider {
		return nil, fmt.Errorf("The CDN uses provider %q but its router uses %q", provider, options.Router.Provider)
	}
	if provider == "gcp" {
		if options.Router != nil {
			return nil, errors.New("A gcp CDN serves a bucket only: a router origin is not supported")
		}
		var only []string
		if options.PriceClass != "" {
			only = append(only, "PriceClass")
		}
		if options.WebACL != "" {
			only = append(only, "WebACL")
		}
		if options.Resolver != "" {
			only = append(only, "Resolver")
		}
		if len(only) > 0 {
			return nil, fmt.Errorf("%s only apply to a CloudFront CDN", strings.Join(only, ", "))
		}
	}
	if options.Resolver != "" && options.Router == nil {
		return nil, errors.New("Resolver only applies to a CDN that serves a router")
	}
	if options.Resolver != "" && options.Resolver != "path" && options.Resolver != "pnm" {
		return nil, fmt.Errorf(`Resolver must be "path" or "pnm", got %q`, options.Resolver)
	}
	domain := cert.Domain()
	if dns.IsWildcardDomain(domain) {
		if options.Domain == "" {
			return nil, fmt.Errorf(`The Cert is for %q, so the CDN needs the hostname it serves: Domain: "files%s"`, domain, domain[1:])
		}
		host, err := dns.NormalizeHostname(options.Domain)
		if err != nil {
			return nil, err
		}
		if !dns.WildcardCovers(domain, host) {
			return nil, fmt.Errorf("%q is not covered by %q: a wildcard covers exactly one label", host, domain)
		}
	} else if options.Domain != "" {
		host, err := dns.NormalizeHostname(options.Domain)
		if err != nil {
			return nil, err
		}
		if host != domain {
			return nil, fmt.Errorf("The CDN's domain %q is not the Cert's %q; use a wildcard Cert to serve other hostnames", options.Domain, domain)
		}
	}
	return &CDN{Provider: provider, Cert: cert, Options: options, driver: options.Driver}, nil
}

// Resolver builds the path and query that Fetch takes for a router CDN.
type Resolver struct {
	Name string
}

// Resolver reports which resolver the CDN uses.
func (c *CDN) Resolver() Resolver {
	if c.Options.Resolver == "" {
		return Resolver{Name: "pnm"}
	}
	return Resolver{Name: c.Options.Resolver}
}

// URLFor returns path with query appended, as Fetch takes it.
func (Resolver) URLFor(path string, query url.Values) (string, error) {
	target, err := objectPath(path)
	if err != nil {
		return "", err
	}
	if len(query) == 0 {
		return target, nil
	}
	separator := "?"
	if strings.Contains(target, "?") {
		separator = "&"
	}
	return target + separator + query.Encode(), nil
}

// Domain is the hostname the CDN serves.
func (c *CDN) Domain() string {
	if c.Options.Domain != "" {
		if host, err := dns.NormalizeHostname(c.Options.Domain); err == nil {
			return host
		}
	}
	return c.Cert.Domain()
}

// URL is the deployed address; it fails until the CDN is deployed.
func (c *CDN) URL(ctx context.Context) (string, error) {
	if deployed := readDeployedCDN(c.Domain()); deployed != "" {
		return deployed, nil
	}
	info, err := c.Status(ctx)
	if err != nil {
		return "", err
	}
	if info.URL == "" {
		return "", fmt.Errorf("The CDN for %q is not deployed; run cloudgear apply", c.Domain())
	}
	return info.URL, nil
}

// Status reports what cloudgear apply deployed.
func (c *CDN) Status(ctx context.Context) (Info, error) {
	c.mu.Lock()
	if c.driver == nil {
		driver, err := createDriver(ctx, c.Provider)
		if err != nil {
			c.mu.Unlock()
			return Info{}, err
		}
		c.driver = driver
	}
	driver := c.driver
	c.mu.Unlock()
	return driver.Describe(ctx, c.Domain())
}

// Fetch calls a route name or path of a router, or an object path of a bucket, through the CDN.
func (c *CDN) Fetch(ctx context.Context, input string, options functions.FetchOptions) (*http.Response, error) {
	base, err := c.URL(ctx)
	if err != nil {
		return nil, err
	}
	if c.Options.Router != nil {
		return c.Options.Router.FetchVia(ctx, base, input, options)
	}
	if options.Timeout < 0 {
		return nil, fmt.Errorf("FetchOptions.Timeout must not be negative, got %s", options.Timeout)
	}
	method := strings.ToUpper(options.Method)
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodHead {
		return nil, fmt.Errorf("A CDN serving a bucket is read-only: %s is not allowed, use GET or HEAD", method)
	}
	if options.Body != nil {
		return nil, fmt.Errorf("A %s request cannot have a body", method)
	}
	target, err := objectPath(input)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+target, nil)
	if err != nil {
		return nil, err
	}
	for name, values := range options.Header {
		req.Header[name] = values
	}
	timeout := options.Timeout
	if timeout == 0 {
		timeout = httpx.DefaultTimeout
	}
	return httpx.Do(httpx.Client(), req, timeout)
}

var (
	absoluteInput = regexp.MustCompile(`(?i)^(?:[a-z][a-z\d+.-]*://|//|\\\\)`)
	controlChars  = regexp.MustCompile(`[\t\r\n]`)
	parentSegment = regexp.MustCompile(`(?i)^(?:\.|%2e){2}$`)
	currentSegmnt = regexp.MustCompile(`(?i)^(?:\.|%2e)$`)
	splitSegments = regexp.MustCompile(`[/\\]`)
)

const objectOrigin = "http://cdn.invalid"
const querySafe = "/:@!$&()*+,;=-._~?\\"
const safeBytes = "/:@!$&'()*+,;=-._~"

func isHex(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F'
}

func escapeBytes(text, safe string) string {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		b := text[i]
		if b == '%' && i+2 < len(text) && isHex(text[i+1]) && isHex(text[i+2]) {
			out.WriteByte(b)
		} else if b != '%' && b < 0x80 && (b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte(safe, b) >= 0) {
			out.WriteByte(b)
		} else {
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}

func objectPath(given string) (string, error) {
	input := controlChars.ReplaceAllString(given, "")
	message := fmt.Errorf(`fetch takes an object path, got "%s"; the CDN owns the host`, given)
	if absoluteInput.MatchString(input) {
		return "", message
	}
	rooted := input
	if !strings.HasPrefix(rooted, "/") {
		rooted = "/" + rooted
	}
	pathPart := rooted
	if i := strings.IndexAny(pathPart, "?#"); i >= 0 {
		pathPart = pathPart[:i]
	}
	depth := 0
	for _, segment := range splitSegments.Split(pathPart, -1) {
		switch {
		case parentSegment.MatchString(segment):
			depth--
			if depth < 0 {
				return "", fmt.Errorf(`"%s" leaves the CDN's root`, given)
			}
		case segment != "" && !currentSegmnt.MatchString(segment):
			depth++
		}
	}
	text, _, _ := strings.Cut(rooted, "#")
	path, query, hasQuery := strings.Cut(text, "?")
	segments := strings.Split(strings.ReplaceAll(path, `\`, "/"), "/")
	for i, segment := range segments {
		switch {
		case parentSegment.MatchString(segment):
			segments[i] = ".."
		case currentSegmnt.MatchString(segment):
			segments[i] = "."
		}
	}
	ref := escapeBytes(strings.Join(segments, "/"), safeBytes)
	if hasQuery {
		ref += "?" + escapeBytes(query, querySafe)
	}
	base, _ := url.Parse(objectOrigin)
	parsed, err := url.Parse(ref)
	if err != nil {
		return "", message
	}
	resolved := base.ResolveReference(parsed)
	if resolved.Scheme+"://"+resolved.Host != objectOrigin {
		return "", message
	}
	out := resolved.EscapedPath()
	if resolved.RawQuery != "" {
		out += "?" + resolved.RawQuery
	}
	return out, nil
}

type deployedFile struct {
	CDN *struct {
		Domain string `json:"domain"`
		URL    string `json:"url"`
	} `json:"cdn"`
	CDNs map[string]struct {
		URL string `json:"url"`
	} `json:"cdns"`
	API *struct {
		Domain string `json:"domain"`
		URL    string `json:"url"`
		Via    string `json:"via"`
	} `json:"api"`
}

var cloudFrontHost = regexp.MustCompile(`(?i)\.cloudfront\.net$`)

func readDeployedCDN(domain string) string {
	file := os.Getenv("CLOUDGEAR_ENDPOINTS_FILE")
	if file == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return ""
		}
		file = findUp(cwd, ".cloudgear/endpoints.json")
	}
	data, err := os.ReadFile(file)
	if file == "" || err != nil {
		return ""
	}
	var parsed deployedFile
	if json.Unmarshal(data, &parsed) != nil {
		return ""
	}
	if own := parsed.CDNs[domain]; own.URL != "" {
		return own.URL
	}
	if parsed.CDN != nil && parsed.CDN.Domain == domain && parsed.CDN.URL != "" {
		return parsed.CDN.URL
	}
	if api := parsed.API; api != nil && api.Domain != "" {
		if host, err := dns.NormalizeHostname(api.Domain); err == nil && host == domain {
			if api.Via == "cloudfront" {
				return "https://" + domain
			}
			if u, err := url.Parse(api.URL); err == nil && api.URL != "" && cloudFrontHost.MatchString(u.Hostname()) {
				return "https://" + domain
			}
		}
	}
	return ""
}

func findUp(dir, relative string) string {
	for current := dir; ; current = filepath.Dir(current) {
		candidate := filepath.Join(current, relative)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		for _, marker := range []string{"package.json", "go.mod", "pyproject.toml"} {
			if _, err := os.Stat(filepath.Join(current, marker)); err == nil {
				return ""
			}
		}
		if filepath.Dir(current) == current {
			return ""
		}
	}
}
