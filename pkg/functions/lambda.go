package functions

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// InvokeContentType marks a router-to-function call that carries the already-parsed input.
const InvokeContentType = "application/vnd.cloudgear.invoke+json"

// RouteHeader names the route a router call targets.
const RouteHeader = "x-cloudgear-route"

// LambdaResponse is the Lambda function URL response shape.
type LambdaResponse struct {
	StatusCode int               `json:"statusCode"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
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
	Input   map[string]any `json:"input"`
	Context struct {
		Auth *struct {
			Subject string         `json:"subject"`
			Claims  map[string]any `json:"claims"`
		} `json:"auth"`
	} `json:"context"`
	Request *struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	} `json:"request"`
}

type lambdaConfig struct{ trustContext bool }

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
	return func(ctx context.Context, raw json.RawMessage) (*LambdaResponse, error) {
		var event functionURLEvent
		if err := json.Unmarshal(raw, &event); err != nil || event.RequestContext.HTTP.Method == "" {
			return nil, errors.New("unsupported event: expected a Lambda function URL request")
		}
		return toLambda(rt.serveEvent(ctx, &event, config)), nil
	}
}

func toLambda(result Result) *LambdaResponse {
	headers := result.Headers
	if headers == nil {
		headers = map[string]string{}
	}
	return &LambdaResponse{StatusCode: result.Status, Headers: headers, Body: result.Body}
}

func (rt *Router) serveEvent(ctx context.Context, event *functionURLEvent, config lambdaConfig) Result {
	headers := make(map[string]string, len(event.Headers))
	for key, value := range event.Headers {
		headers[strings.ToLower(key)] = value
	}
	text := event.Body
	if event.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(event.Body)
		if err != nil {
			return errorResult(400, "Malformed request body")
		}
		text = string(decoded)
	}
	method := strings.ToUpper(event.RequestContext.HTTP.Method)
	contentType := headers["content-type"]
	invoked := strings.HasPrefix(contentType, InvokeContentType)

	var payload invokePayload
	routePath := event.RawPath
	routeMethod := method
	if invoked {
		if err := json.Unmarshal([]byte(orEmptyObject(text)), &payload); err != nil || payload.Input == nil {
			return errorResult(400, "Malformed invoke payload: expected { input, context }")
		}
		if config.trustContext && payload.Request != nil {
			routeMethod = strings.ToUpper(payload.Request.Method)
			path, err := requestPath(payload.Request.URL)
			if err != nil {
				return errorResult(400, "Malformed invoke payload: expected { input, context }")
			}
			routePath = path
		}
	}

	candidate, params, headOnly, err := rt.lookup(routeMethod, routePath)
	if err != nil {
		return errorResult(400, "Malformed path")
	}
	if candidate == nil {
		return errorResult(404, "Not found")
	}

	request := &Request{Params: params}
	httpRequest := eventRequest(ctx, event, headers, method)
	if rt.authenticate != nil && !candidate.public {
		principal, err := rt.authenticate(httpRequest)
		if err != nil {
			return errorResult(503, "Authentication unavailable")
		}
		if principal == nil {
			result := errorResult(401, "Unauthorized")
			result.Headers["www-authenticate"] = "Bearer"
			return result
		}
		request.Auth = principal
	}

	if invoked {
		request.Input = payload.Input
		if request.Auth == nil && config.trustContext && payload.Context.Auth != nil {
			request.Auth = &Principal{Subject: payload.Context.Auth.Subject, Claims: payload.Context.Auth.Claims}
		}
		if candidate.wantRequest {
			if config.trustContext && payload.Request != nil {
				original, body, err := originalRequest(ctx, payload.Request.Method, payload.Request.URL, payload.Request.Headers, payload.Request.Body)
				if err != nil {
					return errorResult(400, "Malformed invoke payload: expected { input, context }")
				}
				request.HTTP, request.Body = original, body
			} else {
				request.HTTP, request.Body = httpRequest, []byte(text)
			}
		}
	} else {
		body, hasBody, err := parseBody(text, contentType)
		if err != nil {
			return errorResult(400, "Malformed request body")
		}
		request.Input = buildInput(body, hasBody, parseQuery(event.RawQueryString), params)
		if candidate.wantRequest {
			request.HTTP, request.Body = httpRequest, []byte(text)
		}
	}

	result := invoke(ctx, candidate.handler, request)
	if headOnly {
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
			return found, params, false, err
		}
	}
	if method == "HEAD" {
		found, params, err = find("GET")
		return found, params, found != nil, err
	}
	return nil, nil, false, nil
}

func orEmptyObject(text string) string {
	if text == "" {
		return "{}"
	}
	return text
}

func eventRequest(ctx context.Context, event *functionURLEvent, headers map[string]string, method string) *http.Request {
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
	if method != "GET" && method != "HEAD" && event.Body != "" {
		body = []byte(event.Body)
		if event.IsBase64Encoded {
			body, _ = base64.StdEncoding.DecodeString(event.Body)
		}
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
	return req.URL.EscapedPath(), nil
}

func copyHeaders(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	return out
}
