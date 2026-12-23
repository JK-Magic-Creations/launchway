package delivery_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// notEnforced is the one sentence that says what a freeze, window or approval rule does today. Nothing on a deploy path asks
// delivery.Admit yet. The slice "admit" makes it ask, and changes this test and the contract together: the sentence goes, and the
// texts may then say what the rules hold.
const notEnforced = "Freezes, windows and approval rules are not enforced yet: they are recorded and shown, and the check previews " +
	"what freezes and windows would refuse, but no deployment is held by them and no change record is made."

const maxToolDescription = 1200

// nowEnforced is what a failure of TestNoDeployPathAsksTheCheckYet says.
const nowEnforced = "a deploy path may ask the check now: the slice admit removes the sentence from the contract and from the pages " +
	"listed here, and changes this test with them"

// promisesAHold matches wording that says a rule stops or delays a real launch.
var promisesAHold = regexp.MustCompile(`(?i)\bno launch (to|is allowed)|\btakes no launch|\blaunches? (are|is) (held|frozen|refused|allowed)|` +
	`\blets launches go|\blaunches go\b|\bmust approve\b|\bwaits for (its|the) Clearance|\bheld by the approval step|\bchange wait for`)

func TestTheContractClaimsNoHoldThatNothingEnforces(t *testing.T) {
	raw, err := os.ReadFile("contract.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	// The texts that speak of a freeze, window or approval rule, each of which carries the sentence.
	must := map[string]bool{
		"tags.delivery": false, "deliveryCreateEnvironment": false, "deliveryProtectEnvironment": false, "deliveryCheckEnvironment": false,
		"deliverySetDefaults": false, "deliveryListFreezes": false, "deliveryCreateFreeze": false, "deliveryLiftFreeze": false,
		"DeliveryWindow": false, "DeliveryEffective": false, "DeliveryEnvironment": false, "DeliveryEnvironmentNew": false,
		"DeliveryProtectionChange": false, "DeliveryDefaults": false, "DeliveryFreeze": false, "DeliveryFreezeNew": false,
		"DeliveryAdmission": false,
	}
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch x := v.(type) {
		case map[string]any:
			name := key
			if id, ok := x["operationId"].(string); ok {
				name = id
			}
			if x["name"] == "delivery" {
				name = "tags.delivery"
			}
			if d, ok := x["description"].(string); ok {
				// A tool's description is the summary and the description, cut at 1,200 bytes (maxDescription in
				// kernel/api/mcp/tools.go). The sentence is last, so a longer text would lose it first and silently.
				if summary, isOperation := x["summary"].(string); isOperation && strings.HasSuffix(d, notEnforced) {
					if n := len(strings.TrimSpace(summary + ". " + d)); n > maxToolDescription {
						t.Errorf("%s: the tool description is %d bytes, over %d, so the warning at its end is cut off", name, n, maxToolDescription)
					}
				}
				if m := promisesAHold.FindString(d); m != "" {
					t.Errorf("%s says %q, and nothing enforces it (the slice admit changes this test and the text together)", name, m)
				}
				if _, listed := must[name]; listed && strings.HasSuffix(d, notEnforced) {
					must[name] = true
				}
			}
			for k, child := range x {
				walk(k, child)
			}
		case []any:
			for _, child := range x {
				walk(key, child)
			}
		}
	}
	walk("", doc)
	for name, said := range must {
		if !said {
			t.Errorf("the description of %s does not end with %q", name, notEnforced)
		}
	}
}

// The sentence is true while the module's own preview is the one caller of the check. The launch path has to build its purpose with
// LaunchPurpose or PurposeOfRun, so a use of either outside their definitions is the first sign of one.
func TestNoDeployPathAsksTheCheckYet(t *testing.T) {
	const module = `"github.com/jk-magic-creations/launchway-kernel/modules/delivery"`
	uses := map[string][]string{}
	eachFile(t, "../..", ".go", func(path string, src []byte) {
		if strings.HasSuffix(path, "_test.go") {
			return
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		inModule := strings.HasPrefix(path, "modules/delivery/") && f.Name.Name == "delivery"
		if !inModule && !slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool { return i.Path.Value == module }) {
			return
		}
		defined := map[*ast.Ident]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				defined[x.Name] = true
			case *ast.Ident:
				if !defined[x] && (x.Name == "Admit" || x.Name == "LaunchPurpose" || x.Name == "PurposeOfRun") {
					uses[x.Name] = append(uses[x.Name], path)
				}
			case *ast.CallExpr:
				// Records.Check takes five arguments; the other methods of that name take fewer.
				if s, ok := x.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Check" && len(x.Args) == 5 {
					uses["Check"] = append(uses["Check"], path)
				}
			}
			return true
		})
	})
	want := map[string][]string{"Admit": {"modules/delivery/freezes.go"}, "Check": {"modules/delivery/handlers.go"}}
	if !maps.EqualFunc(uses, want, slices.Equal) {
		t.Errorf("the check is used in %v, want %v: %s", uses, want, nowEnforced)
	}
}

func TestThePagesCarryTheSentence(t *testing.T) {
	got := map[string]int{}
	for _, ext := range []string{".md", ".json"} {
		eachFile(t, "../../docs", ext, func(path string, src []byte) {
			if n := strings.Count(string(src), notEnforced); n > 0 {
				got[path] = n
			}
		})
	}
	want := map[string]int{
		"architecture/delivery/index.md": 2, "concepts/next/delivery.md": 1, "reference/features/delivery.md": 3, "portal/features.json": 1,
	}
	if !maps.Equal(got, want) {
		t.Errorf("the pages that carry the sentence are %v, want %v", got, want)
	}
}

// eachFile gives every file under root with the extension, by its path from root. Tools, caches, other checkouts and installed
// packages are not the repository's own files.
func eachFile(t *testing.T, root, ext string, see func(path string, src []byte)) {
	t.Helper()
	dir := os.DirFS(root)
	err := fs.WalkDir(dir, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "node_modules" || n == "testdata" || (strings.HasPrefix(n, ".") && n != ".") || path == "bin" {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ext {
			return nil
		}
		src, err := fs.ReadFile(dir, path)
		if err != nil {
			return err
		}
		see(path, src)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
