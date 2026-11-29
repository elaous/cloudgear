package tsfront

import (
	"os"
	"path/filepath"
	"testing"
)

func load(t *testing.T, name, text string) (*Project, *File) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	p := NewProject()
	p.Root = dir
	f := p.Load(path)
	if f == nil {
		t.Fatal("cannot load")
	}
	return p, f
}

// identifiersNamed returns the reference identifiers with a name, in source order.
func identifiersNamed(f *File, name string) []*Node {
	var out []*Node
	f.Root.Walk(func(n *Node) bool {
		if (n.Type == "identifier" || n.Type == "shorthand_property_identifier_pattern") && n.Text() == name {
			out = append(out, n)
		}
		return true
	})
	return out
}

func TestVarInForInIsFunctionScoped(t *testing.T) {
	p, f := load(t, "a.ts", "function f(o: object) { for (var k in o) {} return k; }")
	ids := identifiersNamed(f, "k")
	if len(ids) != 2 || p.Reference(ids[1]) == nil {
		t.Fatalf("k after the loop must resolve: %v", ids)
	}
}

func TestDestructuringAssignmentWritesAreReferences(t *testing.T) {
	_, f := load(t, "a.ts", "let a = 0, b = 0; ({ a, b } = { a: 1, b: 2 });")
	for _, name := range []string{"a", "b"} {
		resolved := 0
		for _, id := range identifiersNamed(f, name) {
			if f.refs[id] != nil {
				resolved++
			}
		}
		if resolved != 1 {
			t.Errorf("%s: %d resolved references in the assignment pattern, want 1", name, resolved)
		}
	}
}

func TestTypeAssertionsUnwrapToTheExpression(t *testing.T) {
	_, f := load(t, "a.ts", "const e = <any>process.env; const g = (/* c */ process as any).env;")
	var envs int
	f.Root.Walk(func(n *Node) bool {
		if isEnvAccess(n) {
			envs++
		}
		return true
	})
	if envs != 2 {
		t.Fatalf("found %d env accesses, want 2", envs)
	}
}

func TestExportStarAsNamespace(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "helpers.ts", "export function help() {}")
	write(t, dir, "ns.ts", `export * as helpers from "./helpers";`)
	main := write(t, dir, "main.ts", `import { helpers } from "./ns"; helpers.help();`)
	p := NewProject()
	p.Root = dir
	f := p.Load(main)
	var access *Node
	f.Root.Walk(func(n *Node) bool {
		if n.Type == "member_expression" {
			access = n
		}
		return true
	})
	if b := p.Member(access); b == nil || b.Name != "help" {
		t.Fatalf("helpers.help resolved to %+v", b)
	}
}

func TestTSXParses(t *testing.T) {
	_, f := load(t, "view.tsx", "export function View() { return <div title={process.env.X}>x</div>; }")
	if f.HasError {
		t.Fatal("the TSX grammar must parse JSX")
	}
}

func TestUnresolvedImportStaysUnknown(t *testing.T) {
	p, f := load(t, "a.ts", `import { thing } from "not-installed"; thing();`)
	ids := identifiersNamed(f, "thing")
	b := p.Reference(ids[len(ids)-1])
	if b == nil || b.Kind != "import" {
		t.Fatalf("an import that leaves the project must stay an import binding, got %+v", b)
	}
}
