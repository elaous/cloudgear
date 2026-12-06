package functions

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Methods a route may name.
var methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

// AnyMethod is the route method that answers every method no other route claims for the path.
const AnyMethod = "*"

// Principal is the caller an authenticator accepted.
type Principal struct {
	Subject string
	Claims  map[string]any
}

// Request is what a handler receives.
type Request struct {
	// Input holds body fields, then query parameters, then path parameters; later ones win.
	Input  map[string]any
	Params map[string]string
	// Auth is set when the router authenticated the caller.
	Auth *Principal
	// HTTP is the original request when the route was declared with WithRequest; its body is already read.
	HTTP *http.Request
	// Body is the raw request body, set with HTTP.
	Body []byte
}

// Response is a handler result with a status and headers of its own.
type Response struct {
	Status  int
	Headers map[string]string
	Body    any
}

// Respond builds a Response; the status is 200 unless an option changes it.
func Respond(body any, options ...ResponseOption) *Response {
	r := &Response{Status: 200, Body: body}
	for _, option := range options {
		option(r)
	}
	return r
}

// ResponseOption changes a Response.
type ResponseOption func(*Response)

// WithStatus sets the status of a Response.
func WithStatus(status int) ResponseOption { return func(r *Response) { r.Status = status } }

// WithHeader sets a header of a Response.
func WithHeader(name, value string) ResponseOption {
	return func(r *Response) {
		if r.Headers == nil {
			r.Headers = map[string]string{}
		}
		r.Headers[name] = value
	}
}

// Error is an error a handler returns to answer with a status and a message.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Message) }

// Fail returns an *Error.
func Fail(status int, message string) error { return &Error{Status: status, Message: message} }

// Result is what a handler's output becomes on the wire.
type Result struct {
	Status  int
	Headers map[string]string
	Body    string
}

var paramPattern = regexp.MustCompile(`\{([A-Za-z_$][A-Za-z0-9_$]*)\}`)

type compiledPath struct {
	regex  *regexp.Regexp
	source string
	params []string
}

func compilePath(path string) (compiledPath, error) {
	if !strings.HasPrefix(path, "/") {
		return compiledPath{}, fmt.Errorf(`Route path %q must start with "/"`, path)
	}
	var source strings.Builder
	var params []string
	last := 0
	for _, loc := range paramPattern.FindAllStringSubmatchIndex(path, -1) {
		source.WriteString(regexp.QuoteMeta(path[last:loc[0]]))
		source.WriteString("([^/]+)")
		params = append(params, path[loc[2]:loc[3]])
		last = loc[1]
	}
	source.WriteString(regexp.QuoteMeta(path[last:]))
	text := "^" + source.String() + "/?$"
	return compiledPath{regex: regexp.MustCompile(text), source: text, params: params}, nil
}

// matchPath returns the decoded path parameters; ok is false when the path does not match.
func (c compiledPath) matchPath(pathname string) (params map[string]string, ok bool, err error) {
	match := c.regex.FindStringSubmatch(pathname)
	if match == nil {
		return nil, false, nil
	}
	params = make(map[string]string, len(c.params))
	for i, name := range c.params {
		value, err := url.PathUnescape(match[i+1])
		if err != nil {
			return nil, true, err
		}
		params[name] = value
	}
	return params, true, nil
}

func routeKey(method, path string) string { return method + " " + path }

func checkRouteMethod(method string) (string, error) {
	if method == AnyMethod {
		return AnyMethod, nil
	}
	upper := strings.ToUpper(method)
	for _, m := range methods {
		if m == upper {
			return upper, nil
		}
	}
	return "", fmt.Errorf(`Unsupported HTTP method %q, expected one of %s or "%s"`, method, strings.Join(methods, ", "), AnyMethod)
}

// parseBody reads a request body by its content type: JSON, a form, or text.
func parseBody(text, contentType string) (any, error) {
	if text == "" {
		return nil, nil
	}
	switch {
	case strings.Contains(contentType, "json"):
		var value any
		if err := json.Unmarshal([]byte(text), &value); err != nil {
			return nil, err
		}
		return value, nil
	case strings.Contains(contentType, "application/x-www-form-urlencoded"):
		values, err := url.ParseQuery(text)
		if err != nil {
			return nil, err
		}
		form := map[string]any{}
		for key, all := range values {
			form[key] = all[0]
		}
		return form, nil
	}
	return text, nil
}

// buildInput merges body fields, query parameters and path parameters, the later ones winning.
func buildInput(body any, query url.Values, params map[string]string) map[string]any {
	input := map[string]any{}
	if object, ok := body.(map[string]any); ok {
		for key, value := range object {
			input[key] = value
		}
	} else if body != nil {
		input["body"] = body
	}
	for key, values := range query {
		if len(values) > 1 {
			list := make([]any, len(values))
			for i, v := range values {
				list[i] = v
			}
			input[key] = list
		} else if len(values) == 1 {
			input[key] = values[0]
		}
	}
	for key, value := range params {
		input[key] = value
	}
	return input
}

func marshalJSON(value any) (string, error) {
	data, err := marshal(value)
	return string(data), err
}

func toResult(output any) Result {
	res, ok := output.(*Response)
	if !ok {
		res = Respond(output)
	}
	if res.Status == 0 {
		copied := *res
		copied.Status = 200
		res = &copied
	}
	headers := map[string]string{}
	if res.Body == nil || res.Status == 204 {
		for k, v := range res.Headers {
			headers[k] = v
		}
		return Result{Status: res.Status, Headers: headers}
	}
	headers["content-type"] = "application/json"
	for k, v := range res.Headers {
		headers[strings.ToLower(k)] = v
	}
	text, err := marshalJSON(res.Body)
	if err != nil {
		return errorResult(500, "Internal Server Error")
	}
	return Result{Status: res.Status, Headers: headers, Body: text}
}

func errorResult(status int, message string) Result {
	text, _ := marshalJSON(map[string]string{"error": message})
	return Result{Status: status, Headers: map[string]string{"content-type": "application/json"}, Body: text}
}
