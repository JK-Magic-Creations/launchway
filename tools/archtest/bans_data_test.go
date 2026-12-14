package archtest

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// sqlText matches a string that is a SQL statement, or the start of one built by joining strings. It is
// deliberately about the shape of a statement (a verb with the words that go with it), so that a sentence that
// begins with the word "select" is not one.
func sqlText() *regexp.Regexp {
	return regexp.MustCompile(`(?is)^\s*(--[^\n]*\n\s*)*(` +
		`select\s+(\*|[a-z_0-9.]+\s*\(|.+\sfrom\s)|` +
		`insert\s+into\s+\S+|update\s+\S+\s+set\s|delete\s+from\s+\S+|with\s+(recursive\s+)?\S+\s+as\s*(not\s+materialized\s*)?\(|` +
		`(create|alter|drop)\s+(or\s+replace\s+)?(unique\s+|temp\s+|temporary\s+|unlogged\s+)?(table|index|schema|role|user|function|view|materialized|extension|trigger|type|policy|event|database|sequence|domain|publication|subscription)\s|` +
		`grant\s+.+\s(on|to)\s|revoke\s+.+\s(on|from)\s|truncate\s+(table\s+)?\S+|set\s+(local\s+|session\s+)?[a-z_][a-z_.]*\s*(=|to\s)|` +
		`lock\s+table\s|explain\s+(analyze\s+)?(select|insert|update|delete)|copy\s+\S+\s+(from|to)\s)`)
}

// sqlStart matches the uppercase start of a statement that is finished by joining another string to it.
func sqlStart() *regexp.Regexp {
	return regexp.MustCompile(`^\s*(SELECT|INSERT INTO|DELETE FROM|UPDATE|WITH|WHERE|AND|ORDER BY|VALUES|BEGIN|COMMIT|ROLLBACK)\s*;?\s*$`)
}

// checkSQLText refuses SQL written in Go. The statements live in .sql files, next to their package, and sqlc
// generates the Go that runs them; the files sqlc writes (rule field generated_ok) and the data layer's own package
// are the places SQL text may appear in Go. This is the second layer: the first is that nothing outside the data
// layer can import the database driver at all.
func checkSQLText(s *source, _ rule) []hit {
	text, start := sqlText(), sqlStart()
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(lit.Value)
		if err == nil && (text.MatchString(value) || start.MatchString(value)) {
			out = append(out, hit{lit.Pos(), "SQL text in Go"})
		}
		return true
	})
	return out
}

// checkEmbedSQL refuses a //go:embed that reaches SQL files other than the migrations/ directory of the package. The
// patterns are resolved to the files they name (a directory is every file under it, a glob is expanded), so a directory
// or a wildcard cannot carry a script in.
func checkEmbedSQL(s *source, _ rule) []hit {
	var out []hit
	dir := filepath.Join(s.all.root, filepath.Dir(filepath.FromSlash(s.rel)))
	for _, group := range s.file.Comments {
		for _, c := range group.List {
			rest, ok := strings.CutPrefix(c.Text, "//go:embed ")
			if !ok {
				continue
			}
			for _, pattern := range strings.Fields(rest) {
				for _, f := range embeddedFiles(dir, strings.TrimPrefix(pattern, "all:")) {
					if strings.HasSuffix(f, ".sql") && !strings.HasPrefix(f, "migrations/") {
						out = append(out, hit{c.Pos(), "embedded SQL " + f})
					}
				}
			}
		}
	}
	return out
}

// embeddedFiles lists, relative to dir, the files a //go:embed pattern names: a file, the files a glob matches, and every
// file under a directory it names or matches.
func embeddedFiles(dir, pattern string) []string {
	matches, err := filepath.Glob(filepath.Join(dir, filepath.FromSlash(pattern)))
	if err != nil {
		return []string{pattern}
	}
	var out []string
	for _, m := range matches {
		walkErr := filepath.WalkDir(m, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if rel, rerr := filepath.Rel(dir, p); rerr == nil {
				out = append(out, filepath.ToSlash(rel))
			}
			return nil
		})
		if walkErr != nil {
			out = append(out, pattern)
		}
	}
	return out
}

// checkImportOnly refuses, in the files that may hold the database driver (the data layer and what sqlc writes), any import
// from the driver families that is not on the rule's list of exact paths.
func checkImportOnly(s *source, r rule) []hit {
	var out []hit
	for _, spec := range s.file.Imports {
		p := importPath(spec)
		if slices.ContainsFunc(r.Targets, func(t string) bool { return within(p, t) }) && !slices.Contains(r.Paths, p) {
			out = append(out, hit{spec.Pos(), "import of " + p + " (not a path the data layer may use)"})
		}
	}
	return out
}

// sqlMethods are the methods that run a statement, send a batch, copy rows or prepare one.
func sqlMethods() []string {
	return []string{"Exec", "Query", "QueryRow", "SendBatch", "CopyFrom", "Prepare", "ExecContext", "QueryContext", "QueryRowContext", "PrepareContext"}
}

// checkStmtCall refuses any use of a method that runs a statement, on any type: the handle, an interface or a type
// parameter that it satisfies, a type that embeds one, or a method value taken from one. A method counts when its name is on
// the list and its first parameter is a context (what every statement-running method of a driver or of generated code takes).
// Only the files sqlc writes and the data and tenancy parts may use one.
func checkStmtCall(s *source, _ rule) []hit {
	var out []hit
	methods := sqlMethods()
	ast.Inspect(s.file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || !slices.Contains(methods, sel.Sel.Name) {
			return true
		}
		obj, ok := s.info.Uses[sel.Sel].(*types.Func)
		if !ok {
			return true
		}
		if sig, isSig := obj.Type().(*types.Signature); isSig && sig.Params().Len() > 0 && isContext(sig.Params().At(0).Type()) {
			out = append(out, hit{sel.Pos(), "use of " + sel.Sel.Name + ", which runs a statement"})
		}
		return true
	})
	return out
}

func isContext(t types.Type) bool {
	named, ok := t.(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "context" && named.Obj().Name() == "Context"
}

// reflectNames are the reflect methods that reach a method or a field by a name worked out at run time, or call one.
func reflectNames() []string {
	return []string{"Method", "MethodByName", "Call", "CallSlice", "FieldByName", "FieldByNameFunc", "FieldByIndex", "FieldByIndexErr"}
}

// checkReflect refuses a use of a reflect method that reaches a method or field by a computed name, or calls one: through
// them a statement method is reached without its name appearing in the code.
func checkReflect(s *source, _ rule) []hit {
	var out []hit
	names := reflectNames()
	ast.Inspect(s.file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || !slices.Contains(names, sel.Sel.Name) {
			return true
		}
		if obj, isFunc := s.info.Uses[sel.Sel].(*types.Func); isFunc && obj.Pkg() != nil && obj.Pkg().Path() == "reflect" {
			out = append(out, hit{sel.Pos(), "use of reflect's " + sel.Sel.Name})
		}
		return true
	})
	return out
}

// checkUnbound refuses any use of the Unbound field of the data layer's transaction options (a selector or a key in a
// composite literal) outside the rule's home directories.
func checkUnbound(s *source, _ rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || id.Name != "Unbound" {
			return true
		}
		if v, isVar := s.info.Uses[id].(*types.Var); isVar && v.IsField() && v.Pkg() != nil && strings.HasSuffix(v.Pkg().Path(), "kernel/data") {
			out = append(out, hit{id.Pos(), "use of the Unbound option"})
		}
		return true
	})
	return out
}

// checkKernelImport refuses an import of a package of this module, named from the module's root ("kernel/tenancy/admin"):
// the rules file cannot know the module's path, and a fixture module has another one.
func checkKernelImport(s *source, r rule) []hit {
	var out []hit
	for _, spec := range s.file.Imports {
		p := importPath(spec)
		for _, target := range r.Targets {
			if strings.HasSuffix(p, "/"+target) || strings.Contains(p, "/"+target+"/") {
				out = append(out, hit{spec.Pos(), "import of " + target})
			}
		}
	}
	return out
}

// checkClosureContext refuses a function literal given to one of the doors (the rule's targets, named from the module's root)
// that refers to a context.Context declared outside it, or makes a root context inside it: the door marks the context it
// gives the function, so only that one is known to be inside, and a call that uses another (the caller's, captured by the
// closure, or a fresh root) can open a second transaction while the first holds its connection.
func checkClosureContext(s *source, r rule) []hit {
	if s.info == nil {
		return nil
	}
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || !slices.Contains(r.Targets, s.keyOf(s.info.Uses[calleeIdent(ast.Unparen(call.Fun))])) {
			return true
		}
		for _, arg := range call.Args {
			if lit, isLit := ast.Unparen(arg).(*ast.FuncLit); isLit {
				out = append(out, s.outsideContexts(lit)...)
			}
		}
		return true
	})
	return out
}

// checkEveryCallback refuses a function given to the periodic primitive that waits for a retry (For, Backoff, Jitter), and an
// argument that is not a function written in place, which no rule could read.
func checkEveryCallback(s *source, r rule) []hit {
	if s.info == nil {
		return nil
	}
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || !slices.Contains(r.Targets, s.keyOf(s.info.Uses[calleeIdent(ast.Unparen(call.Fun))])) || len(call.Args) == 0 {
			return true
		}
		last := ast.Unparen(call.Args[len(call.Args)-1])
		lit, isLit := last.(*ast.FuncLit)
		if !isLit {
			out = append(out, hit{last.Pos(), "the function given to Every is not written in place"})
			return true
		}
		ast.Inspect(lit.Body, func(m ast.Node) bool {
			if id, isID := m.(*ast.Ident); isID {
				switch s.keyOf(s.info.Uses[id]) {
				case "//kernel/wait.For", "//kernel/wait.Backoff", "//kernel/wait.Jitter":
					out = append(out, hit{id.Pos(), "the function given to Every waits for a retry"})
				}
			}
			return true
		})
		return true
	})
	return out
}

// outsideContexts are the places in a function literal that name a context declared outside it or make a root one.
func (s *source) outsideContexts(lit *ast.FuncLit) []hit {
	var out []hit
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			v, ok := s.info.Uses[n].(*types.Var)
			if ok && isContext(v.Type()) && (v.Pos() < lit.Pos() || v.Pos() >= lit.End()) {
				out = append(out, hit{n.Pos(), "the context " + n.Name + " is declared outside the function given to the door"})
			}
		case *ast.CallExpr:
			switch key := s.keyOf(s.info.Uses[calleeIdent(ast.Unparen(n.Fun))]); key {
			case "context.Background", "context.TODO":
				out = append(out, hit{n.Pos(), "a root context is made inside the function given to the door"})
			}
		}
		return true
	})
	return out
}

// wallViolation is a package that registers module migrations and has no test of the wall.
type wallViolation struct{ rel, msg string }

// completenessTest is the test a home with a hand-written call table must have: it reads the queries package and fails when the
// table names fewer queries than the package has.
const completenessTest = "TestTheCallTableNamesEveryQuery"

// declaredFunc is the top-level function of the name the file declares, or nil.
func declaredFunc(s *source, name string) *ast.FuncDecl {
	for _, d := range s.file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

// completeness is what the completeness test must do, said in what its body names: a test that takes the *testing.T, reads the
// directory of the queries package (os.ReadDir), reads the call table's entries (a .Calls selector) and fails the test
// (Error, Errorf, Fatal, Fatalf, Fail or FailNow on its T). It is the compensating control for a table kept by hand, so a
// function of that name that does less than this is not the control and the home is refused.
func completeness(fn *ast.FuncDecl) bool {
	param, ok := testParam(fn)
	if !ok || fn.Body == nil {
		return false
	}
	reads, table, fails := false, false, false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if sel, isSel := n.(*ast.SelectorExpr); isSel {
			table = table || sel.Sel.Name == "Calls"
			reads = reads || isSelector(sel, "os", "ReadDir")
			fails = fails || isFailure(sel, param)
		}
		return true
	})
	return reads && table && fails
}

// testParam is the name of the one *testing.T parameter of a function.
func testParam(fn *ast.FuncDecl) (string, bool) {
	if fn.Type.Params == nil || len(fn.Type.Params.List) != 1 || len(fn.Type.Params.List[0].Names) != 1 {
		return "", false
	}
	star, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok || !isSelector(star.X, "testing", "T") {
		return "", false
	}
	return fn.Type.Params.List[0].Names[0].Name, true
}

// isFailure says whether the selector is a call that fails the test on its T.
func isFailure(sel *ast.SelectorExpr, param string) bool {
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == param && slices.Contains([]string{"Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow"}, sel.Sel.Name)
}

// isSelector says whether the expression is pkg.name.
func isSelector(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	x, isIdent := sel.X.(*ast.Ident)
	return isIdent && x.Name == pkg
}

// entriesCallTheirQueries refuses a hand-written call table whose entry names one query and runs another: for each literal with a
// Name that is a string and a Run that is a function of the package, the function's body must call a method of that name. A
// table that passes the completeness test names every query, and this makes each name mean what it says.
func entriesCallTheirQueries(sources []*source, dir string) []wallViolation {
	funcs := map[string]*ast.FuncDecl{}
	for _, s := range sources {
		if path.Dir(s.rel) != dir {
			continue
		}
		for _, d := range s.file.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Body != nil {
				funcs[fn.Name.Name] = fn
			}
		}
	}
	var out []wallViolation
	for _, s := range sources {
		if path.Dir(s.rel) != dir || !s.isTest {
			continue
		}
		ast.Inspect(s.file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			name, run := tableEntry(lit)
			if name == "" || run == "" {
				return true
			}
			if fn := funcs[run]; fn == nil || !callsMethod(fn.Body, name) {
				out = append(out, wallViolation{rel: fmt.Sprintf("%s:%d", s.rel, s.fset.Position(lit.Pos()).Line), msg: "the call table entry " + name + " runs " + run + ", which does not call the query " + name})
			}
			return true
		})
	}
	return out
}

// tableEntry is the Name (a string literal) and the Run (a name) of a literal with both fields, else empty.
func tableEntry(lit *ast.CompositeLit) (name, run string) {
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		switch {
		case isName(kv.Key, "Name"):
			if b, isLit := kv.Value.(*ast.BasicLit); isLit && b.Kind == token.STRING {
				name = strings.Trim(b.Value, "\"`")
			}
		case isName(kv.Key, "Run"):
			if id, isIdent := kv.Value.(*ast.Ident); isIdent {
				run = id.Name
			}
		}
	}
	return name, run
}

// callsMethod says whether the body calls a method of the name.
func callsMethod(body *ast.BlockStmt, name string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, isSel := call.Fun.(*ast.SelectorExpr); isSel && sel.Sel.Name == name {
				found = true
			}
		}
		return !found
	})
	return found
}

// checkCompleteness reads the completeness test a test file declares, if it does: whether it is one, and the violation if it is not.
func checkCompleteness(s *source) ([]wallViolation, bool) {
	fn := declaredFunc(s, completenessTest)
	if !s.isTest || fn == nil {
		return nil, false
	}
	if completeness(fn) {
		return nil, true
	}
	return []wallViolation{{rel: s.rel, msg: "the test " + completenessTest + " must take a *testing.T, read the queries package with os.ReadDir, read the call table's .Calls and fail the test: it is what keeps a table kept by hand complete"}}, true
}

// checkWallTested holds a module to the wall suite. The rule's targets are three names, each from the module's root: the
// type of the migrations, the suite's entry point and the suite's Module type. It refuses
//   - a package that makes a value of the migrations type in code that is not a test (a literal, a variable, a conversion,
//     new, or a function that returns one, whatever name or alias the type is reached by) when no test of the same directory
//     has wall.Run as one of the top-level statements of a Test function, with nothing before it that can return: a call
//     under an if, a loop, a switch, a function literal or t.Run may never run;
//   - a wall.Module that is not given the call table of its generated queries as exactly the call `<package>calls.Calls()`,
//     in a literal or an assignment, in any file: a hand-cut table would let the suite skip a query.
//
// Its home lists the directories that register migrations on purpose without the test, or give the suite a call table
// kept by hand because their queries take structures the generator does not build.
// withoutCompleteness are the homes with a hand-written call table and no completeness test.
func withoutCompleteness(handTables, complete map[string]bool) []wallViolation {
	var out []wallViolation
	for dir := range handTables {
		if !complete[dir] {
			out = append(out, wallViolation{rel: dir, msg: "this home's call table is written by hand, so it needs a test named " + completenessTest + " that reads the queries package and fails when the table leaves a query out"})
		}
	}
	return out
}

func checkWallTested(sources []*source, r rule) []wallViolation {
	if len(r.Targets) != 3 {
		return []wallViolation{{rel: "quality/rules.json", msg: "the walltested rule names the migrations type, the suite's entry point and its Module type"}}
	}
	typeDir := path.Dir(r.Targets[0])
	registers := make(map[string]*source, len(sources))
	tested := map[string]bool{}
	// handTables are the homes whose call table is written by hand (a kernel package cannot import the test helpers, so the tool's
	// table has no place there), and complete the ones that name the test that reads the queries package and says what the table leaves out.
	handTables, complete := make(map[string]bool), make(map[string]bool)
	var out []wallViolation
	for _, s := range sources {
		dir := path.Dir(s.rel)
		if !s.isTest && dir != typeDir && makesMigrations(s, r.Targets[0]) {
			registers[dir] = s
		}
		if s.isTest && runsTheSuite(s, r.Targets[1]) {
			tested[dir] = true
		}
		if bad, found := checkCompleteness(s); found {
			complete[dir] = bad == nil
			out = append(out, bad...)
		}
		if unchecked := uncheckedTables(s, r.Targets[2]); !slices.Contains(r.Home, dir) {
			out = append(out, unchecked...)
		} else if len(unchecked) > 0 {
			handTables[dir] = true
		}
	}
	out = append(out, withoutCompleteness(handTables, complete)...)
	for dir := range handTables {
		out = append(out, entriesCallTheirQueries(sources, dir)...)
	}
	for dir, s := range registers {
		if tested[dir] || slices.Contains(r.Home, path.Dir(s.rel)) {
			continue
		}
		out = append(out, wallViolation{rel: dir, msg: "this package makes module migrations and no test in it runs " + r.Targets[1] + " as an unconditional top-level statement of a Test function"})
	}
	slices.SortFunc(out, func(a, b wallViolation) int { return strings.Compare(a.rel+a.msg, b.rel+b.msg) })
	return out
}

// typeIs says whether a type, through aliases and a pointer, is the named type the target names.
func (s *source) typeIs(t types.Type, target string) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	n, ok := t.(*types.Named)
	return ok && s.keyOf(n.Origin().Obj()) == "//"+target
}

// makesMigrations says whether the file makes a value of the type: a literal, a variable of the type, a conversion or new
// of it, or a function that returns it.
func makesMigrations(s *source, target string) bool {
	if s.info == nil {
		return false
	}
	found := false
	ast.Inspect(s.file, func(n ast.Node) bool {
		found = found || s.makesValue(n, target)
		return true
	})
	return found
}

// makesValue says whether one node makes a value of the type.
func (s *source) makesValue(n ast.Node, target string) bool {
	switch n := n.(type) {
	case *ast.CompositeLit:
		return s.typeIs(s.info.TypeOf(n), target)
	case *ast.ValueSpec:
		return slices.ContainsFunc(n.Names, func(name *ast.Ident) bool { return s.typeIs(s.info.TypeOf(name), target) })
	case *ast.CallExpr:
		return s.convertsOrNews(n) && s.typeIs(s.info.TypeOf(n), target)
	case *ast.FuncType:
		return n.Results != nil && slices.ContainsFunc(n.Results.List, func(f *ast.Field) bool { return s.typeIs(s.info.TypeOf(f.Type), target) })
	}
	return false
}

// convertsOrNews says whether a call is a conversion to a type or a call of new.
func (s *source) convertsOrNews(call *ast.CallExpr) bool {
	if tv, ok := s.info.Types[call.Fun]; ok && tv.IsType() {
		return true
	}
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	_, builtin := s.info.Uses[id].(*types.Builtin)
	return builtin
}

// runsTheSuite says whether a Test function of the file has the entry point as a top-level statement that no earlier
// statement can skip by returning.
func runsTheSuite(s *source, target string) bool {
	for _, decl := range s.file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || !strings.HasPrefix(fn.Name.Name, "Test") {
			continue
		}
		for _, st := range fn.Body.List {
			if es, isExpr := st.(*ast.ExprStmt); isExpr && s.callsEntry(es.X, target) {
				return true
			}
			if canReturn(st) {
				break
			}
		}
	}
	return false
}

// canReturn says whether a statement holds a return or a goto outside any function literal.
func canReturn(st ast.Stmt) bool {
	found := false
	ast.Inspect(st, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			found = true
		case *ast.BranchStmt:
			found = found || n.Tok == token.GOTO
		}
		return !found
	})
	return found
}

// callsEntry says whether the expression is a call of the named function, with or without type arguments.
func (s *source) callsEntry(e ast.Expr, target string) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	fun := ast.Unparen(call.Fun)
	switch f := fun.(type) {
	case *ast.IndexExpr:
		fun = f.X
	case *ast.IndexListExpr:
		fun = f.X
	}
	return s.namedFrom(calleeIdent(fun), target)
}

// uncheckedTables are the places in a file that give a wall.Module something other than the call of a generated table.
func uncheckedTables(s *source, module string) []wallViolation {
	if s.info == nil {
		return nil
	}
	var out []wallViolation
	bad := func(n ast.Node, what string) {
		out = append(out, wallViolation{rel: fmt.Sprintf("%s:%d", s.rel, s.fset.Position(n.Pos()).Line), msg: what})
	}
	ast.Inspect(s.file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			s.checkModuleLiteral(n, module, bad)
		case *ast.AssignStmt:
			s.checkTableAssignment(n, module, bad)
		}
		return true
	})
	return out
}

const notGenerated = "a wall.Module's Calls must be exactly the call <package>calls.Calls() of a generated table (a module's is the one under internal/testlib/modulecalls/<module>/)"

func (s *source) checkModuleLiteral(n *ast.CompositeLit, module string, bad func(ast.Node, string)) {
	if !s.typeIs(s.info.TypeOf(n), module) {
		return
	}
	given := false
	for _, el := range n.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok && isName(kv.Key, "Calls") {
			given = true
			if !s.isGeneratedTable(kv.Value) {
				bad(kv.Value, notGenerated)
			}
		}
	}
	if !given {
		bad(n, "a wall.Module without Calls: give it the generated table, <package>calls.Calls()")
	}
}

func (s *source) checkTableAssignment(n *ast.AssignStmt, module string, bad func(ast.Node, string)) {
	for i, lhs := range n.Lhs {
		sel, ok := lhs.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Calls" || !s.typeIs(s.info.TypeOf(sel.X), module) {
			continue
		}
		if len(n.Rhs) != len(n.Lhs) || !s.isGeneratedTable(n.Rhs[i]) {
			bad(n, notGenerated)
		}
	}
}

func isName(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// moduleCallsDir is where tools/walltable writes the call tables of a module's queries: one directory for each module, under the
// test helpers, so only tests can import them.
const moduleCallsDir = "internal/testlib/modulecalls"

// isGeneratedTable says whether the expression is the call of a function Calls, with no argument, of a package whose name ends in
// "calls": the table tools/walltable writes. In a module's file (modules/<module>/...) it must be the table the tool writes for
// that module, under internal/testlib/modulecalls/<module>/: a package of the module's own with such a name, or another module's
// table, is not the generated table of its queries.
func (s *source) isGeneratedTable(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Calls" {
		return false
	}
	fn, ok := s.info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Signature().Recv() != nil || fn.Pkg() == nil || !strings.HasSuffix(fn.Pkg().Name(), "calls") {
		return false
	}
	parts := strings.Split(s.rel, "/")
	if len(parts) < 3 || parts[0] != "modules" {
		return true
	}
	return strings.HasPrefix(s.keyOf(fn), "//"+moduleCallsDir+"/"+parts[1]+"/")
}

// calleeIdent is the name a call expression calls: the identifier or the selected name.
func calleeIdent(fun ast.Expr) *ast.Ident {
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return f
	case *ast.SelectorExpr:
		return f.Sel
	}
	return nil
}

// namedFrom says whether an identifier stands for the object a target names from the module's root ("kernel/module.Migrations").
func (s *source) namedFrom(id *ast.Ident, target string) bool {
	if id == nil || s.info == nil {
		return false
	}
	key := s.keyOf(s.info.Uses[id])
	return key == "//"+target
}
