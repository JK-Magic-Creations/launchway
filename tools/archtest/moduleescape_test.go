package archtest

import (
	"go/ast"
	"go/types"
	"sort"
)

// checkModuleEscape refuses, in a module's code and the example module's, the ways out of the types of the language that the
// rules of the whole tree leave to the kernel: an import of reflect (a field or a method by its index or name, a read-only field
// written through its address), and an expression of type unsafe.Pointer (which reflect's UnsafePointer and Pointer hand out
// without the import of unsafe). The rest is refused everywhere already: unsafe, plugin and C by the rule unsafe, //go:linkname
// by the rule linkname, and files in assembly, C or another language by the check of native code.
func checkModuleEscape(s *source, _ rule) []hit {
	if !moduleCode(s.rel) {
		return nil
	}
	var out []hit
	for _, spec := range s.file.Imports {
		if p := importPath(spec); p == "reflect" {
			out = append(out, hit{spec.Pos(), "import of reflect in a module"})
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
	sort.Slice(out, func(i, j int) bool { return out[i].pos < out[j].pos })
	return out
}

// escapeHelper is a package of the tree that hands out an unsafe.Pointer, which a module may import: what reflect's UnsafePointer
// does without the module importing unsafe.
var escapeHelper = map[string]string{
	"internal/helper/h.go": "package helper\n\nimport \"unsafe\"\n\nfunc P() unsafe.Pointer { return nil }\n",
}

var escapeFixtures = []dataFixture{
	tf("a module imports reflect", "modules/m/a.go", body("_ = reflect.TypeOf", "reflect"), "module-escape", nil),
	tf("a module holds an unsafe.Pointer it did not import unsafe for", "modules/m/a.go",
		body("_ = helper.P()", "example.test/fx/internal/helper"), "module-escape", escapeHelper),
	tf("the example module imports reflect", "internal/testlib/examplemodule/a.go", body("_ = reflect.TypeOf", "reflect"), "module-escape", nil),
	tf("a module's test imports reflect", "modules/m/a_test.go", body("_ = reflect.TypeOf", "reflect"), "module-escape", nil),
	tf("a kernel part imports reflect", "kernel/x/a.go", body("_ = reflect.TypeOf", "reflect"), "", nil),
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
	tf("the trail binds with the kernel parts' form", "kernel/records/trail/a.go", body("_ = api.HandlePart(nil, \"trail.x\", nil)", "example.test/fx/kernel/api"), "", apiFixture),
	tf("the rest of the records part takes the kernel parts' form", "kernel/records/a.go", body("var _ func(*api.PartCall) error", "example.test/fx/kernel/api"), "part-call", apiFixture),
	tf("the module part binds a module's registry", "kernel/module/a.go", body("_ = api.RegistryFor(nil, \"m\")", "example.test/fx/kernel/api"), "", apiFixture),
}
