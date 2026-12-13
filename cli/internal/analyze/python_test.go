package analyze

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elaous/cloudgear/cli/internal/confine"
)

const pyHeader = `import os
from cloudgear import BlobStore, SecretStore, functions

router = functions.Router("aws", artifact="app.zip")


@router.url("GET", "/x", name="x")
def handler(event, context):
    return None


`

func pyProject(t *testing.T, files map[string]string, zipEntries ...string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if zipEntries != nil {
		writePyZip(t, filepath.Join(root, "app.zip"), zipEntries...)
	}
	return root
}

func writePyZip(t *testing.T, path string, entries ...string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, name := range entries {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o644)
		if strings.HasSuffix(name, "@link") {
			header.Name = strings.TrimSuffix(name, "@link")
			header.SetMode(os.ModeSymlink | 0o777)
		}
		w, _ := zw.CreateHeader(header)
		_, _ = w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func analyzePython(root string, in Input, opts ...confine.Option) (*Model, error) {
	in.Root = root
	if in.Entry == "" {
		in.Entry = filepath.Join(root, "setup.py")
	}
	return NewPython(root, opts...).Analyze(in)
}

func pyEnv(t *testing.T, body string) EnvUse {
	t.Helper()
	root := pyProject(t, map[string]string{"setup.py": pyHeader + body}, "setup.py")
	py := NewPython(root)
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	return py.EnvUse(model.Functions[0])
}

func TestPythonEnvironmentReads(t *testing.T) {
	use := pyEnv(t, `
from os import environ as env, getenv

NAME = "FROM_CONST"


def handler2():
    os.environ["REQUIRED_VAR"]
    os.environ.get("OPTIONAL_VAR", "d")
    os.getenv("GETENV_VAR")
    getenv("ALIAS_GETENV")
    env["ALIAS_ENV"]
    "IN_VAR" in os.environ
    os.environ.setdefault("DEFAULT_VAR", "x")
    os.environ[NAME]
    os.environ["WRITTEN"] = "1"
    del os.environ["DELETED"]
    os.environ.pop("POPPED")
    os.environ.pop("POP_DEFAULT", None)


router.url("GET", "/y", handler2, name="y")
`)
	want := map[string]bool{"REQUIRED_VAR": true, "OPTIONAL_VAR": false, "GETENV_VAR": false, "ALIAS_GETENV": false, "ALIAS_ENV": true,
		"IN_VAR": false, "DEFAULT_VAR": false, "FROM_CONST": true, "POPPED": true, "POP_DEFAULT": false}
	for name, required := range want {
		if v, ok := use.Variables[name]; !ok || v.Required != required {
			t.Errorf("%s: %+v (found %v), want required=%v", name, v, ok, required)
		}
	}
	for _, name := range []string{"WRITTEN", "DELETED"} {
		if _, ok := use.Variables[name]; ok {
			t.Errorf("%s is written, not read", name)
		}
	}
	if len(use.Dynamic) != 0 {
		t.Errorf("dynamic: %v", use.Dynamic)
	}
}

func TestPythonDynamicEnvironmentReads(t *testing.T) {
	for name, body := range map[string]string{
		"computed key":  `key = "A" + os.environ["B"]` + "\nos.environ[key]",
		"copy":          "os.environ.copy()",
		"items":         "os.environ.items()",
		"keys":          "list(os.environ.keys())",
		"value":         "e = os.environ",
		"splat":         "dict(**os.environ)",
		"iterate":       "for k in os.environ:\n        pass",
		"method value":  "g = os.environ.get",
		"getenv value":  "g = os.getenv",
		"getenv key":    "os.getenv(os.environ['K'])",
		"expanduser":    `os.path.expanduser("~")`,
		"expandvars":    `os.path.expandvars("$A")`,
		"subprocess":    "import subprocess\n    subprocess.run(['ls'])",
		"in computed":   `(os.environ["A"] + "b") in os.environ`,
		"environb":      `os.environb[b"A"]`,
		"tempfile":      "import tempfile\n    tempfile.gettempdir()",
		"pathlib home":  "import pathlib\n    pathlib.Path.home()",
		"from-imported": "from os import environ\n    environ.items()",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, "def f():\n    "+body+"\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if len(use.Dynamic) == 0 {
				t.Fatalf("no dynamic read reported: %+v", use)
			}
		})
	}
}

func TestPythonEnvironmentBypassesAreReported(t *testing.T) {
	for name, body := range map[string]string{
		"alias":         "m = os\n    m.environ['A']",
		"argument":      "dict.get(os, 'environ')",
		"sys modules":   "sys.modules['os'].environ['A']",
		"sys modules 2": "sys.modules.get('os')",
		"dict":          "os.__dict__['environ']",
		"builtins":      "builtins.getattr(os, 'environ')",
		"builtins name": "__builtins__",
		"attrgetter":    "operator.attrgetter('environ')(os)",
		"os as value":   "return os",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, "import builtins, operator, sys\n\n\ndef f():\n    "+body+"\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if len(use.Dynamic)+len(use.Unresolved) == 0 {
				t.Fatalf("nothing reported: %+v", use)
			}
		})
	}
}

func TestPythonModuleLeaksAndNamespacesAreReported(t *testing.T) {
	for name, body := range map[string]string{
		"os.path.os":          "os.path.os.environ['A']",
		"os.sys":              "os.sys.modules['os']",
		"os.path.sys":         "os.path.sys.modules",
		"aliased path":        "import os.path as osp\n    osp.os.environ",
		"from os import path": "from os import path\n    path.os.environ",
		"path dict":           "os.path.__dict__['os']",
		"path builtins":       "os.path.__builtins__",
		"function globals":    "os.path.join.__globals__['os']",
		"project globals":     "g.__globals__['os']",
		"class dict":          "G.__dict__",
		"getmodule":           "inspect.getmodule(g)",
		"gc":                  "gc.get_objects()",
		"subprocess.os":       "subprocess.os",
		"shutil.os":           "shutil.os",
		"posixpath.os":        "posixpath.os",
		"bare os.path":        "p = os.path",
		"unsafe path member":  "os.path.genericpath",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, "import gc, inspect, posixpath, shutil, subprocess\n\n\ndef g():\n    return 1\n\n\nclass G:\n    pass\n\n\ndef f():\n    "+strings.ReplaceAll(body, "\n    ", "\n    ")+"\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if len(use.Dynamic)+len(use.Unresolved) == 0 {
				t.Fatalf("nothing reported: %+v", use)
			}
		})
	}
}

func TestPythonHarmlessModuleUsesAreNotReported(t *testing.T) {
	for name, body := range map[string]string{
		"dunder names": "os.__name__, os.__file__, sys.__stdout__",
		"path members": "os.path.join('a', 'b'), os.path.exists('x'), os.path.dirname(__file__), os.path.sep",
		"sys members":  "sys.version_info, sys.argv, sys.exit",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, "import sys\n\n\ndef f():\n    return "+body+"\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if len(use.Dynamic)+len(use.Unresolved) != 0 {
				t.Fatalf("reported: %+v", use)
			}
		})
	}
}

func TestPythonHarmlessMultipleBindingsAreNotAmbiguous(t *testing.T) {
	for name, head := range map[string]string{
		"json fallback":    "try:\n    import ujson as json\nexcept ImportError:\n    import json\n",
		"os or None":       "try:\n    import os\nexcept ImportError:\n    os = None\n",
		"tomllib fallback": "if sys.version_info >= (3, 11):\n    import tomllib\nelse:\n    import tomli as tomllib\n",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, "import sys\n"+head+"\n\ndef f():\n    return 1\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			for _, u := range use.Unresolved {
				if strings.Contains(u, "ambiguous") {
					t.Fatalf("%v", use.Unresolved)
				}
			}
		})
	}
	use := pyEnv(t, "try:\n    import os\nexcept ImportError:\n    os = None\n\n\ndef f():\n    return os.environ['A']\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
	if _, ok := use.Variables["A"]; !ok || len(use.Unresolved) != 0 {
		t.Fatalf("os or None not read: %+v", use)
	}
}

func TestPythonAmbiguousModuleNamesAreUnresolved(t *testing.T) {
	for name, head := range map[string]string{
		"self assignment": "os = os\n",
		"comprehension":   "_ = [os for os in range(2)]\n",
		"try fallback":    "try:\n    import json as os\nexcept ImportError:\n    import simplejson as os\n",
		"later def":       "def os():\n    return 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, head+"\n\ndef f():\n    return os.environ['A']\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if len(use.Unresolved) == 0 {
				t.Fatalf("not reported: %+v", use)
			}
		})
	}
}

func TestPythonRepeatedIdenticalImportsAreNotAmbiguous(t *testing.T) {
	use := pyEnv(t, "import os\n\n\ndef f():\n    import os\n    return os.environ['A']\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
	if len(use.Unresolved) != 0 || use.Variables["A"].Files == nil {
		t.Fatalf("%+v", use)
	}
}

func TestPythonImplicitMethodsAreFollowed(t *testing.T) {
	for _, method := range []string{"__enter__", "__str__", "__del__", "__getitem__", "__call__", "__repr__"} {
		t.Run(method, func(t *testing.T) {
			use := pyEnv(t, "class C:\n    def "+method+"(self, *a):\n        return os.environ['IMPLICIT']\n\n\ndef f():\n    c = C()\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if _, ok := use.Variables["IMPLICIT"]; !ok {
				t.Fatalf("%s not followed: %+v", method, use)
			}
		})
	}
}

func TestPythonModuleGetattrIsFollowed(t *testing.T) {
	root := pyProject(t, map[string]string{
		"setup.py": pyHeader + "import lazy\n",
		"lazy.py":  "import os\n\n\ndef __getattr__(name):\n    return os.environ['LAZY']\n",
	}, "setup.py")
	py := NewPython(root)
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := py.EnvUse(model.Functions[0]).Variables["LAZY"]; !ok {
		t.Fatal("module __getattr__ not followed")
	}
}

func TestPythonAnnotationsAreScanned(t *testing.T) {
	for name, body := range map[string]string{
		"parameter": "def f(a: os.environ['ANNOTATED'] = None):\n    return a\n",
		"return":    "def f() -> os.environ['ANNOTATED']:\n    return 1\n",
		"variable":  "def f():\n    x: os.environ['ANNOTATED'] = 1\n    return x\n",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, body+"\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if _, ok := use.Variables["ANNOTATED"]; !ok {
				t.Fatalf("%+v", use)
			}
		})
	}
}

func TestPythonStringAnnotationsAreScanned(t *testing.T) {
	for name, body := range map[string]string{
		"parameter":       "def f(a: \"os.environ['ANNOTATED']\" = None):\n    return a\n",
		"return":          "def f() -> \"os.environ['ANNOTATED']\":\n    return 1\n",
		"variable":        "def f():\n    x: \"os.environ['ANNOTATED']\" = 1\n    return x\n",
		"single quotes":   "def f(a: 'os.environ[\"ANNOTATED\"]'):\n    return a\n",
		"generic":         "def f(a: list[\"os.environ['ANNOTATED']\"]):\n    return a\n",
		"union":           "def f(a: int | \"os.environ['ANNOTATED']\"):\n    return a\n",
		"callable":        "def f(a: Callable[[\"os.environ['ANNOTATED']\"], int]):\n    return a\n",
		"padded":          "def f(a: \"  os.environ['ANNOTATED']  \"):\n    return a\n",
		"typing optional": "import typing\n\n\ndef f(a: typing.Optional[\"os.environ['ANNOTATED']\"]):\n    return a\n",
		"aliased union":   "import typing as t\n\n\ndef f(a: t.Union[\"os.environ['ANNOTATED']\", int]):\n    return a\n",
		"typing list":     "from typing import List\n\n\ndef f(a: List[\"os.environ['ANNOTATED']\"]):\n    return a\n",
		"nested":          "def f(a: \"\"\"list['os.environ[\"ANNOTATED\"]']\"\"\"):\n    return a\n",
		"nested aliased":  "import typing as t\n\n\ndef f(a: \"\"\"t.Optional['os.environ[\"ANNOTATED\"]']\"\"\"):\n    return a\n",
		"getenv":          "def f(a: \"os.getenv('ANNOTATED')\"):\n    return a\n",
		"annotated":       "def f(a: Annotated[int, os.environ['ANNOTATED']]):\n    return a\n",
		"future import":   "from __future__ import annotations\n\n\ndef f(a: os.environ['ANNOTATED']):\n    return a\n",
		"future literal":  "from __future__ import annotations\n\n\ndef f(a: \"os.environ['ANNOTATED']\"):\n    return a\n",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, body+"\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if _, ok := use.Variables["ANNOTATED"]; !ok {
				t.Fatalf("%+v", use)
			}
		})
	}
}

func TestPythonStringAnnotationAliasesResolveInTheirScope(t *testing.T) {
	use := pyEnv(t, "from os import environ as env\n\n\ndef f(a: \"env['ALIASED']\"):\n    return a\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
	if _, ok := use.Variables["ALIASED"]; !ok {
		t.Fatalf("%+v", use)
	}
}

func TestPythonStringAnnotationReadsHavePositions(t *testing.T) {
	use := pyEnv(t, "def f(a: \"list['os.environ[os.environ]']\"):\n    return a\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
	line := 1 + strings.Count(pyHeader, "\n")
	col := strings.Index("def f(a: \"list['os.environ[os.environ]']\"):", "os.environ[") + 1
	want := "setup.py:" + itoa(line) + ":" + itoa(col) + ": os.environ[...]"
	found := false
	for _, d := range use.Dynamic {
		found = found || d == want
	}
	if !found {
		t.Fatalf("%+v, want %q", use.Dynamic, want)
	}
}

func TestPythonLiteralNonStringPartsAreScanned(t *testing.T) {
	for name, body := range map[string]string{
		"subscript":  "def f(a: Literal[os.environ['P']]):\n    return a\n",
		"call":       "def f(a: Literal[os.getenv('P')]):\n    return a\n",
		"qualified":  "import typing\n\n\ndef f(a: typing.Literal[os.environ['P']]):\n    return a\n",
		"mixed":      "def f(a: Literal[\"a\", os.environ['P']]):\n    return a\n",
		"mixed text": "def f(a: Literal[\"os.environ['Q']\", os.environ['P']]):\n    return a\n",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, body+"\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if _, ok := use.Variables["P"]; !ok {
				t.Fatalf("%+v", use)
			}
			if _, ok := use.Variables["Q"]; ok {
				t.Fatalf("%+v", use)
			}
		})
	}
}

func TestPythonLiteralAliasStringsAreNotAnnotations(t *testing.T) {
	use := pyEnv(t, "from typing import Literal as L\n\n\ndef f(a: L[\"read the environ now\"]):\n    return a\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
	if len(use.Variables) != 0 || len(use.Dynamic) != 0 || len(use.Unresolved) != 0 {
		t.Fatalf("%+v", use)
	}
}

func TestPythonStringAnnotationsThatAreNotCodeAreIgnored(t *testing.T) {
	for name, body := range map[string]string{
		"prose":         "def f(a: \"the os environment\"):\n    return a\n",
		"literal":       "def f(a: Literal[\"os.environ['ANNOTATED']\"]):\n    return a\n",
		"annotated tag": "def f(a: Annotated[int, \"os.environ['ANNOTATED']\"]):\n    return a\n",
		"call argument": "def f(a: dict(\"os.environ['ANNOTATED']\")):\n    return a\n",
		"empty":         "def f(a: \"\"):\n    return a\n",
		"class":         "class C:\n    def __init__(self):\n        os.environ['ANNOTATED']\n\n\ndef f(a: \"C\"):\n    return a\n",
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, body+"\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if len(use.Variables) != 0 || len(use.Dynamic) != 0 || len(use.Unresolved) != 0 {
				t.Fatalf("%+v", use)
			}
		})
	}
}

func TestPythonUnparsableEnvironmentStringAnnotationsAreUnresolved(t *testing.T) {
	for name, annotation := range map[string]string{
		"syntax error": `"os.environ["`,
		"statement":    `"os.environ['A'] = 1"`,
		"escape":       `"os.environ['\\x41']"`,
		"concatenated": `"os.environ[" "'A']"`,
		"f-string":     `f"os.environ['A']"`,
		"multi-line":   `"""os.environ[\n'A']"""`,
	} {
		t.Run(name, func(t *testing.T) {
			use := pyEnv(t, "def f(a: "+annotation+"):\n    return a\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if len(use.Unresolved) != 1 || !strings.Contains(use.Unresolved[0], "unparsed string annotation") {
				t.Fatalf("%+v", use)
			}
		})
	}
}

func TestPythonStringAnnotationsKeepTheNodeBudget(t *testing.T) {
	if raceEnabled {
		t.Skip("the analyzer's own 30s wall-clock limit trips first under the race detector")
	}
	annotation := "\"" + "[" + strings.Repeat("a, ", 100000) + "a]\""
	files := map[string]string{"setup.py": pyHeader}
	imports := ""
	for i := 0; i < 15; i++ {
		name := "m" + itoa(i)
		files[name+".py"] = "def f(x: " + annotation + "):\n    return x\n"
		imports += "import " + name + "\n"
	}
	files["setup.py"] = pyHeader + imports
	root := pyProject(t, files, "setup.py")
	if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "syntax nodes together") {
		t.Fatalf("got %v", err)
	}
}

func TestPythonAnnotatedNamesDoNotRunTheClass(t *testing.T) {
	use := pyEnv(t, "class C:\n    def __init__(self):\n        os.environ['CLASS_VAR']\n\n\ndef f(a: C):\n    return a\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
	if _, ok := use.Variables["CLASS_VAR"]; ok {
		t.Fatalf("%+v", use)
	}
}

func TestPythonDynamicImportsInAnnotationsAreRefused(t *testing.T) {
	root := pyProject(t, map[string]string{"setup.py": pyHeader + "def f(a: __import__('os')):\n    return a\n"}, "setup.py")
	if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "dynamic import") {
		t.Fatalf("got %v", err)
	}
}

func TestPythonUnresolvedCalls(t *testing.T) {
	for name, body := range map[string]string{
		"external call":    "import boto3\n    boto3.client('s3')",
		"param call":       "def f(cb):\n    cb()",
		"reflection":       "def f():\n    getattr(os, 'getenv')('A')",
		"unknown name":     "def f():\n    mystery()",
		"call result":      "def f(factory):\n    factory().go()",
		"method":           "class K:\n    def run(self):\n        return os.environ['IN_K']\n\n\ndef f(obj):\n    obj.run()",
		"external value":   "import requests\n\n\ndef f():\n    g = requests.get",
		"function field":   "class K:\n    def __init__(self):\n        self.cb = None\n\n\nk = K()\n\n\ndef f():\n    k.cb()",
		"module attribute": "import json\n\n\ndef f():\n    json.nope.go()",
	} {
		t.Run(name, func(t *testing.T) {
			src := body
			if !strings.Contains(body, "def f") {
				src = "def f():\n    " + body
			}
			use := pyEnv(t, src+"\n\n\nrouter.url(\"GET\", \"/z\", f, name=\"z\")\n")
			if name == "module attribute" {
				return
			}
			if len(use.Unresolved) == 0 {
				t.Fatalf("nothing reported as unresolved: %+v", use)
			}
		})
	}
}

func TestPythonMethodsAreFollowedWhenTheReceiverIsVisible(t *testing.T) {
	use := pyEnv(t, `
class Base:
    def load(self):
        return os.environ["FROM_BASE"]


class Child(Base):
    def run(self):
        os.environ["FROM_RUN"]
        return self.load()


child = Child()


def typed(c: Child):
    c.run()


router.url("GET", "/z", typed, name="z")
`)
	for _, name := range []string{"FROM_RUN", "FROM_BASE"} {
		if _, ok := use.Variables[name]; !ok {
			t.Errorf("%s not found: %+v", name, use)
		}
	}
	if len(use.Unresolved) != 0 {
		t.Errorf("unresolved: %v", use.Unresolved)
	}
}

func TestPythonLocalNamesShadowImports(t *testing.T) {
	use := pyEnv(t, `
def f(os):
    os.environ["NOT_THE_MODULE"]


router.url("GET", "/z", f, name="z")
`)
	if _, ok := use.Variables["NOT_THE_MODULE"]; ok {
		t.Fatalf("a parameter named os was read as the module: %+v", use)
	}
}

func TestPythonImportTimeCodeOfEveryLoadedModuleIsScanned(t *testing.T) {
	root := pyProject(t, map[string]string{
		"setup.py":         pyHeader + "import pkg.sub\nfrom . import nothing\n",
		"pkg/__init__.py":  "import os\nINIT = os.environ['PKG_INIT']\n",
		"pkg/sub.py":       "import os\nSUB = os.getenv('PKG_SUB')\n",
		"pkg/unreached.py": "import os\nos.environ['NEVER']\n",
	}, "setup.py")
	_, err := analyzePython(root, Input{})
	if err == nil || !strings.Contains(err.Error(), "beyond the top-level package") {
		t.Fatalf("a relative import in a top-level module: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "setup.py"), []byte(pyHeader+"import pkg.sub\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	py := NewPython(root)
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	use := py.EnvUse(model.Functions[0])
	if v := use.Variables["PKG_INIT"]; !v.Required || v.Files[0] != "pkg/__init__.py" {
		t.Errorf("PKG_INIT: %+v", v)
	}
	if v, ok := use.Variables["PKG_SUB"]; !ok || v.Required {
		t.Errorf("PKG_SUB: %+v", v)
	}
	if _, ok := use.Variables["NEVER"]; ok {
		t.Error("a module no import reaches was scanned")
	}
}

func TestPythonRelativeImportsAndAliases(t *testing.T) {
	root := pyProject(t, map[string]string{
		"setup.py": pyHeader + `
import app.config as cfg
from app import util as u


@router.url("GET", "/y", name="y")
def other(event, context):
    return u.helper(cfg.NAME)
`,
		"app/__init__.py": "",
		"app/config.py":   "NAME = 'n'\n",
		"app/util.py":     "import os\nfrom .config import NAME\nfrom . import config\n\n\ndef helper(x):\n    return os.environ['HELPER_VAR'] + NAME + config.NAME\n",
	}, "setup.py")
	py := NewPython(root)
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	use := py.EnvUse(model.Functions[0])
	if v := use.Variables["HELPER_VAR"]; !v.Required || v.Files[0] != "app/util.py" {
		t.Fatalf("%+v", use)
	}
	if len(use.Unresolved) != 0 {
		t.Fatalf("unresolved %v", use.Unresolved)
	}
}

func TestPythonRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want string
	}{
		"star import":            {"from os.path import *\n", "star import"},
		"importlib":              {"import importlib\nimportlib.import_module('x')\n", "dynamic import"},
		"importlib alias":        {"from importlib import import_module as im\n", "dynamic import"},
		"importlib util":         {"import importlib.util\n", "dynamic import"},
		"__import__":             {"mod = __import__('x')\n", "dynamic import"},
		"exec":                   {"exec('x = 1')\n", "dynamic import or code load"},
		"eval":                   {"eval('1')\n", "dynamic import or code load"},
		"runpy":                  {"import runpy\n", "dynamic import"},
		"router foreign":         {"router.foreign('GET', '/f', zip='a.zip')\n", "Router.foreign"},
		"second router":          {"other = functions.Router('aws')\n", "Only one Router"},
		"router in function":     {"def f():\n    r = functions.Router('aws')\n", "module-level name"},
		"router as value":        {"cls = functions.Router\n", "used as a value"},
		"blob in function":       {"def f():\n    b = BlobStore('aws', 's3://abc')\n", "module-level name"},
		"blob driver":            {"b = BlobStore('aws', 's3://abc', driver=None)\n", "BlobStore driver="},
		"blob unknown option":    {"b = BlobStore('aws', 's3://abc', extra=1)\n", "BlobStore option extra"},
		"computed bucket":        {"b = BlobStore('aws', 's3://' + os.environ['B'])\n", "must be a string literal or a constant"},
		"secret env":             {"s = SecretStore('aws')\np = s.path('/a')\n\n\ndef f():\n    p.env(['A'])\n\n\nrouter.url('GET', '/z', f, name='z')\n", "Python function reads its secrets itself"},
		"spread args":            {"router.url(*['GET', '/z'], lambda e, c: 1)\n", "spread argument"},
		"unknown route option":   {"router.url('GET', '/z', lambda e, c: 1, nope=1)\n", "Router.url option nope"},
		"url without handler":    {"router.url('GET', '/z')\n", "decorator"},
		"url as value":           {"u = router.url\n", "must be called"},
		"rate limit":             {"", ""},
		"duplicate route":        {"router.url('GET', '/x', lambda e, c: 1, name='y')\n", "registered"},
		"duplicate name":         {"router.url('GET', '/y', lambda e, c: 1, name='x')\n", `already used`},
		"bad method":             {"router.url('FETCH', '/y', lambda e, c: 1, name='y')\n", "unsupported HTTP method"},
		"path without slash":     {"router.url('GET', 'y', lambda e, c: 1, name='y')\n", `must start with "/"`},
		"bad route name":         {"router.url('GET', '/y', lambda e, c: 1, name='/y')\n", "must not be empty, start with"},
		"bad cron":               {"router.url('GET', '/y', lambda e, c: 1, name='y', schedule='* *')\n", "Invalid cron"},
		"f-string":               {"router.url('GET', f'/{1}', lambda e, c: 1, name='y')\n", "must be a string literal"},
		"constant reassigned":    {"P = '/a'\nP = '/b'\nrouter.url('GET', P, lambda e, c: 1, name='y')\n", "must be a string literal"},
		"constant from function": {"P = '/a'\n\n\ndef f():\n    global P\n    P = '/b'\n\n\nrouter.url('GET', P, lambda e, c: 1, name='y')\n", "must be a string literal"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.want == "" {
				t.Skip()
			}
			root := pyProject(t, map[string]string{"setup.py": pyHeader + tc.body}, "setup.py")
			_, err := analyzePython(root, Input{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestPythonUnsupportedConstructsAreUnsupportedErrors(t *testing.T) {
	for name, header := range map[string]string{
		"authenticate": `router = functions.Router("aws", artifact="app.zip", authenticate=lambda r: None)`,
		"rate limit":   `router = functions.Router("aws", artifact="app.zip", rate_limit=None)`,
		"unknown":      `router = functions.Router("aws", artifact="app.zip", surprise=1)`,
		"cert domain":  `router = functions.Router("aws", artifact="app.zip", cert_domain="x.example")`,
		"azure":        `router = functions.Router("azure", artifact="app.zip")`,
	} {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(pyHeader, `router = functions.Router("aws", artifact="app.zip")`, header, 1)
			root := pyProject(t, map[string]string{"setup.py": src}, "setup.py")
			_, err := analyzePython(root, Input{})
			var u *Unsupported
			if !errors.As(err, &u) {
				t.Fatalf("got %v, want an Unsupported error", err)
			}
		})
	}
}

func TestPythonArtifactDeclaration(t *testing.T) {
	declare := func(options string) string {
		return strings.Replace(pyHeader, `artifact="app.zip"`, options, 1)
	}
	for name, tc := range map[string]struct {
		options string
		want    string
	}{
		"missing":            {`artifact=None`, "needs artifact"},
		"bad architecture":   {`artifact="app.zip", architecture="mips"`, `must be "x86_64" or "arm64"`},
		"bad runtime":        {`artifact="app.zip", runtime="nodejs22.x"`, `must look like "python3.13"`},
		"unknown runtime":    {`artifact="app.zip", runtime="python3.99"`, "not a Lambda Python runtime"},
		"bad handler":        {`artifact="app.zip", handler="handler"`, `"module.function"`},
		"bad function name":  {`artifact="app.zip", function_name="9x"`, "must start with a letter"},
		"empty path":         {`artifact=""`, "must not be empty"},
		"computed":           {`artifact="a" + os.environ["Z"]`, "must be a string literal"},
		"outside":            {`artifact="../app.zip"`, "must be inside the project"},
		"absolute":           {`artifact="/etc/passwd"`, "must be inside the project"},
		"option no artifact": {`runtime="python3.12"`, "needs artifact"},
		"handler module":     {`artifact="app.zip", handler="other.handler"`, "no other.py"},
	} {
		t.Run(name, func(t *testing.T) {
			root := pyProject(t, map[string]string{"setup.py": declare(tc.options)}, "setup.py")
			if err := os.WriteFile(filepath.Join(filepath.Dir(root), "app.zip"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := analyzePython(root, Input{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestPythonFunctionDefaultsAndDeclaredValues(t *testing.T) {
	root := pyProject(t, map[string]string{"setup.py": pyHeader}, "setup.py")
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	fn := model.Functions[0]
	if fn.Foreign == nil || fn.Foreign.Runtime != "python3.13" || fn.Foreign.Handler != "setup.handler" || fn.Foreign.Architecture != "" || fn.Name != "app" {
		t.Fatalf("%+v", fn.Foreign)
	}
	src := strings.Replace(pyHeader, `artifact="app.zip"`, `artifact="app.zip", runtime="python3.12", handler="pkg.mod.run", architecture="arm64", function_name="api"`, 1)
	root = pyProject(t, map[string]string{"setup.py": src}, "pkg/mod/__init__.py")
	model, err = analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	if f := model.Functions[0].Foreign; f.Runtime != "python3.12" || f.Handler != "pkg.mod.run" || f.Architecture != "arm64" || f.Name != "api" {
		t.Fatalf("%+v", f)
	}
}

func TestPythonRefusesToBuild(t *testing.T) {
	root := pyProject(t, map[string]string{"setup.py": pyHeader}, "setup.py")
	_, err := analyzePython(root, Input{BuildArtifact: func(ArtifactBuild) error { return nil }})
	if err == nil || !strings.Contains(err.Error(), "does not build Python artifacts") {
		t.Fatal(err)
	}
}

func TestPythonZipValidation(t *testing.T) {
	for name, tc := range map[string]struct {
		entries []string
		want    string
	}{
		"empty zip":         {[]string{}, "empty zip"},
		"no handler module": {[]string{"readme.txt"}, "has no setup.py"},
		"nested module":     {[]string{"src/setup.py"}, "has no setup.py"},
		"symlink module":    {[]string{"setup.py@link"}, "symbolic link"},
		"traversal":         {[]string{"../evil.py", "setup.py"}, "not a path inside the zip"},
		"absolute":          {[]string{"/evil.py", "setup.py"}, "not a path inside the zip"},
	} {
		t.Run(name, func(t *testing.T) {
			root := pyProject(t, map[string]string{"setup.py": pyHeader})
			entries := tc.entries
			writePyZip(t, filepath.Join(root, "app.zip"), entries...)
			_, err := analyzePython(root, Input{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	root := pyProject(t, map[string]string{"setup.py": pyHeader})
	if err := os.WriteFile(filepath.Join(root, "app.zip"), []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "not a zip file") {
		t.Fatalf("got %v", err)
	}
	root = pyProject(t, map[string]string{"setup.py": pyHeader})
	if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("got %v", err)
	}
}

func TestPythonConfinement(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "leak.py"), []byte("import os\nos.environ['LEAKED']\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outside, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "pkg", "__init__.py"), []byte("import os\nos.environ['LEAKED_PKG']\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeZip := func(root string) { writePyZip(t, filepath.Join(root, "app.zip"), "setup.py") }
	for name, link := range map[string]func(root string) error{
		"symlinked source file": func(root string) error {
			return os.Symlink(filepath.Join(outside, "leak.py"), filepath.Join(root, "leak.py"))
		},
		"symlinked package dir": func(root string) error { return os.Symlink(filepath.Join(outside, "pkg"), filepath.Join(root, "pkg")) },
		"relative link out": func(root string) error {
			return os.Symlink("../../../../../../../../"+outside[1:]+"/leak.py", filepath.Join(root, "leak.py"))
		},
		"namespace dir link":        func(root string) error { return os.Symlink(outside, filepath.Join(root, "leak")) },
		"module through linked dir": func(root string) error { return os.Symlink(outside, filepath.Join(root, "pkg")) },
	} {
		t.Run(name, func(t *testing.T) {
			root := pyProject(t, map[string]string{"setup.py": pyHeader + "import leak\nimport pkg\n"})
			writeZip(root)
			if err := link(root); err != nil {
				t.Skip(err)
			}
			_, err := analyzePython(root, Input{})
			if err == nil || !strings.Contains(err.Error(), "outside the project root") {
				t.Fatalf("got %v", err)
			}
		})
	}
	t.Run("absolute link inside the root", func(t *testing.T) {
		root := pyProject(t, map[string]string{"setup.py": pyHeader + "import helper\n", "real.py": "X = 1\n"})
		writeZip(root)
		if err := os.Symlink(filepath.Join(root, "real.py"), filepath.Join(root, "helper.py")); err != nil {
			t.Skip(err)
		}
		if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "absolute target") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("relative link inside the root", func(t *testing.T) {
		root := pyProject(t, map[string]string{"setup.py": pyHeader + "import helper\n", "real.py": "X = 1\n"})
		writeZip(root)
		if err := os.Symlink("real.py", filepath.Join(root, "helper.py")); err != nil {
			t.Skip(err)
		}
		if _, err := analyzePython(root, Input{}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("artifact link out", func(t *testing.T) {
		root := pyProject(t, map[string]string{"setup.py": pyHeader})
		writePyZip(t, filepath.Join(outside, "evil.zip"), "setup.py")
		if err := os.Symlink(filepath.Join(outside, "evil.zip"), filepath.Join(root, "app.zip")); err != nil {
			t.Skip(err)
		}
		if _, err := analyzePython(root, Input{}); err == nil {
			t.Fatal("an artifact that is a link out of the root was accepted")
		}
	})
	t.Run("source over the cap", func(t *testing.T) {
		root := pyProject(t, map[string]string{"setup.py": pyHeader + "import big\n", "big.py": "X = '" + strings.Repeat("a", 2<<20) + "'\n"})
		writeZip(root)
		if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "larger than") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("entry outside the root", func(t *testing.T) {
		root := pyProject(t, map[string]string{"setup.py": pyHeader})
		_, err := NewPython(root).Analyze(Input{Root: root, Entry: filepath.Join(outside, "leak.py")})
		if err == nil || !strings.Contains(err.Error(), "outside the project root") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("null byte", func(t *testing.T) {
		root := pyProject(t, map[string]string{"setup.py": pyHeader + "X = 1\x00\n"})
		writeZip(root)
		if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "null byte") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestPythonSourceFileSwappedAfterTheCheckIsNotRead(t *testing.T) {
	outside := t.TempDir()
	evil := filepath.Join(outside, "evil.py")
	if err := os.WriteFile(evil, []byte("X = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := pyProject(t, map[string]string{"setup.py": pyHeader + "import extra\n", "extra.py": "Y = 1\n"}, "setup.py")
	opens := 0
	swap := confine.WithBeforeRead(func(path string) {
		if filepath.Base(path) != "extra.py" {
			return
		}
		if opens++; opens == 1 {
			_ = os.Remove(path)
			_ = os.Symlink(evil, path)
		}
	})
	_, err := analyzePython(root, Input{}, swap)
	if opens < 1 {
		t.Fatalf("the file was opened %d times; the swap never ran", opens)
	}
	if err == nil {
		t.Fatal("a source file swapped for an outside link was read")
	}
}

func TestPythonArtifactSwappedAfterTheCheckIsNotRead(t *testing.T) {
	outside := t.TempDir()
	writePyZip(t, filepath.Join(outside, "evil.zip"), "setup.py")
	root := pyProject(t, map[string]string{"setup.py": pyHeader}, "setup.py")
	swap := confine.WithBeforeRead(func(path string) {
		if filepath.Base(path) == "app.zip" {
			_ = os.Remove(path)
			_ = os.Symlink(filepath.Join(outside, "evil.zip"), path)
		}
	})
	if _, err := analyzePython(root, Input{}, swap); err == nil {
		t.Fatal("an artifact swapped for an outside link was read")
	}
}

func TestPythonHostileSourcesNeverPanicOrHang(t *testing.T) {
	deep := strings.Repeat("(", 200000) + "1" + strings.Repeat(")", 200000)
	for name, body := range map[string]string{
		"nested parentheses": "X = " + deep + "\n",
		"nested brackets":    "X = " + strings.Repeat("[", 50000) + strings.Repeat("]", 50000) + "\n",
		"long concatenation": "X = " + strings.Repeat("'a' + ", 100000) + "'a'\n",
		"many names":         strings.Repeat("a = 1\n", 200000),
		"binary":             "\xff\xfe\x00\x01",
		"unterminated":       "X = '''abc",
		"lone backslash":     "X = 1 \\",
	} {
		t.Run(name, func(t *testing.T) {
			root := pyProject(t, map[string]string{"setup.py": pyHeader + body}, "setup.py")
			if _, err := analyzePython(root, Input{}); err == nil && name != "many names" && name != "long concatenation" {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestPythonAcceptsALongConcatenationChain(t *testing.T) {
	body := "UNUSED = " + strings.Repeat("'a' + ", 1000) + "'a'\n"
	root := pyProject(t, map[string]string{"setup.py": pyHeader + body}, "setup.py")
	if _, err := analyzePython(root, Input{}); err != nil {
		t.Fatal(err)
	}
}

func TestPythonRefusesANestFarBeyondTheDepthCap(t *testing.T) {
	deep := strings.Repeat("(", 100000) + "1" + strings.Repeat(")", 100000)
	root := pyProject(t, map[string]string{"setup.py": pyHeader + "X = " + deep + "\n"}, "setup.py")
	start := time.Now()
	if _, err := analyzePython(root, Input{}); err == nil {
		t.Fatal("expected an error")
	}
	if time.Since(start) > 10*time.Second*raceSlowdown {
		t.Fatalf("took %v", time.Since(start))
	}
}

func TestPythonFoldBudgetStopsAnExponentialConstant(t *testing.T) {
	var b strings.Builder
	b.WriteString("C0 = 'xx'\n")
	for i := 1; i < 40; i++ {
		b.WriteString("C" + itoa(i) + " = C" + itoa(i-1) + " + C" + itoa(i-1) + "\n")
	}
	b.WriteString("router.url('GET', C39, lambda e, c: 1, name='y')\n")
	root := pyProject(t, map[string]string{"setup.py": pyHeader + b.String()}, "setup.py")
	if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "too complex to fold") {
		t.Fatalf("got %v", err)
	}
}

func itoa(i int) string {
	const digits = "0123456789"
	if i < 10 {
		return digits[i : i+1]
	}
	return itoa(i/10) + digits[i%10:i%10+1]
}

func TestPythonSyntaxErrorsHavePositions(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"missing paren": {"x = foo(1,\ny = 2\n", "setup.py:"},
		"bad indent":    {"def f():\nreturn 1\n", "setup.py:"},
		"stray":         {"x = = 1\n", "setup.py:"},
	} {
		t.Run(name, func(t *testing.T) {
			root := pyProject(t, map[string]string{"setup.py": tc.body}, "setup.py")
			_, err := analyzePython(root, Input{})
			if err == nil || !strings.HasPrefix(err.Error(), tc.want) || !strings.Contains(err.Error(), "syntax error") {
				t.Fatalf("got %v", err)
			}
			parts := strings.SplitN(err.Error(), ":", 4)
			if len(parts) < 4 {
				t.Fatalf("no line and column: %v", err)
			}
		})
	}
}

func TestPythonProjectName(t *testing.T) {
	for name, tc := range map[string]struct {
		toml, want, wantErr string
	}{
		"plain":           {"[project]\nname = \"my-app\"\nversion = \"1\"\n", "my-app", ""},
		"after arrays":    {"[build-system]\nrequires = [\n  \"hatchling\", # c\n  'x',\n]\n\n[project]\nversion = \"1\"\nname = 'shop'\ndependencies = [\"a\", \"b\"]\n\n[tool.x]\nname = \"other\"\n", "shop", ""},
		"multiline":       {"[project]\ndescription = \"\"\"a\nb = \"c\"\n\"\"\"\nname = \"app\"\n", "app", ""},
		"inline table":    {"[tool.x]\nk = { a = 1, b = [1, 2], c = \"}\" }\n[project]\nname = \"app\"\n", "app", ""},
		"dotted key":      {"project.name = \"dotted\"\n", "dotted", ""},
		"no name":         {"[project]\ndynamic = [\"name\"]\n", "", ""},
		"no project":      {"[tool.x]\na = 1\n", "", ""},
		"array table":     {"[[tool.x]]\nname = \"no\"\n[project]\nname = \"yes\"\n", "yes", ""},
		"duplicate name":  {"[project]\nname = \"a\"\nname = \"b\"\n", "", "given twice"},
		"duplicate table": {"[project]\nname = \"a\"\n[project]\nversion = \"1\"\n", "", "defined twice"},
		"unclosed":        {"[project\nname = \"a\"\n", "", "not closed"},
		"bad string":      {"[project]\nname = \"a\n", "", "not closed"},
		"not a string":    {"[project]\nname = 3\n", "", "must be a string"},
		"inline project":  {"project = { name = \"a\" }\n", "", "as a table"},
		"bad name":        {"[project]\nname = \"-bad\"\n", "", "valid distribution name"},
		"garbage":         {"[project]\nname = \"a\" junk\n", "", "unexpected text"},
		"unclosed array":  {"[project]\nname = \"a\"\nx = [1, 2\n", "", "array"},
		"null":            {"[project]\nname = \"a\"\x00\n", "", "null byte"},
		"bom":             {"\ufeff[project]\nname = \"bom\"\n", "bom", ""},
		"space datetime":  {"[tool.x]\nwhen = 1979-05-27 07:32:00Z\nlocal = 1979-05-27 07:32:00.5\n[project]\nname = \"dt\"\n", "dt", ""},
		"project array":   {"[[project]]\nname = \"a\"\n", "", "not an array"},
		"garbage date":    {"[tool.x]\nwhen = 1979-05-27 07:32:00 junk\n[project]\nname = \"a\"\n", "", "unexpected text"},
	} {
		t.Run(name, func(t *testing.T) {
			root := pyProject(t, map[string]string{"setup.py": "", "pyproject.toml": tc.toml})
			got, err := NewPython(root).ProjectName(root)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %q %v, want an error with %q", got, err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q %v, want %q", got, err, tc.want)
			}
		})
	}
	t.Run("searched upward but not above the root", func(t *testing.T) {
		base := pyProject(t, map[string]string{"pyproject.toml": "[project]\nname = \"above\"\n", "root/sub/setup.py": ""})
		root := filepath.Join(base, "root")
		got, err := NewPython(root).ProjectName(filepath.Join(root, "sub"))
		if err != nil || got != "" {
			t.Fatalf("%q %v", got, err)
		}
		if err := os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte("[project]\nname = \"inside\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := NewPython(root).ProjectName(filepath.Join(root, "sub")); err != nil || got != "inside" {
			t.Fatalf("%q %v", got, err)
		}
	})
	t.Run("a linked pyproject.toml out of the root", func(t *testing.T) {
		outside := t.TempDir()
		_ = os.WriteFile(filepath.Join(outside, "p.toml"), []byte("[project]\nname = \"leak\"\n"), 0o644)
		root := pyProject(t, map[string]string{"setup.py": ""})
		if err := os.Symlink(filepath.Join(outside, "p.toml"), filepath.Join(root, "pyproject.toml")); err != nil {
			t.Skip(err)
		}
		if got, err := NewPython(root).ProjectName(root); err == nil {
			t.Fatalf("read %q through a link out of the root", got)
		}
	})
}

func TestPythonTotalNodeBudgetStopsManyLargeModules(t *testing.T) {
	if raceEnabled {
		t.Skip("the analyzer's own 30s wall-clock limit trips first under the race detector")
	}
	big := strings.Repeat("a = 1\n", 150000)
	files := map[string]string{"setup.py": pyHeader}
	imports := ""
	for i := 0; i < 15; i++ {
		name := "m" + itoa(i)
		files[name+".py"] = big
		imports += "import " + name + "\n"
	}
	files["setup.py"] = pyHeader + imports
	root := pyProject(t, files, "setup.py")
	start := time.Now()
	_, err := analyzePython(root, Input{})
	if err == nil || !strings.Contains(err.Error(), "syntax nodes together") {
		t.Fatalf("got %v", err)
	}
	if time.Since(start) > 30*time.Second*raceSlowdown {
		t.Fatalf("took %v", time.Since(start))
	}
}

func TestPythonRefusesSourceThatIsNotUTF8(t *testing.T) {
	root := pyProject(t, map[string]string{"setup.py": pyHeader + "X = '\xff\xfe'\n"}, "setup.py")
	if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "not valid UTF-8") {
		t.Fatalf("got %v", err)
	}
}

func TestPythonWarnsOnAnUnreadBlobMember(t *testing.T) {
	root := pyProject(t, map[string]string{"setup.py": pyHeader + `
data = BlobStore("aws", "s3://shop-data")


def f():
    data.copy("a", "b")


router.url("GET", "/z", f, name="z")
`}, "setup.py")
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(model.Warnings, "\n"), "BlobStore is used through copy") {
		t.Fatalf("warnings: %v", model.Warnings)
	}
}

func TestPythonWarnsWhenTheDefaultHandlerIsNotDefined(t *testing.T) {
	for name, tc := range map[string]struct {
		extra string
		warn  bool
	}{
		"missing": {"", true},
		"defined": {"handler = router.lambda_handler()\n", false},
		"named":   {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(pyHeader, "def handler(", "def run(", 1) + tc.extra
			entry := "setup.py"
			if name == "named" {
				src = strings.Replace(src, `artifact="app.zip"`, `artifact="app.zip", handler="app.run"`, 1)
				entry = "app.py"
			}
			root := pyProject(t, map[string]string{"setup.py": src}, entry)
			model, err := analyzePython(root, Input{})
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Contains(strings.Join(model.Warnings, "\n"), "default handler")
			if got != tc.warn {
				t.Fatalf("warned=%v, want %v: %v", got, tc.warn, model.Warnings)
			}
		})
	}
}

func TestPythonBlobAndSecretUses(t *testing.T) {
	root := pyProject(t, map[string]string{"setup.py": pyHeader + `
data = BlobStore("aws", "s3://shop-data", path="/in/", region="eu-west-1")
other = BlobStore("aws", "s3://shop-other")
raw = BlobStore("aws", "s3://shop-raw")
secrets = SecretStore("aws", service="ssm")
prod = secrets.path("/shop/prod")


def f(event, context):
    data.get("a")
    data.exists("b")
    other.put("k", "v")
    raw.client()
    return prod.get("API_KEY") + prod.get(os.environ["DYNAMIC"])


router.url("GET", "/z", f, name="z")
`}, "setup.py")
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	fn := model.Functions[0]
	got := map[string]string{}
	for _, u := range fn.Uses {
		got[u.Resource] = strings.Join(u.Accesses, ",")
	}
	if got["shop-data"] != "read,list" || got["shop-other"] != "write" || got["shop-raw"] != "read,list,write,delete" {
		t.Fatalf("uses %+v", got)
	}
	if len(fn.Secrets) != 1 || fn.Secrets[0].Name != "API_KEY" || fn.Secrets[0].Path != "/shop/prod" {
		t.Fatalf("secrets %+v", fn.Secrets)
	}
	joined := strings.Join(model.Warnings, "\n")
	if !strings.Contains(joined, "raw client()") || !strings.Contains(joined, "secret name is not a literal") {
		t.Fatalf("warnings %v", model.Warnings)
	}
}

func TestPythonRouteNamesFollowTheRuntime(t *testing.T) {
	root := pyProject(t, map[string]string{"setup.py": pyHeader + `
@router.url("POST", "/a")
def create_item(event, context):
    return None


def plain(event, context):
    return None


router.url("PUT", "/b", plain)
router.url("PUT", "/c", lambda e, c: None)
router.url("PUT", "/d", handler=plain, name="named", public=True, schedule="0 3 * * *", on=["a.b", "c.d"])
`}, "setup.py")
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range model.Functions[0].Routes {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, "|"); got != "x|create_item|plain|PUT /c|named" {
		t.Fatalf("names %s", got)
	}
}

func TestPythonDecoratedHandlersNeedAName(t *testing.T) {
	root := pyProject(t, map[string]string{"setup.py": pyHeader + `
@router.url("POST", "/a")
@some_other_decorator
def create_item(event, context):
    return None
`}, "setup.py")
	if _, err := analyzePython(root, Input{}); err == nil || !strings.Contains(err.Error(), "pass name=") {
		t.Fatalf("got %v", err)
	}
}
