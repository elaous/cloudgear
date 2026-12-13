package functions

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/elaous/cloudgear/go/internal/httpx"
)

const (
	serverReadHeaderTimeout = 10 * time.Second
	// Whole-request read allowance: a 6 MB body at about 20 KB/s.
	serverReadTimeout = 5 * time.Minute
)

const placeholderOrigin = "http://router.invalid"

var (
	absoluteInput = regexp.MustCompile(`(?i)^(?:[a-z][a-z\d+.-]*://|//|\\\\)`)
	dotSegments   = regexp.MustCompile(`(?i)%2e`)
	cloudfrontRe  = regexp.MustCompile(`(?i)\.cloudfront\.net$`)
)

type targetKind string

const (
	kindLocal    targetKind = "local"
	kindAPI      targetKind = "api"
	kindCDN      targetKind = "cdn"
	kindFunction targetKind = "function"
)

type target struct {
	kind targetKind
	base string
}

type serving struct {
	mu     sync.Mutex
	server *http.Server
	origin string
}

// WithCert serves the routes of a Cert's domain through API Gateway at that domain.
func WithCert(domain string) RouterOption { return func(r *Router) { r.certDomain = domain } }

func (rt *Router) resolver() (func(*route) (target, bool), error) {
	mode, err := rt.Mode()
	if err != nil {
		return nil, err
	}
	var endpoints *Endpoints
	if mode == Remote {
		if endpoints, err = rt.remote.endpointsFor(rt.Provider); err != nil {
			return nil, err
		}
		if endpoints == nil {
			return nil, errors.New("Remote mode needs deployed endpoints; run cloudgear apply or pass endpoints")
		}
	}
	rt.serving.mu.Lock()
	local := rt.serving.origin
	rt.serving.mu.Unlock()
	var apiDomain string
	if endpoints != nil {
		apiDomain = rt.certDomain
		if apiDomain == "" && endpoints.API != nil {
			apiDomain = endpoints.API.Domain
		}
	}
	if apiDomain != "" {
		kind := kindAPI
		if rt.certDomain == "" && servedByCDN(endpoints.API) {
			kind = kindCDN
		}
		return func(*route) (target, bool) { return target{kind, "https://" + apiDomain}, true }, nil
	}
	if endpoints == nil && local == "" {
		return nil, errors.New("No deployed endpoints and the router is not listening; call Listen first")
	}
	return func(r *route) (target, bool) {
		base, kind := local, kindLocal
		if endpoints != nil {
			base, kind = endpoints.Routes[r.key], kindFunction
		}
		if base == "" {
			return target{}, false
		}
		return target{kind, strings.TrimSuffix(base, "/")}, true
	}, nil
}

func servedByCDN(api *EndpointsAPI) bool {
	if api == nil {
		return false
	}
	if api.Via != "" {
		return true
	}
	parsed, err := url.Parse(api.URL)
	return err == nil && api.URL != "" && cloudfrontRe.MatchString(parsed.Hostname())
}

// URLs maps each route name to its URL, with path parameters left as {placeholders}.
func (rt *Router) URLs() (map[string]string, error) {
	resolve, err := rt.resolver()
	if err != nil {
		return nil, err
	}
	urls := map[string]string{}
	for _, r := range rt.routes {
		if t, ok := resolve(r); ok {
			urls[r.name] = t.base + r.path
		}
	}
	return urls, nil
}

// URLFrom builds the URL of a named route, filling its path parameters.
func (rt *Router) URLFrom(name string, params map[string]any) (*url.URL, error) {
	return rt.routeURL(name, params, "")
}

func (rt *Router) routeURL(name string, params map[string]any, cdnBase string) (*url.URL, error) {
	var found *route
	for _, r := range rt.routes {
		if r.name == name {
			found = r
			break
		}
	}
	if found == nil {
		known := strings.Join(rt.Routes(), ", ")
		if known == "" {
			known = "none"
		}
		return nil, fmt.Errorf("No route named %q; known routes: %s", name, known)
	}
	var template string
	if cdnBase == "" {
		urls, err := rt.URLs()
		if err != nil {
			return nil, err
		}
		template = urls[name]
	} else {
		template = cdnBase + found.path
	}
	if template == "" {
		return nil, fmt.Errorf("Route %q has no URL yet; deploy it or call Listen first", name)
	}
	unused := map[string]bool{}
	for key := range params {
		unused[key] = true
	}
	var failure error
	filled := paramPattern.ReplaceAllStringFunc(template, func(match string) string {
		key := match[1 : len(match)-1]
		value, ok := params[key]
		if !ok {
			failure = fmt.Errorf("Route %q needs the path parameter %q", name, key)
			return match
		}
		delete(unused, key)
		text := fmt.Sprint(value)
		if text == "." || text == ".." {
			failure = fmt.Errorf("Path parameter %q of route %q cannot be %q", key, name, text)
			return match
		}
		return encodeURIComponent(text)
	})
	if failure != nil {
		return nil, failure
	}
	if len(unused) > 0 {
		keys := make([]string, 0, len(unused))
		for key := range unused {
			keys = append(keys, fmt.Sprintf("%q", key))
		}
		sort.Strings(keys)
		return nil, fmt.Errorf("Route %q has no path parameter %s", name, strings.Join(keys, ", "))
	}
	return url.Parse(filled)
}

// encodeURIComponent escapes like JavaScript's function of that name.
func encodeURIComponent(s string) string {
	var out strings.Builder
	for _, b := range []byte(s) {
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte("-_.!~*'()", b) >= 0 {
			out.WriteByte(b)
		} else {
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}

// FetchOptions configure Fetch.
type FetchOptions struct {
	// Defaults to the route's own method, GET for a "*" route.
	Method string
	Header http.Header
	// A string, []byte or io.Reader is sent as is; url.Values as a form; anything else as JSON.
	Body any
	// Appended to the URL: url.Values, map[string]string or a raw query string.
	Query any
	// Fills {placeholders} in the route's path; "." and ".." are refused.
	Params map[string]any
	// Bounds connect and response headers for this call, not the body; zero keeps the router's timeout. Negative is an error.
	Timeout time.Duration
}

func (o FetchOptions) validate() error {
	if o.Timeout < 0 {
		return fmt.Errorf("FetchOptions.Timeout must not be negative, got %s", o.Timeout)
	}
	return nil
}

// Fetch calls a route by name at its URL.
func (rt *Router) Fetch(ctx context.Context, name string, options FetchOptions) (*http.Response, error) {
	return rt.fetchRoute(ctx, name, options, "")
}

// FetchVia calls a route by name, or a path, through a CDN base URL.
func (rt *Router) FetchVia(ctx context.Context, base, input string, options FetchOptions) (*http.Response, error) {
	base = strings.TrimRight(base, "/")
	if strings.HasPrefix(input, "/") || strings.HasPrefix(input, `\`) || schemeURL.MatchString(input) {
		return rt.fetchPath(ctx, input, options, base)
	}
	return rt.fetchRoute(ctx, input, options, base)
}

// FetchPath calls the route matching a path and query, without a host.
func (rt *Router) FetchPath(ctx context.Context, input string, options FetchOptions) (*http.Response, error) {
	return rt.fetchPath(ctx, input, options, "")
}

func (rt *Router) httpClient() *http.Client {
	if rt.remote.client != nil {
		return rt.remote.client
	}
	return defaultClient
}

// do applies the header timeout: a per-call override, else the router's default unless WithHTTPClient is set.
func (rt *Router) do(req *http.Request, override time.Duration) (*http.Response, error) {
	timeout := override
	if timeout <= 0 && rt.remote.client == nil {
		timeout = rt.remote.timeout
		if timeout <= 0 {
			timeout = httpx.DefaultTimeout
		}
	}
	return httpx.Do(rt.httpClient(), req, timeout)
}

func (rt *Router) fetchRoute(ctx context.Context, name string, options FetchOptions, cdnBase string) (*http.Response, error) {
	if err := options.validate(); err != nil {
		return nil, err
	}
	target, err := rt.routeURL(name, options.Params, cdnBase)
	if err != nil {
		return nil, err
	}
	var routeMethod string
	for _, r := range rt.routes {
		if r.name == name {
			routeMethod = r.method
			break
		}
	}
	method := options.Method
	if method == "" {
		method = routeMethod
		if method == AnyMethod {
			method = "GET"
		}
	}
	if method, err = checkMethod(method); err != nil {
		return nil, err
	}
	switch q := options.Query.(type) {
	case nil:
	case url.Values:
		appendQuery(target, q)
	case map[string]string:
		values := url.Values{}
		for k, v := range q {
			values.Add(k, v)
		}
		appendQuery(target, values)
	case map[string]any:
		values := url.Values{}
		for k, v := range q {
			values.Add(k, fmt.Sprint(v))
		}
		appendQuery(target, values)
	case string:
		appendQuery(target, parseQuery(strings.TrimPrefix(q, "?")))
	default:
		return nil, errors.New("fetch query must be url.Values, a map or a string")
	}
	headers := http.Header{}
	for k, v := range options.Header {
		headers[http.CanonicalHeaderKey(k)] = v
	}
	var body []byte
	if options.Body != nil {
		if method == "GET" || method == "HEAD" {
			return nil, fmt.Errorf("A %s request cannot have a body", method)
		}
		if body, err = encodeBody(options.Body, headers); err != nil {
			return nil, err
		}
	}
	if cdnBase != "" {
		addCDNDigest(headers, method, body)
	} else if method == "POST" || method == "PUT" || method == "PATCH" {
		sum := sha256.Sum256(body)
		headers.Set("X-Amz-Content-Sha256", hex.EncodeToString(sum[:]))
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = headers
	return rt.do(req, options.Timeout)
}

func appendQuery(target *url.URL, values url.Values) {
	existing := target.Query()
	for k, vs := range values {
		for _, v := range vs {
			existing.Add(k, v)
		}
	}
	target.RawQuery = existing.Encode()
}

func encodeBody(body any, headers http.Header) ([]byte, error) {
	switch b := body.(type) {
	case string:
		return []byte(b), nil
	case []byte:
		return b, nil
	case io.Reader:
		return io.ReadAll(b)
	case url.Values:
		if headers.Get("Content-Type") == "" {
			headers.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		return []byte(b.Encode()), nil
	}
	text, err := marshal(body)
	if err != nil {
		return nil, fmt.Errorf("fetch body must be a string, bytes, url.Values or JSON-encodable: %w", err)
	}
	if headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", "application/json")
	}
	return text, nil
}

func checkMethod(method string) (string, error) {
	upper := strings.ToUpper(method)
	for _, m := range methods {
		if m == upper {
			return upper, nil
		}
	}
	return "", fmt.Errorf("Unsupported HTTP method %q, expected one of %s", method, strings.Join(methods, ", "))
}

func addCDNDigest(headers http.Header, method string, payload []byte) {
	hasBody := len(payload) > 0 || method == "POST" || method == "PUT" || method == "PATCH"
	if hasBody && headers.Get("X-Amz-Content-Sha256") == "" {
		sum := sha256.Sum256(payload)
		headers.Set("X-Amz-Content-Sha256", hex.EncodeToString(sum[:]))
	}
}

func (rt *Router) parseClientPath(input string) (*url.URL, error) {
	if absoluteInput.MatchString(input) {
		return nil, fmt.Errorf("fetch takes a path and query without a host, got %q; the router owns the host", input)
	}
	base, _ := url.Parse(placeholderOrigin)
	parsed, err := url.Parse(dotSegments.ReplaceAllString(input, "."))
	if err != nil {
		return nil, fmt.Errorf("Malformed path %q", input)
	}
	resolved := base.ResolveReference(parsed)
	if resolved.Path == "" {
		resolved.Path = "/"
	}
	if resolved.Host != base.Host {
		return nil, fmt.Errorf("fetch takes a path and query without a host, got %q; the router owns the host", input)
	}
	return resolved, nil
}

func (rt *Router) pickRoute(pathname, requested string) (*route, string, error) {
	var matches []*route
	for _, r := range rt.routes {
		_, ok, err := r.matcher.matchPath(pathname)
		if err != nil {
			return nil, "", fmt.Errorf("Malformed path %q", pathname)
		}
		if ok {
			matches = append(matches, r)
		}
	}
	if len(matches) == 0 {
		return nil, "", fmt.Errorf("No route matches %q", pathname)
	}
	var routeMethods []string
	seen := map[string]bool{}
	for _, r := range matches {
		if !seen[r.method] {
			seen[r.method] = true
			routeMethods = append(routeMethods, r.method)
		}
	}
	find := func(method string) *route {
		for _, r := range matches {
			if rt.acceptsMethod(r, method) {
				return r
			}
		}
		return nil
	}
	if requested == "" {
		var defaults []string
		dedupe := map[string]bool{}
		for _, m := range routeMethods {
			if m == AnyMethod {
				m = "GET"
			}
			if !dedupe[m] {
				dedupe[m] = true
				defaults = append(defaults, m)
			}
		}
		if len(defaults) > 1 {
			return nil, "", fmt.Errorf("%q matches routes for %s; pass Method", pathname, strings.Join(routeMethods, ", "))
		}
		return find(defaults[0]), defaults[0], nil
	}
	method, err := checkMethod(requested)
	if err != nil {
		return nil, "", err
	}
	r := find(method)
	if r == nil {
		return nil, "", fmt.Errorf("Method %s is not allowed for %q; allowed: %s", method, pathname, strings.Join(routeMethods, ", "))
	}
	return r, method, nil
}

func (rt *Router) fetchPath(ctx context.Context, input string, options FetchOptions, cdnBase string) (*http.Response, error) {
	if err := options.validate(); err != nil {
		return nil, err
	}
	parsed, err := rt.parseClientPath(input)
	if err != nil {
		return nil, err
	}
	picked, method, err := rt.pickRoute(parsed.EscapedPath(), options.Method)
	if err != nil {
		return nil, err
	}
	var t target
	if cdnBase != "" {
		t = target{kindCDN, cdnBase}
	} else {
		resolve, err := rt.resolver()
		if err != nil {
			return nil, err
		}
		var ok bool
		if t, ok = resolve(picked); !ok {
			return nil, fmt.Errorf("Route %q has no URL yet; deploy it or call Listen first", picked.name)
		}
	}
	headers := http.Header{}
	for k, v := range options.Header {
		headers[http.CanonicalHeaderKey(k)] = v
	}
	var body []byte
	if options.Body != nil {
		if method == "GET" || method == "HEAD" {
			return nil, fmt.Errorf("A %s request cannot have a body", method)
		}
		if body, err = encodeBodyRaw(options.Body); err != nil {
			return nil, err
		}
	}
	if t.kind == kindFunction {
		return rt.fetchFunctionURL(ctx, picked, parsed, method, headers, body)
	}
	hasBody := len(body) > 0 || method == "POST" || method == "PUT" || method == "PATCH"
	if t.kind == kindCDN {
		addCDNDigest(headers, method, body)
	}
	var reader io.Reader
	if hasBody {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, t.base+parsed.EscapedPath()+queryOf(parsed), reader)
	if err != nil {
		return nil, err
	}
	req.Header = headers
	return rt.do(req, options.Timeout)
}

func queryOf(u *url.URL) string {
	if u.RawQuery == "" {
		return ""
	}
	return "?" + u.RawQuery
}

func encodeBodyRaw(body any) ([]byte, error) {
	switch b := body.(type) {
	case string:
		return []byte(b), nil
	case []byte:
		return b, nil
	case io.Reader:
		return io.ReadAll(b)
	}
	return nil, errors.New("FetchPath body must be a string, bytes or a reader")
}

func (rt *Router) fetchFunctionURL(ctx context.Context, picked *route, parsed *url.URL, method string, headers http.Header, body []byte) (*http.Response, error) {
	params, _, err := picked.matcher.matchPath(parsed.EscapedPath())
	if err != nil {
		return nil, errors.New("Malformed request body")
	}
	parsedBody, hasBody, err := parseBody(string(body), headers.Get("Content-Type"))
	if err != nil {
		return nil, errors.New("Malformed request body")
	}
	req, err := http.NewRequestWithContext(ctx, method, placeholderOrigin+parsed.EscapedPath()+queryOf(parsed), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = headers
	request := &Request{Input: buildInput(parsedBody, hasBody, parseQuery(parsed.RawQuery), params), Params: params}
	result := rt.callFunction(ctx, picked, request, req, body)
	return result.response(), nil
}

// response turns a result into an *http.Response.
func (r Result) response() *http.Response {
	header := http.Header{}
	for k, v := range r.Headers {
		header.Set(k, v)
	}
	for _, cookie := range r.Cookies {
		header.Add("Set-Cookie", cookie)
	}
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", r.Status, http.StatusText(r.Status)),
		StatusCode:    r.Status,
		Header:        header,
		Body:          io.NopCloser(strings.NewReader(r.Body)),
		ContentLength: int64(len(r.Body)),
		Proto:         "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
	}
}

// Listen serves the routes on addr (default ":$PORT" or ":3000") and returns their URLs.
// It does nothing inside AWS Lambda.
func (rt *Router) Listen(addr string) (map[string]string, error) {
	if os.Getenv("AWS_LAMBDA_FUNCTION_NAME") != "" {
		return map[string]string{}, nil
	}
	mode, err := rt.Mode()
	if err != nil {
		return nil, err
	}
	if mode == Remote {
		if endpoints, err := rt.remote.endpointsFor(rt.Provider); err != nil || endpoints == nil {
			if err == nil {
				err = errors.New("Remote mode needs deployed endpoints; run cloudgear apply or pass endpoints")
			}
			return nil, err
		}
	}
	if addr == "" {
		port := os.Getenv("PORT")
		if port == "" {
			port = "3000"
		}
		addr = ":" + port
	}
	rt.serving.mu.Lock()
	running := rt.serving.server != nil
	rt.serving.mu.Unlock()
	if running {
		return nil, errors.New("The router is already listening; call Close first")
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	server := &http.Server{Handler: rt, ReadHeaderTimeout: serverReadHeaderTimeout, ReadTimeout: serverReadTimeout, IdleTimeout: 120 * time.Second}
	rt.serving.mu.Lock()
	rt.serving.server = server
	rt.serving.origin = "http://localhost:" + port
	origin := rt.serving.origin
	rt.serving.mu.Unlock()
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("cloudgear: %v", err)
		}
	}()
	log.Printf("cloudgear: %d route(s) on %s (%s)", len(rt.routes), origin, mode)
	return rt.URLs()
}

// Close stops the server started by Listen.
func (rt *Router) Close(ctx context.Context) error {
	rt.serving.mu.Lock()
	server := rt.serving.server
	rt.serving.server, rt.serving.origin = nil, ""
	rt.serving.mu.Unlock()
	if server == nil {
		return nil
	}
	return server.Shutdown(ctx)
}
