package functions

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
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
	// Event describes the bus event that triggered the handler; nil for HTTP and scheduled runs.
	Event *EventInfo
	// HTTP is the original request when the route was declared with WithRequest; its body is already read.
	HTTP *http.Request
	// Body is the raw request body, set with HTTP.
	Body []byte
	// Query holds each query parameter as a string, or a list when repeated; set with HTTP.
	Query map[string]any
	// Cookies holds the Cookie header pairs, percent-decoded when valid; set with HTTP.
	Cookies map[string]string
}

// EventInfo identifies a bus event.
type EventInfo struct {
	ID     string
	Type   string
	Source string
	Time   string
}

// Response is a handler result with a status and headers of its own.
type Response struct {
	Status  int
	Headers map[string]string
	// Cookies are Set-Cookie values, which cannot share one header.
	Cookies []string
	Body    any
	// Bytes, when set, is sent as is instead of Body encoded as JSON.
	Bytes []byte
}

// Respond builds a Response; the status is 200 unless an option changes it.
func Respond(body any, options ...ResponseOption) *Response {
	r := &Response{Status: 200, Body: body}
	for _, option := range options {
		option(r)
	}
	return r
}

// RespondBytes builds a Response sent as raw bytes with a content type; Lambda returns it base64-encoded.
func RespondBytes(data []byte, contentType string, options ...ResponseOption) *Response {
	r := Respond(nil, append([]ResponseOption{WithHeader("content-type", contentType)}, options...)...)
	if data == nil {
		data = []byte{}
	}
	r.Bytes = data
	return r
}

// ResponseOption changes a Response.
type ResponseOption func(*Response)

// WithStatus sets the status of a Response.
func WithStatus(status int) ResponseOption { return func(r *Response) { r.Status = status } }

// WithCookie adds a Set-Cookie value to a Response.
func WithCookie(value string) ResponseOption {
	return func(r *Response) { r.Cookies = append(r.Cookies, value) }
}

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
	Cookies []string
	Body    string
	// Binary marks Body as raw bytes rather than text.
	Binary bool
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
		if err == nil && !utf8.ValidString(value) {
			err = errors.New("invalid UTF-8 in path")
		}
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
func parseBody(text, contentType string) (value any, present bool, err error) {
	if text == "" {
		return nil, false, nil
	}
	switch {
	case strings.Contains(contentType, "json"):
		if err := json.Unmarshal([]byte(text), &value); err != nil {
			return nil, false, err
		}
		return value, true, nil
	case strings.Contains(contentType, "application/x-www-form-urlencoded"):
		form := map[string]any{}
		for key, all := range parseQuery(text) {
			form[key] = all[len(all)-1]
		}
		return form, true, nil
	}
	return text, true, nil
}

// parseQuery splits on "&" and decodes leniently, as URLSearchParams does.
func parseQuery(raw string) url.Values {
	values := url.Values{}
	for _, pair := range strings.Split(raw, "&") {
		if pair == "" {
			continue
		}
		key, value, _ := strings.Cut(pair, "=")
		key, value = unescapeLenient(key), unescapeLenient(value)
		values[key] = append(values[key], value)
	}
	return values
}

func unescapeLenient(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			out = append(out, unhex(s[i+1])<<4|unhex(s[i+2]))
			i += 2
			continue
		}
		out = append(out, s[i])
	}
	return strings.Map(func(r rune) rune { return r }, string(out))
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// queryMap keeps a single value as a string and repeated values as a list; params win.
func queryMap(query url.Values, params map[string]string) map[string]any {
	out := map[string]any{}
	for key, values := range query {
		if len(values) > 1 {
			list := make([]any, len(values))
			for i, v := range values {
				list[i] = v
			}
			out[key] = list
		} else if len(values) == 1 {
			out[key] = values[0]
		}
	}
	for key, value := range params {
		out[key] = value
	}
	return out
}

// attach records the original HTTP request with its raw body, query and cookies.
func (r *Request) attach(req *http.Request, body []byte) {
	r.HTTP, r.Body = req, body
	r.Query = queryMap(parseQuery(req.URL.RawQuery), r.Params)
	r.Cookies = parseCookies(strings.Join(req.Header.Values("Cookie"), "; "))
}

func parseCookies(header string) map[string]string {
	cookies := map[string]string{}
	for _, pair := range strings.Split(header, ";") {
		at := strings.Index(pair, "=")
		if at < 1 {
			continue
		}
		value := strings.TrimSpace(pair[at+1:])
		if decoded, err := url.PathUnescape(value); err == nil && utf8.ValidString(decoded) {
			value = decoded
		}
		cookies[strings.TrimSpace(pair[:at])] = value
	}
	return cookies
}

// buildInput merges body fields, query parameters and path parameters, the later ones winning.
func buildInput(body any, hasBody bool, query url.Values, params map[string]string) map[string]any {
	input := map[string]any{}
	if object, ok := body.(map[string]any); ok {
		for key, value := range object {
			input[key] = value
		}
	} else if hasBody {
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

// toResult maps a handler output to a wire result; nil means no body, as undefined does in TypeScript.
func toResult(output any) Result {
	var res *Response
	switch v := output.(type) {
	case *Response:
		res = v
	case Response:
		res = &v
	default:
		res = Respond(output)
	}
	if res == nil {
		res = Respond(nil)
	}
	if res.Status == 0 {
		copied := *res
		copied.Status = 200
		res = &copied
	}
	if res.Status < 100 || res.Status > 999 {
		return errorResult(500, "Internal Server Error")
	}
	headers := map[string]string{}
	if res.Bytes != nil && res.Status != 204 {
		for k, v := range res.Headers {
			headers[strings.ToLower(k)] = v
		}
		return Result{Status: res.Status, Headers: headers, Cookies: res.Cookies, Body: string(res.Bytes), Binary: true}
	}
	if res.Body == nil || res.Status == 204 {
		for k, v := range res.Headers {
			headers[strings.ToLower(k)] = v
		}
		return Result{Status: res.Status, Headers: headers, Cookies: res.Cookies}
	}
	headers["content-type"] = "application/json"
	for k, v := range res.Headers {
		headers[strings.ToLower(k)] = v
	}
	text, err := marshalJSON(res.Body)
	if err != nil {
		return errorResult(500, "Internal Server Error")
	}
	return Result{Status: res.Status, Headers: headers, Cookies: res.Cookies, Body: text}
}

func errorResult(status int, message string) Result {
	text, _ := marshalJSON(map[string]string{"error": message})
	return Result{Status: status, Headers: map[string]string{"content-type": "application/json"}, Body: text}
}
