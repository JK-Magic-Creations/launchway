package archtest

import (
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

// wallViolation is a package that registers module migrations and has no test of the wall.
type wallViolation struct{ rel, msg string }

// checkWallTested refuses a package that hands the kernel module migrations (a literal of kernel/module.Migrations in code
// that is not a test) and has no test, in the same directory, that calls wall.Run: a module whose tables nobody proved walled
// is a module that can leak. The rule's targets are two names, the type of the migrations and the suite's entry point, each
// named from the module's root; its home lists the directories that register migrations on purpose without the test.
func checkWallTested(sources []*source, r rule) []wallViolation {
	if len(r.Targets) != 2 {
		return []wallViolation{{rel: "quality/rules.json", msg: "the walltested rule names the migrations type and the suite's entry point"}}
	}
	registers := make(map[string]*source, len(sources))
	tested := map[string]bool{}
	for _, s := range sources {
		dir := path.Dir(s.rel)
		ast.Inspect(s.file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				if sel, ok := n.Type.(*ast.SelectorExpr); ok && !s.isTest && s.namedFrom(sel.Sel, r.Targets[0]) {
					registers[dir] = s
				}
			case *ast.CallExpr:
				if s.isTest && s.namedFrom(calleeIdent(n.Fun), r.Targets[1]) {
					tested[dir] = true
				}
			}
			return true
		})
	}
	var out []wallViolation
	for dir, s := range registers {
		if tested[dir] || slices.Contains(r.Home, path.Dir(s.rel)) {
			continue
		}
		out = append(out, wallViolation{rel: dir, msg: "this package registers module migrations and no test in it calls " + r.Targets[1]})
	}
	slices.SortFunc(out, func(a, b wallViolation) int { return strings.Compare(a.rel, b.rel) })
	return out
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
