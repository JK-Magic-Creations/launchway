package archtest

import (
	"go/ast"
	"go/types"
	"sort"
	"strings"
)

// checkUnitKeep refuses the places where a value of a target type (the unit of work) would outlive the work it was made for: a
// field of a struct, a package-level variable, the element of a channel, a goroutine that is handed one or closes over one, a
// task started with the kernel's spawn that closes over one, a value of an interface type it is put in (where no field or
// result type would show it), and the result of a function. A parameter and a local variable are allowed: the work is a call,
// and they end with it. A function type that takes one (a handler) holds no unit and is allowed. The run-time half is the unit's
// own: every use after its work is refused.
func checkUnitKeep(s *source, r rule) []hit {
	return kept(s, r, "a unit of work", true)
}

// kept is the places of the file where a value of a target type outlives its work, named what in the findings; a function's
// result is one when results.
func kept(s *source, r rule, what string, results bool) []hit {
	holds := func(e ast.Expr) bool { return e != nil && typeHolds(s, s.info.TypeOf(e), r.Targets, nil) }
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		out = append(out, keptIn(n, holds, what, results)...)
		out = append(out, spawnedWith(s, n, holds, what)...)
		out = append(out, hiddenIn(s, n, holds, what)...)
		return true
	})
	out = append(out, typeArguments(s, r, what)...)
	return append(out, packageVarsHolding(s, r, what)...)
}

// typeArguments is, in a module's code, every instance of a generic (a function or a type) whose type arguments hold a target: a
// generic wrapper (a box of any type, a function that starts a task with what it is given) holds a value of the type it is
// instantiated with where no check of the wrapper's own code can see it.
func typeArguments(s *source, r rule, what string) []hit {
	if !moduleCode(s.rel) {
		return nil
	}
	var out []hit
	for id, inst := range s.info.Instances {
		if id.Pos() < s.file.Pos() || id.Pos() > s.file.End() {
			continue
		}
		for i := range inst.TypeArgs.Len() {
			if typeHolds(s, inst.TypeArgs.At(i), r.Targets, nil) {
				out = append(out, hit{id.Pos(), what + " given as the type argument of a generic, which holds it where no check sees"})
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].pos < out[j].pos })
	return out
}

// typeParamHeld says whether a value of type t holds a value of a type parameter: in a generic, any type at all, a unit too.
func typeParamHeld(t types.Type, seen map[types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	if seen == nil {
		seen = map[types.Type]bool{}
	}
	seen[t] = true
	t = types.Unalias(t)
	if _, ok := t.(*types.TypeParam); ok {
		return true
	}
	if n, ok := t.(*types.Named); ok {
		for i := range n.TypeArgs().Len() {
			if typeParamHeld(n.TypeArgs().At(i), seen) {
				return true
			}
		}
	}
	for _, in := range inner(t, func(*types.Var) bool { return true }, false) {
		if typeParamHeld(in, seen) {
			return true
		}
	}
	return false
}

// checkModuleKeep is checkUnitKeep in a module's code, the generated queries aside: the transaction handle a unit gives a module
// (its targets, and the generated queries that hold one) lives as long as the unit, and is kept no more than the unit is. A
// function may return one (the generated New does, and a helper that makes the queries for a call): the caller is still inside
// the call. The kernel's own parts hold transactions in their structs.
func checkModuleKeep(s *source, r rule) []hit {
	if !moduleCode(s.rel) || ast.IsGenerated(s.file) {
		return nil
	}
	return kept(s, r, "a transaction handle", false)
}

// spawnedWith is a task started with the kernel's spawn (the way code starts work that outlives the call) whose function closes
// over a unit, and, in a module's code, a task given a function value rather than a literal: a helper that took the function
// would hide what it closes over.
func spawnedWith(s *source, n ast.Node, holds func(ast.Expr) bool, what string) []hit {
	call, ok := n.(*ast.CallExpr)
	if !ok || !strings.HasPrefix(s.keyOf(calledObject(s, call)), "//kernel/spawn.") {
		return nil
	}
	var out []hit
	for i, arg := range call.Args {
		if _, isSig := types.Unalias(s.info.TypeOf(arg)).Underlying().(*types.Signature); isSig && moduleCode(s.rel) && i == len(call.Args)-1 {
			if _, isLit := ast.Unparen(arg).(*ast.FuncLit); !isLit {
				out = append(out, hit{arg.Pos(), "a task started with spawn in a module is given a function value, whose captures no check can see: give it a function literal"})
			}
		}
		if lit, isLit := arg.(*ast.FuncLit); isLit {
			ast.Inspect(lit.Body, func(m ast.Node) bool {
				if id, isID := m.(*ast.Ident); isID && moduleCode(s.rel) && typeParamHeld(s.info.TypeOf(id), nil) {
					out = append(out, hit{id.Pos(), "a task started with spawn in a module closes over a value of a type parameter, which may be " + what})
				}
				if id, isID := m.(*ast.Ident); isID && holds(id) {
					out = append(out, hit{id.Pos(), "a task started with spawn closes over " + what})
				}
				return true
			})
		}
	}
	return out
}

// calledObject is the function or method a call names, or nil.
func calledObject(s *source, call *ast.CallExpr) types.Object {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return s.info.Uses[f]
	case *ast.SelectorExpr:
		return s.info.Uses[f.Sel]
	}
	return nil
}

// hiddenIn is a unit put in a value of the empty interface (any): assigned to one, given as an argument or a field or element
// of one, or sent on a channel of one. From there no type says it holds a unit, and a field or variable of it keeps the unit
// past its work unseen.
func hiddenIn(s *source, n ast.Node, holds func(ast.Expr) bool, what string) []hit {
	var out []hit
	into := func(e ast.Expr, t types.Type) {
		if t != nil && isEmptyInterface(t) && holds(e) {
			out = append(out, hit{e.Pos(), what + " is put in a value of type any"})
		}
	}
	switch n := n.(type) {
	case *ast.AssignStmt:
		for i, rhs := range n.Rhs {
			if len(n.Lhs) == len(n.Rhs) {
				into(rhs, s.info.TypeOf(n.Lhs[i]))
			}
		}
	case *ast.CallExpr:
		if sig, ok := types.Unalias(s.info.TypeOf(n.Fun)).(*types.Signature); ok {
			for i, arg := range n.Args {
				into(arg, paramType(sig, i))
			}
		}
	case *ast.CompositeLit:
		for _, el := range n.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				into(kv.Value, elementType(s, n, kv.Key))
			} else {
				into(el, elementType(s, n, nil))
			}
		}
	case *ast.SendStmt:
		into(n.Value, chanElem(s, n.Chan))
	}
	return out
}

// chanElem is the element type of the channel an expression is, or nil when the checker gave the expression no type or it is no channel.
func chanElem(s *source, ch ast.Expr) types.Type {
	t := s.info.TypeOf(ch)
	if t == nil {
		return nil
	}
	if c, ok := types.Unalias(t).Underlying().(*types.Chan); ok {
		return c.Elem()
	}
	return nil
}

// isEmptyInterface is whether t is the interface with no methods.
func isEmptyInterface(t types.Type) bool {
	i, ok := types.Unalias(t).Underlying().(*types.Interface)
	return ok && i.Empty()
}

// elementType is the type an element of a composite literal is put in: the field a key names, or the element type of a slice,
// array or map.
func elementType(s *source, lit *ast.CompositeLit, key ast.Expr) types.Type {
	t := s.info.TypeOf(lit)
	if t == nil {
		// A literal the checker gave no type (in a file its build tags leave out of the type check) is opaque, as in `into`.
		return nil
	}
	switch u := types.Unalias(t).Underlying().(type) {
	case *types.Struct:
		if id, ok := key.(*ast.Ident); ok {
			for i := range u.NumFields() {
				if u.Field(i).Name() == id.Name {
					return u.Field(i).Type()
				}
			}
		}
	case *types.Slice:
		return u.Elem()
	case *types.Array:
		return u.Elem()
	case *types.Map:
		return u.Elem()
	}
	return nil
}

// keptIn is what one node of the syntax keeps of a unit: a field, the element of a channel, a result, a goroutine's argument.
func keptIn(n ast.Node, holds func(ast.Expr) bool, what string, results bool) []hit {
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
		fields(n.Fields, "a field holds "+what)
	case *ast.ChanType:
		if holds(n.Value) {
			out = append(out, hit{n.Pos(), "a channel carries " + what})
		}
	case *ast.FuncType:
		if results {
			fields(n.Results, "a function returns "+what)
		}
	case *ast.GoStmt:
		ast.Inspect(n.Call, func(m ast.Node) bool {
			if id, ok := m.(*ast.Ident); ok && holds(id) {
				out = append(out, hit{id.Pos(), "a goroutine is handed " + what})
			}
			return true
		})
	}
	return out
}

// packageVarsHolding is the package-level variables of the file whose type holds a unit.
func packageVarsHolding(s *source, r rule, what string) []hit {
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
					out = append(out, hit{name.Pos(), "a package-level variable holds " + what})
				}
			}
		}
	}
	return out
}

// targetsName is whether key is one of targets, or ends with what a target "*.Name" names: the type of that name in any
// package.
func targetsName(targets []string, key string) bool {
	for _, t := range targets {
		if t == key || (strings.HasPrefix(t, "*.") && strings.HasSuffix(key, t[1:])) {
			return true
		}
	}
	return false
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
	t = types.Unalias(t)
	if n, ok := t.(*types.Named); ok && targetsName(targets, s.keyOf(n.Obj())) {
		return true
	}
	for _, in := range inner(t, func(*types.Var) bool { return true }, false) {
		if typeHolds(s, in, targets, seen) {
			return true
		}
	}
	return false
}
