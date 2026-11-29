package tsfront

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Project loads files on demand and resolves module specifiers the way the TypeScript compiler's bundler mode does.
type Project struct {
	// Root is the directory identities are reported relative to.
	Root         string
	files        map[string]*File
	missing      map[string]bool
	tsconfigs    map[string]*tsconfig
	packages     map[string]*packageInfo
	packageNames map[string]string
}

func NewProject() *Project {
	return &Project{files: map[string]*File{}, missing: map[string]bool{}, tsconfigs: map[string]*tsconfig{}, packages: map[string]*packageInfo{}}
}

// Load parses and binds a file once; it returns nil when the file cannot be read.
func (p *Project) Load(path string) *File {
	path = filepath.Clean(path)
	if f, ok := p.files[path]; ok {
		return f
	}
	if p.missing[path] {
		return nil
	}
	src, err := os.ReadFile(path)
	if err != nil {
		p.missing[path] = true
		return nil
	}
	f := &File{Path: path, Src: src}
	root, hasErr, err := parse(f)
	if err != nil {
		p.missing[path] = true
		return nil
	}
	f.Root, f.HasError = root, hasErr
	p.files[path] = f
	bind(f)
	return f
}

type tsconfig struct {
	dir     string
	baseURL string
	paths   map[string][]string
	// pathsBase is the directory `paths` targets are relative to.
	pathsBase string
}

var trailingComma = regexp.MustCompile(`,(\s*[}\]])`)

// stripComments removes // and /* */ comments outside strings.
func stripComments(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '"':
			j := i + 1
			for j < len(text) && text[j] != '"' {
				if text[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(text) {
				j = len(text) - 1
			}
			b.WriteString(text[i : j+1])
			i = j
		case c == '/' && i+1 < len(text) && text[i+1] == '/':
			for i < len(text) && text[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			end := strings.Index(text[i+2:], "*/")
			if end < 0 {
				return b.String()
			}
			i += end + 3
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func readJSONC(path string, into any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := trailingComma.ReplaceAllString(stripComments(string(b)), "$1")
	return json.Unmarshal([]byte(text), into)
}

// config reads a tsconfig and what it extends; the extending file's settings win.
func (p *Project) config(path string) *tsconfig {
	if c, ok := p.tsconfigs[path]; ok {
		return c
	}
	var raw struct {
		Extends         any `json:"extends"`
		CompilerOptions struct {
			BaseURL *string             `json:"baseUrl"`
			Paths   map[string][]string `json:"paths"`
		} `json:"compilerOptions"`
	}
	c := &tsconfig{dir: filepath.Dir(path)}
	p.tsconfigs[path] = c
	if err := readJSONC(path, &raw); err != nil {
		return c
	}
	var parents []string
	switch e := raw.Extends.(type) {
	case string:
		parents = []string{e}
	case []any:
		for _, x := range e {
			if s, ok := x.(string); ok {
				parents = append(parents, s)
			}
		}
	}
	for _, parent := range parents {
		target := filepath.Join(c.dir, parent)
		if !strings.HasSuffix(target, ".json") {
			target += ".json"
		}
		if strings.HasPrefix(parent, ".") {
			inherited := p.config(target)
			c.baseURL, c.paths, c.pathsBase = inherited.baseURL, inherited.paths, inherited.pathsBase
		}
	}
	if raw.CompilerOptions.BaseURL != nil {
		c.baseURL = filepath.Join(c.dir, *raw.CompilerOptions.BaseURL)
		c.pathsBase = c.baseURL
	}
	if raw.CompilerOptions.Paths != nil {
		c.paths = raw.CompilerOptions.Paths
		if raw.CompilerOptions.BaseURL == nil {
			c.pathsBase = c.dir
		}
	}
	return c
}

func findUp(dir, name string) string {
	for c := dir; ; c = filepath.Dir(c) {
		candidate := filepath.Join(c, name)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		if filepath.Dir(c) == c {
			return ""
		}
	}
}

var extensions = []string{".ts", ".tsx", ".d.ts"}

// tryFile finds the source file a path names: with an extension, as a directory index, or `.js` for `.ts`.
func (p *Project) tryFile(path string) string {
	candidates := []string{path}
	if ext := filepath.Ext(path); ext == ".js" || ext == ".jsx" || ext == ".mjs" {
		stem := strings.TrimSuffix(path, ext)
		candidates = append(candidates, stem+".ts", stem+".tsx")
	}
	for _, e := range extensions {
		candidates = append(candidates, path+e)
	}
	for _, e := range extensions {
		candidates = append(candidates, filepath.Join(path, "index"+e))
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && (strings.HasSuffix(c, ".ts") || strings.HasSuffix(c, ".tsx")) {
			return c
		}
	}
	return ""
}

// Resolve returns the file a specifier names from a file, or "" when it leaves the project.
func (p *Project) Resolve(from, specifier string) string {
	dir := filepath.Dir(from)
	if strings.HasPrefix(specifier, ".") {
		return p.tryFile(filepath.Join(dir, specifier))
	}
	if cfgPath := findUp(dir, "tsconfig.json"); cfgPath != "" {
		cfg := p.config(cfgPath)
		for _, pattern := range sortedPatterns(cfg.paths) {
			if rest, ok := matchPattern(pattern, specifier); ok {
				for _, target := range cfg.paths[pattern] {
					if found := p.tryFile(filepath.Join(cfg.pathsBase, strings.Replace(target, "*", rest, 1))); found != "" {
						return found
					}
				}
			}
		}
		if cfg.baseURL != "" {
			if found := p.tryFile(filepath.Join(cfg.baseURL, specifier)); found != "" {
				return found
			}
		}
	}
	return p.resolvePackage(dir, specifier)
}

func sortedPatterns(paths map[string][]string) []string {
	var keys []string
	for k := range paths {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	return keys
}

func matchPattern(pattern, specifier string) (string, bool) {
	star := strings.Index(pattern, "*")
	if star < 0 {
		return "", pattern == specifier
	}
	prefix, suffix := pattern[:star], pattern[star+1:]
	if len(specifier) >= len(prefix)+len(suffix) && strings.HasPrefix(specifier, prefix) && strings.HasSuffix(specifier, suffix) {
		return specifier[len(prefix) : len(specifier)-len(suffix)], true
	}
	return "", false
}

type packageInfo struct {
	dir     string
	exports map[string]string
	main    string
}

func packageName(specifier string) (name, sub string) {
	parts := strings.Split(specifier, "/")
	n := 1
	if strings.HasPrefix(specifier, "@") {
		n = 2
	}
	if len(parts) < n {
		return specifier, "."
	}
	name = strings.Join(parts[:n], "/")
	sub = "."
	if len(parts) > n {
		sub = "./" + strings.Join(parts[n:], "/")
	}
	return name, sub
}

func (p *Project) resolvePackage(dir, specifier string) string {
	name, sub := packageName(specifier)
	for c := dir; ; c = filepath.Dir(c) {
		pkgDir := filepath.Join(c, "node_modules", name)
		if st, err := os.Stat(pkgDir); err == nil && st.IsDir() {
			// Symlinked workspace packages resolve to their real directory.
			if real, err := filepath.EvalSymlinks(pkgDir); err == nil {
				pkgDir = real
			}
			return p.packageEntry(pkgDir, sub)
		}
		if filepath.Dir(c) == c {
			return ""
		}
	}
}

func (p *Project) packageEntry(dir, sub string) string {
	info, ok := p.packages[dir]
	if !ok {
		info = &packageInfo{dir: dir, exports: map[string]string{}}
		var raw struct {
			Main    string `json:"main"`
			Module  string `json:"module"`
			Types   string `json:"types"`
			Exports any    `json:"exports"`
		}
		if readJSONC(filepath.Join(dir, "package.json"), &raw) == nil {
			info.main = raw.Types
			if info.main == "" {
				info.main = raw.Module
			}
			if info.main == "" {
				info.main = raw.Main
			}
			switch e := raw.Exports.(type) {
			case string:
				info.exports["."] = e
			case map[string]any:
				for k, v := range e {
					if s := exportTarget(v); s != "" {
						info.exports[k] = s
					}
				}
			}
		}
		p.packages[dir] = info
	}
	if target, ok := info.exports[sub]; ok {
		return p.tryFile(filepath.Join(dir, target))
	}
	if sub == "." {
		if info.main != "" {
			if found := p.tryFile(filepath.Join(dir, info.main)); found != "" {
				return found
			}
		}
		return p.tryFile(filepath.Join(dir, "index"))
	}
	return p.tryFile(filepath.Join(dir, sub))
}

// exportTarget picks a file from a conditional exports entry.
func exportTarget(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		for _, key := range []string{"types", "import", "default", "bun", "node"} {
			if t, ok := x[key]; ok {
				if s := exportTarget(t); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

// ExportOf returns the binding a module exports under a name, following re-exports.
func (p *Project) ExportOf(f *File, name string) *Binding {
	return p.exportOf(f, name, map[string]bool{})
}

func (p *Project) exportOf(f *File, name string, seen map[string]bool) *Binding {
	key := f.Path + "#" + name
	if seen[key] {
		return nil
	}
	seen[key] = true
	if e, ok := f.exports[name]; ok {
		switch {
		case e.binding != nil:
			return e.binding
		case e.from != "":
			target := p.Load(p.Resolve(f.Path, e.from))
			if target == nil {
				return &Binding{Name: e.name, File: f, Kind: "import", Import: &ImportRef{e.from, e.name}}
			}
			return p.exportOf(target, e.name, seen)
		default:
			if b := f.scope.lookup(e.name); b != nil {
				return p.Ultimate(b)
			}
			return nil
		}
	}
	if name == "default" {
		return nil
	}
	for _, star := range f.stars {
		if target := p.Load(p.Resolve(f.Path, star)); target != nil {
			if b := p.exportOf(target, name, seen); b != nil {
				return b
			}
		}
	}
	return nil
}

// Ultimate follows an import binding to the declaration it names. A binding that leaves the project stays an import.
func (p *Project) Ultimate(b *Binding) *Binding {
	for depth := 0; b != nil && b.Kind == "import" && depth < 32; depth++ {
		target := p.Load(p.Resolve(b.File.Path, b.Import.Specifier))
		if target == nil || b.Import.Imported == "*" {
			return b
		}
		next := p.ExportOf(target, b.Import.Imported)
		if next == nil {
			return nil
		}
		b = next
	}
	return b
}

// Resolve returns what an identifier in a file stands for after following imports.
func (p *Project) Reference(id *Node) *Binding {
	b := id.File.refs[id]
	if b == nil {
		return nil
	}
	return p.Ultimate(b)
}

// Member resolves `ns.name` where ns is a namespace import of a project file.
func (p *Project) Member(access *Node) *Binding {
	if access.Type != "member_expression" {
		return nil
	}
	obj, prop := access.ChildByField("object"), access.ChildByField("property")
	if obj == nil || prop == nil || obj.Type != "identifier" {
		return nil
	}
	b := obj.File.refs[obj]
	if b == nil || b.Kind != "import" || b.Import.Imported != "*" {
		return nil
	}
	target := p.Load(p.Resolve(b.File.Path, b.Import.Specifier))
	if target == nil {
		return nil
	}
	return p.ExportOf(target, prop.Text())
}
