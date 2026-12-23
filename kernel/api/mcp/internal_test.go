package mcp

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

func key(n string) cacheKey { return cacheKey{token: n, organization: "acme", contract: "v1"} }

// A full list cache drops the one used longest ago, and only that one: a list read just now stays, however old it is.
func TestTheListCacheDropsTheLeastRecentlyUsedAndNoOtherOne(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	c := newListCache(clk, time.Minute, 2)
	c.put(key("a"), []string{"x"})
	c.put(key("b"), []string{"y"})
	if _, ok := c.get(key("a")); !ok {
		t.Fatal("a is not kept")
	}
	c.put(key("c"), []string{"z"})
	if _, ok := c.get(key("b")); ok {
		t.Error("b, the least recently used, is kept")
	}
	for _, k := range []string{"a", "c"} {
		if _, ok := c.get(key(k)); !ok {
			t.Errorf("%s was dropped though it was not the oldest use", k)
		}
	}
	clk.Advance(2 * time.Minute)
	if _, ok := c.get(key("a")); ok {
		t.Error("a list older than the time is served")
	}
}

func committed(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The committed contract makes tools, every one with a name of its own.
func TestTheCommittedContractMakesTools(t *testing.T) {
	set, err := buildTools([]byte(committed(t)), "v1")
	if err != nil || len(set.ordered) < 20 || len(set.groups) >= len(set.ordered) {
		t.Fatalf("%d tools in %d groups: %v", len(set.ordered), len(set.groups), err)
	}
}

// A contract in which two operations would be one tool, or an operation has an input called what the endpoint's inputs are called, makes no
// tools: nothing is dropped or overwritten quietly.
func TestAContractWhoseToolsCollideMakesNoTools(t *testing.T) {
	text := committed(t)
	renamed := strings.Replace(text, "operationId: gitGetRepository\n", "operationId: gitGetURL\n", 1)
	renamed = strings.Replace(renamed, "operationId: gitDeleteRepository\n", "operationId: gitGetUrl\n", 1)
	if renamed == text {
		t.Fatal("the contract has no gitGetRepository")
	}
	_, err := buildTools([]byte(renamed), "v1")
	var te *ToolsError
	if !errors.As(err, &te) || !errors.Is(err, ErrTools) || (te.Operation != "gitGetURL" && te.Operation != "gitGetUrl") {
		t.Errorf("two operations with one tool name: %v", err)
	}
	for _, reservedName := range reserved() {
		changed := strings.ReplaceAll(text, "{pipeline}", "{"+reservedName+"}")
		changed = strings.ReplaceAll(changed, "name: pipeline\n", "name: "+reservedName+"\n")
		_, err := buildTools([]byte(changed), "v1")
		if !errors.As(err, &te) || te.Input != reservedName {
			t.Errorf("a path parameter called %s: %v", reservedName, err)
		}
	}
}

// The list asks once for each group of permission and safety, which holds only while the server's own Authorizer reads nothing but the
// permission, the safety and the Organization of what it is asked. Reading the operation's id or method there would make the list show
// tools the call refuses: such a change must make the Authorizer a PerOperationAuthorizer, and this test fails until it does. An access
// part that declares DecidesPerOperation is asked about each tool, so what it reads of the operation is right for it.
func TestTheServersOwnAuthorizerReadsNothingThatTheListGroupsAway(t *testing.T) {
	fset := token.NewFileSet()
	files, err := filepath.Glob("../../access/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no files of the access part: %v", err)
	}
	var parsed []*ast.File
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, f)
	}
	if slices.ContainsFunc(parsed, declaresPerOperation) {
		return
	}
	for _, f := range parsed {
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "OperationID" && sel.Sel.Name != "Method") {
				return true
			}
			if x, isIdent := sel.X.(*ast.Ident); isIdent && x.Name == "req" {
				t.Errorf("%s reads req.%s: the grouped list of tools is wrong for it", fset.Position(sel.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
}

// declaresPerOperation says whether a file declares a method DecidesPerOperation.
func declaresPerOperation(f *ast.File) bool {
	return slices.ContainsFunc(f.Decls, func(d ast.Decl) bool {
		fn, isFunc := d.(*ast.FuncDecl)
		return isFunc && fn.Recv != nil && fn.Name.Name == "DecidesPerOperation"
	})
}

// An agent's tools carry JSON: an operation that takes or gives a file has no tool, an agent reads a log through the operation that gives
// it as text, and the operations that are left out for being files are listed with the reason.
func TestAnOperationThatGivesAFileHasNoToolAndTheLogAsTextHasOne(t *testing.T) {
	set, err := buildTools([]byte(committed(t)), "v1")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, tool := range set.ordered {
		have[tool.name] = true
	}
	for _, name := range []string{"pipelines_read_step_log", "pipelines_download_artifact"} {
		if have[name] {
			t.Errorf("%s is a tool, though it gives a file", name)
		}
	}
	for _, name := range []string{"pipelines_read_step_log_text", "pipelines_list_flight_artifacts"} {
		if !have[name] {
			t.Errorf("%s is not a tool", name)
		}
	}
}

// One tool of each module whose operations a token could not call before, and the decisions among them, which are none.
func TestTheRulesMirrorsTogglesAndRoleServersAreTools(t *testing.T) {
	set, err := buildTools([]byte(committed(t)), "v1")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"git_list_ref_rules", "git_sync_mirror", "git_delete_mirror", "toggles_create_toggle", "toggles_archive_toggle", "list_role_servers"} {
		if set.byName[name] == nil {
			t.Errorf("there is no tool %s", name)
		}
	}
	for _, name := range []string{"create_role_server", "revoke_role_replica", "git_update_mirror", "git_purge_repository", "toggles_remove_toggle"} {
		if set.byName[name] != nil {
			t.Errorf("%s is a tool", name)
		}
	}
	if del := set.byName["git_delete_mirror"]; del == nil || !del.takes(inputConfirm) {
		t.Errorf("removing a mirror does not ask for a confirmation: %v", del)
	}
}
