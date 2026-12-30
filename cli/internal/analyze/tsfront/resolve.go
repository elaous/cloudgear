package tsfront

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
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
	ambient      map[string]map[string]bool
	augments     map[string]*augmentations
	narrowing    map[*Binding]narrowState
	libImports   map[string]*libraryReach
	aliasing     map[*Node]bool
	plain        map[*Node]bool
	// primitiveFns memoizes which project functions return only primitives.
	primitiveFns map[*Node]bool
	guardedPaths map[*Binding][][]string
	// implementations memoizes Implementations while the set of loaded files stays the same.
	implementations map[implementationKey][]*Node
	closures        map[*File]closureEntry
	shapes          map[*File]*fileShapes
	classShapes     map[*Node]*classShape
	objectShapes    map[*Node]objectShape
	index           *shapeIndex
	steps           map[reachKey]reachStep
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
			if str, ok := x.(string); ok {
				parents = append(parents, str)
			}
		}
	}
	// A later parent overrides an earlier one only for the options it sets.
	for _, parent := range parents {
		target := p.extendsTarget(c.dir, parent)
		if target == "" {
			continue
		}
		inherited := p.config(target)
		if inherited.baseURL != "" {
			c.baseURL = inherited.baseURL
		}
		if inherited.paths != nil {
			c.paths, c.pathsBase = inherited.paths, inherited.pathsBase
		}
		if inherited.baseURL != "" && inherited.paths == nil && c.paths != nil {
			c.pathsBase = inherited.baseURL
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

// extendsTarget finds the config file an `extends` names: a relative path, or a file in a package.
func (p *Project) extendsTarget(dir, parent string) string {
	withExt := func(path string) string {
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path
		}
		if _, err := os.Stat(path + ".json"); err == nil {
			return path + ".json"
		}
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			if _, err := os.Stat(filepath.Join(path, "tsconfig.json")); err == nil {
				return filepath.Join(path, "tsconfig.json")
			}
		}
		return ""
	}
	if strings.HasPrefix(parent, ".") || filepath.IsAbs(parent) {
		return withExt(filepath.Join(dir, parent))
	}
	for c := dir; ; c = filepath.Dir(c) {
		if found := withExt(filepath.Join(c, "node_modules", parent)); found != "" {
			return found
		}
		if filepath.Dir(c) == c {
			return ""
		}
	}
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

// tryModule is the app `.mjs` file a relative import names in full.
func (p *Project) tryModule(from, path string) string {
	if filepath.Ext(path) != ".mjs" || !p.IsAppFile(from) || !p.IsAppFile(path) {
		return ""
	}
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return ""
	}
	return path
}

// Resolve returns the file a specifier names from a file, or "" when it leaves the project.
func (p *Project) Resolve(from, specifier string) string {
	dir := filepath.Dir(from)
	if strings.HasPrefix(specifier, ".") {
		path := filepath.Join(dir, specifier)
		if module := p.tryModule(from, path); module != "" {
			return module
		}
		if found := p.tryFile(path); found != "" {
			return found
		}
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			return p.packageEntry(path, ".")
		}
		return ""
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
	exports jsonx.Value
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

func (p *Project) packageInfo(dir string) *packageInfo {
	if info, ok := p.packages[dir]; ok {
		return info
	}
	info := &packageInfo{dir: dir}
	if raw, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		if v, err := jsonx.Parse(string(raw)); err == nil {
			if obj, ok := v.(jsonx.Object); ok {
				for _, key := range []string{"types", "typings", "module", "main"} {
					if s, ok := obj.MustGet(key).(jsonx.String); ok && info.main == "" {
						info.main = string(s)
					}
				}
				info.exports = obj.MustGet("exports")
			}
		}
	}
	p.packages[dir] = info
	return info
}

func (p *Project) packageEntry(dir, sub string) string {
	info := p.packageInfo(dir)
	if info.exports != nil {
		for _, target := range resolveExports(info.exports, sub) {
			if found := p.tryFile(filepath.Join(dir, target)); found != "" {
				return found
			}
		}
		return ""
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

// resolveExports applies the package.json `exports` field to a subpath ("." or "./x"), returning the candidate
// targets in order.
func resolveExports(exports jsonx.Value, sub string) []string {
	table, isTable := exports.(jsonx.Object)
	if isTable {
		isTable = false
		for _, m := range table {
			if strings.HasPrefix(m.Key, ".") {
				isTable = true
			}
		}
	}
	if !isTable {
		// A string, an array or a set of conditions stands for the package root.
		if sub != "." {
			return nil
		}
		return exportTargets(exports, "")
	}
	if v, ok := table.Get(sub); ok {
		return exportTargets(v, "")
	}
	best, rest := "", ""
	for _, m := range table {
		if strings.Contains(m.Key, "*") {
			if r, ok := matchPattern(m.Key, sub); ok && len(m.Key) > len(best) {
				best, rest = m.Key, r
			}
		}
	}
	if best != "" {
		v, _ := table.Get(best)
		return exportTargets(v, rest)
	}
	return nil
}

// exportTargets lists the files an exports entry names: a string, every item of an array, or what the first
// accepted condition in the object's own order names.
func exportTargets(v jsonx.Value, star string) []string {
	switch x := v.(type) {
	case jsonx.String:
		return []string{strings.ReplaceAll(string(x), "*", star)}
	case jsonx.Array:
		var out []string
		for _, item := range x {
			out = append(out, exportTargets(item, star)...)
		}
		return out
	case jsonx.Object:
		for _, m := range x {
			switch m.Key {
			case "types", "import", "default", "bun", "node":
				return exportTargets(m.Value, star)
			}
		}
	}
	return nil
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
		case e.from != "" && e.name == "*":
			return &Binding{Name: name, File: f, Kind: "import", Import: &ImportRef{e.from, "*"}}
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
	if obj == nil || prop == nil {
		return nil
	}
	if spec, ok := loadedModule(obj); ok {
		if target := p.Load(p.Resolve(obj.File.Path, spec)); target != nil {
			return p.ExportOf(target, prop.Text())
		}
		return nil
	}
	var b *Binding
	switch obj.Type {
	case "identifier":
		b = p.Ultimate(obj.File.refs[obj])
	case "member_expression":
		// `export * as ns` reached through another namespace.
		if b = p.Ultimate(p.Member(obj)); b == nil || b.Kind != "import" {
			return nil
		}
	default:
		return nil
	}
	if b != nil && b.Kind == "namespace" {
		if body := b.Decl.ChildByField("body"); body != nil {
			if sc := b.File.scopeOf[body]; sc != nil {
				return sc.names[prop.Text()]
			}
		}
		return nil
	}
	if b == nil || b.Kind != "import" || b.Import == nil || b.Import.Imported != "*" {
		return nil
	}
	target := p.Load(p.Resolve(b.File.Path, b.Import.Specifier))
	if target == nil {
		return nil
	}
	return p.ExportOf(target, prop.Text())
}

// ReferenceAny resolves an identifier by name even where it is not a value reference, such as the base class in
// `extends Base`; the type checker follows those too.
func (p *Project) ReferenceAny(id *Node) *Binding {
	return p.Ultimate(p.DeclaredAny(id))
}

// LeavesApp follows a binding's import and re-export hops without loading package typings, and says whether one
// reaches code outside the app's own source files.
func (p *Project) LeavesApp(b *Binding) bool {
	seen := map[string]bool{}
	for depth := 0; b != nil && depth < 32; depth++ {
		if b.Kind != "import" || b.Import == nil {
			return b.File != nil && !p.IsAppFile(b.File.Path)
		}
		path := p.Resolve(b.File.Path, b.Import.Specifier)
		if path == "" {
			return !p.isProjectSpecifier(b.File.Path, b.Import.Specifier)
		}
		if !p.IsAppFile(path) {
			return true
		}
		target := p.Load(path)
		if target == nil || b.Import.Imported == "*" || seen[path+"#"+b.Import.Imported] {
			return false
		}
		seen[path+"#"+b.Import.Imported] = true
		b = p.rawExport(target, b.Import.Imported, 0)
	}
	return false
}

// rawExport is the binding or next hop a file exports under a name, before any hop is followed.
func (p *Project) rawExport(f *File, name string, depth int) *Binding {
	b, outside := p.rawExportIn(f, name, depth, map[string]bool{})
	if b != nil {
		return b
	}
	return outside
}

// rawExportIn is a name's binding in app files, or failing that a hop into a star export that leaves the app.
func (p *Project) rawExportIn(f *File, name string, depth int, seen map[string]bool) (*Binding, *Binding) {
	if depth > 32 || seen[f.Path+"#"+name] {
		return nil, nil
	}
	seen[f.Path+"#"+name] = true
	if e, ok := f.exports[name]; ok {
		switch {
		case e.binding != nil:
			return e.binding, nil
		case e.from != "":
			return &Binding{Name: name, File: f, Kind: "import", Import: &ImportRef{e.from, e.name}}, nil
		default:
			return f.scope.lookup(e.name), nil
		}
	}
	if name == "default" {
		return nil, nil
	}
	var outside *Binding
	for _, star := range f.stars {
		path := p.Resolve(f.Path, star)
		if path == "" || !p.IsAppFile(path) {
			if outside == nil {
				outside = &Binding{Name: name, File: f, Kind: "import", Import: &ImportRef{star, name}}
			}
			continue
		}
		if target := p.Load(path); target != nil {
			b, out := p.rawExportIn(target, name, depth+1, seen)
			if b != nil {
				return b, nil
			}
			if outside == nil {
				outside = out
			}
		}
	}
	return nil, outside
}

// DeclaredAny is the binding an identifier names in its own file, before imports are followed.
func (p *Project) DeclaredAny(id *Node) *Binding {
	return id.File.scopeAt(id).lookup(id.Text())
}

var dataExtensions = map[string]bool{
	".json": true, ".css": true, ".scss": true, ".sass": true, ".less": true, ".svg": true, ".png": true, ".jpg": true,
	".jpeg": true, ".gif": true, ".webp": true, ".ico": true, ".txt": true, ".md": true, ".mdx": true, ".html": true,
	".sql": true, ".wasm": true, ".yaml": true, ".yml": true, ".toml": true, ".csv": true, ".graphql": true, ".gql": true,
	".woff": true, ".woff2": true, ".ttf": true, ".pdf": true, ".xml": true, ".proto": true,
}

// isDataFile is an import of a file that exists and is data, such as JSON, not code.
func (p *Project) IsDataFile(from, specifier string) bool { return p.isDataFile(from, specifier) }

func (p *Project) isDataFile(from, specifier string) bool {
	if !strings.HasPrefix(specifier, ".") || !dataExtensions[strings.ToLower(filepath.Ext(specifier))] {
		return false
	}
	st, err := os.Stat(filepath.Join(filepath.Dir(from), specifier))
	return err == nil && !st.IsDir()
}

// isProjectSpecifier says whether a specifier names project code: a relative path, a `package.json` `imports`
// alias, or one a tsconfig maps.
func (p *Project) IsProjectSpecifier(from, specifier string) bool {
	return p.isProjectSpecifier(from, specifier)
}

func (p *Project) isProjectSpecifier(from, specifier string) bool {
	if strings.HasPrefix(specifier, ".") || strings.HasPrefix(specifier, "#") {
		return true
	}
	if cfgPath := findUp(filepath.Dir(from), "tsconfig.json"); cfgPath != "" {
		cfg := p.config(cfgPath)
		for pattern := range cfg.paths {
			if _, ok := matchPattern(pattern, specifier); ok {
				return true
			}
		}
		if cfg.baseURL != "" {
			if st, err := os.Stat(filepath.Join(cfg.baseURL, strings.Split(specifier, "/")[0])); err == nil && st != nil {
				return true
			}
		}
	}
	return false
}

func (p *Project) relative(path string) string {
	rel, err := filepath.Rel(p.Root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

// ambientNames are the names declared with `declare` in the `.d.ts` files beside and below a project's tsconfig:
// globals the compiler knows without an import.
func (p *Project) ambientNames(from string) map[string]bool {
	cfgPath := findUp(filepath.Dir(from), "tsconfig.json")
	if cfgPath == "" {
		return nil
	}
	dir := filepath.Dir(cfgPath)
	if names, ok := p.ambient[dir]; ok {
		return names
	}
	names := map[string]bool{}
	if p.ambient == nil {
		p.ambient = map[string]map[string]bool{}
	}
	p.ambient[dir] = names
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(path, ".d.ts") {
			if f := p.Load(path); f != nil {
				collectAmbient(f.Root, names)
			}
		}
		return nil
	})
	return names
}

func collectAmbient(n *Node, names map[string]bool) {
	for _, c := range n.Children {
		switch c.Type {
		case "ambient_declaration":
			collectAmbient(c, names)
		case "function_signature", "function_declaration", "class_declaration", "abstract_class_declaration", "enum_declaration", "internal_module":
			if name := c.ChildByField("name"); name != nil {
				names[name.Text()] = true
			}
			if c.Type == "internal_module" {
				if body := c.ChildByField("body"); body != nil {
					collectAmbient(body, names)
				}
			}
		case "lexical_declaration", "variable_declaration":
			for _, d := range c.Children {
				if d.Type == "variable_declarator" {
					if name := d.ChildByField("name"); name != nil && name.Type == "identifier" {
						names[name.Text()] = true
					}
				}
			}
		case "statement_block":
			collectAmbient(c, names)
		}
	}
}

var nodeBuiltins = map[string]bool{}

func init() {
	for _, m := range strings.Fields("assert async_hooks buffer child_process cluster console constants crypto dgram diagnostics_channel dns domain events fs http http2 https inspector module net os path perf_hooks process punycode querystring readline repl stream string_decoder sys timers tls trace_events tty url util v8 vm wasi worker_threads zlib") {
		nodeBuiltins[m] = true
	}
}

// IsExternalModule says whether a specifier names a runtime built-in or a package installed for the file, which the
// bundler resolves and the analyzer does not read.
func (p *Project) IsExternalModule(from, specifier string) bool {
	if strings.HasPrefix(specifier, ".") || strings.HasPrefix(specifier, "/") || strings.HasPrefix(specifier, "#") {
		return false
	}
	if strings.HasPrefix(specifier, "node:") || strings.HasPrefix(specifier, "bun:") {
		return true
	}
	name, _ := packageName(specifier)
	if nodeBuiltins[strings.Split(specifier, "/")[0]] {
		return true
	}
	for c := filepath.Dir(from); ; c = filepath.Dir(c) {
		if st, err := os.Stat(filepath.Join(c, "node_modules", name)); err == nil && st.IsDir() {
			return true
		}
		if filepath.Dir(c) == c {
			return false
		}
	}
}
