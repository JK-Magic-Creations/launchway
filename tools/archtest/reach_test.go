package archtest

import (
	"go/types"
	"slices"
	"sort"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// reach walks everything a module can reach from the names of its surface, by type information: a type it can name or is handed
// (a result, a parameter of a function it is handed, a field, an element, the constraint of a type parameter, a type argument),
// every exported method of such a type, its own or promoted from an embedded type, and every exported field. A method or a type of
// the kernel that it reaches and the surface does not list is a finding: a generic constraint, an interface of the module's own or
// an embedding would let the module call it without naming it, which the surface rule (which reads names) cannot see.
type reach struct {
	module  string
	surface []string
	// aliases maps the key of a type the surface lists under an alias ("//kernel/jobs.Record" for operate.Record) to the alias's
	// key: the type and its methods are on the surface under the alias's name.
	aliases map[string]string
	seen    map[types.Type]bool
	found   map[string]string
}

// listed says whether a key of the kernel is on the surface, under its own name or under the name of an alias the surface lists.
func (r *reach) listed(key string) bool {
	if onSurface(key, r.surface) {
		return true
	}
	for target, alias := range r.aliases {
		if key == target || strings.HasPrefix(key, target+".") {
			if onSurface(alias+strings.TrimPrefix(key, target), r.surface) {
				return true
			}
		}
	}
	return false
}

// key is the rule key of an object of the kernel ("//kernel/work.Unit"), or "" for another module's or the standard library's.
func (r *reach) key(obj types.Object) string {
	key := objKey(obj)
	if !strings.HasPrefix(key, r.module+"/kernel/") {
		return ""
	}
	return "//" + strings.TrimPrefix(key, r.module+"/")
}

func (r *reach) refuse(key, via string) {
	if _, ok := r.found[key]; !ok {
		r.found[key] = via
	}
}

func (r *reach) walk(t types.Type, via string) {
	t = types.Unalias(t)
	if t == nil || r.seen[t] {
		return
	}
	r.seen[t] = true
	switch u := t.(type) {
	case *types.Named:
		r.named(u, via)
	case *types.TypeParam:
		r.walk(u.Constraint(), via)
	case *types.Signature:
		r.tuple(u.Params(), via)
		r.tuple(u.Results(), via)
	case *types.Struct:
		r.fields(u, via)
	case *types.Interface:
		r.methods(u, via)
	case *types.Union:
		for i := range u.Len() {
			r.walk(u.Term(i).Type(), via)
		}
	default:
		for _, e := range elements(t) {
			r.walk(e, via)
		}
	}
}

// elements are the types a pointer, slice, array, channel or map holds; none for any other type.
func elements(t types.Type) []types.Type {
	switch u := t.(type) {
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
	}
	return nil
}

// fields walks the exported fields of a struct.
func (r *reach) fields(u *types.Struct, via string) {
	for i := range u.NumFields() {
		if f := u.Field(i); f.Exported() {
			r.walk(f.Type(), via+"."+f.Name())
		}
	}
}

// methods walks the exported methods and the embedded types of an interface.
func (r *reach) methods(u *types.Interface, via string) {
	for i := range u.NumMethods() {
		if m := u.Method(i); m.Exported() {
			r.walk(m.Type(), via+"."+m.Name())
		}
	}
	for i := range u.NumEmbeddeds() {
		r.walk(u.EmbeddedType(i), via)
	}
}

func (r *reach) tuple(tu *types.Tuple, via string) {
	for i := range tu.Len() {
		r.walk(tu.At(i).Type(), via)
	}
}

// named walks a named type: refused when it is the kernel's, exported and off the surface, else its type arguments, its underlying
// type and the exported methods of its pointer's method set (which holds the value's, and those promoted from embedded types), each
// refused when the kernel's and off the surface. An unexported type cannot be named, but a value of it can be handed over, and its
// exported methods called through an interface: they are walked and held to the surface too.
func (r *reach) named(n *types.Named, via string) {
	key := r.key(n.Obj())
	if key != "" && n.Obj().Exported() && !r.listed(key) {
		r.refuse(key, via)
		return
	}
	if key == "" && n.Obj().Pkg() != nil && !strings.HasPrefix(n.Obj().Pkg().Path(), r.module+"/") {
		return // a type of the standard library or of a dependency: the kernel's surface does not list them
	}
	for i := range n.TypeArgs().Len() {
		r.walk(n.TypeArgs().At(i), via)
	}
	r.walk(n.Underlying(), via)
	ms := types.NewMethodSet(types.NewPointer(n))
	for i := range ms.Len() {
		m := ms.At(i).Obj()
		if !m.Exported() {
			continue
		}
		if mk := r.key(m); mk != "" && !r.listed(mk) {
			r.refuse(mk, via)
			continue
		}
		r.walk(m.Type(), via+"."+m.Name())
	}
}

// surfaceReach loads the packages of the surface and of the modules and walks what a module reaches: every name on the surface, and
// every instance of a generic of the kernel in a module's code, with its type arguments.
func surfaceReach(t *testing.T, root string, surface []string) map[string]string {
	t.Helper()
	module := "github.com/jk-magic-creations/launchway-kernel"
	var patterns []string
	for _, k := range surface {
		if p := "." + strings.TrimPrefix(keyPackage(k), "/"); !slices.Contains(patterns, p) {
			patterns = append(patterns, p)
		}
	}
	patterns = append(patterns, "./modules/...")
	for _, d := range exampleModuleDirs() {
		patterns = append(patterns, "./"+d+"/...")
	}
	pkgs, byPath := loadReach(t, root, patterns)
	r := &reach{module: module, surface: surface, aliases: map[string]string{}, seen: map[types.Type]bool{}, found: map[string]string{}}
	roots, rootKeys := r.roots(t, byPath)
	for i, obj := range roots {
		r.walk(obj.Type(), rootKeys[i])
	}
	for _, p := range pkgs {
		if !moduleCode(strings.TrimPrefix(p.PkgPath, module+"/") + "/x.go") {
			continue
		}
		for id, inst := range p.TypesInfo.Instances {
			if obj := p.TypesInfo.Uses[id]; obj != nil && r.key(obj) != "" {
				r.walk(inst.Type, "an instance of "+r.key(obj))
			}
		}
	}
	return r.found
}

// loadReach loads the packages of the patterns with their types and syntax, by path.
func loadReach(t *testing.T, root string, patterns []string) ([]*packages.Package, map[string]*packages.Package) {
	t.Helper()
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedSyntax | packages.NeedFiles,
		Dir: root, Env: testlib.Env(root)}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]*packages.Package{}
	for _, p := range pkgs {
		if len(p.Errors) != 0 {
			t.Fatalf("load %s: %v", p.PkgPath, p.Errors)
		}
		byPath[p.PkgPath] = p
	}
	return pkgs, byPath
}

// roots are the exported objects the surface names, each with its key, and the aliases of the kernel's types the surface lists.
func (r *reach) roots(t *testing.T, byPath map[string]*packages.Package) ([]types.Object, []string) {
	t.Helper()
	module := r.module
	var roots []types.Object
	var rootKeys []string
	for _, k := range r.surface {
		p := byPath[module+strings.TrimPrefix(keyPackage(k), "/")]
		if p == nil {
			t.Fatalf("the surface names %s, whose package did not load", k)
		}
		name := strings.TrimPrefix(k, keyPackage(k)+".")
		for _, n := range p.Types.Scope().Names() {
			if obj := p.Types.Scope().Lookup(n); obj.Exported() && (name == "*" || name == n) {
				key := "//" + strings.TrimPrefix(p.PkgPath, module+"/") + "." + n
				if tn, ok := obj.(*types.TypeName); ok && tn.IsAlias() {
					if named, ok := types.Unalias(tn.Type()).(*types.Named); ok && r.key(named.Obj()) != "" {
						r.aliases[r.key(named.Obj())] = key
					}
				}
				roots, rootKeys = append(roots, obj), append(rootKeys, key)
			}
		}
	}
	return roots, rootKeys
}

// Every type a module can name or is handed exposes nothing off the surface: no exported method of the kernel's that the surface
// does not list (its own or promoted), and no type of the kernel the surface does not list, through results, parameters, fields,
// embedded types, type parameters and the instances of the kernel's generics in a module's code. A method the kernel keeps for its
// own parts is a function guarded by a rule, which a constraint cannot name.
func TestEveryTypeAModuleCanNameExposesOnlyItsSurface(t *testing.T) {
	root := testlib.Root(t)
	var surface []string
	for _, r := range repoRules(t) {
		if r.ID == "module-surface" {
			surface = r.Targets
		}
	}
	if len(surface) == 0 {
		t.Fatal("no module surface in the rules")
	}
	found := surfaceReach(t, root, surface)
	keys := make([]string, 0, len(found))
	for k := range found {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Errorf("a module reaches %s (from %s), which is not on its surface", k, found[k])
	}
}
