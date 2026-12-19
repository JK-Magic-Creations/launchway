package migcheck

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// columnTypes are the only types a column may have, by the name the parser gives them, and what to use for the common
// wrong choices. A type outside the list is refused: a domain or an enum cannot be made at all (a status is a text
// column with a CHECK), and an extension's type has no extension to come from.
func columnTypes() map[string]bool {
	out := map[string]bool{}
	for _, t := range []string{"uuid", "text", "bool", "int2", "int4", "int8", "numeric", "float4", "float8", "date", "timestamptz", "jsonb", "bytea", "interval"} {
		out[t] = true
	}
	return out
}

// typeAdvice says what to use in place of a type people reach for.
func typeAdvice(name string) string {
	switch name {
	case "timestamp", "time", "timetz":
		return "timestamptz (an instant, named *_at) or date (a day, named *_on)"
	case "json":
		return "jsonb"
	case "money":
		return "numeric, or bigint of the smallest unit"
	case "serial", "bigserial", "smallserial", "serial2", "serial4", "serial8":
		return "uuid, with the id made in Go (UUIDv7)"
	case "varchar", "bpchar", "char":
		return "text, with a CHECK on its length"
	}
	return "one of uuid, text, bool, int2, int4, int8, numeric, float4, float8, date, timestamptz, jsonb, bytea, interval"
}

// stableDefaults are the functions a column default may call: they do not change per row.
func stableDefaults() map[string]bool {
	return map[string]bool{"now": true, "transaction_timestamp": true}
}

// state is what the statements of the earlier migrations of a source left: the tables that exist, and the NOT NULL
// proofs.
type state struct {
	tables    map[string]bool // schema.table, made by an earlier migration file
	proofs    map[string]string
	validated map[string]bool // schema.table.column has a validated CHECK (column IS NOT NULL)
	// partitioned holds the partitioned tables of the source: a partition may be made, in this file or a later one, only
	// of one of them.
	partitioned map[string]bool
	// lastAdded are the columns the file before added: a .notx file holds one statement, so its unique index may count on them.
	lastAdded map[string]colInfo
	// functions are the functions, as schema.name, an earlier file made.
	functions map[string]bool
	// triggers are the names of the triggers an earlier file made.
	triggers map[string]bool
	// shape is what the rules for older tables read of the tables: keys, column types, length bounds and partitions.
	shape shapes
	// owed are the constraints a widening added NOT VALID that no later file has validated yet, schema.table.name to the file.
	owed map[string]string
}

func newState() *state {
	return &state{tables: map[string]bool{}, proofs: map[string]string{}, validated: map[string]bool{}, partitioned: map[string]bool{}, lastAdded: map[string]colInfo{}, functions: map[string]bool{}, triggers: map[string]bool{}, shape: newShapes(), owed: map[string]string{}}
}

// fileCheck is one migration file as the rules read it.
type fileCheck struct {
	m           data.Migration
	where       string
	sql         string
	schema      string
	rules       Rules
	st          *state
	fresh       map[string]bool // tables this file creates: empty, so anything done to them is cheap
	partitioned map[string]bool // partitioned tables this file creates: the only parents a partition may have
	// attached are the partitions this file makes of a partitioned table an earlier file made: the older build writes them
	// through it, so they are judged as it is.
	attached map[string]bool
	contract bool
	// added are the columns, as schema.table.column, this file adds to tables an earlier file made.
	added map[string]colInfo
	// removes counts what a removing file removes or tightens.
	removes int
	// pending are the constraints, as schema.table.name, this file adds NOT VALID to a table an earlier file made: the file may not
	// validate them, because VALIDATE CONSTRAINT in the transaction that adds the constraint holds the table's lock through the scan.
	pending map[string]bool
	// widenDrop and widenAdd are the constraints, as schema.table.name, that a file drops and adds as one widening of a CHECK that
	// lists words (widen.go).
	widenDrop, widenAdd map[string]bool
	// functions are the functions this file makes or replaces.
	functions map[string]bool
	// triggers are the names of the triggers this file creates.
	triggers map[string]bool
	out      []Finding
}

// CheckStatements reads every migration in order with the PostgreSQL parser and returns what it refuses. A source owns
// one schema, named after it, and its statements touch no other.
func CheckStatements(files []data.Migration, rules Rules) []Finding {
	states := map[string]*state{}
	var out []Finding
	for _, m := range files {
		if states[m.Source] == nil {
			states[m.Source] = newState()
		}
		st := states[m.Source]
		fc := &fileCheck{m: m, where: m.Source + "/" + m.File(), sql: m.SQL, schema: m.Source, rules: rules, st: st,
			fresh: map[string]bool{}, partitioned: map[string]bool{}, attached: map[string]bool{}, pending: map[string]bool{}, widenDrop: map[string]bool{}, widenAdd: map[string]bool{}, added: map[string]colInfo{}, functions: map[string]bool{}, triggers: map[string]bool{}, contract: strings.HasPrefix(m.Name, "contract_")}
		out = append(out, fc.run()...)
		for t := range fc.fresh {
			st.tables[t] = true
		}
		maps.Copy(st.partitioned, fc.partitioned)
		st.lastAdded = fc.added
		maps.Copy(st.functions, fc.functions)
		maps.Copy(st.triggers, fc.triggers)
	}
	for _, st := range states {
		for name, file := range st.owed {
			out = append(out, Finding{Rule: RuleConstraintNotValid, Where: file, Message: name + " was added NOT VALID to widen a CHECK and no later file validates it: VALIDATE CONSTRAINT in a later file"})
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
	tree, err := pg.Parse(fc.sql)
	if err != nil {
		fc.add(RuleInvalidSQL, nil, "this is not PostgreSQL (%v): migrations are written for PostgreSQL and nothing else", err)
		return fc.out
	}
	fc.longNames()
	fc.widenings(tree)
	switch {
	case fc.m.Partitioned:
		fc.checkPartitionedShape(tree)
	case !fc.m.Transactional:
		fc.checkNoTxShape(tree)
	}
	for _, raw := range tree.Stmts {
		fc.statement(raw)
	}
	fc.foreignKeys(tree)
	fc.removingDone()
	return fc.out
}

// checkNoTxShape holds a file that runs outside a transaction to one statement: a concurrent index build that is safe
// to run again, or a concurrent drop of an index that may be gone.
func (fc *fileCheck) checkNoTxShape(tree *pg.ParseResult) {
	if len(tree.Stmts) != 1 {
		fc.add(RuleNoTxShape, nil, "a .notx.sql file holds exactly one statement (it has %d): outside a transaction a failure half way cannot be undone", len(tree.Stmts))
		return
	}
	raw := tree.Stmts[0]
	switch n := raw.Stmt.Node.(type) {
	case *pg.Node_IndexStmt:
		if !n.IndexStmt.IfNotExists {
			fc.add(RuleNoTxShape, raw, "an index built CONCURRENTLY outside a transaction needs IF NOT EXISTS, so that running the file again after a crash is safe")
		}
	case *pg.Node_DropStmt:
		if n.DropStmt.RemoveType != pg.ObjectType_OBJECT_INDEX {
			fc.add(RuleNoTxShape, raw, "a .notx.sql file is only for CREATE INDEX CONCURRENTLY and DROP INDEX CONCURRENTLY")
		}
	default:
		fc.add(RuleNoTxShape, raw, "a .notx.sql file is only for CREATE INDEX CONCURRENTLY and DROP INDEX CONCURRENTLY")
	}
}

// checkPartitionedShape holds a .partitioned.sql file to a table an earlier file made partitioned. The form of the file, one CREATE
// INDEX of plain columns in their default order, not unique, with no predicate, written without CONCURRENTLY, IF NOT EXISTS or
// ONLY, is data.Load's to refuse: the runner reads the same form, and no other reaches the check. The file is expanding or
// removing like any other, and the rules of its phase apply to the index: one an older build's insert cannot fail on belongs in
// an expanding file, any other is a tightening, in a removing one.
func (fc *fileCheck) checkPartitionedShape(tree *pg.ParseResult) {
	for _, raw := range tree.Stmts {
		r := raw.Stmt.GetIndexStmt().GetRelation()
		if key := r.GetSchemaname() + "." + r.GetRelname(); !fc.st.partitioned[key] {
			fc.add(RulePartitionedShape, raw, "%s is not a partitioned table an earlier file made: a .partitioned.sql file builds an index on such a table; a table that is not partitioned takes CREATE INDEX CONCURRENTLY in a .notx.sql file", key)
		}
	}
}

// kindName names a kind of statement in words, from the parser's own type name: CreateFunctionStmt is create-function.
func kindName(n *pg.Node) string {
	name := strings.TrimSuffix(strings.TrimPrefix(fmt.Sprintf("%T", n.Node), "*pg_query.Node_"), "Stmt")
	return strings.ToLower(regexp.MustCompile(`([a-z0-9])([A-Z])`).ReplaceAllString(name, "${1}-${2}"))
}

func (fc *fileCheck) statement(raw *pg.RawStmt) {
	fc.expressions(raw)
	switch n := raw.Stmt.Node.(type) {
	case *pg.Node_CreateStmt:
		fc.addsInRemoving(raw, "a new table")
		fc.create(raw, n.CreateStmt)
	case *pg.Node_AlterTableStmt:
		fc.alterTable(raw, n.AlterTableStmt)
	case *pg.Node_IndexStmt:
		fc.index(raw, n.IndexStmt)
	case *pg.Node_DropStmt:
		fc.drop(raw, n.DropStmt)
	case *pg.Node_RenameStmt:
		fc.rename(raw, n.RenameStmt)
	case *pg.Node_CommentStmt:
		fc.comment(raw, n.CommentStmt)
	case *pg.Node_SelectStmt:
		fc.wall(raw, n.SelectStmt)
	case *pg.Node_CreateFunctionStmt:
		fc.function(raw, n.CreateFunctionStmt)
	case *pg.Node_CreateTrigStmt:
		fc.trigger(raw, n.CreateTrigStmt)
	default:
		fc.refuse(raw)
	}
}

// expressions walks the whole statement, so every expression in it (CHECK, DEFAULT, generated column, index expression and
// predicate, partition bound) is read against the closed lists of functions and operators. The one SELECT of a migration
// (the wall) is read by its own check, and a function's body is text this check does not read (only the kernel may
// write one, and only as listed).
func (fc *fileCheck) expressions(raw *pg.RawStmt) {
	switch raw.Stmt.Node.(type) {
	case *pg.Node_SelectStmt, *pg.Node_CreateFunctionStmt:
		return
	}
	for _, text := range nameProblems(raw.Stmt) {
		fc.add(RuleIdentifier, raw, "%s", text)
	}
	for _, p := range expressionProblems(raw.Stmt, migrationFunctions(), [3]string{RuleUnlistedFunction, RuleUnlistedOperator, RuleUnlistedExpression}, true) {
		fc.add(p.rule, raw, "%s", p.text)
	}
}

// refuse is the answer to every kind of statement the check does not list.
func (fc *fileCheck) refuse(raw *pg.RawStmt) {
	kind := kindName(raw.Stmt)
	hint := "a migration holds only CREATE TABLE, ALTER TABLE, CREATE INDEX CONCURRENTLY, DROP INDEX CONCURRENTLY IF EXISTS, COMMENT and SELECT kernel.wall('schema.table')"
	switch kind {
	case "create-policy", "alter-policy", "drop-policy":
		hint = "a table gets its row-level security from SELECT kernel.wall('schema.table'), and from nothing else"
	case "grant", "grant-role":
		hint = "the runner grants the rights on a schema by one fixed rule after each migration"
	case "create-table-as", "create-seq", "insert", "update", "delete", "copy", "truncate":
		hint = "a migration changes the structure of the schema and moves no rows: fill rows from a job"
	case "variable-set", "variable-show":
		hint = "the runner sets what a session needs, and a migration changes no session setting"
	}
	fc.add(RuleNotAllowed, raw, "%s is not allowed in a migration: %s", kind, hint)
}

// own returns the key "schema.name" of a relation, complaining when the schema is left out or is not the source's own.
func (fc *fileCheck) own(raw *pg.RawStmt, r *pg.RangeVar) string {
	if r == nil {
		return ""
	}
	return fc.ownName(raw, r.Schemaname, r.Relname)
}

func (fc *fileCheck) ownName(raw *pg.RawStmt, schema, name string) string {
	switch {
	case schema == "":
		fc.add(RuleSchemaQualified, raw, "%s has no schema: name it %s.%s, because the search path is not part of a migration", name, fc.schema, name)
	case schema != fc.schema:
		fc.add(RuleOwnSchema, raw, "%s.%s is in the schema %s, but this source owns only the schema %s", schema, name, schema, fc.schema)
	}
	return schema + "." + name
}

// existing says whether a table has rows to protect: an earlier migration made it, and this file did not.
func (fc *fileCheck) existing(key string) bool { return fc.st.tables[key] && !fc.fresh[key] }

// known says whether the table exists, made by this file or an earlier one.
func (fc *fileCheck) known(key string) bool { return fc.st.tables[key] || fc.fresh[key] }

func (fc *fileCheck) create(raw *pg.RawStmt, s *pg.CreateStmt) {
	key := fc.own(raw, s.Relation)
	switch s.Relation.Relpersistence {
	case "u", "t":
		fc.add(RulePersistence, raw, "%s is UNLOGGED or TEMPORARY: such a table is lost in a crash or a restart and is not replicated; every table is a plain, logged table", key)
	}
	if s.IfNotExists {
		fc.add(RuleAlterAction, raw, "IF NOT EXISTS on a new table lets the check take a table that exists for a new one: name a table that does not exist yet")
	}
	fc.partition(raw, key, s)
	fc.storage(raw, key, s)
	if !fc.st.tables[key] {
		fc.fresh[key] = true
	}
	for _, elt := range s.TableElts {
		switch e := elt.Node.(type) {
		case *pg.Node_ColumnDef:
			fc.st.shape.column(key, e.ColumnDef)
			fc.columnDef(raw, e.ColumnDef, false)
		case *pg.Node_Constraint:
			fc.st.shape.constraint(key, e.Constraint, "")
			fc.constraint(raw, key, e.Constraint, true)
		case *pg.Node_TableLikeClause:
			fc.add(RulePartition, raw, "LIKE copies the shape of another table, with its defaults and constraints unchecked: write the columns out")
		}
	}
}

// queueStorage are the only storage options a table may carry, and only in the kernel's own migrations when the rules list
// "table-storage": how much room a page keeps for updates and when autovacuum runs, for the tables of the queue that are written
// all the time. Where the data lives (tablespace, access method) and every other option stay the operator's.
func queueStorage() []string {
	return []string{"fillfactor", "autovacuum_vacuum_scale_factor", "autovacuum_vacuum_threshold", "autovacuum_analyze_scale_factor", "autovacuum_analyze_threshold"}
}

// storage refuses what changes where or how a table is stored.
func (fc *fileCheck) storage(raw *pg.RawStmt, key string, s *pg.CreateStmt) {
	if s.Tablespacename != "" || s.AccessMethod != "" || (len(s.Options) > 0 && !fc.queueStorageOnly(key, s.Options)) {
		fc.add(RuleAlterAction, raw, "storage options, a tablespace or an access method on a table are an operator's choice, not a migration's")
	}
}

// queueStorageOnly says whether the options are the closed list, on a table of the kernel's own schema, in the kernel's own
// migrations, where the rules allow it.
func (fc *fileCheck) queueStorageOnly(key string, options []*pg.Node) bool {
	if fc.m.Source != data.KernelName || !fc.rules.kernelMay("table-storage") || !strings.HasPrefix(key, data.KernelName+".") {
		return false
	}
	for _, o := range options {
		if d := o.GetDefElem(); d == nil || !slices.Contains(queueStorage(), d.Defname) {
			return false
		}
	}
	return true
}

// partition reads a partitioned table and its partitions: a partition is made of a partitioned table of the same schema (in
// the same file or a later one, which is how a new period is added), so that each one is checked like a table, and no table
// inherits from another. Attaching and detaching are refused elsewhere.
func (fc *fileCheck) partition(raw *pg.RawStmt, key string, s *pg.CreateStmt) {
	if s.Partspec != nil {
		fc.partitioned[key] = true
	}
	switch {
	case s.Partbound != nil && len(s.InhRelations) == 1:
		parent := parentKey(s.InhRelations[0])
		if !fc.partitioned[parent] && !fc.st.partitioned[parent] {
			fc.add(RulePartition, raw, "a partition is made of a partitioned table of this source, and %s is not one", parent)
		}
		fc.st.shape.parentOf[key] = parent
		if fc.strict() && fc.protected(parent) {
			fc.attached[key] = true
			if len(s.TableElts) > 0 {
				fc.tightening(raw, "%s is a new partition of %s, which an older build writes through: it takes its columns and constraints from it, and adds none", key, parent)
			}
			if s.Partbound.IsDefault {
				fc.tightening(raw, "%s is a DEFAULT partition of %s, which an older build writes through: it takes the rows the older build's writes were refused for, and makes every later partition scan it under a lock", key, parent)
			}
		}
		if s.Partbound != nil {
			fc.own(raw, s.InhRelations[0].GetRangeVar())
		}
	case len(s.InhRelations) > 0:
		fc.add(RulePartition, raw, "INHERITS makes a table that reads rows of another: use declarative partitioning, with every partition made in the same file as its parent")
	}
}

func parentKey(n *pg.Node) string {
	if r := n.GetRangeVar(); r != nil {
		return r.Schemaname + "." + r.Relname
	}
	return ""
}

// columnDef checks the type and the default of a column. existing says the table has rows.
func (fc *fileCheck) columnDef(raw *pg.RawStmt, def *pg.ColumnDef, existing bool) {
	if def.TypeName == nil || len(def.TypeName.Names) == 0 {
		fc.add(RuleForbiddenType, raw, "column %s has no type the check can read", def.Colname)
		return
	}
	names := make([]string, 0, len(def.TypeName.Names))
	for _, n := range def.TypeName.Names {
		names = append(names, n.GetString_().GetSval())
	}
	last := names[len(names)-1]
	if len(names) > 2 || (len(names) == 2 && names[0] != "pg_catalog") || !columnTypes()[last] {
		fc.add(RuleForbiddenType, raw, "column %s is %s: use %s", def.Colname, strings.Join(names, "."), typeAdvice(last))
	}
	if def.RawDefault != nil {
		fc.defaultExpr(raw, def.Colname, def.RawDefault, existing)
	}
	for _, c := range def.Constraints {
		if con := c.GetConstraint(); con != nil {
			fc.columnConstraint(raw, def, con, existing)
		}
	}
}

// columnConstraint reads a constraint written with a column.
func (fc *fileCheck) columnConstraint(raw *pg.RawStmt, def *pg.ColumnDef, con *pg.Constraint, existing bool) {
	switch con.Contype {
	case pg.ConstrType_CONSTR_DEFAULT:
		fc.defaultExpr(raw, def.Colname, con.RawExpr, existing)
	case pg.ConstrType_CONSTR_NULL, pg.ConstrType_CONSTR_NOTNULL, pg.ConstrType_CONSTR_ATTR_DEFERRABLE, pg.ConstrType_CONSTR_ATTR_NOT_DEFERRABLE,
		pg.ConstrType_CONSTR_ATTR_DEFERRED, pg.ConstrType_CONSTR_ATTR_IMMEDIATE:
	case pg.ConstrType_CONSTR_CHECK, pg.ConstrType_CONSTR_FOREIGN, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_PRIMARY:
		if existing {
			fc.add(RuleConstraintNotValid, raw, "a constraint written with the column scans the table under a lock: add the column, then add the constraint separately (NOT VALID, then VALIDATE)")
		}
		if con.Contype == pg.ConstrType_CONSTR_FOREIGN && con.Pktable != nil {
			fc.own(raw, con.Pktable)
		}
	default:
		fc.add(RuleColumnDefault, raw, "column %s has a generated or identity definition: ids are uuid made in Go, and a column holds what is written to it", def.Colname)
	}
}

// defaultExpr allows a constant, a cast of a constant, a time function, and nothing else. On a table that has rows a
// function that is worked out per row is refused with its own reason.
func (fc *fileCheck) defaultExpr(raw *pg.RawStmt, col string, e *pg.Node, existing bool) {
	if call := volatileCall(e); call != "" {
		if existing {
			fc.add(RuleVolatileDefault, raw, "the default of %s calls %s, which is worked out for every row: the table is rewritten under a lock; use a constant, and fill the rows in batches", col, call)
		} else {
			fc.add(RuleColumnDefault, raw, "the default of %s calls %s: a default is a constant or now()", col, call)
		}
		return
	}
	if !plainDefault(e) {
		fc.add(RuleColumnDefault, raw, "the default of %s is more than a constant or now(): ids and other values are made in Go", col)
	}
}

// plainDefault says whether an expression is a constant, a cast of one, or a time function.
func plainDefault(e *pg.Node) bool {
	switch n := e.Node.(type) {
	case *pg.Node_AConst, *pg.Node_SqlvalueFunction:
		return true
	case *pg.Node_TypeCast:
		return plainDefault(n.TypeCast.Arg)
	case *pg.Node_FuncCall:
		return volatileCall(e) == ""
	}
	return false
}

// volatileCall returns the name of a function an expression calls that is not one of the stable ones, or "".
func volatileCall(e *pg.Node) string {
	switch n := e.GetNode().(type) {
	case *pg.Node_FuncCall:
		parts := make([]string, 0, len(n.FuncCall.Funcname))
		for _, p := range n.FuncCall.Funcname {
			parts = append(parts, p.GetString_().GetSval())
		}
		name := parts[len(parts)-1]
		if !stableDefaults()[name] {
			return name
		}
	case *pg.Node_TypeCast:
		return volatileCall(n.TypeCast.Arg)
	}
	return ""
}

// constraint reads a table constraint: references stay in the schema, and on a table that has rows each kind is added
// the online way. fresh says the table was made by this file.
func (fc *fileCheck) constraint(raw *pg.RawStmt, key string, con *pg.Constraint, fresh bool) {
	switch con.Contype {
	case pg.ConstrType_CONSTR_FOREIGN:
		if con.Pktable != nil {
			fc.own(raw, con.Pktable)
		}
		fc.notValid(raw, key, con, fresh)
	case pg.ConstrType_CONSTR_CHECK:
		if col := notNullColumn(con); con.SkipValidation && col != "" {
			fc.st.proofs[key+"."+con.Conname] = col
		}
		fc.notValid(raw, key, con, fresh)
	case pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_PRIMARY:
		if !fresh && con.Indexname == "" {
			fc.add(RuleUniqueUsingIndex, raw, "a unique or primary key constraint added to %s builds its index under a lock: build a unique index CONCURRENTLY first, then ADD CONSTRAINT ... USING INDEX", key)
		}
	case pg.ConstrType_CONSTR_EXCLUSION:
		fc.add(RuleAlterAction, raw, "an exclusion constraint builds an index of a kind the check does not read: use a unique index")
	case pg.ConstrType_CONSTR_ATTR_DEFERRABLE, pg.ConstrType_CONSTR_ATTR_NOT_DEFERRABLE, pg.ConstrType_CONSTR_ATTR_DEFERRED, pg.ConstrType_CONSTR_ATTR_IMMEDIATE:
	default:
		fc.add(RuleAlterAction, raw, "this kind of constraint is not one a migration adds")
	}
}

func (fc *fileCheck) notValid(raw *pg.RawStmt, key string, con *pg.Constraint, fresh bool) {
	if !fresh && fc.existing(key) && !con.SkipValidation {
		fc.add(RuleConstraintNotValid, raw, "a constraint added to %s, which has rows, is checked against every row under a lock: add it NOT VALID, then VALIDATE CONSTRAINT in a later file", key)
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

func (fc *fileCheck) alterTable(raw *pg.RawStmt, s *pg.AlterTableStmt) {
	if s.Objtype != pg.ObjectType_OBJECT_TABLE {
		fc.add(RuleAlterAction, raw, "only ALTER TABLE is allowed: an index, a view, a sequence or a type is not changed by a migration")
		return
	}
	key := fc.own(raw, s.Relation)
	for _, c := range s.Cmds {
		if cmd := c.GetAlterTableCmd(); cmd != nil {
			fc.alterCommand(raw, key, cmd)
		}
	}
}

// alterCommand allows a closed set of actions. Every other action is refused, so a new kind of ALTER is refused too.
func (fc *fileCheck) alterCommand(raw *pg.RawStmt, key string, cmd *pg.AlterTableCmd) {
	fresh := fc.fresh[key]
	switch cmd.Subtype {
	case pg.AlterTableType_AT_ValidateConstraint:
		fc.validateConstraint(raw, key, cmd)
	case pg.AlterTableType_AT_AddConstraint:
		fc.addConstraint(raw, key, cmd.Def.GetConstraint(), fresh)
	case pg.AlterTableType_AT_AddColumn:
		fc.addsInRemoving(raw, "a new column")
		if cmd.MissingOk {
			fc.add(RuleAlterAction, raw, "IF NOT EXISTS on a new column lets the check take a column that exists for a new one: name a column that does not exist yet")
		}
		if def := cmd.Def.GetColumnDef(); def != nil && !cmd.MissingOk {
			fc.st.shape.column(key, def)
			fc.addedColumn(raw, key, def, fresh)
		}
		fc.addColumn(raw, key, cmd.Def.GetColumnDef(), !fresh && fc.existing(key))
	case pg.AlterTableType_AT_SetNotNull:
		fc.setNotNull(raw, key, cmd.Name, fresh)
	case pg.AlterTableType_AT_DropNotNull:
		fc.dropNotNull(raw, key, cmd.Name)
	case pg.AlterTableType_AT_ColumnDefault:
		fc.columnDefault(raw, key, cmd)
	case pg.AlterTableType_AT_AlterColumnType:
		fc.add(RuleAlterType, raw, "changing the type of %s.%s rewrites the table under a lock: add a new column, fill it in batches, switch, and drop the old one in a contract file", key, cmd.Name)
	case pg.AlterTableType_AT_DropColumn, pg.AlterTableType_AT_DropConstraint:
		fc.dropped(raw, key, cmd)
	default:
		fc.add(RuleAlterAction, raw, "this change to a table is not one a migration makes (row-level security comes from kernel.wall, partitions are made with their parent, owners, schemas, storage and triggers are not a migration's to change)")
	}
}

// validateConstraint judges VALIDATE CONSTRAINT: a removing file's, never in the file that adds the constraint NOT VALID, and it
// settles the debt of a widening.
func (fc *fileCheck) validateConstraint(raw *pg.RawStmt, key string, cmd *pg.AlterTableCmd) {
	fc.removal()
	if fc.pending[key+"."+cmd.Name] {
		fc.add(RuleConstraintNotValid, raw, "%s is validated in the file that adds it NOT VALID: the scan then runs under the lock the file holds on %s until it commits. VALIDATE CONSTRAINT in a later file", cmd.Name, key)
	}
	delete(fc.st.owed, key+"."+cmd.Name)
	fc.validate(key, cmd.Name)
}

// addConstraint judges ADD CONSTRAINT: the half of a widening is owed its validation, any other constraint that tightens a table the
// older build writes is judged by the rules for it.
func (fc *fileCheck) addConstraint(raw *pg.RawStmt, key string, con *pg.Constraint, fresh bool) {
	if con != nil && con.SkipValidation && !fresh {
		fc.pending[key+"."+con.Conname] = true
	}
	fc.st.shape.constraint(key, con, "")
	fc.constraint(raw, key, con, fresh)
	if name := key + "." + con.GetConname(); fc.widenAdd[name] {
		fc.st.owed[name] = fc.where
	} else {
		fc.tightens(raw, key, con, fresh, "")
	}
}

// dropped judges DROP COLUMN and DROP CONSTRAINT: a removing file's, except the drop that is half of a widening.
func (fc *fileCheck) dropped(raw *pg.RawStmt, key string, cmd *pg.AlterTableCmd) {
	fc.st.shape.dropped(key, cmd)
	if fc.removal() || cmd.Subtype == pg.AlterTableType_AT_DropConstraint && fc.widenDrop[key+"."+cmd.Name] {
		return
	}
	fc.add(RuleDrop, raw, "a DROP breaks the older build that is still running during a rollout: drop it in a later file named NNNN_contract_name.sql, after no build uses it")
}

// dropNotNull refuses taking NOT NULL away in an expanding file: an older build reads the column into a value that cannot be NULL.
func (fc *fileCheck) dropNotNull(raw *pg.RawStmt, key, col string) {
	if fc.strict() {
		fc.removalOf(raw, "taking away NOT NULL from "+key+"."+col+", which an older build reads into a value that cannot be NULL,")
	}
}

// setNotNull reads SET NOT NULL: a tightening on a table an older build writes, and only after a validated proof on one with rows.
func (fc *fileCheck) setNotNull(raw *pg.RawStmt, key, col string, fresh bool) {
	if !fc.removal() && fc.strict() && fc.protected(key) {
		fc.tightening(raw, "SET NOT NULL on %s.%s refuses the older build's writes that leave it NULL: no constraint is added to such a table in an expanding file", key, col)
	}
	if !fresh && !fc.st.validated[key+"."+col] {
		fc.add(RuleSetNotNull, raw, "SET NOT NULL on %s.%s scans the table under a lock: first ADD CONSTRAINT ... CHECK (%s IS NOT NULL) NOT VALID, then VALIDATE CONSTRAINT in a later file, then SET NOT NULL", key, col, col)
	}
}

// removal counts a change that removes or tightens in a removing (contract) file, and says whether the file is one.
func (fc *fileCheck) removal() bool {
	if fc.contract {
		fc.removes++
	}
	return fc.contract
}

// addColumn reads a column added to a table.
func (fc *fileCheck) addColumn(raw *pg.RawStmt, key string, def *pg.ColumnDef, existing bool) {
	if def == nil {
		return
	}
	fc.columnDef(raw, def, existing)
	if !existing {
		return
	}
	notNull, hasDefault := def.IsNotNull, false
	for _, c := range def.Constraints {
		switch c.GetConstraint().Contype {
		case pg.ConstrType_CONSTR_NOTNULL:
			notNull = true
		case pg.ConstrType_CONSTR_DEFAULT:
			hasDefault = true
		}
	}
	if notNull && !hasDefault {
		fc.add(RuleAddColumnNotNull, raw, "%s.%s is added NOT NULL with no default, which fails when the table has rows: add it as nullable, fill it, then prove it NOT NULL with a validated CHECK", key, def.Colname)
	}
}

// validate records that a constraint that was added NOT VALID has now been checked against every row.
func (fc *fileCheck) validate(key, name string) {
	if col, ok := fc.st.proofs[key+"."+name]; ok {
		fc.st.validated[key+"."+col] = true
	}
}

func (fc *fileCheck) index(raw *pg.RawStmt, s *pg.IndexStmt) {
	key := fc.own(raw, s.Relation)
	if m := s.AccessMethod; m != "" && m != "btree" && m != "gin" && m != "brin" {
		fc.add(RuleIndexMethod, raw, "an index of the kind %s is not one a migration builds: use btree, gin or brin", m)
	}
	if s.Relation != nil && !s.Relation.Inh {
		fc.add(RuleIndexOnly, raw, "an index made with ONLY on a partitioned table is invalid until every partition's index is attached, and attaching is not allowed: build the index on the partitioned table without ONLY")
	}
	fc.indexShape(raw, s)
	if fc.partitioned[key] || fc.st.partitioned[key] {
		fc.st.shape.partIndexes[s.Relation.Schemaname+"."+s.Idxname] = key
	}
	if s.Concurrent && fc.m.Transactional {
		fc.add(RuleConcurrentlyNoTx, raw, "CONCURRENTLY cannot run inside the transaction of a migration: put this statement alone in a NNNN_name.notx.sql file")
	}
	// The runner builds the index of a .partitioned.sql file concurrently on each partition.
	if fc.existing(key) && !s.Concurrent && !fc.m.Partitioned {
		fc.add(RuleIndexConcurrently, raw, "an index built on %s, which has rows, blocks its writes: build it CONCURRENTLY in a .notx.sql file", key)
	}
	fc.indexKind(raw, key, s)
}

// indexKind judges what an index does to an older build's writes: a unique index, or one an insert could fail on, on a table an
// older build writes is a tightening; any other index is an addition.
func (fc *fileCheck) indexKind(raw *pg.RawStmt, key string, s *pg.IndexStmt) {
	if s.Unique && fc.protected(key) {
		fc.uniqueIndex(raw, key, s)
		return
	}
	if fc.strict() && fc.protected(key) {
		if why := fc.olderTableIndex(key, s); why != "" {
			fc.tightening(raw, "an index on %s, which an older build writes, %s: an older build's insert could fail on it", key, why)
			return
		}
	}
	fc.addsInRemoving(raw, "a new index")
}

// indexShape refuses an index of a kind, or with options, a migration does not choose.
func (fc *fileCheck) indexShape(raw *pg.RawStmt, s *pg.IndexStmt) {
	if s.TableSpace != "" || len(s.Options) > 0 || indexElementOptions(s) {
		fc.add(RuleIndexOption, raw, "an index has no storage options, tablespace, collation or operator class: those are an operator's choice, not a migration's")
	}
}

func (fc *fileCheck) drop(raw *pg.RawStmt, s *pg.DropStmt) {
	if s.RemoveType == pg.ObjectType_OBJECT_TABLE {
		for _, obj := range s.Objects {
			if names := obj.GetList().GetItems(); len(names) == 2 {
				forgetPrefix(fc.st.shape.checks, names[0].GetString_().GetSval()+"."+names[1].GetString_().GetSval())
			}
		}
	}
	if s.RemoveType != pg.ObjectType_OBJECT_INDEX {
		fc.add(RuleDrop, raw, "a migration drops nothing but an index (DROP INDEX CONCURRENTLY IF EXISTS), and a column or constraint in a contract file: tables and schemas are not dropped by a migration")
		return
	}
	fc.removalOf(raw, "dropping an index, which may be the uniqueness an older build's writes rely on,")
	var keys []string
	for _, obj := range s.Objects {
		var names []string
		for _, part := range obj.GetList().GetItems() {
			names = append(names, part.GetString_().GetSval())
		}
		if len(names) == 2 {
			fc.ownName(raw, names[0], names[1])
			keys = append(keys, names[0]+"."+names[1])
		} else {
			fc.add(RuleSchemaQualified, raw, "name the index schema.index")
		}
	}
	if len(keys) == 1 && fc.st.shape.partIndexes[keys[0]] != "" {
		fc.dropPartitioned(raw, s, keys[0])
		return
	}
	if !s.Concurrent || !s.MissingOk {
		fc.add(RuleDropIndex, raw, "an index is dropped CONCURRENTLY and IF EXISTS, alone in a .notx.sql file: it otherwise blocks writes while it waits for its lock, and fails when run again")
	}
}

// dropPartitioned reads DROP INDEX of the index of a partitioned table, which PostgreSQL cannot drop CONCURRENTLY: a plain DROP
// INDEX, in a removing file that runs in a transaction (its wait for the lock is bounded by the runner's lock timeout and tried
// again); it drops the index of every partition with it.
func (fc *fileCheck) dropPartitioned(raw *pg.RawStmt, s *pg.DropStmt, key string) {
	if s.Concurrent || !fc.m.Transactional {
		fc.add(RuleDropIndex, raw, "%s is the index of a partitioned table, which cannot be dropped CONCURRENTLY: drop it with DROP INDEX in a removing file, NNNN_contract_name.sql, that runs in a transaction", key)
	}
	if s.Behavior == pg.DropBehavior_DROP_CASCADE {
		fc.add(RuleDropIndex, raw, "%s is dropped with CASCADE, which drops whatever depends on it unseen: drop the index alone", key)
	}
	if s.MissingOk {
		fc.add(RuleDropIndex, raw, "%s is dropped IF EXISTS: the file runs in a transaction and is recorded with it, so a name that is wrong must fail, not pass unseen", key)
	}
	delete(fc.st.shape.partIndexes, key)
}

func (fc *fileCheck) rename(raw *pg.RawStmt, s *pg.RenameStmt) {
	if s.Relation != nil {
		fc.own(raw, s.Relation)
	}
	if s.RenameType != pg.ObjectType_OBJECT_COLUMN && s.RenameType != pg.ObjectType_OBJECT_TABLE {
		if s.RenameType == pg.ObjectType_OBJECT_TABCONSTRAINT && s.Relation != nil {
			// The rename is refused, and the model forgets both names, so nothing read of the old one is taken for the new.
			table := s.Relation.Schemaname + "." + s.Relation.Relname + "."
			delete(fc.st.shape.checks, table+s.Subname)
			delete(fc.st.shape.checks, table+s.Newname)
		}
		fc.add(RuleNotAllowed, raw, "rename of this kind of object is not allowed in a migration")
		return
	}
	fc.follow(s)
	if fc.contract {
		fc.removes++
		return
	}
	if s.Relation != nil && fc.fresh[s.Relation.Schemaname+"."+s.Newname] {
		return
	}
	fc.add(RuleRename, raw, "a rename breaks the older build that is still running during a rollout: add the new name first, copy, and drop the old one in a later NNNN_contract_name.sql")
}

func (fc *fileCheck) comment(raw *pg.RawStmt, s *pg.CommentStmt) {
	if s.Objtype != pg.ObjectType_OBJECT_TABLE && s.Objtype != pg.ObjectType_OBJECT_COLUMN {
		fc.add(RuleCommentTarget, raw, "a comment goes on a table or a column of the source's own schema")
		return
	}
	var names []string
	for _, part := range s.Object.GetList().GetItems() {
		names = append(names, part.GetString_().GetSval())
	}
	if len(names) < 2 {
		fc.add(RuleSchemaQualified, raw, "name the object schema.table or schema.table.column")
		return
	}
	fc.ownName(raw, names[0], names[1])
}

// wall reads the one SELECT a migration may hold: SELECT kernel.wall('schema.table') on a table of its own schema.
func (fc *fileCheck) wall(raw *pg.RawStmt, s *pg.SelectStmt) {
	call := wallCall(s)
	if call == nil {
		fc.add(RuleWallForm, raw, "the only SELECT a migration holds is SELECT kernel.wall('schema.table') and nothing around it: no FROM, no WHERE, one table, named as a plain string")
		return
	}
	schema, table, ok := strings.Cut(call.Args[0].GetAConst().GetSval().GetSval(), ".")
	if !ok || strings.Contains(table, ".") || strings.ContainsAny(schema+table, `"' ;`) {
		fc.add(RuleWallForm, raw, "kernel.wall takes one table as the plain text schema.table")
		return
	}
	key := fc.ownName(raw, schema, table)
	if !fc.known(key) {
		fc.add(RuleWallForm, raw, "kernel.wall names %s, which no migration has made yet", key)
	}
	if fc.existing(key) && fc.strict() {
		fc.tightening(raw, "a wall put on %s, which an earlier file made, hides its rows from an older build", key)
		return
	}
	fc.addsInRemoving(raw, "the wall of a table")
}

// wallCall returns the call of kernel.wall when the select is exactly SELECT kernel.wall('text').
func wallCall(s *pg.SelectStmt) *pg.FuncCall {
	if !bareSelect(s) || len(s.TargetList) != 1 {
		return nil
	}
	call := s.TargetList[0].GetResTarget().GetVal().GetFuncCall()
	if call == nil || len(call.Funcname) != 2 || len(call.Args) != 1 || call.AggStar || call.AggDistinct || call.Over != nil || call.AggFilter != nil {
		return nil
	}
	if call.Funcname[0].GetString_().GetSval() != "kernel" || call.Funcname[1].GetString_().GetSval() != "wall" {
		return nil
	}
	if call.Args[0].GetAConst().GetSval() == nil {
		return nil
	}
	return call
}

// bareSelect says whether a select has nothing but a list of targets: no FROM, WHERE, grouping, sorting, limits, set
// operations or WITH.
func bareSelect(s *pg.SelectStmt) bool {
	return len(s.FromClause) == 0 && s.WhereClause == nil && len(s.GroupClause) == 0 && s.HavingClause == nil && s.WithClause == nil &&
		s.LimitCount == nil && len(s.SortClause) == 0 && len(s.ValuesLists) == 0 && s.Larg == nil && s.Rarg == nil
}

// function reads the statements only the kernel's own migrations may hold: a function, never SECURITY DEFINER.
func (fc *fileCheck) function(raw *pg.RawStmt, s *pg.CreateFunctionStmt) {
	if fc.m.Source != data.KernelName || !fc.rules.kernelMay("create-function") {
		fc.add(RuleKernelOnly, raw, "create-function is allowed only in the kernel's own migrations, and only as listed in quality/rules.json: logic goes in Go, where it is reviewed and tested")
		return
	}
	for _, o := range s.Options {
		if d := o.GetDefElem(); d != nil && d.Defname == "security" && d.Arg.GetBoolean().GetBoolval() {
			fc.add(RuleSecurityDefiner, raw, "a function that runs with its owner's rights lets whoever can call it do what the owner can: use SECURITY INVOKER")
		}
	}
	if len(s.Funcname) != 2 {
		fc.add(RuleSchemaQualified, raw, "name the function schema.function")
		fc.addsInRemoving(raw, "a function")
		return
	}
	name := fc.ownName(raw, s.Funcname[0].GetString_().GetSval(), s.Funcname[1].GetString_().GetSval())
	fc.functions[name] = true
	if fc.contract && slices.Contains(data.UnitFunctionNames(), s.Funcname[1].GetString_().GetSval()) {
		fc.add(RuleRemovingChecked, raw, "%s is a function of the check at commit, which the start-up check reads: a removing file does not write it, for the database holds the older body until the file is applied, after the rollout, and the check expects the body of the last file applied. Replace it in an expanding file", name)
		return
	}
	if fc.st.functions[name] && fc.strict() {
		fc.tightening(raw, "%s is a function an earlier file made: replacing it changes in place what an older build's statements do", name)
		return
	}
	fc.addsInRemoving(raw, "a function")
}

// triggerBefore is how the parser says BEFORE in the timing of a trigger.
const triggerBefore = 2

// triggerAfter is how it says AFTER (no bit set).
const triggerAfter = 0

// trigger reads the one other statement only the kernel's own migrations may hold: on a table of the kernel's own schema, a
// function of the kernel's own schema run either for each row before the change (a guard), or once for each statement after it,
// reading the rows it changed as transition tables (a count kept in the statement that changes what it counts).
func (fc *fileCheck) trigger(raw *pg.RawStmt, s *pg.CreateTrigStmt) {
	if fc.m.Source != data.KernelName || !fc.rules.kernelMay("create-trig") {
		fc.add(RuleKernelOnly, raw, "create-trig is allowed only in the kernel's own migrations, and only as listed in quality/rules.json: a trigger hides logic from the code that reads the queries")
		return
	}
	if !kernelTriggerShape(s) {
		fc.add(RuleKernelOnly, raw, "a trigger of the kernel has no condition and is a BEFORE ROW trigger, or an AFTER STATEMENT trigger that reads transition tables on the table of jobs only, on a table of the kernel schema that runs a function of the kernel schema")
	}
	fc.triggerOfRemoving(raw, s)
	fc.triggers[s.Trigname] = true
	if key := fc.own(raw, s.Relation); fc.strict() {
		fc.tightening(raw, "a trigger on %s changes what an older build's writes do, and on a new table reached by an older build's delete can refuse it: a trigger goes in a removing file", key)
		return
	}
	fc.addsInRemoving(raw, "a trigger")
}

// triggerOfRemoving holds a trigger of a removing file to what the start-up check can tell of a migration not applied yet: it reads the
// name of the trigger from the file, and lets the trigger be missing until the file is applied, so the name must be one no earlier
// file made, and the statement without OR REPLACE, for a replaced trigger is there, with its older definition, until then.
func (fc *fileCheck) triggerOfRemoving(raw *pg.RawStmt, s *pg.CreateTrigStmt) {
	switch {
	case !fc.contract:
	case s.Replace:
		fc.add(RuleRemovingChecked, raw, "the trigger %s is replaced in a removing file (OR REPLACE): the older trigger stays until the file is applied, and the start-up check holds a trigger that is there to the definition of the kernel's list, so the build would be refused while it waits. Make a new trigger, of a name no earlier file made, without OR REPLACE", s.Trigname)
	case fc.st.triggers[s.Trigname]:
		fc.add(RuleRemovingChecked, raw, "the trigger %s was made by an earlier file: a removing file makes a trigger of a name no earlier file made, for the start-up check reads the trigger as missing until the file is applied", s.Trigname)
	}
}

// countedTable is the one table whose changes a count may be kept from, in the statement that changes it: the table of jobs.
const countedTable = "jobs"

// kernelTriggerShape says whether a trigger is one of the shapes the kernel may make: a guard, the count of the jobs, or the mark of
// the ledger's record (recordMark).
func kernelTriggerShape(s *pg.CreateTrigStmt) bool {
	if !kernelsOwn(s) || s.Deferrable || s.Initdeferred || s.Constrrel != nil || s.WhenClause != nil {
		return false
	}
	guard := s.Row && s.Timing == triggerBefore && len(s.TransitionRels) == 0
	count := !s.Row && s.Timing == triggerAfter && len(s.TransitionRels) > 0 && s.Relation.Relname == countedTable
	return guard || count || recordMark(s)
}

// kernelsOwn says whether a trigger is on a table of the kernel's schema and runs a function of it.
func kernelsOwn(s *pg.CreateTrigStmt) bool {
	return s.Relation != nil && s.Relation.Schemaname == data.KernelName && len(s.Funcname) == 2 &&
		s.Funcname[0].GetString_().GetSval() == data.KernelName
}

// recordMark says whether a trigger is the one mark of the ledger's record: after each statement that inserts into the ledger
// (kernel.record_entries) and nothing else, reading the rows it inserted as one new transition table, it runs
// kernel.unit_recorded, which notes in the transaction that it recorded an entry, for the check at commit.
func recordMark(s *pg.CreateTrigStmt) bool {
	if s.Row || s.Isconstraint || s.Timing != triggerAfter || s.Events != triggerInsert || s.Relation.Relname != recordTable ||
		s.Funcname[1].GetString_().GetSval() != recordMarkFunction || len(s.Args) != 0 || len(s.TransitionRels) != 1 {
		return false
	}
	rel := s.TransitionRels[0].GetTriggerTransition()
	return rel != nil && rel.IsNew && rel.IsTable
}

// recordTable is the ledger's table, and recordMarkFunction the function of its mark.
const (
	recordTable        = "record_entries"
	recordMarkFunction = "unit_recorded"
)

// indexElementOptions says whether a column of an index names a collation, an operator class or its options.
func indexElementOptions(s *pg.IndexStmt) bool {
	for _, p := range s.IndexParams {
		if e := p.GetIndexElem(); e != nil && (len(e.Collation) > 0 || len(e.Opclass) > 0 || len(e.Opclassopts) > 0) {
			return true
		}
	}
	return false
}

// longNames refuses a name of more than 63 bytes. The parser cuts such a name short without a word, so the length is read
// from the text of the file, token by token.
func (fc *fileCheck) longNames() {
	scan, err := pg.Scan(fc.sql)
	if err != nil {
		return
	}
	for _, tok := range scan.Tokens {
		if tok.Token != pg.Token_IDENT {
			continue
		}
		if text := strings.Trim(fc.sql[tok.Start:tok.End], `"`); len(text) > 63 {
			fc.out = append(fc.out, Finding{Rule: RuleIdentifier, Where: fmt.Sprintf("%s:%d", fc.where, lineOf(fc.sql, int(tok.Start))),
				Message: fmt.Sprintf("the name %q is longer than 63 bytes: PostgreSQL would cut it short without a word", text)})
		}
	}
}
