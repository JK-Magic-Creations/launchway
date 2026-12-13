package archtest

import (
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"
)

// nativeExtensions are the files the go command builds or links into a package besides Go: assembly, objects and the
// sources cgo compiles. None of the gates reads them (the linters, the vulnerability check and the tests see only the
// Go), so code in them would run unreviewed by any gate.
var nativeExtensions = map[string]string{
	".s": "an assembly file", ".S": "an assembly file", ".sx": "an assembly file",
	".syso": "an object file",
	".c":    "a C source", ".h": "a C header",
	".cc": "a C++ source", ".cpp": "a C++ source", ".cxx": "a C++ source", ".hh": "a C++ header", ".hpp": "a C++ header", ".hxx": "a C++ header",
	".m": "an Objective-C source",
	".f": "a Fortran source", ".F": "a Fortran source", ".for": "a Fortran source", ".f90": "a Fortran source",
	".swig": "a SWIG interface", ".swigcxx": "a SWIG interface",
}

// allowedNative names the tracked files of nativeExtensions, and the Go files that use cgo, that may be there, each
// with its reason. There are none.
var allowedNative = map[string]string{}

// nativeFindings names every tracked file the gates cannot see into: a file of nativeExtensions, or a Go file that
// imports "C" (cgo).
func nativeFindings(root string, files []string, allowed map[string]string) []string {
	var out []string
	for _, rel := range files {
		if _, ok := allowed[rel]; ok {
			continue
		}
		if kind, ok := nativeExtensions[path.Ext(rel)]; ok {
			out = append(out, rel+": "+kind+" is tracked; the gates see only Go, so code in it would run unreviewed")
			continue
		}
		if !strings.HasSuffix(rel, ".go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, filepath.FromSlash(rel)), nil, parser.ImportsOnly)
		if err != nil {
			out = append(out, rel+": its imports cannot be read: "+report.Text(err))
			continue
		}
		for _, imp := range f.Imports {
			if p, err := strconv.Unquote(imp.Path.Value); err == nil && p == "C" {
				out = append(out, rel+": it uses cgo (import \"C\"); the gates see only Go, so the C in it would run unreviewed")
			}
		}
	}
	return out
}

func TestNoCodeIsHiddenFromTheGates(t *testing.T) {
	root := testlib.Root(t)
	files, err := trackedFiles(root)
	if err != nil {
		t.Fatalf("listing tracked files: %v", err)
	}
	for _, f := range nativeFindings(root, files, allowedNative) {
		t.Error(f)
	}
}

func TestCodeHiddenFromTheGatesIsFound(t *testing.T) {
	files := map[string]string{
		"pkg/asm_amd64.s":     "TEXT ·f(SB),$0\n",
		"pkg/asm_arm64.S":     "nop\n",
		"pkg/rsrc.syso":       "\x4c\x01",
		"pkg/a.c":             "int f(void) { return 0; }\n",
		"pkg/a.h":             "int f(void);\n",
		"pkg/b.cpp":           "int g() { return 0; }\n",
		"pkg/m.m":             "\n",
		"pkg/f.f90":           "\n",
		"pkg/i.swig":          "\n",
		"pkg/cgo.go":          "package pkg\n\n// int f(void) { return 0; }\nimport \"C\"\n",
		"pkg/cgogroup.go":     "package pkg\n\nimport (\n\t\"fmt\"\n\tc \"C\"\n)\n\nvar _ = fmt.Sprint\nvar _ = c.f\n",
		"pkg/plain.go":        "package pkg\n\nimport \"fmt\"\n\nvar _ = fmt.Sprint\n",
		"pkg/comment.go":      "package pkg\n\n// import \"C\" in a comment is not cgo\n",
		"pkg/notes.txt":       "a .s file is assembly\n",
		"pkg/allowed_amd64.s": "TEXT ·g(SB),$0\n",
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	root := writeTree(t, files)
	got := nativeFindings(root, names, map[string]string{"pkg/allowed_amd64.s": "a reason"})
	if len(got) != 11 {
		t.Fatalf("want 11 findings (nine native files, two cgo files), got %d:\n%s", len(got), strings.Join(got, "\n"))
	}
	for _, f := range got {
		if strings.HasPrefix(f, "pkg/plain.go") || strings.HasPrefix(f, "pkg/comment.go") || strings.HasPrefix(f, "pkg/notes.txt") || strings.HasPrefix(f, "pkg/allowed") {
			t.Errorf("a finding where there is none: %s", f)
		}
	}
	if bad := nativeFindings(writeTree(t, map[string]string{"x.go": "package"}), []string{"x.go"}, nil); len(bad) != 1 {
		t.Errorf("a Go file whose imports cannot be read: %q", bad)
	}
}
