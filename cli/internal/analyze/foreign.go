package analyze

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// Foreign is a handler built elsewhere and uploaded as a zip.
type Foreign struct {
	// Name is the function's name.
	Name string
	// Zip is the absolute path of the zip.
	Zip string
	// Root, when set, confines every read of Zip to that directory.
	Root         string
	Handler      string
	Architecture string
	// Runtime is the Lambda runtime; "" means provided.al2023, the custom runtime of a Go binary.
	Runtime string
}

var foreignName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

// readForeign reads `{ zip, handler?, architecture?, name? }` given as a route's handler.
func (a *Analyzer) readForeign(obj *tsfront.Node, at, callerFile string) (*Foreign, error) {
	foreign := &Foreign{Handler: "bootstrap"}
	zip := ""
	for _, prop := range obj.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return nil, fmt.Errorf("%s: spread cannot be analyzed", at)
		}
		key, computed := propName(prop)
		if computed {
			return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		var node *tsfront.Node
		if prop.Type == "pair" {
			node = prop.ChildByField("value")
		}
		value := func() (string, error) {
			if node == nil {
				return "", fmt.Errorf("%s: foreign handler %s must be a string literal", at, key)
			}
			return stringLiteral(node, at+": foreign handler "+key)
		}
		var err error
		switch key {
		case "zip":
			zip, err = value()
		case "handler":
			foreign.Handler, err = value()
			if err == nil && foreign.Handler == "" {
				err = fmt.Errorf("%s: foreign handler handler must not be empty", at)
			}
		case "architecture":
			foreign.Architecture, err = value()
			if err == nil && foreign.Architecture != "x86_64" && foreign.Architecture != "arm64" {
				err = fmt.Errorf(`%s: foreign handler architecture must be "x86_64" or "arm64", got "%s"`, at, foreign.Architecture)
			}
		case "name":
			foreign.Name, err = value()
			if err == nil && !foreignName.MatchString(foreign.Name) {
				err = fmt.Errorf(`%s: foreign handler name "%s" must start with a letter and use up to 64 letters, digits, "_" or "-"`, at, foreign.Name)
			}
		default:
			err = fmt.Errorf(`%s: unknown foreign handler option "%s" (expected zip, handler, architecture, name)`, at, key)
		}
		if err != nil {
			return nil, err
		}
	}
	if zip == "" {
		return nil, fmt.Errorf("%s: a foreign handler needs a zip", at)
	}
	path := zip
	if strings.HasPrefix(zip, "./") || strings.HasPrefix(zip, "../") {
		path = filepath.Join(filepath.Dir(callerFile), zip)
	} else if !filepath.IsAbs(zip) {
		path = filepath.Join(a.P.Root, zip)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf(`%s: zip "%s" not found; "./x" is relative to this file, any other path to the project root`, at, zip)
	}
	if head := make([]byte, 4); !zipHeader(path, head) {
		return nil, fmt.Errorf(`%s: "%s" is not a zip file`, at, zip)
	}
	foreign.Zip = path
	if foreign.Name == "" {
		name, err := foreignNameOf(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", at, err)
		}
		foreign.Name = name
	}
	return foreign, nil
}

// foreignNameOf names a function after its zip's file name.
func foreignNameOf(path string) (string, error) {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	base = regexp.MustCompile(`[^A-Za-z0-9_-]+`).ReplaceAllString(base, "-")
	if !foreignName.MatchString(base) {
		return "", fmt.Errorf(`the zip name "%s" cannot name a function; pass { name }`, filepath.Base(path))
	}
	return base, nil
}

// foreignFunction returns the function of a foreign handler, adding it on first use; nil when the name is taken by other settings.
func foreignFunction(model *Model, foreign *Foreign) *Function {
	for _, fn := range model.Functions {
		if fn.Name == foreign.Name {
			if fn.Foreign == nil || *fn.Foreign != *foreign {
				return nil
			}
			return fn
		}
	}
	fn := &Function{Name: foreign.Name, DeclaredName: foreign.Name, File: foreign.Zip, ExportName: foreign.Handler, Foreign: foreign}
	model.Functions = append(model.Functions, fn)
	return fn
}

func zipHeader(path string, buf []byte) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	if _, err := io.ReadFull(file, buf); err != nil {
		return false
	}
	return string(buf) == "PK\x03\x04" || string(buf) == "PK\x05\x06"
}
