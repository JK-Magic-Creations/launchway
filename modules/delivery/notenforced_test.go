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
	eachDescribed("", doc, func(name string, x map[string]any, d string) {
		if m := promisesAHold.FindString(d); m != "" {
			t.Errorf("%s says %q, and nothing enforces it (the slice admit changes this test and the text together)", name, m)
		}
		if !strings.HasSuffix(d, notEnforced) {
			return
		}
		if _, listed := must[name]; listed {
			must[name] = true
		}
		// A tool's description is the summary and the description, cut at 1,200 bytes (maxDescription in
		// kernel/api/mcp/tools.go). The sentence is last, so a longer text would lose it first and silently.
		if summary, isOperation := x["summary"].(string); isOperation {
			if n := len(strings.TrimSpace(summary + ". " + d)); n > maxToolDescription {
				t.Errorf("%s: the tool description is %d bytes, over %d, so the warning at its end is cut off", name, n, maxToolDescription)
			}
		}
	})
	for name, said := range must {
		if !said {
			t.Errorf("the description of %s does not end with %q", name, notEnforced)
		}
	}
}

// eachDescribed gives every object of the document that has a description, named by its operation id, else its key.
func eachDescribed(key string, v any, see func(name string, x map[string]any, description string)) {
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
			see(name, x, d)
		}
		for k, child := range x {
			eachDescribed(k, child, see)
		}
	case []any:
		for _, child := range x {
			eachDescribed(key, child, see)
		}
	}
}

// The sentence is true while the module's own preview is the one caller of the check. The launch path has to build its purpose with
// LaunchPurpose or PurposeOfRun, so a use of either outside their definitions is the first sign of one.
func TestNoDeployPathAsksTheCheckYet(t *testing.T) {
	uses := map[string][]string{}
	eachFile(t, "../..", ".go", func(path string, src []byte) {
		if strings.HasSuffix(path, "_test.go") {
			return
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if seesDelivery(path, f) {
			for _, name := range checkUses(f) {
				uses[name] = append(uses[name], path)
			}
		}
	})
	want := map[string][]string{"Admit": {"modules/delivery/freezes.go"}, "Check": {"modules/delivery/handlers.go"}}
	if !maps.EqualFunc(uses, want, slices.Equal) {
		t.Errorf("the check is used in %v, want %v: %s", uses, want, nowEnforced)
	}
}

// seesDelivery says whether the file is of the delivery module or imports it.
func seesDelivery(path string, f *ast.File) bool {
	const module = `"github.com/jk-magic-creations/launchway-kernel/modules/delivery"`
	if strings.HasPrefix(path, "modules/delivery/") && f.Name.Name == "delivery" {
		return true
	}
	return slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool { return i.Path.Value == module })
}

// checkUses names each use of the check and of what builds its purpose in the file, their definitions left out.
func checkUses(f *ast.File) []string {
	var uses []string
	defined := map[*ast.Ident]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			defined[x.Name] = true
		case *ast.Ident:
			if !defined[x] && (x.Name == "Admit" || x.Name == "LaunchPurpose" || x.Name == "PurposeOfRun") {
				uses = append(uses, x.Name)
			}
		case *ast.CallExpr:
			// Records.Check takes five arguments; the other methods of that name take fewer.
			if s, ok := x.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Check" && len(x.Args) == 5 {
				uses = append(uses, "Check")
			}
		}
		return true
	})
	return uses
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
			if notOurs(path, d.Name()) {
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

func notOurs(path, name string) bool {
	return name == "node_modules" || name == "testdata" || path == "bin" || (strings.HasPrefix(name, ".") && name != ".")
}
