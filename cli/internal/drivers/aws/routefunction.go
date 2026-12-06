package aws

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/collate"
	"github.com/elaous/cloudgear/cli/internal/routes"
)

type methodRoute struct{ Method, Path, Function string }

func originIDOf(functionName string) string { return "cloudgear-fn-" + functionName }

var regexSpecials = regexp.MustCompile(`[.*+?^${}()|\[\]\\]`)

func escapeRegex(text string) string { return regexSpecials.ReplaceAllString(text, `\$0`) }

// pathRegex mirrors compilePath; the trailing slash is optional.
func pathRegex(shape string) string {
	parts := strings.Split(shape, "{}")
	for i, part := range parts {
		parts[i] = escapeRegex(part)
	}
	return "^" + strings.Join(parts, "([^/]+)") + "/?$"
}

var errCollation = errors.New("text the collation order is not ported for")

func localeCompare(a, b string) (int, error) {
	if !collate.Supported(a) || !collate.Supported(b) {
		return 0, errCollation
	}
	return collate.Compare(a, b), nil
}

type routeEntry struct {
	Method string `json:"method"`
	Regex  string `json:"regex"`
	Origin string `json:"origin"`
}

// routeFunctionCode is the CloudFront Function that picks the origin of a request by method and path.
func routeFunctionCode(routesIn []methodRoute) (string, error) {
	literal := func(path string) int { return utf16Len(strings.ReplaceAll(routes.Shape(path), "{}", "")) }
	ordered := append([]methodRoute{}, routesIn...)
	var failed error
	compare := func(a, b string) int {
		c, err := localeCompare(a, b)
		if err != nil {
			failed = err
		}
		return c
	}
	bool01 := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if d := literal(b.Path) - literal(a.Path); d != 0 {
			return d < 0
		}
		if d := compare(routes.Shape(a.Path), routes.Shape(b.Path)); d != 0 {
			return d < 0
		}
		if d := bool01(a.Method == "*") - bool01(b.Method == "*"); d != 0 {
			return d < 0
		}
		if d := compare(a.Path, b.Path); d != 0 {
			return d < 0
		}
		return compare(a.Method, b.Method) < 0
	})
	if failed != nil {
		return "", failed
	}
	table := make([]routeEntry, len(ordered))
	for i, route := range ordered {
		table[i] = routeEntry{route.Method, pathRegex(routes.Shape(route.Path)), originIDOf(route.Function)}
	}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(table); err != nil {
		return "", err
	}
	literalTable := strings.NewReplacer(` `, " ", ` `, " ").Replace(strings.TrimSuffix(encoded.String(), "\n"))
	return `import cf from 'cloudfront';

var ROUTES = ` + literalTable + `.map(function (route) {
  return { method: route.method, regex: new RegExp(route.regex), origin: route.origin };
});

function find(method, uri) {
  for (var i = 0; i < ROUTES.length; i++) {
    if ((ROUTES[i].method === method || ROUTES[i].method === '*') && ROUTES[i].regex.test(uri)) return ROUTES[i];
  }
  return null;
}

function handler(event) {
  var request = event.request;
  var route = find(request.method, request.uri) || (request.method === 'HEAD' ? find('GET', request.uri) : null);
  if (route) {
    cf.selectRequestOriginById(route.origin);
    return request;
  }
  return {
    statusCode: 404,
    statusDescription: 'Not Found',
    headers: { 'content-type': { value: 'application/json' } },
    body: '{"error":"not found"}'
  };
}
`, nil
}
