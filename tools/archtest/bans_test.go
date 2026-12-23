package archtest

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// hit is one place where a rule is broken.
type hit struct {
	pos token.Pos
	msg string
}

// objKey names a package-level object, a method or a builtin the way rules.json does:
// "time.Sleep", "net/http.DefaultClient", "sync.WaitGroup.Go", "builtin.panic". Everything else
// (fields and objects of no package) has no key.
func objKey(obj types.Object) string {
	if b, ok := obj.(*types.Builtin); ok {
		return "builtin." + b.Name()
	}
	if obj == nil || obj.Pkg() == nil {
		return ""
	}
	if fn, ok := obj.(*types.Func); ok {
		if recv := fn.Signature().Recv(); recv != nil {
			if name := recvName(recv.Type()); name != "" {
				return obj.Pkg().Path() + "." + name + "." + fn.Name()
			}
			return ""
		}
	}
	return obj.Pkg().Path() + "." + obj.Name()
}

func recvName(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := t.(*types.Named); ok {
		return n.Obj().Name()
	}
	return ""
}

// importPath is the path an import spec names, without its quotes.
func importPath(spec *ast.ImportSpec) string {
	return strings.Trim(spec.Path.Value, "\"`")
}

func checkImport(s *source, r rule) []hit {
	var out []hit
	for _, spec := range s.file.Imports {
		p := importPath(spec)
		if slices.ContainsFunc(r.Targets, func(t string) bool { return within(p, t) }) {
			out = append(out, hit{spec.Pos(), "import of " + p})
		}
	}
	return out
}

// checkRef refuses every use of a named object: a call, a function value, a method value, a type in
// a declaration, an alias, an embedded field, new(T), var x T or a literal. The type checker says which
// object each name stands for, so renamed imports and look-alike local names are judged correctly.
func checkRef(s *source, r rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if key := s.keyOf(s.info.Uses[id]); key != "" && slices.Contains(r.Targets, key) {
				out = append(out, hit{id.Pos(), "use of " + key})
			}
		}
		return true
	})
	return out
}

// checkConstArg refuses a call of a target with a constant written into it: the same function reading what an operator or a caller
// gave is let through.
func checkConstArg(s *source, r rule) []hit {
	var out []hit
	listed := rangedConstants(s)
	written := func(a ast.Expr) bool {
		id, ok := ast.Unparen(a).(*ast.Ident)
		return s.info.Types[a].Value != nil || ok && listed[s.info.Uses[id]]
	}
	ast.Inspect(s.file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			if key := s.namedKey(node.Fun); slices.Contains(r.Targets, key) && slices.ContainsFunc(node.Args, written) {
				out = append(out, hit{node.Pos(), "a constant given to " + key})
			}
		case *ast.CompositeLit:
			if key := s.namedKey(node.Type); slices.Contains(r.Targets, key) && len(node.Elts) > 0 {
				out = append(out, hit{node.Pos(), "a " + key + " written out"})
			}
		}
		return true
	})
	return out
}

// namedKey is the key of what a plain or a qualified name stands for; empty for any other expression.
func (s *source) namedKey(e ast.Expr) string {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if sel, isSelector := ast.Unparen(e).(*ast.SelectorExpr); isSelector {
		id, ok = sel.Sel, true
	}
	if !ok {
		return ""
	}
	return s.keyOf(s.info.Uses[id])
}

// rangedConstants are the variables that run over a list written where it is ranged and holding a constant.
func rangedConstants(s *source) map[types.Object]bool {
	out := map[types.Object]bool{}
	ast.Inspect(s.file, func(n ast.Node) bool {
		loop, ok := n.(*ast.RangeStmt)
		if !ok {
			return true
		}
		list, isList := ast.Unparen(loop.X).(*ast.CompositeLit)
		id, isName := loop.Value.(*ast.Ident)
		if isList && isName && slices.ContainsFunc(list.Elts, func(e ast.Expr) bool { return s.info.Types[e].Value != nil }) {
			out[s.info.Defs[id]] = true
		}
		return true
	})
	return out
}

func checkGoStmt(s *source, _ rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		if g, ok := n.(*ast.GoStmt); ok {
			out = append(out, hit{g.Pos(), "go statement"})
		}
		return true
	})
	return out
}

// commentMatches reports whether a comment is the directive named by target. A target that starts with //
// matches the directive form (the target right after the slashes, followed by a space, a colon or the end)
// and the spaced form that tools also read ("// nolint:x"); a text that only starts with the same word does not.
// A target without slashes matches anywhere in the comment.
func commentMatches(text, target string) bool {
	if !strings.HasPrefix(target, "//") {
		return strings.Contains(text, target)
	}
	if !strings.HasPrefix(text, "//") {
		return false
	}
	if rest, ok := strings.CutPrefix(text, target); ok && (rest == "" || !isWordEnd(target) || strings.ContainsAny(rest[:1], " \t:")) {
		return true
	}
	name := strings.TrimLeft(target[2:], " ")
	rest, ok := strings.CutPrefix(strings.TrimLeft(text[2:], " \t"), name)
	return ok && (rest == "" || rest[0] == ':')
}

// isWordEnd reports whether a target ends in a letter or digit, so that it must be followed by a break.
func isWordEnd(target string) bool {
	last := rune(target[len(target)-1])
	return unicode.IsLetter(last) || unicode.IsDigit(last)
}

func checkComment(s *source, r rule) []hit {
	var out []hit
	for _, group := range s.file.Comments {
		for _, c := range group.List {
			for _, target := range r.Targets {
				if commentMatches(c.Text, target) {
					out = append(out, hit{c.Pos(), "comment " + target})
				}
			}
		}
	}
	return out
}

func checkDotImport(s *source, _ rule) []hit {
	var out []hit
	for _, spec := range s.file.Imports {
		if spec.Name != nil && spec.Name.Name == "." {
			out = append(out, hit{spec.Pos(), "dot import"})
		}
	}
	return out
}

// splitWords cuts an identifier into lower-case words at underscores, digits and case changes:
// "hasEdition" gives has, edition; "HTTPTier_x" gives http, tier, x.
func splitWords(name string) []string {
	var words []string
	runes := []rune(name)
	start := 0
	flush := func(end int) {
		if end > start {
			words = append(words, strings.ToLower(string(runes[start:end])))
		}
		start = end
	}
	for i, c := range runes {
		switch {
		case c == '_' || unicode.IsDigit(c):
			flush(i)
			start = i + 1
		case i > 0 && unicode.IsUpper(c) && (unicode.IsLower(runes[i-1]) || i+1 < len(runes) && unicode.IsLower(runes[i+1]) && unicode.IsUpper(runes[i-1])):
			flush(i)
		}
	}
	flush(len(runes))
	return words
}

// checkIdentWords refuses a name that holds one of the target words as a whole word, or its plural.
func checkIdentWords(s *source, r rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		for _, w := range splitWords(id.Name) {
			if slices.Contains(r.Targets, strings.TrimSuffix(w, "s")) {
				out = append(out, hit{id.Pos(), "identifier " + id.Name})
				break
			}
		}
		return true
	})
	return out
}

func checkInit(s *source, _ rule) []hit {
	var out []hit
	for _, decl := range s.file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "init" {
			out = append(out, hit{fn.Pos(), "init function"})
		}
	}
	return out
}

// checkPkgVar refuses package-level variables, except var _ T = x (a compile-time assertion with no call in it),
// a value marked //go:embed, and the three forms that make a value once and never change it: errors.New or
// regexp.MustCompile with a constant, and sync.OnceValue or sync.OnceValues with a function literal.
func checkPkgVar(s *source, _ rule) []hit {
	var out []hit
	for _, decl := range s.file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			if vs, ok := spec.(*ast.ValueSpec); ok && !allowedPackageVar(s, gen, vs) {
				out = append(out, hit{vs.Pos(), "package-level variable " + vs.Names[0].Name})
			}
		}
	}
	return out
}

func allowedPackageVar(s *source, gen *ast.GenDecl, vs *ast.ValueSpec) bool {
	if hasEmbed(gen.Doc) || hasEmbed(vs.Doc) {
		return true
	}
	if vs.Type != nil && !slices.ContainsFunc(vs.Names, func(n *ast.Ident) bool { return n.Name != "_" }) {
		return !slices.ContainsFunc(vs.Values, func(v ast.Expr) bool { return callsFunction(s, v) })
	}
	if len(vs.Values) == 0 || len(vs.Values) != len(vs.Names) {
		return false
	}
	return !slices.ContainsFunc(vs.Values, func(v ast.Expr) bool { return !sanctionedValue(s, v) })
}

// callsFunction reports whether an expression calls anything but a conversion.
func callsFunction(s *source, e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if tv, isType := s.info.Types[call.Fun]; !isType || !tv.IsType() {
				found = true
			}
		}
		return !found
	})
	return found
}

// sanctionedValue reports whether an initialiser is one of the three forms that make a value once.
func sanctionedValue(s *source, e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	switch objKey(calleeObject(s.info, call.Fun)) {
	case "errors.New", "regexp.MustCompile":
		return len(call.Args) == 1 && s.info.Types[call.Args[0]].Value != nil
	case "sync.OnceValue", "sync.OnceValues":
		if len(call.Args) != 1 {
			return false
		}
		_, lit := call.Args[0].(*ast.FuncLit)
		return lit
	}
	return false
}

// packageVarKeys lists the package-level variables that were allowed by their initialiser, which must then
// never be assigned or have their address taken anywhere.
func packageVarKeys(all *scanned) map[string]bool {
	keys := map[string]bool{}
	for _, src := range all.sources {
		for _, decl := range src.file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				vs, isSpec := spec.(*ast.ValueSpec)
				if !isSpec || !allowedPackageVar(src, gen, vs) {
					continue
				}
				for _, name := range vs.Names {
					if name.Name != "_" {
						keys[objKey(src.info.Defs[name])] = true
					}
				}
			}
		}
	}
	delete(keys, "")
	return keys
}

// changedVars finds every place a variable of the set is assigned, incremented or has its address taken.
func changedVars(s *source, keys map[string]bool) []hit {
	var out []hit
	flag := func(e ast.Expr, what string) {
		if key := rootVar(s, e); key != "" && keys[key] {
			out = append(out, hit{e.Pos(), what + " of the package variable " + key + ", which must stay as it was made"})
		}
	}
	ast.Inspect(s.file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				flag(lhs, "assignment")
			}
		case *ast.IncDecStmt:
			flag(x.X, "change")
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				flag(x.X, "address")
			}
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN {
				for _, e := range []ast.Expr{x.Key, x.Value} {
					if e != nil {
						flag(e, "assignment")
					}
				}
			}
		}
		return true
	})
	return out
}

// rootVar names the variable at the root of an assignable expression: x, x.f, x[i], *x, pkg.x.
func rootVar(s *source, e ast.Expr) string {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			if v, ok := s.info.Uses[x].(*types.Var); ok {
				return objKey(v)
			}
			return ""
		case *ast.SelectorExpr:
			if v, ok := s.info.Uses[x.Sel].(*types.Var); ok && !v.IsField() {
				return objKey(v)
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		default:
			return ""
		}
	}
}

func hasEmbed(doc *ast.CommentGroup) bool {
	return doc != nil && slices.ContainsFunc(doc.List, func(c *ast.Comment) bool { return strings.HasPrefix(c.Text, "//go:embed ") })
}

// calleeObject returns the function, method or variable a call expression names.
func calleeObject(info *types.Info, fun ast.Expr) types.Object {
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return info.Uses[f]
	case *ast.SelectorExpr:
		return info.Uses[f.Sel]
	}
	return nil
}

// checkGenerated refuses a "Code generated ... DO NOT EDIT." header on a file that is not a declared
// output of make generate. The rule's targets list the declared outputs.
func checkGenerated(s *source, r rule) []hit {
	if slices.Contains(r.Targets, s.rel) {
		return nil
	}
	var out []hit
	for _, group := range s.file.Comments {
		if group.Pos() >= s.file.Package {
			break
		}
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, "// Code generated ") && strings.HasSuffix(c.Text, " DO NOT EDIT.") {
				out = append(out, hit{c.Pos(), "a generated-file header on a file that is not a declared generator output"})
			}
		}
	}
	return out
}

var checkers = map[string]func(*source, rule) []hit{
	"import": checkImport, "ref": checkRef, "gostmt": checkGoStmt, "comment": checkComment,
	"dotimport": checkDotImport, "identwords": checkIdentWords, "errtext": checkErrText, "init": checkInit,
	"pkgvar": checkPkgVar, "generated": checkGenerated, "testmain": checkTestMain, "noassert": checkNoAssertion,
	"literal": checkLiteral, "roundtrip": checkRoundTrip, "httpclient": checkHTTPClient, "ifacemethod": checkIfaceMethods,
	"discard": checkDiscard, "conversion": checkConversion, "emptytable": checkEmptyTable,
	"sqltext": checkSQLText, "embedsql": checkEmbedSQL, "stmtcall": checkStmtCall, "importonly": checkImportOnly,
	"reflectcall": checkReflect, "unboundopt": checkUnbound, "kernelimport": checkKernelImport, "closurectx": checkClosureContext, "everycallback": checkEveryCallback, "unitkeep": checkUnitKeep,
	"constarg": checkConstArg, "surface": checkSurface, "scopetype": checkScopeType, "modulekeep": checkModuleKeep, "moduleescape": checkModuleEscape,
}

// applies reports whether a rule covers a file. A home is one exact package (a directory), never a tree, or one exact .go file; a
// test_home is a package, and excuses only the files whose names end in _test.go.
func applies(r rule, s *source) bool {
	if r.Kind == "importonly" {
		return s.generated() || slices.Contains(r.Home, path.Dir(s.rel))
	}
	switch {
	case r.Scope == "code" && s.isTest, r.Scope == "tests" && !s.isTest:
		return false
	case r.MainOK && s.file.Name.Name == "main" && !s.isTest:
		return false
	case r.GeneratedOK && s.generated():
		return false
	}
	dir := path.Dir(s.rel)
	if slices.Contains(r.Home, dir) || slices.Contains(r.Home, s.rel) || (s.isTest && slices.Contains(r.TestHome, dir)) {
		return false
	}
	return true
}

// wrongFileHome says what is wrong with a home that names a file, or nothing.
func wrongFileHome(root string, r rule, home string) string {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(home)))
	switch {
	case err != nil || !info.Mode().IsRegular():
		return "is not a file of this repository"
	case slices.Contains(r.Home, path.Dir(home)):
		return "names a file whose package is home already"
	case r.Kind != "ref":
		return "names a file, which is only for the ref kind"
	}
	return ""
}

// scanBans reports every broken rule under root as "file:line: [id] what (reason; use ...)".
func scanBans(root string, rules ruleFile) ([]string, error) {
	s, err := scanTree(root, rules)
	if err != nil {
		return nil, err
	}
	return banFindings(s, rules.Bans), nil
}

func banFindings(s *scanned, rules []rule) []string {
	var out []string
	report := func(src *source, r rule, h hit) {
		out = append(out, fmt.Sprintf("%s:%d: [%s] %s: %s; use %s", src.rel, src.fset.Position(h.pos).Line, r.ID, h.msg, r.Reason, r.Use))
	}
	for _, r := range rules {
		if r.Kind == "walltested" {
			for _, v := range checkWallTested(s.sources, r) {
				out = append(out, fmt.Sprintf("%s: [%s] %s: %s; use %s", v.rel, r.ID, v.msg, r.Reason, r.Use))
			}
			continue
		}
		var keys map[string]bool
		if r.Kind == "pkgvar" {
			keys = packageVarKeys(s)
		}
		for _, src := range s.sources {
			if applies(r, src) {
				for _, h := range checkers[r.Kind](src, r) {
					report(src, r, h)
				}
			}
			// A variable that was allowed because it is made once must stay so, in tests and in every package.
			if keys != nil && !slices.Contains(r.Home, path.Dir(src.rel)) {
				for _, h := range changedVars(src, keys) {
					report(src, r, h)
				}
			}
		}
	}
	return out
}

func TestBannedCallsHoldInRepository(t *testing.T) {
	root := testlib.Root(t)
	s, err := scanTree(root, repoRuleFile(t))
	if err != nil || len(s.sources) < 20 {
		t.Fatalf("saw %d Go files (%v): the scan would pass by seeing nothing", len(s.sources), err)
	}
	for _, v := range banFindings(s, repoRules(t)) {
		t.Error(v)
	}
}
