// Package testlib holds the helpers shared by tests. Only test files may import it.
//
// There is no way to skip a test here, on purpose: a test that needs an outside
// tool fails when the tool is missing, so a gate can never pass by not running.
package testlib

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Root returns the directory of the repository: the nearest parent of the
// working directory that holds a go.mod and a quality directory.
func Root(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("working directory: %v", err)
	}
	root, err := findRoot(dir)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return root
}

func findRoot(dir string) (string, error) {
	for {
		if isFile(filepath.Join(dir, "go.mod")) && isDir(filepath.Join(dir, "quality")) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no repository root above the working directory")
		}
		dir = parent
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// FindTool returns the path of a tool: the pinned copy in bin/tools/bin of the
// repository first, then the search path.
func FindTool(root, name string) (string, error) {
	pinned := filepath.Join(root, "bin", "tools", "bin", name)
	if isFile(pinned) {
		return pinned, nil
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("tool %q is missing: run make tools", name)
	}
	return path, nil
}

// NeedTool returns the path of a tool the test cannot run without. When the
// tool is missing the test fails; it is never skipped.
func NeedTool(t testing.TB, name string) string {
	t.Helper()
	path, err := FindTool(Root(t), name)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return path
}

// Env returns an environment for a child process that can never ask a person
// for a password, with the pinned tools first on the path and the caches and
// temporary directories of the parent kept.
func Env(root string) []string {
	env := os.Environ()
	return append(env,
		"GIT_ASKPASS=/bin/false",
		"GIT_TERMINAL_PROMPT=0",
		"SSH_ASKPASS_REQUIRE=never",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"PATH="+filepath.Join(root, "bin", "tools", "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
}

// WriteTree writes the files (slash-separated paths relative to a new temporary
// directory) and returns the directory.
func WriteTree(t testing.TB, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("make directory for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

// PinSurface fails the test unless the exported surface of the package in dir is exactly
// want: every exported function, type, variable and constant ("Name"), and every exported
// method, interface method and struct field ("Type.Name"), from the non-test files. A
// helper home pins its surface so that nobody adds an escape hatch without changing a test.
func PinSurface(t testing.TB, dir string, want []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var got []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Clean(filepath.Join(dir, e.Name())), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		got = append(got, surfaceOf(file)...)
	}
	slices.Sort(got)
	want = slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Fatalf("the exported surface changed:\n got  %v\n want %v", got, want)
	}
}

func surfaceOf(file *ast.File) []string {
	var out []string
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			out = append(out, funcSurface(d)...)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				out = append(out, specSurface(spec)...)
			}
		}
	}
	return out
}

func funcSurface(d *ast.FuncDecl) []string {
	if !d.Name.IsExported() {
		return nil
	}
	if d.Recv == nil {
		return []string{d.Name.Name}
	}
	if recv := receiverName(d.Recv.List[0].Type); ast.IsExported(recv) {
		return []string{recv + "." + d.Name.Name}
	}
	return nil
}

func receiverName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return receiverName(x.X)
	case *ast.Ident:
		return x.Name
	}
	return ""
}

func specSurface(spec ast.Spec) []string {
	var out []string
	switch s := spec.(type) {
	case *ast.ValueSpec:
		for _, n := range s.Names {
			if n.IsExported() {
				out = append(out, n.Name)
			}
		}
	case *ast.TypeSpec:
		if !s.Name.IsExported() {
			return nil
		}
		out = append(out, s.Name.Name)
		var fields *ast.FieldList
		switch typ := s.Type.(type) {
		case *ast.StructType:
			fields = typ.Fields
		case *ast.InterfaceType:
			fields = typ.Methods
		}
		if fields != nil {
			for _, f := range fields.List {
				for _, n := range f.Names {
					if n.IsExported() {
						out = append(out, s.Name.Name+"."+n.Name)
					}
				}
			}
		}
	}
	return out
}

// ErrorText returns the text of an error, for a test that checks what a person will read. Nothing else in the
// repository may read the text of an error; a test that branches on it is checking the wrong thing.
func ErrorText(err error) string { return err.Error() }

// Panics says whether fn panicked, for a test of what is left behind by a panic.
func Panics(fn func()) (did bool) {
	defer func() { did = recover() != nil }()
	fn()
	return false
}
