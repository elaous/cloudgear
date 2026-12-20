package analyze

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// TypeScript is the front end for setup.ts.
type TypeScript struct{ P *tsfront.Project }

func NewTypeScript(p *tsfront.Project) *TypeScript { return &TypeScript{P: p} }

func (*TypeScript) Language() string { return "typescript" }

func (*TypeScript) Detect(entry string) bool {
	switch strings.ToLower(filepath.Ext(entry)) {
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return true
	}
	return false
}

func (t *TypeScript) Analyze(in Input) (*Model, error) {
	a := &Analyzer{P: t.P, Root: in.Root, Env: in.Env, Build: in.Build}
	return a.Analyze(in.Entry)
}

func (*TypeScript) ProjectName(root string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return "", nil
	}
	var pkg struct {
		Name any `json:"name"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return "", &Unsupported{What: "an unreadable package.json (the TypeScript reports the parser's error)"}
	}
	name, _ := pkg.Name.(string)
	return name, nil
}

func (t *TypeScript) EnvUse(fn *Function) EnvUse {
	node, ok := fn.scan.(*tsfront.Node)
	if !ok {
		return EnvUse{}
	}
	use := t.P.ScanEnvUseWithin(node, fn.bundle)
	out := EnvUse{Dynamic: use.Dynamic, Unresolved: use.Unresolved, Variables: make(map[string]EnvVar, len(use.Variables))}
	for name, v := range use.Variables {
		out.Variables[name] = EnvVar{Required: v.Required, Files: v.Files}
	}
	return out
}
