package archtest

// The engine and the API act for one Organization at a time (docs/development/the-wall.md, "One binding per transaction").
//
//   - No new package-level sync.Map in internal/engine or internal/api. A map that lives in the package, keyed by a
//     pointer or an id, is state every Organization shares and nothing ties to one of them; the ones listed here predate
//     the rule and may only be removed (moved into the Engine or the Server, or keyed by an Organization).
//   - Code that acts for the default Organization by name (scope0(), LiveScope(), DefaultScope()) is counted per file and the counts only go down, so
//     that the stages that make the engine act for one Organization at a time have to remove them.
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

// isSyncMap says whether an expression is, or builds, a sync.Map: the type sync.Map or *sync.Map, a sync.Map or &sync.Map
// literal, or new(sync.Map).
func isSyncMap(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			return isSyncMap(x.X)
		}
	case *ast.StarExpr:
		return isSyncMap(x.X)
	case *ast.ParenExpr:
		return isSyncMap(x.X)
	case *ast.CompositeLit:
		return isSyncMap(x.Type)
	case *ast.CallExpr:
		if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "new" && len(x.Args) == 1 {
			return isSyncMap(x.Args[0])
		}
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		return ok && id.Name == "sync" && x.Sel.Name == "Map"
	}
	return false
}

// foundPackageSyncMaps reads the non-test files of internal/engine and internal/api for package-level variables of type
// sync.Map (declared with the type sync.Map or *sync.Map, or with a sync.Map or &sync.Map literal or new(sync.Map)).
func foundPackageSyncMaps(t *testing.T) map[string]bool {
	t.Helper()
	root := repoRoot(t)
	found := map[string]bool{}
	fset := token.NewFileSet()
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
	"internal/engine/inspect.go": "inspect requests (what a deploy runner is asked to look at, and the sessions) belong to no Organization until the deploy side moves",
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

// TestSyncMapDetectorSeesEveryForm checks the scan above against the ways a package-level sync.Map is written.
func TestSyncMapDetectorSeesEveryForm(t *testing.T) {
	for src, want := range map[string]bool{
		"sync.Map": true, "*sync.Map": true, "&sync.Map{}": true, "sync.Map{}": true, "new(sync.Map)": true,
		"map[string]int{}": false, "new(int)": false, "sync.Mutex{}": false, "other.Map{}": false,
	} {
		e, err := parser.ParseExpr(src)
		if err != nil {
			t.Fatal(src, err)
		}
		if got := isSyncMap(e); got != want {
			t.Errorf("%s: %v, want %v", src, got, want)
		}
	}
}

// scope0Uses counts, per file, the calls that make the engine act for the default Organization by name (scope0(), LiveScope(), DefaultScope()) in non-test
// engine code. Each is a place that must be given the Organization it acts for (S2.x). The counts only go down: a file that
// gains one fails, and one that loses one must lower its number here (a count of zero is removed).
var scope0Uses = map[string]int{
	"internal/engine/account_sessions.go":    3,
	"internal/engine/accounts.go":            23,
	"internal/engine/accounts_links.go":      4,
	"internal/engine/aistep.go":              1,
	"internal/engine/appconfig.go":           1,
	"internal/engine/artifacts.go":           1,
	"internal/engine/cache_end.go":           3,
	"internal/engine/cache_job.go":           1,
	"internal/engine/cache_lookup.go":        5,
	"internal/engine/cache_policy.go":        4,
	"internal/engine/cache_prune.go":         1,
	"internal/engine/cache_save.go":          7,
	"internal/engine/cache_scopes.go":        1,
	"internal/engine/change_clearance.go":    22,
	"internal/engine/change_result.go":       5,
	"internal/engine/change_window.go":       5,
	"internal/engine/changes.go":             9,
	"internal/engine/configstore.go":         3,
	"internal/engine/control.go":             1,
	"internal/engine/dashboards.go":          4,
	"internal/engine/database.go":            1, // Database.LiveScope, the forward of LiveScope to the packages that keep tables here
	"internal/engine/engine.go":              5,
	"internal/engine/eventlog.go":            2,
	"internal/engine/eventsources.go":        4,
	"internal/engine/flow.go":                1,
	"internal/engine/identity.go":            14,
	"internal/engine/incidents.go":           16,
	"internal/engine/inventory.go":           2,
	"internal/engine/metrics_collect.go":     2,
	"internal/engine/observe.go":             1,
	"internal/engine/observe_control.go":     1,
	"internal/engine/policy.go":              2,
	"internal/engine/pool_load.go":           2,
	"internal/engine/queries_runners.go":     2,
	"internal/engine/queues_brief.go":        2,
	"internal/engine/refs.go":                4,
	"internal/engine/releases_formations.go": 1,
	"internal/engine/resources.go":           1,
	"internal/engine/rollbacks.go":           1,
	"internal/engine/roster_read.go":         3,
	"internal/engine/runnerids.go":           7,
	"internal/engine/scopes.go":              2,
	"internal/engine/tokens.go":              12,
	"internal/engine/triggers.go":            1,
	"internal/engine/wall.go":                4, // scope0 (which calls DefaultScope) and what returns the same Scope
}

// defaultScopeForms are the ways engine code acts for the default Organization by name: scope0() itself and the two doors that
// hand out the same Scope (LiveScope(), an alias of it, and the registry's DefaultScope()). All are counted, so that renaming
// the call does not leave the list.
var defaultScopeForms = map[string]bool{"scope0": true, "LiveScope": true, "DefaultScope": true}

func TestDefaultOrganizationByNameOnlyShrinks(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	got := map[string]int{}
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
			if c, ok := n.(*ast.CallExpr); ok {
				if s, ok := c.Fun.(*ast.SelectorExpr); ok && defaultScopeForms[s.Sel.Name] {
					got[rel]++
				}
			}
			return true
		})
	}
	for _, k := range sortedKeys(got) {
		switch want := scope0Uses[k]; {
		case got[k] > want:
			t.Errorf("%s calls scope0(), LiveScope() or DefaultScope() %d times, %d allowed: act for the Organization the caller gave (a Scope parameter), not the default one by name", k, got[k], want)
		case got[k] < want:
			t.Errorf("%s calls scope0(), LiveScope() or DefaultScope() %d times, fewer than the %d listed: lower scope0Uses in internal/archtest/engine_scope_test.go", k, got[k], want)
		}
	}
	for _, k := range sortedKeys(scope0Uses) {
		if got[k] == 0 {
			t.Errorf("%s no longer calls scope0(), LiveScope() or DefaultScope(): remove it from scope0Uses", k)
		}
	}
}
