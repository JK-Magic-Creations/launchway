package archtest

import (
	"go/ast"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// escapeImports are the packages that let code reach past the types of the language: reflection (a field or a method by its
// index or name, a read-only field written through its address), unsafe memory, plugins and C.
func escapeImports() []string { return []string{"reflect", "unsafe", "plugin", "C"} }

// foreignSources are the endings of the files the Go tool builds into a package besides Go: assembly, C, C++, Objective-C,
// Fortran, SWIG and linked objects.
func foreignSources() []string {
	return []string{".s", ".S", ".sx", ".c", ".h", ".hh", ".hpp", ".hxx", ".cc", ".cpp", ".cxx", ".m", ".f", ".F", ".for", ".f90", ".swig", ".swigcxx", ".syso"}
}

// checkModuleEscape refuses, in a module's code and the example module's, every way out of the types of the language: an import of
// reflect, unsafe, plugin or C (cgo), an expression of type unsafe.Pointer (which reflect's UnsafePointer and Pointer hand out
// without the import), a //go:linkname directive (which binds a name to a symbol of another package, unexported ones too), and a
// file of the package's directory in assembly, C or another language the Go tool builds in. Each would let a module read or write
// what the kernel's types keep from it (a unit's read-only state, a transaction without its gate).
func checkModuleEscape(s *source, _ rule) []hit {
	if !moduleCode(s.rel) {
		return nil
	}
	var out []hit
	for _, spec := range s.file.Imports {
		if p := importPath(spec); slices.Contains(escapeImports(), p) {
			out = append(out, hit{spec.Pos(), "import of " + p + " in a module"})
		}
	}
	for _, group := range s.file.Comments {
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, "//go:linkname") {
				out = append(out, hit{c.Pos(), "a //go:linkname directive in a module"})
			}
		}
	}
	if s.info != nil {
		ast.Inspect(s.file, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				if tv, has := s.info.Types[e]; has && tv.Type != nil && types.Identical(tv.Type, types.Typ[types.UnsafePointer]) {
					out = append(out, hit{e.Pos(), "an expression of type unsafe.Pointer in a module"})
				}
			}
			return true
		})
	}
	out = append(out, foreignFiles(s)...)
	sort.Slice(out, func(i, j int) bool { return out[i].pos < out[j].pos })
	return out
}

// foreignFiles reports, on the first Go file of a module's directory by name, every file of the directory in a language other than
// Go that the Go tool would build into the package.
func foreignFiles(s *source) []hit {
	if s.all == nil {
		return nil
	}
	dir := filepath.Join(s.all.root, filepath.FromSlash(path.Dir(s.rel)))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []hit{{s.file.Package, "the directory of a module cannot be read, so no file in another language can be ruled out"}}
	}
	var goFiles, foreign []string
	for _, e := range entries {
		switch name := e.Name(); {
		case e.IsDir():
		case strings.HasSuffix(name, ".go"):
			goFiles = append(goFiles, name)
		case slices.Contains(foreignSources(), filepath.Ext(name)):
			foreign = append(foreign, name)
		}
	}
	if len(foreign) == 0 || len(goFiles) == 0 || goFiles[0] != path.Base(s.rel) {
		return nil
	}
	var out []hit
	for _, f := range foreign {
		out = append(out, hit{s.file.Package, "a file in another language than Go in a module: " + f})
	}
	return out
}

// escapeHelper is a package of the tree that hands out an unsafe.Pointer, which a module may import: what reflect's UnsafePointer
// does without the module importing unsafe.
var escapeHelper = map[string]string{
	"internal/helper/h.go": "package helper\n\nimport \"unsafe\"\n\nfunc P() unsafe.Pointer { return nil }\n",
}

// plain is a module file with nothing in it to refuse.
const plain = head + "func f() {}\n"

var escapeFixtures = []dataFixture{
	tf("a module imports reflect", "modules/m/a.go", body("_ = reflect.TypeOf", "reflect"), "module-escape", nil),
	tf("a module imports unsafe", "modules/m/a.go", body("_ = unsafe.Sizeof(0)", "unsafe"), "module-escape", nil),
	tf("a module imports plugin", "modules/m/a.go", body("_ = plugin.Open", "plugin"), "module-escape", nil),
	tf("a module holds an unsafe.Pointer it did not import unsafe for", "modules/m/a.go",
		body("_ = helper.P()", "example.test/fx/internal/helper"), "module-escape", escapeHelper),
	tf("a module links a name to another package's symbol", "modules/m/a.go", head+"//go:linkname now time.now\nfunc now() int64\n", "module-escape", nil),
	tf("a module uses cgo", "modules/m/a.go", head+"// #include <stdlib.h>\nimport \"C\"\n\nfunc f() {}\n", "module-escape", nil),
	tf("a module holds assembly", "modules/m/a.go", plain, "module-escape", map[string]string{"modules/m/a_amd64.s": "// nothing\n"}),
	tf("a module holds C", "modules/m/a.go", plain, "module-escape", map[string]string{"modules/m/a.c": "int f(void) { return 0; }\n"}),
	tf("the example module imports reflect", "internal/testlib/examplemodule/a.go", body("_ = reflect.TypeOf", "reflect"), "module-escape", nil),
	tf("a module's test imports reflect", "modules/m/a_test.go", body("_ = reflect.TypeOf", "reflect"), "module-escape", nil),
	tf("a kernel part imports reflect", "kernel/x/a.go", body("_ = reflect.TypeOf", "reflect"), "", nil),
	tf("a kernel part holds assembly", "kernel/x/a.go", plain, "", map[string]string{"kernel/x/a_amd64.s": "// nothing\n"}),
}

// apiFixture is a tree with the kernel's API part: the functions it keeps for its own wiring.
var apiFixture = map[string]string{
	"kernel/api/a.go": "package api\n\ntype Call struct{}\n\ntype Registry struct{}\n\n" +
		"func CallPlatform(c *Call) error { return nil }\n\nfunc RegistryFor(r *Registry, module string) *Registry { return r }\n\n" +
		"func Adopt(r, from *Registry) error { return nil }\n\nfunc Owners(r *Registry) map[string]string { return nil }\n\n" +
		"type OrgCall struct{}\n\ntype PartCall struct{ *OrgCall }\n\nfunc HandlePart(r *Registry, id string, fn func(*PartCall) error) error { return nil }\n",
}

var kernelOnlyFixtures = []dataFixture{
	tf("a module opens a transaction outside its Organization", "modules/m/a.go", body("_ = api.CallPlatform(nil)", "example.test/fx/kernel/api"), "call-platform", apiFixture),
	tf("a module binds as another module", "modules/m/a.go", body("_ = api.RegistryFor(nil, \"other\")", "example.test/fx/kernel/api"), "registry-kernel", apiFixture),
	tf("a module adopts another registry", "modules/m/a.go", body("_ = api.Adopt(nil, nil)", "example.test/fx/kernel/api"), "registry-kernel", apiFixture),
	tf("a module lists the owners of the operations", "modules/m/a.go", body("_ = api.Owners(nil)", "example.test/fx/kernel/api"), "registry-kernel", apiFixture),
	tf("a module's handler takes the kernel parts' form of a call", "modules/m/a.go", body("var _ func(*api.PartCall) error", "example.test/fx/kernel/api"), "part-call", apiFixture),
	tf("a module binds with the kernel parts' form", "modules/m/a.go", body("_ = api.HandlePart(nil, \"m.x\", nil)", "example.test/fx/kernel/api"), "part-call", apiFixture),
	tf("a kernel part outside the composition takes the kernel parts' form", "kernel/blob/a.go", body("var _ func(*api.PartCall) error", "example.test/fx/kernel/api"), "part-call", apiFixture),
	tf("the identity part binds with the kernel parts' form", "kernel/access/a.go", body("_ = api.HandlePart(nil, \"access.x\", nil)", "example.test/fx/kernel/api"), "", apiFixture),
	tf("the module part binds a module's registry", "kernel/module/a.go", body("_ = api.RegistryFor(nil, \"m\")", "example.test/fx/kernel/api"), "", apiFixture),
}
