package archtest

import (
	"go/ast"
	"go/types"
	"slices"
)

// checkUnitKeep refuses the places where a value of a target type (the unit of work) would outlive the work it was made for: a
// field of a struct, a package-level variable, the element of a channel, a goroutine that is handed one, and the result of a
// function. A parameter and a local variable are allowed: the work is a call, and they end with it. A function type that takes
// one (a handler) holds no unit and is allowed. The run-time half is the unit's own: every use after its work is refused.
func checkUnitKeep(s *source, r rule) []hit {
	holds := func(e ast.Expr) bool { return e != nil && typeHolds(s, s.info.TypeOf(e), r.Targets, nil) }
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		out = append(out, keptIn(n, holds)...)
		return true
	})
	return append(out, packageVarsHolding(s, r)...)
}

// keptIn is what one node of the syntax keeps of a unit: a field, the element of a channel, a result, a goroutine's argument.
func keptIn(n ast.Node, holds func(ast.Expr) bool) []hit {
	var out []hit
	fields := func(list *ast.FieldList, msg string) {
		if list == nil {
			return
		}
		for _, f := range list.List {
			if holds(f.Type) {
				out = append(out, hit{f.Pos(), msg})
			}
		}
	}
	switch n := n.(type) {
	case *ast.StructType:
		fields(n.Fields, "a field holds a unit of work")
	case *ast.ChanType:
		if holds(n.Value) {
			out = append(out, hit{n.Pos(), "a channel carries a unit of work"})
		}
	case *ast.FuncType:
		fields(n.Results, "a function returns a unit of work")
	case *ast.GoStmt:
		ast.Inspect(n.Call, func(m ast.Node) bool {
			if id, ok := m.(*ast.Ident); ok && holds(id) {
				out = append(out, hit{id.Pos(), "a goroutine is handed a unit of work"})
			}
			return true
		})
	}
	return out
}

// packageVarsHolding is the package-level variables of the file whose type holds a unit.
func packageVarsHolding(s *source, r rule) []hit {
	var out []hit
	for _, decl := range s.file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, name := range vs.Names {
				if obj := s.info.Defs[name]; obj != nil && typeHolds(s, obj.Type(), r.Targets, nil) {
					out = append(out, hit{name.Pos(), "a package-level variable holds a unit of work"})
				}
			}
		}
	}
	return out
}

// typeHolds says whether a value of type t holds a value of a target type: the type itself, a pointer to it, or a slice, array,
// map, channel or struct that holds one. A function type holds nothing: it is code, not a value kept.
func typeHolds(s *source, t types.Type, targets []string, seen map[types.Type]bool) bool {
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
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		return typeHolds(s, u.Elem(), targets, seen)
	case *types.Slice:
		return typeHolds(s, u.Elem(), targets, seen)
	case *types.Array:
		return typeHolds(s, u.Elem(), targets, seen)
	case *types.Map:
		return typeHolds(s, u.Key(), targets, seen) || typeHolds(s, u.Elem(), targets, seen)
	case *types.Chan:
		return typeHolds(s, u.Elem(), targets, seen)
	case *types.Struct:
		for i := range u.NumFields() {
			if typeHolds(s, u.Field(i).Type(), targets, seen) {
				return true
			}
		}
	}
	return false
}
