package migcheck

import (
	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// The two kinds of migration file. An expanding file (NNNN_name.sql) only adds: the build before it keeps working on the schema
// it leaves, so it is applied before the rollout of the build that needs it. A removing file (NNNN_contract_name.sql) takes away,
// tightens or changes in place what an older build may still use, so it is applied after the rollout, when no such build runs
// (`server migrate -removing`).
//
// What an older build does that a migration can break: it inserts rows without the columns it does not know (they get their
// default, or NULL), writes the values it always wrote into the columns it knows, and reads every column it knows, with the
// uniqueness, defaults and NOT NULL it was written against. So, in an expanding file:
//   - no constraint may hold a row the older build writes: a CHECK, foreign key or uniqueness reads only columns the file adds, and
//     only so that the default or NULL those columns get from the older build passes (expand-tightens);
//   - a unique index is the same: on a table that already has rows it needs a key column the file (or, for a .notx file, which
//     holds one statement, the file just before it) adds, nullable and without a default, so that rows the older build writes
//     never meet (expand-tightens);
//   - a wall is put only on a table the file makes: a wall on an older table hides its rows from the older build (expand-tightens);
//   - no default, index, column or constraint is taken away (drop): an older build relies on it;
//   - no default of a column the file does not add is set or changed (change-default): the older build's inserts would store
//     something else.
// A removing file only removes, tightens or changes in place, and does at least one of these (removing-shape).
//
// The check judges each file against the schema the file before it left: it treats each file as a step a build may be rolled out
// on. A build that runs on several such steps at once is the operator's to order: one release at a time, its expanding files
// before its rollout, its removing files after it. A dropped NOT NULL is allowed in an expanding file: the older build reads only
// what is written, and the build that drops it must not write NULL there until the release after.

// colInfo is what the check knows of a column a file adds.
type colInfo struct {
	notNull, hasDefault bool
}

// tightens judges a constraint added to a table an earlier file made: a tightening is refused in an expanding file and counted as
// the work of a removing one. cols are the columns of an inline constraint (one written with its column), else empty.
func (fc *fileCheck) tightens(raw *pg.RawStmt, key string, con *pg.Constraint, fresh bool, inline string) {
	if fresh || !fc.existing(key) {
		return
	}
	if !fc.constraintSafe(key, con, inline) {
		fc.tightening(raw, "a constraint added to %s holds rows an older build writes: during a rollout its writes would be refused", key)
	}
}

// constraintSafe says whether every row an older build writes still passes the constraint.
func (fc *fileCheck) constraintSafe(key string, con *pg.Constraint, inline string) bool {
	switch con.Contype {
	case pg.ConstrType_CONSTR_CHECK:
		return fc.checkSafe(key, con.RawExpr, inline)
	case pg.ConstrType_CONSTR_FOREIGN:
		cols := orInline(names(con.FkAttrs), inline)
		return len(cols) > 0 && allAdded(key, cols, fc.added)
	case pg.ConstrType_CONSTR_UNIQUE:
		return con.Indexname == "" && !con.NullsNotDistinct && distinctKey(key, orInline(names(con.Keys), inline), fc.added)
	}
	// A primary key holds NOT NULL on every column; a constraint made from an index, or of a kind the check does not read, is
	// judged a tightening.
	return false
}

// checkSafe says whether a CHECK passes every row an older build writes: each column it reads is added by the file, and a row the
// older build inserts holds the columns' defaults, which the database checks against every row when the constraint is validated,
// or NULL, which passes only an expression that is NULL whenever its columns are.
func (fc *fileCheck) checkSafe(key string, expr *pg.Node, inline string) bool {
	if expr == nil {
		return false
	}
	cols := columnRefs(expr)
	if inline != "" {
		cols = append(cols, inline)
	}
	defaulted := true
	for _, c := range cols {
		info, ok := fc.added[key+"."+c]
		if !ok {
			return false
		}
		defaulted = defaulted && info.hasDefault
	}
	return len(cols) > 0 && (defaulted || nullOnNull(expr))
}

// orInline is cols, or the column a constraint written inline in its definition is on.
func orInline(cols []string, inline string) []string {
	if inline != "" && len(cols) == 0 {
		return []string{inline}
	}
	return cols
}

// uniqueIndex judges a unique index built on a table an earlier file made.
func (fc *fileCheck) uniqueIndex(raw *pg.RawStmt, key string, s *pg.IndexStmt) {
	added := fc.added
	if !fc.m.Transactional {
		added = fc.st.lastAdded
	}
	var cols []string
	expression := false
	for _, p := range s.IndexParams {
		e := p.GetIndexElem()
		if e == nil || e.Name == "" {
			expression = true
			continue
		}
		cols = append(cols, e.Name)
	}
	if !expression && !s.NullsNotDistinct && distinctKey(key, cols, added) {
		fc.addsInRemoving(raw, "a unique index an older build's rows cannot meet")
		return
	}
	fc.tightening(raw, "a unique index on %s holds rows an older build writes: during a rollout its writes would be refused", key)
}

// distinctKey says whether a key has a column the older build never writes and that it leaves NULL: rows with NULL in a key are
// distinct, so no row the older build writes can meet another.
func distinctKey(key string, cols []string, added map[string]colInfo) bool {
	for _, c := range cols {
		if info, ok := added[key+"."+c]; ok && !info.notNull && !info.hasDefault {
			return true
		}
	}
	return false
}

func allAdded(key string, cols []string, added map[string]colInfo) bool {
	for _, c := range cols {
		if _, ok := added[key+"."+c]; !ok {
			return false
		}
	}
	return true
}

// tightening refuses a tightening in an expanding file, and counts it as the work of a removing one.
func (fc *fileCheck) tightening(raw *pg.RawStmt, format string, args ...any) {
	if fc.contract {
		fc.removes++
		return
	}
	fc.add(RuleExpandTightens, raw, format+". Do it in a removing file, NNNN_contract_name.sql, applied after the rollout", args...)
}

// removal counts a removal in a removing file and refuses it in an expanding one.
func (fc *fileCheck) removalOf(raw *pg.RawStmt, what string) {
	if fc.removal() {
		return
	}
	fc.add(RuleDrop, raw, "%s breaks the older build that is still running during a rollout: do it in a later file named NNNN_contract_name.sql, after no build relies on it", what)
}

// columnDefault reads SET DEFAULT and DROP DEFAULT on a column.
func (fc *fileCheck) columnDefault(raw *pg.RawStmt, key string, cmd *pg.AlterTableCmd) {
	if cmd.Def == nil {
		fc.removalOf(raw, "taking away the default of "+key+"."+cmd.Name)
		return
	}
	fc.defaultExpr(raw, cmd.Name, cmd.Def, false)
	if fc.contract {
		fc.addsInRemoving(raw, "a default")
		return
	}
	if _, ok := fc.added[key+"."+cmd.Name]; !ok && !fc.fresh[key] {
		fc.add(RuleChangeDefault, raw, "%s.%s is a column an older build writes: a new default changes what its inserts store. Add a new column with the default instead", key, cmd.Name)
	}
}

// nullOnNull says whether an expression is NULL whenever every column it reads is NULL: then a CHECK of it passes a row that
// leaves those columns NULL. It knows the strict forms (operators, comparisons, the listed functions, casts) and AND, OR and NOT
// of such forms; IS NULL, IS DISTINCT FROM, COALESCE, CASE and every other form are not.
func nullOnNull(n *pg.Node) bool {
	if n == nil {
		return false
	}
	switch e := n.Node.(type) {
	case *pg.Node_ColumnRef:
		return true
	case *pg.Node_TypeCast:
		return nullOnNull(e.TypeCast.Arg)
	case *pg.Node_AExpr:
		switch e.AExpr.Kind {
		case pg.A_Expr_Kind_AEXPR_OP, pg.A_Expr_Kind_AEXPR_LIKE, pg.A_Expr_Kind_AEXPR_ILIKE, pg.A_Expr_Kind_AEXPR_SIMILAR:
			return nullOnNull(e.AExpr.Lexpr) || nullOnNull(e.AExpr.Rexpr)
		case pg.A_Expr_Kind_AEXPR_IN, pg.A_Expr_Kind_AEXPR_BETWEEN, pg.A_Expr_Kind_AEXPR_NOT_BETWEEN, pg.A_Expr_Kind_AEXPR_OP_ANY, pg.A_Expr_Kind_AEXPR_OP_ALL:
			return nullOnNull(e.AExpr.Lexpr)
		}
		return false
	case *pg.Node_BoolExpr:
		for _, a := range e.BoolExpr.Args {
			if !nullOnNull(a) {
				return false
			}
		}
		return len(e.BoolExpr.Args) > 0
	case *pg.Node_FuncCall:
		for _, a := range e.FuncCall.Args {
			if nullOnNull(a) {
				return true
			}
		}
		return false
	}
	return false
}

// columnRefs lists the columns an expression reads.
func columnRefs(n *pg.Node) []string {
	var cols []string
	visit(n.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		ref, ok := m.(*pg.ColumnRef)
		if !ok || len(ref.Fields) == 0 {
			return
		}
		if s := ref.Fields[len(ref.Fields)-1].GetString_(); s != nil {
			cols = append(cols, s.GetSval())
		}
	})
	return cols
}

func names(list []*pg.Node) []string {
	out := make([]string, 0, len(list))
	for _, n := range list {
		out = append(out, n.GetString_().GetSval())
	}
	return out
}

// addsInRemoving refuses a statement that adds something in a removing file: what it adds would wait for the job after the rollout,
// while the build being rolled out may already need it.
func (fc *fileCheck) addsInRemoving(raw *pg.RawStmt, what string) {
	if fc.contract {
		fc.add(RuleRemovingShape, raw, "a removing file (NNNN_contract_name.sql) is applied after the rollout and only removes, tightens or changes in place: %s belongs in an expanding file applied before it", what)
	}
}

// removingDone refuses a removing file that removes nothing: it would hold back, until after the rollout, statements that are not a
// removal at all.
func (fc *fileCheck) removingDone() {
	if fc.contract && fc.removes == 0 {
		fc.add(RuleRemovingShape, nil, "a file named NNNN_contract_name.sql removes, tightens or changes in place something (a dropped column, constraint, index or default, a rename, a constraint or unique index an older build's rows meet, a wall on an older table); this one does none of these: name it NNNN_name.sql")
	}
}

// addedColumn records a column a file adds, and judges the constraints written with it as constraints added to the table.
func (fc *fileCheck) addedColumn(raw *pg.RawStmt, key string, def *pg.ColumnDef, fresh bool) {
	info := colInfo{notNull: def.IsNotNull}
	for _, c := range def.Constraints {
		switch c.GetConstraint().Contype {
		case pg.ConstrType_CONSTR_NOTNULL:
			info.notNull = true
		case pg.ConstrType_CONSTR_DEFAULT:
			info.hasDefault = true
		}
	}
	fc.added[key+"."+def.Colname] = info
	for _, c := range def.Constraints {
		con := c.GetConstraint()
		switch con.GetContype() {
		case pg.ConstrType_CONSTR_CHECK, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_FOREIGN, pg.ConstrType_CONSTR_PRIMARY:
			fc.tightens(raw, key, con, fresh, def.Colname)
		}
	}
}
