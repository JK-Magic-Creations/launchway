package migcheck

import (
	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The two kinds of migration file. An expanding file (NNNN_name.sql) only adds: the build before it keeps working on the schema
// it leaves, so it is applied before the rollout of the build that needs it. A removing file (NNNN_contract_name.sql) takes away,
// tightens or changes in place what an older build may still use, so it is applied after the rollout, when no such build runs
// (`server migrate -removing`).
//
// The rule for an expanding file, kept simple enough to be plainly right (it proves nothing about values):
//   - on a table an earlier file made, and on a new partition of one at any depth, no constraint of any kind is added, valid or
//     not, and no DEFAULT partition (expand-tightens); those go in a removing file. Renames are followed;
//   - a column added to such a table is nullable, and its default, if any, is one of a closed list typed against the column: an
//     integer literal in the range of int2, int4 or int8, true or false on bool, a string literal on text, '{}' or '[]' on jsonb,
//     now(), transaction_timestamp() or CURRENT_TIMESTAMP on timestamptz; nothing else, no cast (column-default). A default once
//     set is not changed or taken away (change-default, drop), and neither is NOT NULL (drop);
//   - a new table may carry any constraint, but a foreign key from it to a table whose rows an older build may delete or update
//     (one an earlier file made, or a new one that cascades from one) references the primary key, ON DELETE CASCADE ON UPDATE
//     CASCADE (expand-tightens);
//   - an index that is not unique may be built, CONCURRENTLY on a table that has rows; on an older table it is a b-tree on plain
//     columns of a small fixed-size type, and its predicate cannot raise (expand-tightens);
//   - no trigger is made, no function an earlier file made is replaced, and a wall is put only on a table the file makes
//     (expand-tightens); IF NOT EXISTS on CREATE TABLE or ADD COLUMN is refused (alter-action).
// A removing file only removes, tightens or changes in place, and does at least one of these (removing-shape).
//
// These rules hold above the baseline (appliedThrough): a file at or below it is foundation schema, written before the first
// release, and is held to every other rule; an applied file is never edited (the runner refuses an applied file whose checksum
// changed, data.ErrChanged).
//
// The check judges each file against the schema the file before it left; it cannot see releases. The operator applies one release
// at a time: its expanding files before its rollout, its removing files after it. The server refuses to start on a schema that
// lacks an expanding file of its build (data.ErrBehind) or holds a removing file it does not know (data.ErrAhead).

// kernelBaseline is the last migration of the kernel's schema before its first release. The files at or below it are the
// foundation: an expanding one is held to every rule of the check but those that protect an older build running during a rollout
// (what an expanding file may not do, the protected and tightening rules, the keys an older build's rows must meet), because before
// the first release no older build exists; a removing one is held to every rule (strict). It may move up only until the first release, and it
// stops moving at the first release: a test holds it to the baseline RELEASES records for that release, and another to
// the kernel's last file. It is named here and nowhere else.
const kernelBaseline int32 = 33

// appliedThrough is the baseline of a source: the kernel's, or none.
func appliedThrough(source string) int32 {
	if source == data.KernelName {
		return kernelBaseline
	}
	return 0
}

// strict says whether the file is judged by the stricter rules: it is above the baseline, or it is a removing file, which exists
// only for a rollout and is held to the rules of one at any number (what it tightens is its work, what it adds is refused).
func (fc *fileCheck) strict() bool { return fc.contract || fc.m.Version > appliedThrough(fc.m.Source) }

// colInfo is what the check knows of a column a file adds.
type colInfo struct {
	notNull, hasDefault bool
	// typ is the column's type as typedDefault reads it: empty when it has a modifier or array bounds, which no default fits.
	typ string
}

// tightens judges a constraint added to a table an earlier file made: a tightening is refused in an expanding file and counted as
// the work of a removing one. cols are the columns of an inline constraint (one written with its column), else empty.
func (fc *fileCheck) tightens(raw *pg.RawStmt, key string, con *pg.Constraint, fresh bool, inline string) {
	if fc.strict() {
		if fc.protected(key) {
			fc.tightening(raw, "a constraint added to %s, which an older build writes, can refuse its writes: no constraint is added to such a table in an expanding file", key)
		}
		return
	}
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

// checkSafe is the rule for the files applied before appliedThrough: a CHECK reads only columns the file adds, and each has a
// default or the CHECK is NULL whenever they are.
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

// uniqueIndex judges a unique index built on a table an earlier file made, or a new partition of one: a tightening, except in the
// files applied before appliedThrough, which kept the rule they were written against.
func (fc *fileCheck) uniqueIndex(raw *pg.RawStmt, key string, s *pg.IndexStmt) {
	added := fc.added
	if !fc.strict() && !fc.m.Transactional {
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
	if !fc.strict() && !expression && !s.NullsNotDistinct && distinctKey(key, cols, added) {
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
	info, added := fc.added[key+"."+cmd.Name]
	switch {
	case !added && !fc.fresh[key]:
		fc.add(RuleChangeDefault, raw, "%s.%s is a column an older build writes: a new default changes what its inserts store. Add a new column with the default instead", key, cmd.Name)
	case added && fc.strict() && info.hasDefault:
		fc.add(RuleChangeDefault, raw, "the default of %s.%s was set in this file already: a default once set is not changed in an expanding file", key, cmd.Name)
	case added && fc.strict():
		fc.typedDefault(raw, key, cmd.Name, info.typ, cmd.Def)
	}
	if added {
		info.hasDefault = true
		fc.added[key+"."+cmd.Name] = info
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

// addedColumn records a column a file adds, and judges the constraints written with it as constraints added to the table. On a
// table an older build writes, the column is nullable and its default is one typedDefault accepts.
func (fc *fileCheck) addedColumn(raw *pg.RawStmt, key string, def *pg.ColumnDef, fresh bool) {
	info := colInfo{notNull: def.IsNotNull, typ: columnType(def.TypeName)}
	var dflt *pg.Node
	for _, c := range def.Constraints {
		switch c.GetConstraint().Contype {
		case pg.ConstrType_CONSTR_NOTNULL:
			info.notNull = true
		case pg.ConstrType_CONSTR_DEFAULT:
			info.hasDefault, dflt = true, c.GetConstraint().RawExpr
		}
	}
	fc.added[key+"."+def.Colname] = info
	if fc.strict() && fc.protected(key) {
		if info.notNull {
			fc.tightening(raw, "%s.%s is added NOT NULL to a table an older build writes, which does not write it: add it nullable", key, def.Colname)
		}
		if dflt != nil {
			fc.typedDefault(raw, key, def.Colname, info.typ, dflt)
		}
	}
	for _, c := range def.Constraints {
		con := c.GetConstraint()
		switch con.GetContype() {
		case pg.ConstrType_CONSTR_CHECK, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_FOREIGN, pg.ConstrType_CONSTR_PRIMARY:
			fc.tightens(raw, key, con, fresh, def.Colname)
		}
	}
}

// protected says whether an older build writes the table: an earlier file made it, or it is a partition this file made of one.
func (fc *fileCheck) protected(key string) bool { return fc.existing(key) || fc.attached[key] }
