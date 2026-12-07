package functions

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
)

// InvokeContentType marks a router-to-function call that carries the already-parsed input.
const InvokeContentType = "application/vnd.cloudgear.invoke+json"

// RouteHeader names the route a router call targets.
const RouteHeader = "x-cloudgear-route"

// LambdaResponse is the Lambda function URL response shape.
type LambdaResponse struct {
	StatusCode int               `json:"statusCode"`
	Headers    map[string]string `json:"headers"`
	Cookies    []string          `json:"cookies,omitempty"`
	Body       string            `json:"body"`
	IsBase64   bool              `json:"isBase64Encoded,omitempty"`
}

type functionURLEvent struct {
	RawPath         string            `json:"rawPath"`
	RawQueryString  string            `json:"rawQueryString"`
	Cookies         []string          `json:"cookies"`
	Headers         map[string]string `json:"headers"`
	Body            string            `json:"body"`
	IsBase64Encoded bool              `json:"isBase64Encoded"`
	RequestContext  struct {
		HTTP struct {
			Method string `json:"method"`
		} `json:"http"`
	} `json:"requestContext"`
}

type invokePayload struct {
	Input   map[string]any  `json:"input"`
	Context json.RawMessage `json:"context"`
	Request json.RawMessage `json:"request"`
}

type forwardedContext struct {
	Auth *struct {
		Subject string         `json:"subject"`
		Claims  map[string]any `json:"claims"`
	} `json:"auth"`
}

type forwardedRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

type lambdaConfig struct {
	trustContext bool
	routeName    string
	prepare      func(context.Context) error
}

// Prepare runs once before the first event; a failure is retried on the next event.
func Prepare(prepare func(context.Context) error) LambdaOption {
	return func(c *lambdaConfig) { c.prepare = prepare }
}

type preparation struct {
	mu   sync.Mutex
	done bool
}

func (p *preparation) run(ctx context.Context, prepare func(context.Context) error) error {
	if prepare == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done {
		return nil
	}
	if err := prepare(ctx); err != nil {
		return err
	}
	p.done = true
	return nil
}

// LambdaRoute names the route that scheduled and bus events run; by default the only route
// declaring a schedule, or the first declaring the event's type.
func LambdaRoute(name string) LambdaOption { return func(c *lambdaConfig) { c.routeName = name } }

// LambdaOption configures LambdaHandler.
type LambdaOption func(*lambdaConfig)

// TrustContext accepts the principal and original request a router sends; safe only when
// IAM authenticates the callers.
func TrustContext() LambdaOption { return func(c *lambdaConfig) { c.trustContext = true } }

// LambdaHandler serves Lambda function URL events through the router's routes. Pass it to
// lambda.Start from github.com/aws/aws-lambda-go/lambda.
func (rt *Router) LambdaHandler(options ...LambdaOption) func(context.Context, json.RawMessage) (*LambdaResponse, error) {
	var config lambdaConfig
	for _, option := range options {
		option(&config)
	}
	var prepared preparation
	return func(ctx context.Context, raw json.RawMessage) (*LambdaResponse, error) {
		var event functionURLEvent
		if err := json.Unmarshal(raw, &event); err != nil || event.RequestContext.HTTP.Method == "" {
			if err := prepared.run(ctx, config.prepare); err != nil {
				return nil, err
			}
			return rt.serveAsync(ctx, raw, config)
		}
		if err := prepared.run(ctx, config.prepare); err != nil {
			log.Printf("cloudgear: preparation failed: %v", err)
			return toLambda(errorResult(500, "Function initialization failed")), nil
		}
		return toLambda(rt.serveEvent(ctx, &event, config)), nil
	}
}

func toLambda(result Result) *LambdaResponse {
	headers := result.Headers
	if headers == nil {
		headers = map[string]string{}
	}
	response := &LambdaResponse{StatusCode: result.Status, Headers: headers, Cookies: result.Cookies, Body: result.Body}
	if result.Binary {
		response.Body, response.IsBase64 = base64.StdEncoding.EncodeToString([]byte(result.Body)), true
	}
	return response
}

func (rt *Router) serveEvent(ctx context.Context, event *functionURLEvent, config lambdaConfig) Result {
	headers := make(map[string]string, len(event.Headers))
	for key, value := range event.Headers {
		headers[strings.ToLower(key)] = value
	}
	method := strings.ToUpper(event.RequestContext.HTTP.Method)
	contentType := headers["content-type"]
	invoked := strings.HasPrefix(contentType, InvokeContentType)

	// Failures found while reading the request are answered after authentication.
	var early *Result
	fail := func(status int, message string) {
		if early == nil {
			result := errorResult(status, message)
			early = &result
		}
	}

	raw := []byte(event.Body)
	if event.IsBase64Encoded {
		var err error
		if raw, err = base64.StdEncoding.DecodeString(event.Body); err != nil {
			fail(400, "Malformed request body")
		}
	}
	text := event.Body
	if event.IsBase64Encoded {
		text = lossyUTF8(raw)
	}
	httpRequest := eventRequest(ctx, event, headers, method, raw)

	var payload invokePayload
	var original *forwardedRequest
	var forwarded forwardedContext
	routePath, routeMethod := event.RawPath, method
	if invoked && early == nil {
		if err := json.Unmarshal([]byte(orEmptyObject(text)), &payload); err != nil || payload.Input == nil {
			fail(400, "Malformed invoke payload: expected { input, context }")
		} else if config.trustContext {
			_ = json.Unmarshal(payload.Context, &forwarded)
			var candidate forwardedRequest
			if json.Unmarshal(payload.Request, &candidate) == nil && candidate.Method != "" && candidate.URL != "" {
				path, err := requestPath(candidate.URL)
				if err != nil {
					fail(400, "Malformed invoke payload: expected { input, context }")
				} else {
					original, routePath, routeMethod = &candidate, path, strings.ToUpper(candidate.Method)
				}
			}
		}
	}

	candidate, params, headOnly, err := rt.lookup(routeMethod, routePath)
	if err != nil {
		fail(400, "Malformed path")
	}

	request := &Request{Params: params}
	if rt.authenticate != nil && (candidate == nil || !candidate.public) {
		principal, err := rt.authenticate(httpRequest)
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
	if early != nil {
		return *early
	}
	if candidate == nil {
		return errorResult(404, "Not found")
	}

	if invoked {
		request.Input = payload.Input
		if request.Auth == nil && forwarded.Auth != nil {
			request.Auth = &Principal{Subject: forwarded.Auth.Subject, Claims: forwarded.Auth.Claims}
		}
		if candidate.wantRequest {
			request.attach(httpRequest, []byte(text))
			if original != nil {
				req, body, err := originalRequest(ctx, original.Method, original.URL, original.Headers, original.Body)
				if err != nil {
					return errorResult(400, "Malformed invoke payload: expected { input, context }")
				}
				request.attach(req, body)
			}
		}
	} else {
		input, err := plainInput(text, contentType, event.RawQueryString, params)
		if err != nil {
			return errorResult(400, "Malformed request body")
		}
		request.Input = input
		if candidate.wantRequest {
			request.attach(httpRequest, []byte(text))
		}
	}

	result := invoke(ctx, candidate.handler, request)
	if headOnly && !invoked {
		result.Body = ""
	}
	return result
}

// lookup finds the route for a method and path: an exact method, then "*", then GET for HEAD.
func (rt *Router) lookup(method, path string) (found *route, params map[string]string, headOnly bool, err error) {
	find := func(accepted string) (*route, map[string]string, error) {
		for _, candidate := range rt.routes {
			if candidate.method != accepted {
				continue
			}
			matched, ok, err := candidate.matcher.matchPath(path)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				return candidate, matched, nil
			}
		}
		return nil, nil, nil
	}
	for _, accepted := range []string{method, AnyMethod} {
		if found, params, err = find(accepted); found != nil || err != nil {
			return found, params, method == "HEAD" && accepted != "HEAD", err
		}
	}
	if method == "HEAD" {
		found, params, err = find("GET")
		return found, params, found != nil, err
	}
	return nil, nil, false, nil
}

// plainInput builds a handler's input from a non-invoke request.
func plainInput(text, contentType, rawQuery string, params map[string]string) (map[string]any, error) {
	body, hasBody, err := parseBody(text, contentType)
	if err != nil {
		return nil, err
	}
	return buildInput(body, hasBody, parseQuery(rawQuery), params), nil
}

func lossyUTF8(data []byte) string { return strings.ToValidUTF8(string(data), "\uFFFD") }

func orEmptyObject(text string) string {
	if text == "" {
		return "{}"
	}
	return text
}

func eventRequest(ctx context.Context, event *functionURLEvent, headers map[string]string, method string, raw []byte) *http.Request {
	if len(event.Cookies) > 0 {
		headers = copyHeaders(headers)
		headers["cookie"] = strings.Join(event.Cookies, "; ")
	}
	host := headers["host"]
	if host == "" {
		host = "function.invalid"
	}
	target := "https://" + host + event.RawPath
	if event.RawQueryString != "" {
		target += "?" + event.RawQueryString
	}
	var body []byte
	if method != "GET" && method != "HEAD" {
		body = raw
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		req, _ = http.NewRequestWithContext(ctx, method, "https://function.invalid/", nil)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return req
}

func originalRequest(ctx context.Context, method, target string, headers map[string]string, body string) (*http.Request, []byte, error) {
	var raw []byte
	if body != "" {
		var err error
		if raw, err = base64.StdEncoding.DecodeString(body); err != nil {
			return nil, nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), target, bytes.NewReader(raw))
	if err != nil {
		return nil, nil, err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return req, raw, nil
}

func requestPath(target string) (string, error) {
	req, err := http.NewRequest("GET", target, nil)
	if err != nil {
		return "", err
	}
	if path := req.URL.EscapedPath(); path != "" {
		return path, nil
	}
	return "/", nil
}

func copyHeaders(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	return out
}
