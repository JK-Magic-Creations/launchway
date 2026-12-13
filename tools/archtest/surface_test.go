package archtest

import (
	"go/ast"
	"go/types"
	"path"
	"slices"
	"sort"
	"strings"
)

// exampleModuleDirs are the directories of the example module the kernel's own tests use: it lives with the test helpers (the
// kernel's tests may import it, and never a module under modules/), and it is held to every rule of a module.
func exampleModuleDirs() []string {
	return []string{"internal/testlib/examplemodule", "internal/testlib/wall/example"}
}

// moduleCode says whether a file is a module's: under modules/, or in the example module.
func moduleCode(rel string) bool {
	if strings.HasPrefix(rel, "modules/") {
		return true
	}
	dir := path.Dir(rel)
	for _, d := range exampleModuleDirs() {
		if within(dir, d) {
			return true
		}
	}
	return false
}

// kernelKey says whether a key names something of the kernel ("//kernel/...").
func kernelKey(key string) bool { return strings.HasPrefix(key, "//kernel/") }

// keyPackage is the package part of a key: "//kernel/records/entry" of "//kernel/records/entry.Entry.Kind".
func keyPackage(key string) string {
	slash := strings.LastIndex(key, "/")
	if dot := strings.Index(key[slash+1:], "."); dot >= 0 {
		return key[:slash+1+dot]
	}
	return key
}

// onSurface says whether a key is on the closed list of a module's surface: listed itself, or in a package listed whole
// ("//kernel/clock.*").
func onSurface(key string, list []string) bool {
	return slices.Contains(list, key) || slices.Contains(list, keyPackage(key)+".*")
}

// checkSurface refuses, in a module's code, every use of a name of the kernel (a function, a type, a method, a constant or a
// variable) that is not on the closed list of the module surface (the rule's targets). The fields of a value come with its type,
// which the list names. The import rules keep a module to the packages of the surface; this keeps it to their names.
func checkSurface(s *source, r rule) []hit {
	if !moduleCode(s.rel) || s.info == nil {
		return nil
	}
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := s.info.Uses[id]
		if v, isVar := obj.(*types.Var); isVar && v.IsField() {
			return true
		}
		if key := s.keyOf(obj); kernelKey(key) && !onSurface(key, r.Targets) {
			out = append(out, hit{id.Pos(), "use of " + key + ", which is not on the kernel's surface for modules"})
		}
		return true
	})
	return out
}

// checkScopeType refuses, in a module's code, every expression whose type is or holds a target type (the raw Scope of an
// Organization): a value of it, a call that returns one, a struct whose exported fields carry one, the type named in a
// declaration. A module that holds no Scope can call no function that takes one: the raw door, the forms of the kernel's parts
// that act for a named Organization, the context that names one.
func checkScopeType(s *source, r rule) []hit {
	if !moduleCode(s.rel) || s.info == nil {
		return nil
	}
	var out []hit
	for e, tv := range s.info.Types {
		if e.Pos() < s.file.Pos() || e.Pos() > s.file.End() {
			continue // the information is the package's: this file's expressions only
		}
		if tv.Type != nil && exposes(s, tv.Type, r.Targets, nil) {
			out = append(out, hit{e.Pos(), "an expression of the raw scope of an Organization"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].pos < out[j].pos })
	return out
}

// exposes says whether a value of type t lets its holder reach a value of a target type: the type itself, a pointer, slice,
// array, map or channel of it, a struct whose exported fields do, or a function that returns one. Unexported fields of another
// package's struct are out of the holder's reach.
func exposes(s *source, t types.Type, targets []string, seen map[types.Type]bool) bool {
	t = types.Unalias(t)
	if t == nil || seen[t] {
		return false
	}
	if seen == nil {
		seen = map[types.Type]bool{}
	}
	seen[t] = true
	if n, ok := t.(*types.Named); ok && slices.Contains(targets, s.keyOf(n.Obj())) {
		return true
	}
	for _, in := range inner(t, (*types.Var).Exported, true) {
		if exposes(s, in, targets, seen) {
			return true
		}
	}
	return false
}

// inner is the types a value of type t holds directly: the element of a pointer, slice, array or channel, the key and the element
// of a map, the fields of a struct that field accepts, and, when results, the results of a function.
func inner(t types.Type, field func(*types.Var) bool, results bool) []types.Type {
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		return []types.Type{u.Elem()}
	case *types.Slice:
		return []types.Type{u.Elem()}
	case *types.Array:
		return []types.Type{u.Elem()}
	case *types.Chan:
		return []types.Type{u.Elem()}
	case *types.Map:
		return []types.Type{u.Key(), u.Elem()}
	case *types.Signature:
		var out []types.Type
		for i := range u.Results().Len() {
			if results {
				out = append(out, u.Results().At(i).Type())
			}
		}
		return out
	case *types.Struct:
		var out []types.Type
		for i := range u.NumFields() {
			if field(u.Field(i)) {
				out = append(out, u.Field(i).Type())
			}
		}
		return out
	}
	return nil
}
