package archtest

// The engine and the API act for one Organization at a time (docs/development/the-wall.md, "One binding per transaction").
//
//   - No new package-level sync.Map in internal/engine or internal/api. A map that lives in the package, keyed by a
//     pointer or an id, is state every Organization shares and nothing ties to one of them; the ones listed here predate
//     the rule and may only be removed (moved into the Engine or the Server, or keyed by an Organization).
//   - A transaction that binds no Organization (beginGlobal) is begun only from the files that are listed here.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// packageSyncMaps are the package-level sync.Map variables that exist today, as "file:name". The list only shrinks: a name
// that is gone must be removed from it (TestPackageSyncMapsOnlyShrink), and none is added.
var packageSyncMaps = map[string]bool{
	"internal/api/debrief.go:debriefSettings":          true,
	"internal/api/forms.go:formStates":                 true,
	"internal/api/home.go:homeCaches":                  true,
	"internal/api/home_live.go:noticeStates":           true,
	"internal/api/inventory.go:lastRefreshes":          true,
	"internal/api/limits.go:limiters":                  true,
	"internal/api/mcp.go:mcpLimiters":                  true,
	"internal/api/pipelines_list.go:logSearchSlots":    true,
	"internal/api/view.go:viewMemos":                   true,
	"internal/api/work_core.go:workOnce":               true,
	"internal/api/workload_access.go:recordingPruners": true,
	"internal/api/workload_forward.go:forwardChecked":  true,
	"internal/api/workload_stream.go:inputPolls":       true,

	"internal/engine/accounts.go:totpBoxes":               true,
	"internal/engine/audit_stream.go:auditStreams":        true,
	"internal/engine/change_window.go:holdsChecked":       true,
	"internal/engine/changes.go:changeRanges":             true,
	"internal/engine/estimate.go:histCaches":              true,
	"internal/engine/history.go:historyBusy":              true,
	"internal/engine/notifications.go:notifyBases":        true,
	"internal/engine/notifications_people.go:personHooks": true,
	"internal/engine/observe_control.go:specs":            true,
	"internal/engine/queues_settings.go:olderSeen":        true,
	"internal/engine/schema70.go:lastBlockers":            true,
	"internal/engine/warmlist.go:warmByEngine":            true,
}

// foundPackageSyncMaps reads the non-test files of internal/engine and internal/api for package-level variables of type
// sync.Map (declared with the type, or with a sync.Map or &sync.Map literal).
func foundPackageSyncMaps(t *testing.T) map[string]bool {
	t.Helper()
	root := repoRoot(t)
	found := map[string]bool{}
	fset := token.NewFileSet()
	isSyncMap := func(e ast.Expr) bool {
		if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
			e = u.X
		}
		if c, ok := e.(*ast.CompositeLit); ok {
			e = c.Type
		}
		s, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := s.X.(*ast.Ident)
		return ok && id.Name == "sync" && s.Sel.Name == "Map"
	}
	for _, dir := range []string{"internal/engine", "internal/api"} {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, en := range entries {
			if en.IsDir() || !strings.HasSuffix(en.Name(), ".go") || strings.HasSuffix(en.Name(), "_test.go") {
				continue
			}
			rel := dir + "/" + en.Name()
			f, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range f.Decls {
				g, ok := d.(*ast.GenDecl)
				if !ok || g.Tok != token.VAR {
					continue
				}
				for _, sp := range g.Specs {
					vs := sp.(*ast.ValueSpec)
					hit := vs.Type != nil && isSyncMap(vs.Type)
					for _, v := range vs.Values {
						hit = hit || isSyncMap(v)
					}
					if hit {
						for _, n := range vs.Names {
							found[rel+":"+n.Name] = true
						}
					}
				}
			}
		}
	}
	return found
}

// TestNoNewPackageSyncMaps refuses a package-level sync.Map in the engine or the API that is not on the list.
func TestNoNewPackageSyncMaps(t *testing.T) {
	for _, k := range sortedKeys(foundPackageSyncMaps(t)) {
		if !packageSyncMaps[k] {
			t.Errorf("%s is a package-level sync.Map: state shared by every Organization. Keep it on the Engine or the Server, keyed by what it is for (an Organization where it holds one's data); the list in internal/archtest/engine_scope_test.go only shrinks", k)
		}
	}
}

// TestPackageSyncMapsOnlyShrink fails when a listed variable is gone, so the list is cut when a variable is.
func TestPackageSyncMapsOnlyShrink(t *testing.T) {
	found := foundPackageSyncMaps(t)
	for _, k := range sortedKeys(packageSyncMaps) {
		if !found[k] {
			t.Errorf("%s is no longer a package-level sync.Map: remove it from packageSyncMaps", k)
		}
	}
}

// globalBegins are the files that may begin a transaction that binds no Organization (beginGlobal), with why.
var globalBegins = map[string]string{
	"internal/engine/dbclock.go": "the leases and the database's clock are the installation's until the Flight engine moves",
}

// TestGlobalTransactionsAreBegunOnlyWhereListed lists who may begin a transaction that acts for no Organization.
func TestGlobalTransactionsAreBegunOnlyWhereListed(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	called := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(root, "internal/engine"))
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		if en.IsDir() || !strings.HasSuffix(en.Name(), ".go") || strings.HasSuffix(en.Name(), "_test.go") {
			continue
		}
		rel := "internal/engine/" + en.Name()
		f, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "beginGlobal" {
				if _, own := globalBegins[rel]; !own {
					t.Errorf("%s begins a transaction that binds no Organization (beginGlobal); use beginFor with the Organization it acts for, or add the file to globalBegins in internal/archtest/engine_scope_test.go with a reason in the review", rel)
				}
				called[rel] = true
			}
			return true
		})
	}
	for rel := range globalBegins {
		if !called[rel] {
			t.Errorf("%s no longer begins a global transaction: remove it from globalBegins", rel)
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
