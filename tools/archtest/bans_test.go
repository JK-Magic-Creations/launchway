package archtest

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// source is one type-checked Go file.
type source struct {
	rel    string
	fset   *token.FileSet
	file   *ast.File
	info   *types.Info
	isTest bool
}

// hit is one place where a rule is broken.
type hit struct {
	pos token.Pos
	msg string
}

// loadSources loads every package under root with its test files, type-checked, and
// returns each Go file once. A file that does not parse is an error: a scan must not
// pass because it could not read.
func loadSources(root string) ([]*source, error) {
	cfg := &packages.Config{
		Mode:  packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports,
		Dir:   root,
		Tests: true,
		Env:   testlib.Env(root),
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	seen := map[string]bool{}
	var out []*source
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			if e.Kind != packages.TypeError {
				return nil, fmt.Errorf("package %s: %s", pkg.ID, e.Msg)
			}
		}
		for _, file := range pkg.Syntax {
			name := pkg.Fset.File(file.Pos()).Name()
			rel, err := filepath.Rel(root, name)
			if err != nil || strings.HasPrefix(rel, "..") || seen[rel] {
				continue
			}
			seen[rel] = true
			out = append(out, &source{rel: filepath.ToSlash(rel), fset: pkg.Fset, file: file, info: pkg.TypesInfo,
				isTest: strings.HasSuffix(rel, "_test.go")})
		}
	}
	return out, nil
}

// resolve returns "importpath.Member" for a selector that names a member of an
// imported package. A local name that hides the import is not a package use,
// because the type checker knows which object the name stands for.
func (s *source) resolve(n ast.Node) (string, bool) {
	sel, ok := n.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	pkgName, ok := s.info.Uses[id].(*types.PkgName)
	if !ok {
		return "", false
	}
	return pkgName.Imported().Path() + "." + sel.Sel.Name, true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// importPath is the path an import spec names, without its quotes.
func importPath(spec *ast.ImportSpec) string {
	return strings.Trim(spec.Path.Value, "\"`")
}

func checkImport(s *source, r rule) []hit {
	var out []hit
	for _, spec := range s.file.Imports {
		if p := importPath(spec); contains(r.Targets, p) {
			out = append(out, hit{spec.Pos(), "import of " + p})
		}
	}
	return out
}

func checkRef(s *source, r rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		if name, ok := s.resolve(n); ok && contains(r.Targets, name) {
			out = append(out, hit{n.Pos(), "use of " + name})
		}
		return true
	})
	return out
}

func checkComplit(s *source, r rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || lit.Type == nil {
			return true
		}
		if name, ok := s.resolve(lit.Type); ok && contains(r.Targets, name) {
			out = append(out, hit{n.Pos(), "literal of " + name})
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

// commentWords returns the text of a comment without its markers.
func commentWords(c *ast.Comment) string {
	text := strings.TrimPrefix(c.Text, "//")
	text = strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/")
	return strings.TrimSpace(text)
}

func checkComment(s *source, r rule) []hit {
	var out []hit
	for _, group := range s.file.Comments {
		for _, c := range group.List {
			words := commentWords(c)
			for _, target := range r.Targets {
				if strings.HasPrefix(target, "#") && strings.Contains(words, target) || strings.HasPrefix(words, target) {
					out = append(out, hit{c.Pos(), "comment " + target})
				}
			}
		}
	}
	return out
}

func checkSkip(s *source, _ rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && contains([]string{"Skip", "Skipf", "SkipNow"}, sel.Sel.Name) {
			out = append(out, hit{call.Pos(), "call of " + sel.Sel.Name})
		}
		return true
	})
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

func checkIdentWords(s *source, r rule) []hit {
	words := regexp.MustCompile(r.Targets[0])
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && words.MatchString(id.Name) {
			out = append(out, hit{id.Pos(), "identifier " + id.Name})
		}
		return true
	})
	return out
}

// isErrorCall reports whether e is x.Error().
func isErrorCall(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Error"
}

var textFuncs = []string{"Contains", "ContainsAny", "HasPrefix", "HasSuffix", "EqualFold", "Index", "Count", "MatchString", "Compare", "Cut"}

// errorTexts finds the variables that hold the text of an error.
func errorTexts(s *source) map[types.Object]bool {
	tainted := map[types.Object]bool{}
	ast.Inspect(s.file, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != len(as.Rhs) {
			return true
		}
		for i, rhs := range as.Rhs {
			if id, ok := as.Lhs[i].(*ast.Ident); ok && isErrorCall(rhs) {
				if obj := s.info.ObjectOf(id); obj != nil {
					tainted[obj] = true
				}
			}
		}
		return true
	})
	return tainted
}

func checkErrText(s *source, _ rule) []hit {
	tainted := errorTexts(s)
	isText := func(e ast.Expr) bool {
		id, ok := e.(*ast.Ident)
		return isErrorCall(e) || ok && tainted[s.info.ObjectOf(id)]
	}
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		if msg := errTextUse(n, isText); msg != "" {
			out = append(out, hit{n.Pos(), msg})
		}
		return true
	})
	return out
}

// errTextUse says what a node does with the text of an error, or "" when it does nothing of the kind.
func errTextUse(n ast.Node, isText func(ast.Expr) bool) string {
	switch x := n.(type) {
	case *ast.CallExpr:
		sel, ok := x.Fun.(*ast.SelectorExpr)
		if !ok || !contains(textFuncs, sel.Sel.Name) {
			return ""
		}
		for _, a := range x.Args {
			if isText(a) {
				return "matching on error text"
			}
		}
	case *ast.BinaryExpr:
		if (x.Op == token.EQL || x.Op == token.NEQ) && (isText(x.X) || isText(x.Y)) {
			return "comparing error text"
		}
	case *ast.SwitchStmt:
		if x.Tag != nil && isText(x.Tag) {
			return "switching on error text"
		}
	}
	return ""
}

var checkers = map[string]func(*source, rule) []hit{
	"import": checkImport, "ref": checkRef, "complit": checkComplit, "gostmt": checkGoStmt,
	"comment": checkComment, "skip": checkSkip, "dotimport": checkDotImport,
	"identwords": checkIdentWords, "errtext": checkErrText,
}

// applies reports whether a rule covers a file.
func applies(r rule, s *source) bool {
	switch {
	case r.Scope == "code" && s.isTest, r.Scope == "tests" && !s.isTest:
		return false
	case r.MainOK && s.file.Name.Name == "main" && !s.isTest:
		return false
	}
	for _, home := range r.Home {
		if within(path.Clean(s.rel), home) {
			return false
		}
	}
	return true
}

// scanBans reports every broken rule under root as "file:line: [id] what (reason; use ...)".
func scanBans(root string, rules []rule) ([]string, error) {
	sources, err := loadSources(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range sources {
		for _, r := range rules {
			if !applies(r, s) {
				continue
			}
			for _, h := range checkers[r.Kind](s, r) {
				out = append(out, fmt.Sprintf("%s:%d: [%s] %s: %s; use %s", s.rel, s.fset.Position(h.pos).Line, r.ID, h.msg, r.Reason, r.Use))
			}
		}
	}
	return out, nil
}

func TestBannedCallsHoldInRepository(t *testing.T) {
	root := testlib.Root(t)
	sources, err := loadSources(root)
	if err != nil || len(sources) < 20 {
		t.Fatalf("saw %d Go files (%v): the scan would pass by seeing nothing", len(sources), err)
	}
	violations, err := scanBans(root, repoRules(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range violations {
		t.Error(v)
	}
}
