package functions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
)

var schemeURL = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

// Handler answers a route. A *Response, an *Error or any JSON-encodable value is a valid outcome.
type Handler func(ctx context.Context, req *Request) (any, error)

// Authenticator returns the caller, nil for an unauthenticated one, or an error when it cannot decide.
type Authenticator func(r *http.Request) (*Principal, error)

type route struct {
	method      string
	path        string
	key         string
	name        string
	public      bool
	wantRequest bool
	schedules   []Schedule
	events      []string
	matcher     compiledPath
	handler     Handler
}

// Router declares HTTP routes and serves them in process.
type Router struct {
	Provider string

	authenticate Authenticator
	limiter      *limiter
	remote       remoteConfig
	certDomain   string
	serving      serving
	limitErr     error
	timeoutErr   error
	artifact     *artifact
	routes       []*route
}

// RouterOption configures New.
type RouterOption func(*Router)

// WithAuthenticator sets the hook every non-public route runs before its handler.
func WithAuthenticator(authenticate Authenticator) RouterOption {
	return func(r *Router) { r.authenticate = authenticate }
}

// WithRateLimit limits requests per client before routing; see RateLimit.
func WithRateLimit(limit RateLimit) RouterOption {
	return func(r *Router) { r.limiter, r.limitErr = newLimiter(limit) }
}

// New creates a Router for a provider: "aws", "gcp" or "azure".
func New(provider string, options ...RouterOption) (*Router, error) {
	switch provider {
	case "aws", "gcp", "azure":
	default:
		return nil, fmt.Errorf(`Provider must be "aws", "gcp" or "azure", got %q`, provider)
	}
	r := &Router{Provider: provider}
	for _, option := range options {
		option(r)
	}
	if r.limitErr != nil {
		return nil, r.limitErr
	}
	if r.timeoutErr != nil {
		return nil, r.timeoutErr
	}
	if r.artifact != nil {
		if err := r.artifact.check(); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// RouteOption configures URL.
type RouteOption func(*route)

// WithName names a route; the default is "<METHOD> <path>".
func WithName(name string) RouteOption { return func(r *route) { r.name = name } }

// Public makes a route skip the authenticator.
func Public() RouteOption { return func(r *route) { r.public = true } }

// WithRequest hands the handler the original *http.Request and its raw body.
func WithRequest() RouteOption { return func(r *route) { r.wantRequest = true } }

// Schedule runs a handler on a UTC cron expression, with optional query parameters.
type Schedule struct {
	Expression string
	Query      map[string]string
}

// WithSchedule runs the route's handler on a five-field UTC cron expression.
func WithSchedule(expression string, query ...map[string]string) RouteOption {
	return func(r *route) {
		s := Schedule{Expression: expression}
		if len(query) > 0 {
			s.Query = query[0]
		}
		r.schedules = append(r.schedules, s)
	}
}

// OnEvent runs the route's handler for bus events of that detail type.
func OnEvent(eventType string) RouteOption {
	return func(r *route) { r.events = append(r.events, eventType) }
}

// URL registers a route; method is a HTTP method in either case or "*".
func (rt *Router) URL(method, path string, handler Handler, options ...RouteOption) error {
	m, err := checkRouteMethod(method)
	if err != nil {
		return err
	}
	key := routeKey(m, path)
	for _, existing := range rt.routes {
		if existing.key == key {
			return fmt.Errorf("Route %q is already registered", key)
		}
	}
	if handler == nil {
		return fmt.Errorf("Route %q: handler must not be nil", key)
	}
	matcher, err := compilePath(path)
	if err != nil {
		return err
	}
	r := &route{method: m, path: path, key: key, name: key, matcher: matcher, handler: handler}
	for _, option := range options {
		option(r)
	}
	if r.name == "" {
		return fmt.Errorf("Route %q: name must not be empty", key)
	}
	if strings.HasPrefix(r.name, "/") || strings.HasPrefix(r.name, `\`) || schemeURL.MatchString(r.name) {
		return fmt.Errorf(`Route %q: name %q must not start with "/" or "\" or look like a URL; fetch would read it as a path`, key, r.name)
	}
	for i, s := range r.schedules {
		normalized, err := NormalizeCron(s.Expression)
		if err != nil {
			return fmt.Errorf("Route %q: %w", key, err)
		}
		r.schedules[i].Expression = normalized
	}
	for _, eventType := range r.events {
		if eventType == "" {
			return fmt.Errorf("Route %q: event type must not be empty", key)
		}
	}
	for _, existing := range rt.routes {
		if existing.name == r.name {
			return fmt.Errorf("Route name %q is already used; pass WithName to tell routes apart", r.name)
		}
	}
	rt.routes = append(rt.routes, r)
	return nil
}

// Routes lists the registered route names in declaration order.
func (rt *Router) Routes() []string {
	names := make([]string, len(rt.routes))
	for i, r := range rt.routes {
		names[i] = r.name
	}
	return names
}

func (rt *Router) acceptsMethod(r *route, method string) bool {
	if r.method == method {
		return true
	}
	if r.method != AnyMethod {
		return false
	}
	for _, other := range rt.routes {
		if other.method == method && other.matcher.source == r.matcher.source {
			return false
		}
	}
	return true
}

// ServeHTTP serves the routes in process.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	write(w, rt.handle(r))
}

func write(w http.ResponseWriter, result Result) {
	for name, value := range result.Headers {
		w.Header().Set(name, value)
	}
	for _, cookie := range result.Cookies {
		w.Header().Add("Set-Cookie", cookie)
	}
	w.WriteHeader(result.Status)
	if result.Body != "" {
		_, _ = io.WriteString(w, result.Body)
	}
}

func (rt *Router) handle(r *http.Request) Result {
	if r.ContentLength > MaxBodyBytes {
		return errorResult(413, "Payload too large")
	}
	if r.Body != nil && r.Body != http.NoBody {
		r.Body = http.MaxBytesReader(nil, r.Body, MaxBodyBytes)
		if r.ContentLength < 0 {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					return errorResult(413, "Payload too large")
				}
				return errorResult(400, "Malformed request body")
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			r.ContentLength = int64(len(raw))
		}
	}
	if rt.limiter != nil {
		if limited := rt.limiter.check(r); limited != nil {
			return *limited
		}
	}
	if result, ok := rt.serve(r, r.Method); ok {
		return result
	}
	if r.Method == http.MethodHead {
		if result, ok := rt.serve(r, http.MethodGet); ok {
			result.Body = ""
			return result
		}
	}
	return rt.notFound(r)
}

// serve runs the first route accepting method; ok is false when none does.
func (rt *Router) serve(r *http.Request, method string) (result Result, ok bool) {
	for _, candidate := range rt.routes {
		params, matched, err := candidate.matcher.matchPath(r.URL.EscapedPath())
		if err != nil {
			return errorResult(400, "Malformed path"), true
		}
		if !matched || !rt.acceptsMethod(candidate, method) {
			continue
		}
		result = rt.dispatch(candidate, r, params)
		if r.Method == http.MethodHead && candidate.method != http.MethodHead {
			result.Body = ""
		}
		return result, true
	}
	return Result{}, false
}

func (rt *Router) notFound(r *http.Request) Result {
	return rt.notFoundAt(r.URL.EscapedPath())
}

func (rt *Router) notFoundAt(path string) Result {
	allowed := map[string]bool{}
	for _, candidate := range rt.routes {
		_, matched, err := candidate.matcher.matchPath(path)
		if err != nil {
			return errorResult(400, "Malformed path")
		}
		if matched && candidate.method != AnyMethod {
			allowed[candidate.method] = true
		}
	}
	if len(allowed) == 0 {
		return errorResult(404, "Not found")
	}
	allowed[http.MethodHead] = allowed[http.MethodHead] || allowed[http.MethodGet]
	var listed []string
	for _, method := range methods {
		if allowed[method] {
			listed = append(listed, method)
		}
	}
	result := errorResult(405, "Not found")
	result.Headers["allow"] = strings.Join(listed, ", ")
	return result
}

// MaxBodyBytes is the request body limit; larger bodies answer 413.
const MaxBodyBytes = 6 * 1024 * 1024

func (rt *Router) dispatch(candidate *route, r *http.Request, params map[string]string) Result {
	request := &Request{Params: params}
	if rt.authenticate != nil && !candidate.public {
		principal, err := rt.authenticate(r)
		if err != nil {
			log.Printf("cloudgear: authentication failed: %v", err)
			return errorResult(503, "Authentication unavailable")
		}
		if principal == nil {
			result := errorResult(401, "Unauthorized")
			result.Headers["www-authenticate"] = "Bearer"
			return result
		}
		request.Auth = principal
	}
	var raw []byte
	if r.Body != nil {
		var err error
		if raw, err = io.ReadAll(http.MaxBytesReader(nil, r.Body, MaxBodyBytes)); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return errorResult(413, "Payload too large")
			}
			return errorResult(400, "Malformed request body")
		}
	}
	input, err := plainInput(string(raw), r.Header.Get("Content-Type"), r.URL.RawQuery, params)
	if err != nil {
		return errorResult(400, "Malformed request body")
	}
	request.Input = input
	if candidate.wantRequest {
		request.attach(r, raw)
	}
	mode, err := rt.Mode()
	if err != nil {
		log.Printf("cloudgear: %v", err)
		return errorResult(502, "Function unreachable")
	}
	if mode == Remote {
		return rt.callFunction(r.Context(), candidate, request, r, raw)
	}
	return invoke(r.Context(), candidate.handler, request)
}

func invoke(ctx context.Context, handler Handler, request *Request) (result Result) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("cloudgear: handler panic: %v", recovered)
			result = errorResult(500, "Internal Server Error")
		}
	}()
	output, err := handler(ctx, request)
	if err != nil {
		var failure *Error
		if errors.As(err, &failure) {
			if failure.Status < 100 || failure.Status > 999 {
				return errorResult(500, "Internal Server Error")
			}
			return errorResult(failure.Status, failure.Message)
		}
		log.Printf("cloudgear: handler error: %v", err)
		return errorResult(500, "Internal Server Error")
	}
	return toResult(output)
}
