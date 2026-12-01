// Package routes groups function routes by path shape for CloudFront, as src/routes.ts does.
package routes

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/collate"
)

type Route struct{ Method, Path, Function string }

type Group struct {
	Shape string
	// Pattern is the CloudFront pattern: each {param} becomes `*`.
	Pattern   string
	Methods   []string
	Functions []string
}

type Behavior struct {
	Pattern  string
	Methods  []string
	Function string
}

// Unsupported says a path has characters the collation order is not ported for.
type Unsupported struct{ Path string }

func (u *Unsupported) Error() string {
	return fmt.Sprintf("not supported yet: a route path the collation order is not ported for (%q)", u.Path)
}

var param = regexp.MustCompile(`\{[A-Za-z_$][A-Za-z0-9_$]*\}`)

func Shape(path string) string {
	shape := param.ReplaceAllString(path, "{}")
	if len(shape) > 1 {
		return strings.TrimSuffix(shape, "/")
	}
	return shape
}

func ViewerPattern(shape string) string { return strings.ReplaceAll(shape, "{}", "*") }

func addUnique(list []string, items ...string) []string {
	for _, item := range items {
		found := false
		for _, existing := range list {
			found = found || existing == item
		}
		if !found {
			list = append(list, item)
		}
	}
	return list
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

// GroupRoutes groups by shape, sorted the way localeCompare orders the shapes.
func GroupRoutes(routes []Route) ([]*Group, error) {
	var order []*Group
	byShape := map[string]*Group{}
	for _, r := range routes {
		shape := Shape(r.Path)
		if !collate.Supported(shape) {
			return nil, &Unsupported{r.Path}
		}
		g := byShape[shape]
		if g == nil {
			g = &Group{Shape: shape, Pattern: ViewerPattern(shape)}
			byShape[shape] = g
			order = append(order, g)
		}
		g.Methods = addUnique(g.Methods, r.Method)
		g.Functions = addUnique(g.Functions, r.Function)
	}
	for _, g := range order {
		sortUTF16(g.Methods)
		sortUTF16(g.Functions)
	}
	sort.SliceStable(order, func(i, j int) bool { return collate.Compare(order[i].Shape, order[j].Shape) < 0 })
	return order, nil
}

func literalLength(pattern string) int { return len(strings.ReplaceAll(pattern, "*", "")) }

// Behaviors is behaviorsFor: CloudFront tries behaviors in order, literal-heavy first and exact before wildcard.
func Behaviors(routes []Route) ([]Behavior, error) {
	groups, err := GroupRoutes(routes)
	if err != nil {
		return nil, err
	}
	var out []Behavior
	for _, g := range groups {
		patterns := []string{g.Pattern}
		if !(strings.HasSuffix(g.Shape, "{}") || g.Shape == "/") {
			patterns = append(patterns, g.Pattern+"/")
		}
		for _, p := range patterns {
			out = append(out, Behavior{Pattern: p, Methods: g.Methods, Function: g.Functions[0]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Pattern, out[j].Pattern
		if la, lb := literalLength(a), literalLength(b); la != lb {
			return la > lb
		}
		wa, wb := strings.Contains(a, "*"), strings.Contains(b, "*")
		if wa != wb {
			return !wa
		}
		return collate.Compare(a, b) < 0
	})
	return out, nil
}

func accepts(methods []string, method string) bool {
	for _, m := range methods {
		if m == "*" || m == method {
			return true
		}
	}
	return false
}

func covers(general, specific string) bool {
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

// Conflicts lists the paths CloudFront cannot route: shared by functions, or with methods one hides.
func Conflicts(routes []Route) ([]*Group, error) {
	groups, err := GroupRoutes(routes)
	if err != nil {
		return nil, err
	}
	var conflicts []*Group
	for _, g := range groups {
		if len(g.Functions) > 1 {
			conflicts = append(conflicts, g)
		}
	}
	for _, general := range groups {
		for _, specific := range groups {
			if !covers(general.Shape, specific.Shape) {
				continue
			}
			if len(general.Functions) == 1 && len(specific.Functions) == 1 && general.Functions[0] == specific.Functions[0] {
				continue
			}
			hidden := true
			for _, m := range general.Methods {
				if !accepts(specific.Methods, m) {
					hidden = false
				}
			}
			if hidden {
				continue
			}
			merged := &Group{Shape: general.Shape, Pattern: general.Pattern + " and " + specific.Pattern}
			merged.Methods = addUnique(append([]string{}, general.Methods...), specific.Methods...)
			merged.Functions = addUnique(append([]string{}, general.Functions...), specific.Functions...)
			sortUTF16(merged.Methods)
			sortUTF16(merged.Functions)
			conflicts = append(conflicts, merged)
		}
	}
	return conflicts, nil
}
