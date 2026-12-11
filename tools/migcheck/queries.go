package migcheck

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"
	"gopkg.in/yaml.v3"

	pgquery "github.com/wasilibs/go-pgquery"
)

// forbiddenCalls are functions no query calls, in any directory: they change the session, read or write files, run
// programs or move large objects. set_config has its own list of directories (Rules.QuerySetConfigDirs).
func forbiddenCalls() map[string]bool {
	out := map[string]bool{}
	for _, f := range []string{"pg_read_file", "pg_read_binary_file", "pg_ls_dir", "pg_stat_file", "lo_import", "lo_export", "lo_create", "lo_unlink",
		"pg_terminate_backend", "pg_cancel_backend", "pg_reload_conf", "pg_rotate_logfile", "pg_switch_wal", "pg_create_restore_point",
		"dblink", "dblink_exec", "dblink_connect", "pg_logical_emit_message", "pg_promote"} {
		out[f] = true
	}
	return out
}

// CheckQueries reads the query files of every sqlc entry of the repository at root. Each query is one statement, and
// the statement is a SELECT, INSERT, UPDATE or DELETE and nothing else: no SET, DO, CALL, VACUUM, TRUNCATE, COPY or DDL,
// and no call that changes the session or reaches outside the database.
func CheckQueries(root string, rules Rules) ([]Finding, error) {
	text, err := os.ReadFile(filepath.Clean(filepath.Join(root, "sqlc.yaml")))
	if err != nil {
		return nil, err
	}
	var cfg struct {
		SQL []struct {
			Queries string `yaml:"queries"`
		} `yaml:"sql"`
	}
	if err := yaml.Unmarshal(text, &cfg); err != nil {
		return nil, fmt.Errorf("sqlc.yaml: %w", err)
	}
	var out []Finding
	for _, e := range cfg.SQL {
		found, err := checkQueryDir(root, path.Clean(e.Queries), rules)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

func checkQueryDir(root, dir string, rules Rules) ([]Finding, error) {
	files, err := fs.ReadDir(os.DirFS(root), dir)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".sql") {
			continue
		}
		body, err := fs.ReadFile(os.DirFS(root), dir+"/"+f.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, checkQueryFile(dir+"/"+f.Name(), dir, string(body), rules)...)
	}
	return out, nil
}

func checkQueryFile(where, dir, body string, rules Rules) []Finding {
	tree, err := pgquery.Parse(body)
	if err != nil {
		return []Finding{{Rule: RuleQueryShape, Where: where, Message: fmt.Sprintf("this is not PostgreSQL (%v)", err)}}
	}
	var out []Finding
	named := len(regexp.MustCompile(`(?m)^-- name: `).FindAllString(body, -1))
	if named != len(tree.Stmts) {
		out = append(out, Finding{Rule: RuleQueryShape, Where: where, Message: fmt.Sprintf("%d statements but %d queries named: each query is one statement under its own -- name: line", len(tree.Stmts), named)})
	}
	setConfigOK := false
	for _, d := range rules.QuerySetConfigDirs {
		setConfigOK = setConfigOK || d.Dir == dir
	}
	for _, raw := range tree.Stmts {
		switch raw.Stmt.Node.(type) {
		case *pg.Node_SelectStmt, *pg.Node_InsertStmt, *pg.Node_UpdateStmt, *pg.Node_DeleteStmt:
		default:
			out = append(out, Finding{Rule: RuleQueryKind, Where: where, Message: kindName(raw.Stmt) + " is not a query: a query is a SELECT, INSERT, UPDATE or DELETE"})
			continue
		}
		walk(raw.Stmt.ProtoReflect(), func(call *pg.FuncCall) {
			name := call.Funcname[len(call.Funcname)-1].GetString_().GetSval()
			switch {
			case name == "set_config" && !setConfigOK:
				out = append(out, Finding{Rule: RuleQueryCall, Where: where, Message: "set_config changes the session: only the tenancy part binds the Organization, from a directory listed in quality/rules.json"})
			case forbiddenCalls()[name]:
				out = append(out, Finding{Rule: RuleQueryCall, Where: where, Message: name + " reaches outside the database or changes the server"})
			}
		})
	}
	return out
}

// walk calls fn for every function call anywhere inside a message of the parse tree.
func walk(m protoreflect.Message, fn func(*pg.FuncCall)) {
	if call, ok := m.Interface().(*pg.FuncCall); ok && len(call.Funcname) > 0 {
		fn(call)
	}
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsList() && fd.Message() != nil:
			for i := range v.List().Len() {
				walk(v.List().Get(i).Message(), fn)
			}
		case fd.Message() != nil && !fd.IsMap():
			walk(v.Message(), fn)
		}
		return true
	})
}
