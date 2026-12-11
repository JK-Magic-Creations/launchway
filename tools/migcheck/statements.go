package migcheck

import (
	"fmt"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	pgquery "github.com/wasilibs/go-pgquery"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// forbiddenTypes are the column types the conventions replace with another, and what to use instead.
var forbiddenTypes = map[string]string{
	"timestamp": "timestamptz", "time": "timestamptz", "timetz": "timestamptz", "json": "jsonb", "money": "numeric or bigint",
	"serial": "uuid with an id made in Go", "bigserial": "uuid with an id made in Go", "smallserial": "uuid with an id made in Go",
	"serial2": "uuid with an id made in Go", "serial4": "uuid with an id made in Go", "serial8": "uuid with an id made in Go",
	"varchar": "text with a CHECK on its length", "bpchar": "text with a CHECK on its length", "char": "text with a CHECK on its length",
}

// stableDefaults are the functions a column default may call on a table that has rows: they do not change per row, so
// adding the column does not rewrite the table.
var stableDefaults = map[string]bool{"now": true, "current_timestamp": true, "transaction_timestamp": true, "statement_timestamp": true}

// state is what the statements of the earlier migrations left: the tables that exist, and the NOT NULL proofs.
type state struct {
	tables    map[string]bool // schema.table, made by an earlier migration file
	proofs    map[string]string
	validated map[string]bool // schema.table.column has a validated CHECK (column IS NOT NULL)
}

func newState() *state {
	return &state{tables: map[string]bool{}, proofs: map[string]string{}, validated: map[string]bool{}}
}

// fileCheck is one migration file as the rules read it.
type fileCheck struct {
	m        data.Migration
	where    string
	sql      string
	st       *state
	fresh    map[string]bool // tables this file creates: empty, so anything done to them is cheap
	contract bool
	out      []Finding
}

// CheckStatements reads every migration in order with the PostgreSQL parser and returns what it refuses.
func CheckStatements(files []data.Migration) []Finding {
	st := newState()
	var out []Finding
	for _, m := range files {
		fc := &fileCheck{m: m, where: m.Source + "/" + m.File(), sql: m.SQL, st: st, fresh: map[string]bool{},
			contract: strings.HasPrefix(m.Name, "contract_")}
		out = append(out, fc.run()...)
		for t := range fc.fresh {
			st.tables[t] = true
		}
	}
	return out
}

func (fc *fileCheck) add(rule string, stmt *pg.RawStmt, format string, args ...any) {
	where := fc.where
	if stmt != nil {
		where = fmt.Sprintf("%s:%d", fc.where, lineOf(fc.sql, int(stmt.StmtLocation)))
	}
	fc.out = append(fc.out, Finding{Rule: rule, Where: where, Message: fmt.Sprintf(format, args...)})
}

// lineOf is the line, from 1, of the first word of the statement that starts at offset.
func lineOf(sql string, offset int) int {
	offset = min(max(offset, 0), len(sql))
	for offset < len(sql) && strings.ContainsRune(" \t\r\n", rune(sql[offset])) {
		offset++
	}
	return 1 + strings.Count(sql[:offset], "\n")
}

func (fc *fileCheck) run() []Finding {
	tree, err := pgquery.Parse(fc.sql)
	if err != nil {
		fc.add(RuleInvalidSQL, nil, "this is not PostgreSQL (%v): migrations are written for PostgreSQL and nothing else", err)
		return fc.out
	}
	if !fc.m.Transactional {
		fc.checkNoTxShape(tree)
	}
	for _, raw := range tree.Stmts {
		fc.statement(raw)
	}
	return fc.out
}

// checkNoTxShape holds a file that runs outside a transaction to one statement: a concurrent index build that is
// safe to run again.
func (fc *fileCheck) checkNoTxShape(tree *pg.ParseResult) {
	if len(tree.Stmts) != 1 {
		fc.add(RuleNoTxShape, nil, "a .notx.sql file holds exactly one statement (it has %d): outside a transaction a failure half way cannot be undone", len(tree.Stmts))
		return
	}
	raw := tree.Stmts[0]
	switch s := raw.Stmt; {
	case s.GetIndexStmt() != nil:
		if !s.GetIndexStmt().IfNotExists {
			fc.add(RuleNoTxShape, raw, "an index built CONCURRENTLY outside a transaction needs IF NOT EXISTS, so that running the file again after a crash is safe")
		}
	case s.GetDropStmt() != nil && s.GetDropStmt().Concurrent, s.GetReindexStmt() != nil:
	default:
		fc.add(RuleNoTxShape, raw, "a .notx.sql file is only for CREATE INDEX CONCURRENTLY, DROP INDEX CONCURRENTLY and REINDEX CONCURRENTLY")
	}
}

func (fc *fileCheck) statement(raw *pg.RawStmt) {
	n := raw.Stmt
	switch {
	case n.GetCreateStmt() != nil:
		fc.create(raw, n.GetCreateStmt())
	case n.GetAlterTableStmt() != nil:
		fc.alterTable(raw, n.GetAlterTableStmt())
	case n.GetIndexStmt() != nil:
		fc.index(raw, n.GetIndexStmt())
	case n.GetDropStmt() != nil:
		fc.drop(raw, n.GetDropStmt())
	case n.GetRenameStmt() != nil:
		fc.rename(raw, n.GetRenameStmt())
	default:
		fc.other(raw)
	}
}

// other reads the statements that are refused by their kind alone, or only on a table that has rows.
func (fc *fileCheck) other(raw *pg.RawStmt) {
	n := raw.Stmt
	switch {
	case n.GetVariableSetStmt() != nil:
		fc.setting(raw, n.GetVariableSetStmt())
	case n.GetUpdateStmt() != nil:
		fc.bulk(raw, n.GetUpdateStmt().Relation, "an UPDATE")
	case n.GetDeleteStmt() != nil:
		fc.bulk(raw, n.GetDeleteStmt().Relation, "a DELETE")
	case n.GetInsertStmt() != nil:
		ins := n.GetInsertStmt()
		if sel := ins.SelectStmt.GetSelectStmt(); sel != nil && len(sel.ValuesLists) == 0 {
			fc.bulk(raw, ins.Relation, "an INSERT of selected rows")
		}
	case n.GetTruncateStmt() != nil, n.GetLockStmt() != nil, n.GetVacuumStmt() != nil, n.GetClusterStmt() != nil:
		fc.add(RuleHeavyStatement, raw, "this statement locks or rewrites whole tables: leave it to an operator, not a migration")
	case n.GetReindexStmt() != nil:
		if !reindexConcurrently(n.GetReindexStmt()) {
			fc.add(RuleHeavyStatement, raw, "a REINDEX without CONCURRENTLY blocks writes: use REINDEX ... CONCURRENTLY in a .notx.sql file")
		}
	case n.GetTransactionStmt() != nil:
		fc.add(RuleTransactionControl, raw, "the runner begins and commits each migration: a transaction statement inside one breaks its all-or-nothing")
	case n.GetDoStmt() != nil:
		fc.add(RuleOpaqueStatement, raw, "a DO block cannot be checked: write the statements out, or put the logic in a function the migration creates")
	}
}

func reindexConcurrently(r *pg.ReindexStmt) bool {
	for _, p := range r.Params {
		if p.GetDefElem() != nil && p.GetDefElem().Defname == "concurrently" {
			return true
		}
	}
	return false
}

// table returns the key of a relation, "schema.table", and complains when the schema is left out.
func (fc *fileCheck) table(raw *pg.RawStmt, r *pg.RangeVar) string {
	if r == nil {
		return ""
	}
	if r.Schemaname == "" {
		fc.add(RuleSchemaQualified, raw, "the table %s has no schema: name it schema.table, because the search path is not part of a migration", r.Relname)
	}
	return r.Schemaname + "." + r.Relname
}

// existing says whether a table has rows to protect: an earlier migration made it, and this file did not.
func (fc *fileCheck) existing(key string) bool { return fc.st.tables[key] && !fc.fresh[key] }

func (fc *fileCheck) create(raw *pg.RawStmt, s *pg.CreateStmt) {
	key := fc.table(raw, s.Relation)
	fc.fresh[key] = true
	for _, elt := range s.TableElts {
		if def := elt.GetColumnDef(); def != nil {
			fc.columnType(raw, def)
		}
	}
}

// columnType refuses a column of a type the conventions replace with another.
func (fc *fileCheck) columnType(raw *pg.RawStmt, def *pg.ColumnDef) {
	if def.TypeName == nil || len(def.TypeName.Names) == 0 {
		return
	}
	last := def.TypeName.Names[len(def.TypeName.Names)-1].GetString_().GetSval()
	if use, bad := forbiddenTypes[last]; bad {
		fc.add(RuleForbiddenType, raw, "column %s is %s: use %s", def.Colname, last, use)
	}
}

func (fc *fileCheck) setting(raw *pg.RawStmt, s *pg.VariableSetStmt) {
	switch s.Name {
	case "lock_timeout", "idle_in_transaction_session_timeout", "search_path", "role", "session_authorization":
		fc.add(RuleSessionSetting, raw, "a migration does not change %s: the runner sets the lock timeout and the search path, and runs as the owner login", s.Name)
	}
}

func (fc *fileCheck) bulk(raw *pg.RawStmt, r *pg.RangeVar, what string) {
	key := fc.table(raw, r)
	if fc.existing(key) {
		fc.add(RuleBulkDML, raw, "%s on %s, which has rows, is one statement over every row: change rows in batches from a job, not in a migration", what, key)
	}
}

func (fc *fileCheck) index(raw *pg.RawStmt, s *pg.IndexStmt) {
	key := fc.table(raw, s.Relation)
	if s.Concurrent && fc.m.Transactional {
		fc.add(RuleConcurrentlyNoTx, raw, "CONCURRENTLY cannot run inside the transaction of a migration: put this statement alone in a NNNN_name.notx.sql file")
	}
	if fc.existing(key) && !s.Concurrent {
		fc.add(RuleIndexConcurrently, raw, "an index built on %s, which has rows, blocks its writes: build it CONCURRENTLY in a .notx.sql file", key)
	}
}

func (fc *fileCheck) drop(raw *pg.RawStmt, s *pg.DropStmt) {
	if !fc.contract {
		fc.add(RuleDrop, raw, "a DROP breaks the older build that is still running during a rollout: add the new thing first, and drop the old one in a later file named NNNN_contract_name.sql, after no build uses it")
		return
	}
	if s.RemoveType == pg.ObjectType_OBJECT_INDEX && !s.Concurrent {
		fc.add(RuleIndexConcurrently, raw, "dropping an index blocks writes while it waits for its lock: use DROP INDEX CONCURRENTLY in a .notx.sql file")
	}
}

func (fc *fileCheck) rename(raw *pg.RawStmt, s *pg.RenameStmt) {
	if fc.contract {
		return
	}
	if s.Relation != nil && fc.fresh[s.Relation.Schemaname+"."+s.Relation.Relname] {
		return
	}
	fc.add(RuleRename, raw, "a rename breaks the older build that is still running during a rollout: add the new name first, copy, and drop the old one in a later NNNN_contract_name.sql")
}

func (fc *fileCheck) alterTable(raw *pg.RawStmt, s *pg.AlterTableStmt) {
	key := fc.table(raw, s.Relation)
	for _, c := range s.Cmds {
		cmd := c.GetAlterTableCmd()
		if cmd == nil {
			continue
		}
		if cmd.Subtype == pg.AlterTableType_AT_AddColumn {
			if def := cmd.Def.GetColumnDef(); def != nil {
				fc.columnType(raw, def)
			}
		}
		fc.alterCommand(raw, key, cmd)
	}
}

func (fc *fileCheck) alterCommand(raw *pg.RawStmt, key string, cmd *pg.AlterTableCmd) {
	// A table this file made is empty: nothing below can block or rewrite anything.
	switch cmd.Subtype {
	case pg.AlterTableType_AT_ValidateConstraint:
		fc.validate(key, cmd.Name)
		return
	case pg.AlterTableType_AT_AddConstraint:
		fc.addConstraint(raw, key, cmd.Def.GetConstraint())
		return
	}
	if !fc.existing(key) {
		return
	}
	switch cmd.Subtype {
	case pg.AlterTableType_AT_AddColumn:
		fc.addColumn(raw, key, cmd.Def.GetColumnDef())
	case pg.AlterTableType_AT_SetNotNull:
		if !fc.st.validated[key+"."+cmd.Name] {
			fc.add(RuleSetNotNull, raw, "SET NOT NULL on %s.%s scans the table under a lock: first ADD CONSTRAINT ... CHECK (%s IS NOT NULL) NOT VALID, then VALIDATE CONSTRAINT in a later file, then SET NOT NULL", key, cmd.Name, cmd.Name)
		}
	case pg.AlterTableType_AT_AlterColumnType:
		fc.add(RuleAlterType, raw, "changing the type of %s.%s rewrites the table under a lock: add a new column, fill it in batches, switch, and drop the old one in a contract file", key, cmd.Name)
	case pg.AlterTableType_AT_DropColumn, pg.AlterTableType_AT_DropConstraint:
		if !fc.contract {
			fc.add(RuleDrop, raw, "a DROP breaks the older build that is still running during a rollout: drop it in a later file named NNNN_contract_name.sql, after no build uses it")
		}
	case pg.AlterTableType_AT_SetLogged, pg.AlterTableType_AT_SetUnLogged, pg.AlterTableType_AT_SetTableSpace:
		fc.add(RuleHeavyStatement, raw, "this rewrites the whole table: leave it to an operator, not a migration")
	}
}

// addColumn reads a column added to a table that has rows.
func (fc *fileCheck) addColumn(raw *pg.RawStmt, key string, def *pg.ColumnDef) {
	if def == nil {
		return
	}
	notNull, hasDefault := def.IsNotNull, false
	for _, c := range def.Constraints {
		con := c.GetConstraint()
		switch con.Contype {
		case pg.ConstrType_CONSTR_NOTNULL:
			notNull = true
		case pg.ConstrType_CONSTR_DEFAULT:
			hasDefault = true
			if call := volatileCall(con.RawExpr); call != "" {
				fc.add(RuleVolatileDefault, raw, "the default of %s.%s calls %s, which is worked out for every row: the table is rewritten under a lock; use a constant, and fill the rows in batches", key, def.Colname, call)
			}
		case pg.ConstrType_CONSTR_CHECK, pg.ConstrType_CONSTR_FOREIGN, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_PRIMARY:
			fc.add(RuleConstraintNotValid, raw, "a constraint written with the column scans the table under a lock: add the column, then add the constraint separately (NOT VALID, then VALIDATE)")
		}
	}
	if notNull && !hasDefault {
		fc.add(RuleAddColumnNotNull, raw, "%s.%s is added NOT NULL with no default, which fails when the table has rows: add it as nullable, fill it, then prove it NOT NULL with a validated CHECK", key, def.Colname)
	}
}

// volatileCall returns the name of a function an expression calls that is not one of the stable ones, or "".
func volatileCall(e *pg.Node) string {
	if e == nil {
		return ""
	}
	if call := e.GetFuncCall(); call != nil {
		parts := make([]string, 0, len(call.Funcname))
		for _, p := range call.Funcname {
			parts = append(parts, p.GetString_().GetSval())
		}
		name := parts[len(parts)-1]
		if !stableDefaults[name] {
			return name
		}
		return ""
	}
	if tc := e.GetTypeCast(); tc != nil {
		return volatileCall(tc.Arg)
	}
	return ""
}

func (fc *fileCheck) addConstraint(raw *pg.RawStmt, key string, con *pg.Constraint) {
	if con == nil {
		return
	}
	switch con.Contype {
	case pg.ConstrType_CONSTR_CHECK, pg.ConstrType_CONSTR_FOREIGN:
		if col := notNullColumn(con); con.SkipValidation && col != "" {
			fc.st.proofs[key+"."+con.Conname] = col
		}
		if fc.existing(key) && !con.SkipValidation {
			fc.add(RuleConstraintNotValid, raw, "a constraint added to %s, which has rows, is checked against every row under a lock: add it NOT VALID, then VALIDATE CONSTRAINT in a later file", key)
		}
	case pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_PRIMARY:
		if fc.existing(key) && con.Indexname == "" {
			fc.add(RuleUniqueUsingIndex, raw, "a unique or primary key constraint added to %s builds its index under a lock: build a unique index CONCURRENTLY first, then ADD CONSTRAINT ... USING INDEX", key)
		}
	}
}

// notNullColumn returns the column of a constraint that is CHECK (column IS NOT NULL), or "".
func notNullColumn(con *pg.Constraint) string {
	if con.Contype != pg.ConstrType_CONSTR_CHECK {
		return ""
	}
	test := con.RawExpr.GetNullTest()
	if test == nil || test.Nulltesttype != pg.NullTestType_IS_NOT_NULL {
		return ""
	}
	ref := test.Arg.GetColumnRef()
	if ref == nil || len(ref.Fields) != 1 {
		return ""
	}
	return ref.Fields[0].GetString_().GetSval()
}

// validate records that a constraint that was added NOT VALID has now been checked against every row.
func (fc *fileCheck) validate(key, name string) {
	if col, ok := fc.st.proofs[key+"."+name]; ok {
		fc.st.validated[key+"."+col] = true
	}
}
