package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// source is one parsed Go file with its imports resolved to full paths.
type source struct {
	rel     string
	fset    *token.FileSet
	file    *ast.File
	imports map[string]string // name used in this file -> import path
	isTest  bool
}

// hit is one place where a rule is broken.
type hit struct {
	pos token.Pos
	msg string
}

// skippedDirs are never searched for Go files.
var skippedDirs = map[string]bool{".git": true, ".cache": true, "bin": true, "node_modules": true, "vendor": true, "reports": true}

// goFiles lists the Go files under root, relative to it, in a fixed order.
func goFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != root && skippedDirs[d.Name()] {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(p, ".go") {
			rel, relErr := filepath.Rel(root, p)
			if relErr != nil {
				return relErr
			}
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out, err
}

// importName is the name an import is known by in a file that does not rename it.
func importName(importPath string) string {
	elems := strings.Split(importPath, "/")
	last := elems[len(elems)-1]
	if regexp.MustCompile(`^v[0-9]+$`).MatchString(last) && len(elems) > 1 {
		last = elems[len(elems)-2]
	}
	return last
}

func parseSource(root, rel string) (*source, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(root, filepath.FromSlash(rel)), nil, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", rel, err)
	}
	s := &source{rel: rel, fset: fset, file: file, imports: map[string]string{}, isTest: strings.HasSuffix(rel, "_test.go")}
	for _, spec := range file.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, fmt.Errorf("import in %s: %w", rel, err)
		}
		name := importName(p)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		s.imports[name] = p
	}
	return s, nil
}

// resolve returns "importpath.Member" for a selector that names a member of an
// imported package. A local name that hides the import is not a package use.
func (s *source) resolve(n ast.Node) (string, bool) {
	sel, ok := n.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Obj != nil {
		return "", false
	}
	p, ok := s.imports[id.Name]
	if !ok {
		return "", false
	}
	return p + "." + sel.Sel.Name, true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func checkImport(s *source, r rule) []hit {
	var out []hit
	for _, spec := range s.file.Imports {
		p, _ := strconv.Unquote(spec.Path.Value)
		if contains(r.Targets, p) {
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
func errorTexts(s *source) map[*ast.Object]bool {
	tainted := map[*ast.Object]bool{}
	ast.Inspect(s.file, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != len(as.Rhs) {
			return true
		}
		for i, rhs := range as.Rhs {
			if id, ok := as.Lhs[i].(*ast.Ident); ok && id.Obj != nil && isErrorCall(rhs) {
				tainted[id.Obj] = true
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
		return isErrorCall(e) || ok && id.Obj != nil && tainted[id.Obj]
	}
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && contains(textFuncs, sel.Sel.Name) {
				for _, a := range x.Args {
					if isText(a) {
						out = append(out, hit{x.Pos(), "matching on error text"})
					}
				}
			}
		case *ast.BinaryExpr:
			if (x.Op == token.EQL || x.Op == token.NEQ) && (isText(x.X) || isText(x.Y)) {
				out = append(out, hit{x.Pos(), "comparing error text"})
			}
		case *ast.SwitchStmt:
			if x.Tag != nil && isText(x.Tag) {
				out = append(out, hit{x.Pos(), "switching on error text"})
			}
		}
		return true
	})
	return out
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
	files, err := goFiles(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, rel := range files {
		s, err := parseSource(root, rel)
		if err != nil {
			return nil, err
		}
		for _, r := range rules {
			if !applies(r, s) {
				continue
			}
			for _, h := range checkers[r.Kind](s, r) {
				out = append(out, fmt.Sprintf("%s:%d: [%s] %s: %s; use %s", rel, s.fset.Position(h.pos).Line, r.ID, h.msg, r.Reason, r.Use))
			}
		}
	}
	return out, nil
}

func TestBannedCallsHoldInRepository(t *testing.T) {
	root := testlib.Root(t)
	found, err := os.ReadDir(root)
	if err != nil || len(found) == 0 {
		t.Fatalf("cannot read the repository: %v", err)
	}
	violations, err := scanBans(root, repoRules(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range violations {
		t.Error(v)
	}
}
