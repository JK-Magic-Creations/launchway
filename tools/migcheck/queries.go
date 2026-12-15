package migcheck

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"

	"google.golang.org/protobuf/reflect/protoreflect"
	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// CheckQueries reads the query files of every sqlc entry of the repository at root. Each query is one statement, and
// the statement is a SELECT, INSERT, UPDATE or DELETE and nothing else: no SET, DO, CALL, VACUUM, TRUNCATE, COPY or DDL,
// and no call that changes the session or reaches outside the database. It also checks the layout of what sqlc writes
// (see checkLayout).
func CheckQueries(root string, rules Rules) ([]Finding, error) {
	text, err := os.ReadFile(filepath.Clean(filepath.Join(root, "sqlc.yaml")))
	if err != nil {
		return nil, err
	}
	var cfg struct {
		SQL []sqlcEntry `yaml:"sql"`
	}
	if err = yaml.Unmarshal(text, &cfg); err != nil {
		return nil, fmt.Errorf("sqlc.yaml: %w", err)
	}
	out, err := checkLayout(root, cfg.SQL, rules)
	if err != nil {
		return nil, err
	}
	model, err := loadModel(root)
	if err != nil {
		return nil, err
	}
	for _, e := range cfg.SQL {
		found, use, err := checkQueryDir(root, path.Clean(e.Queries), rules, model)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
		out = append(out, overrideProblems(path.Clean(e.Queries), e.Gen.Go.Overrides, use)...)
	}
	return out, nil
}

func checkQueryDir(root, dir string, rules Rules, model *Model) ([]Finding, protection, error) {
	var use protection
	files, err := fs.ReadDir(os.DirFS(root), dir)
	if err != nil {
		return nil, use, err
	}
	var out []Finding
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".sql") {
			continue
		}
		body, err := fs.ReadFile(os.DirFS(root), dir+"/"+f.Name())
		if err != nil {
			return nil, use, err
		}
		found, fileUse := checkQueryFile(dir+"/"+f.Name(), dir, string(body), rules, model)
		out = append(out, found...)
		use.merge(fileUse)
	}
	return out, use, nil
}

func checkQueryFile(where, dir, body string, rules Rules, model *Model) ([]Finding, protection) {
	var use protection
	tree, err := pg.Parse(body)
	if err != nil {
		return []Finding{{Rule: RuleQueryShape, Where: where, Message: fmt.Sprintf("this is not PostgreSQL (%v)", err)}}, use
	}
	var out []Finding
	named := len(regexp.MustCompile(`(?m)^-- name: `).FindAllString(body, -1))
	if named != len(tree.Stmts) {
		out = append(out, Finding{Rule: RuleQueryShape, Where: where, Message: fmt.Sprintf("%d statements but %d queries named: each query is one statement under its own -- name: line", len(tree.Stmts), named)})
	}
	kind := rules.kindOfDir(dir)
	functions := applicationFunctions()
	switch kind {
	case "system":
		functions = append(functions, systemFunctions()...)
	case "tenancy":
		functions = append(functions, systemFunctions()...)
		functions = append(functions, tenancyFunctions()...)
	case "directory":
		functions = append(functions, directoryFunctions()...)
	case "unitcheck":
		functions = append(functions, systemFunctions()...)
		functions = append(functions, unitcheckFunctions()...)
	case "fixture":
		functions = append(functions, fixtureFunctions()...)
	}
	names := regexp.MustCompile(`(?m)^-- name: (\w+)`).FindAllStringSubmatch(body, -1)
	for i, raw := range tree.Stmts {
		switch raw.Stmt.Node.(type) {
		case *pg.Node_SelectStmt, *pg.Node_InsertStmt, *pg.Node_UpdateStmt, *pg.Node_DeleteStmt:
		default:
			out = append(out, Finding{Rule: RuleQueryKind, Where: where, Message: kindName(raw.Stmt) + " is not a query: a query is a SELECT, INSERT, UPDATE or DELETE"})
			continue
		}
		for _, p := range expressionProblems(raw.Stmt, functions, [3]string{RuleQueryCall, RuleQueryOperator, RuleQueryKind}, kind == "application" || listed(kind)) {
			out = append(out, Finding{Rule: p.rule, Where: where, Message: p.text})
		}
		out = append(out, queryClauseProblems(where, dir, raw.Stmt, kind)...)
		name := ""
		if len(names) == len(tree.Stmts) {
			name = names[i][1]
		}
		out = append(out, soleWriterProblems(where, dir, name, raw.Stmt)...)
		out = append(out, sealedQueryProblems(where, raw.Stmt, model)...)
		out = append(out, flowProblems(where, raw.Stmt, model)...)
		use.merge(protectedUse(raw.Stmt, model))
		if d, listed := rules.dirOf(dir); listed && len(d.Tables) > 0 {
			out = append(out, tableProblems(where, raw.Stmt, d)...)
		}
	}
	return out, use
}

// queryClauseProblems reads what a query reaches besides functions: a SELECT INTO makes a table, a relation of the
// catalogue or the information schema is the server's own business (only the data layer's bookkeeping reads them), a table of a
// module's query named without its schema (a common table expression of the query aside) is whatever the search path finds,
// and a current_setting of a setting of the kernel's own namespace reads the binding of the Organization.
func queryClauseProblems(where, dir string, stmt *pg.Node, kind string) []Finding {
	var out []Finding
	named := map[string]bool{}
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		if cte, ok := m.(*pg.CommonTableExpr); ok {
			named[cte.Ctename] = true
		}
	})
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		switch n := m.(type) {
		case *pg.SelectStmt:
			if n.IntoClause != nil {
				out = append(out, Finding{Rule: RuleQueryKind, Where: where, Message: "SELECT INTO makes a table: a query only reads"})
			}
		case *pg.RangeVar:
			out = append(out, jobTableProblems(where, dir, kind, n)...)
			if kind == "application" {
				out = append(out, applicationRelationProblems(where, dir, n)...)
				if n.Schemaname == "" && !named[n.Relname] && ownSchema(dir) != "." {
					out = append(out, Finding{Rule: RuleQueryRelation, Where: where, Message: "the table " + n.Relname + " is named without its schema: the search path would choose it, and a module's query names its own tables in full"})
				}
			}
		case *pg.FuncCall:
			out = append(out, settingProblems(where, kind, n)...)
		}
	})
	return out
}

// settingProblems refuses a call that sets or reads a setting it may not. A setting is named by a literal, never at run time: a
// name made of parameters or text could name any setting of the kernel's namespace, the marks of the check at commit among them.
// set_config sets only the settings on the list of the kind of its query (settableBy): the tenancy part binds an Organization and
// marks the transaction's check at commit, the test fixture binds an Organization, and no other query sets one. kernel.bind_for_write
// is given the binding's name, as a literal. current_setting reads a setting of the kernel's namespace only where its kind may: the
// end of a unit reads the mark of its writes, and nothing else reads one (the policy reads the binding in the database); only the
// test fixture reads a setting it names at run time, and none of the kernel's namespace.
func settingProblems(where, kind string, n *pg.FuncCall) []Finding {
	name, _ := callName(n)
	if (name != "current_setting" && name != "set_config" && name != "kernel.bind_for_write") || len(n.Args) == 0 {
		return nil
	}
	literal := n.Args[0].GetAConst() != nil && n.Args[0].GetAConst().GetSval() != nil
	setting := strings.ToLower(n.Args[0].GetAConst().GetSval().GetSval())
	var message string
	switch name {
	case "kernel.bind_for_write":
		if setting != data.OrgSetting {
			message = "kernel.bind_for_write is given the name of the binding, " + data.OrgSetting + ", as a literal"
		}
	case "set_config":
		message = setProblem(kind, setting, literal)
	default:
		message = readProblem(kind, setting, literal)
	}
	if message == "" {
		return nil
	}
	return []Finding{{Rule: RuleQueryCall, Where: where, Message: message}}
}

// setProblem says why a query of a kind may not give set_config the setting, or nothing when it may.
func setProblem(kind, setting string, literal bool) string {
	switch {
	case !literal:
		return "set_config of a setting named at run time: a setting is named by a literal on the list of the kind of the query"
	case !slices.Contains(settableBy(kind), setting):
		return "set_config of " + setting + ", which a query of this kind may not set: the tenancy part binds an Organization and marks the check at commit, the marks of a unit's writes are set by the triggers of the wall alone"
	}
	return ""
}

// readProblem says why a query of a kind may not read the setting with current_setting, or nothing when it may.
func readProblem(kind, setting string, literal bool) string {
	switch {
	case !literal && kind != "fixture":
		return "current_setting of a setting named at run time: a setting is named by a literal"
	case setting == data.UnitWrittenSetting && kind == "unitcheck":
		return ""
	case strings.HasPrefix(setting, "launchway."):
		return "current_setting reads the binding of the Organization or the mark of a unit's writes: only the policy and the end of a unit read them"
	}
	return ""
}

// settableBy lists the settings a query of a kind may give set_config, by their literal names.
func settableBy(kind string) []string {
	switch kind {
	case "tenancy":
		return []string{data.OrgSetting, data.UnitSetting, data.UnitKeptSetting, "launchway.housekeep"}
	case "fixture":
		return []string{data.OrgSetting, data.UnitRecordedSetting}
	}
	return nil
}

// applicationRelationProblems refuses a table an application query may not name: the kernel's, another module's, the catalogue.
func applicationRelationProblems(where, dir string, n *pg.RangeVar) []Finding {
	var out []Finding
	if n.Schemaname == "kernel" {
		out = append(out, Finding{Rule: RuleQueryRelation, Where: where, Message: "a table of the kernel is the kernel's own, and some of them (the Organizations) are not behind the wall: a module's query reads its own tables, and asks the kernel through its API for the rest"})
	}
	if own := ownSchema(dir); own != "." && n.Schemaname != "" && n.Schemaname != "kernel" && n.Schemaname != own && !isCatalogue(n) {
		out = append(out, Finding{Rule: RuleQueryRelation, Where: where, Message: "the table " + n.Schemaname + "." + n.Relname + " is not of the schema " + own + " this module owns: a module's query reads and writes its own tables only, and asks another module through its API"})
	}
	if isCatalogue(n) || strings.HasPrefix(n.Relname, "pg_") {
		out = append(out, Finding{Rule: RuleQueryRelation, Where: where, Message: "the catalogue and the information schema are the server's own: an application query reads its own tables"})
	}
	return out
}

// ownSchema is the schema a module's queries may name: the module's own, whose name is the name of the directory that holds its
// queries directory (modules/notes/queries owns the schema notes). A queries directory at the root of a tree is no module's (the
// fixtures of this tool) and is held to nothing here.
func ownSchema(dir string) string { return path.Base(path.Dir(dir)) }

// isCatalogue says a relation is the server's catalogue or information schema (refused for a module by its own finding).
func isCatalogue(n *pg.RangeVar) bool {
	s := n.Schemaname
	return s == "pg_catalog" || s == "information_schema" || s == "pg_toast"
}

// isJobTable says a relation is one of the tables of the job queue.
func isJobTable(name string) bool { return name == "jobs" || strings.HasPrefix(name, "job_") }

// jobTableProblems refuses a query outside the jobs part that names a table of the job queue: every claim, lease and retry goes
// through one place that keeps the order fair, and work is asked for by enqueuing a job. (A module's query is refused the
// whole kernel schema already.)
func jobTableProblems(where, dir, kind string, n *pg.RangeVar) []Finding {
	if kind == "application" || n.Schemaname != "kernel" || !isJobTable(n.Relname) || strings.HasPrefix(dir, "kernel/jobs/") {
		return nil
	}
	return []Finding{{Rule: RuleQueryRelation, Where: where, Message: "the tables of the job queue belong to the jobs part (kernel/jobs): nothing else reads or writes them, so that every claim, lease and retry goes through one place that keeps the order fair; enqueue a job to have work done"}}
}

// tableProblems holds a directory that has an allow-list of tables to it: every relation a statement names must be on the list,
// the table a statement changes must allow that kind of change, and every other one must allow reading. The names a WITH
// clause makes are not tables.
func tableProblems(where string, stmt *pg.Node, d QueryDir) []Finding {
	var out []Finding
	ctes := map[string]bool{}
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		if c, ok := m.(*pg.CommonTableExpr); ok {
			ctes[c.Ctename] = true
		}
	})
	target, op := changedRelation(stmt)
	allowed := func(rel *pg.RangeVar, want string) {
		name := rel.Schemaname + "." + rel.Relname
		if rel.Schemaname == "" && ctes[rel.Relname] {
			return
		}
		for _, t := range d.Tables {
			if t.Table != name {
				continue
			}
			if !slices.Contains(t.Ops, want) {
				out = append(out, Finding{Rule: RuleQueryRelation, Where: where, Message: fmt.Sprintf("%s may not be the subject of a %s here: the list of tables of %s allows %s", name, want, d.Dir, strings.Join(t.Ops, ", "))})
			}
			return
		}
		out = append(out, Finding{Rule: RuleQueryRelation, Where: where, Message: fmt.Sprintf("%s is not on the list of tables of %s: this part of the kernel may use only the tables it is given", name, d.Dir)})
	}
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		if rel, ok := m.(*pg.RangeVar); ok {
			if rel == target {
				allowed(rel, op)
			} else {
				allowed(rel, "select")
			}
		}
	})
	return out
}

// soleWriters are the tables of the kernel that one directory of queries alone writes, each with that directory and the queries
// of it that may write it: the values the operator gives an Organization for the settings of a module are written only by the
// tenancy part's two acts, SetModuleSetting and ClearModuleSetting, which run with the entry of the installation's trail in the
// same transaction. The database refuses an unrecorded change of the table only in a transaction marked as housekeeping; on the
// other doors this rule, with the test that the statements are run only by those acts (kernel/tenancy/internal/core,
// TestOnlyTheOperatorsActsRunTheStatementsThatWriteSettings), is what holds it. The queries are named here, not found: a third
// query of the directory that writes the table is another writer no act records, and fails this rule until the owner adds it.
func soleWriters() map[string]soleWriter {
	return map[string]soleWriter{"kernel.module_settings": {dir: "kernel/tenancy/queries", queries: []string{"SetModuleSetting", "ClearModuleSetting"}}}
}

// soleWriter is the directory of queries that writes a table, and the names of its queries that may.
type soleWriter struct {
	dir     string
	queries []string
}

// soleWriterProblems refuses an INSERT, UPDATE, DELETE or MERGE of a table of soleWriters, anywhere in the statement (a WITH
// clause too), from any directory but its writer's or from a query of its writer's that is not one of the named. A table named
// without its schema is taken as the kernel's, as the search path of the kernel's logins would take it. name is the name of the
// query, empty when the file's statements and names do not match (a finding of its own).
func soleWriterProblems(where, dir, name string, stmt *pg.Node) []Finding {
	var out []Finding
	check := func(target *pg.RangeVar, op string) {
		if target == nil || (target.Schemaname != "" && target.Schemaname != "kernel") {
			return
		}
		table := "kernel." + target.Relname
		writer, ok := soleWriters()[table]
		switch {
		case !ok:
		case dir != writer.dir:
			out = append(out, Finding{Rule: RuleQueryRelation, Where: where, Message: fmt.Sprintf("%s may not be the subject of a %s here: only %s writes it, in the acts that record each change in the same transaction", table, op, writer.dir)})
		case name != "" && !slices.Contains(writer.queries, name):
			out = append(out, Finding{Rule: RuleQueryRelation, Where: where, Message: fmt.Sprintf("%s may not be the subject of a %s in %s: only the queries %s write it, in the acts that record each change in the same transaction", table, op, name, strings.Join(writer.queries, " and "))})
		}
	}
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		switch n := m.(type) {
		case *pg.InsertStmt:
			check(n.Relation, "insert")
		case *pg.UpdateStmt:
			check(n.Relation, "update")
		case *pg.DeleteStmt:
			check(n.Relation, "delete")
		case *pg.MergeStmt:
			check(n.Relation, "merge")
		}
	})
	return out
}

// changedRelation is the table an INSERT, UPDATE or DELETE changes, and which of the three it is; a SELECT changes none.
func changedRelation(stmt *pg.Node) (*pg.RangeVar, string) {
	switch n := stmt.Node.(type) {
	case *pg.Node_InsertStmt:
		return n.InsertStmt.Relation, "insert"
	case *pg.Node_UpdateStmt:
		return n.UpdateStmt.Relation, "update"
	case *pg.Node_DeleteStmt:
		return n.DeleteStmt.Relation, "delete"
	}
	return nil, "select"
}
