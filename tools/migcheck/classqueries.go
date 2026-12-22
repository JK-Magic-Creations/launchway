package migcheck

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// What the generated code does with a protected column is decided by its type, and the type by the name: sqlc.yaml maps every column
// named *_sealed to crypt.Sealed and every column named *_wrapped to crypt.Wrapped, whatever table it is in. A query that reads or
// writes such a column therefore handles a value that cannot be made from, or turned into, plaintext in Go. What a query must not do is
// what would make the database handle it as something else: write it from an expression (a literal, a cast, a function of text), or use
// it in one (a comparison, a function, a cast). The rule below allows exactly: the column in a select list or RETURNING, `IS [NOT] NULL`,
// and a plain parameter (no cast) written into it.
const (
	sealedGoType  = "github.com/jk-magic-creations/launchway-kernel/kernel/crypt.Sealed"
	wrappedGoType = "github.com/jk-magic-creations/launchway-kernel/kernel/crypt.Wrapped"
	// moduleSealedGoType is the name a module's schema types a sealed column with: the module surface's alias of crypt.Sealed, because a
	// module imports no part of the kernel off that surface. The kernel's own schemas keep crypt.Sealed.
	moduleSealedGoType = "github.com/jk-magic-creations/launchway-kernel/kernel/module.Sealed"
)

func protectedName(name string) bool {
	return strings.HasSuffix(name, "_sealed") || strings.HasSuffix(name, "_wrapped")
}

// lastName is the column a reference names: the last of its dotted parts.
func lastName(ref *pg.ColumnRef) string {
	if ref == nil || len(ref.Fields) == 0 {
		return ""
	}
	return ref.Fields[len(ref.Fields)-1].GetString_().GetSval()
}

// bareParameter says a value is a placeholder of sqlc written as it is: `@name`, `sqlc.arg(name)`, `sqlc.narg(name)` or `$1`. A cast, a
// function or an operator around it is not bare: sqlc would give the parameter the type of the cast, not of the column.
func bareParameter(n *pg.Node) bool {
	if a := n.GetAExpr(); a != nil {
		return a.Kind == pg.A_Expr_Kind_AEXPR_OP && a.Lexpr == nil && len(a.Name) == 1 && a.Name[0].GetString_().GetSval() == "@" && a.Rexpr.GetColumnRef() != nil
	}
	if call := n.GetFuncCall(); call != nil {
		name, _ := callName(call)
		return (name == "sqlc.arg" || name == "sqlc.narg") && len(call.Args) == 1 && call.Over == nil
	}
	return n.GetParamRef() != nil
}

// unnestOfParameter allows the one way to write many values of a protected column in one statement: `unnest(@name::bytea[])` with a
// parameter whose name ends as the column's does. sqlc cannot give such a parameter the type of the column, so it is a list of
// byte slices, made from the typed values by crypt.SealedBytes or crypt.WrappedBytes; the CHECK of the column still holds the shape.
func (r *sealedReader) unnestOfParameter(target string, val *pg.Node) bool {
	call := val.GetFuncCall()
	if call == nil {
		return false
	}
	if name, _ := callName(call); name != "unnest" || len(call.Args) != 1 {
		return false
	}
	var refs []*pg.ColumnRef
	extra := false
	visit(call.Args[0].ProtoReflect(), func(m protoreflect.ProtoMessage) {
		switch n := m.(type) {
		case *pg.ColumnRef:
			refs = append(refs, n)
		case *pg.Node, *pg.TypeCast, *pg.TypeName, *pg.String, *pg.A_Expr, *pg.Integer, *pg.A_Const:
		default:
			extra = true
		}
	})
	suffix := "_sealed"
	if strings.HasSuffix(target, "_wrapped") {
		suffix = "_wrapped"
	}
	if extra || len(refs) != 1 || !strings.HasSuffix(lastName(refs[0]), suffix) {
		return false
	}
	r.allowed[refs[0]] = true
	return true
}

// allowParameterName marks the name inside a placeholder (@w_sealed) as no use of the column: it is the name of a parameter.
func allowParameterName(allowed map[*pg.ColumnRef]bool, n *pg.Node) {
	if a := n.GetAExpr(); a != nil {
		allowed[a.Rexpr.GetColumnRef()] = true
	}
	if call := n.GetFuncCall(); call != nil {
		for _, arg := range call.Args {
			if ref := arg.GetColumnRef(); ref != nil {
				allowed[ref] = true
			}
		}
	}
}

// sealedReader reads one statement for the rule above: which uses of a protected column are the allowed ones, and what else is refused.
type sealedReader struct {
	where   string
	model   *Model
	allowed map[*pg.ColumnRef]bool
	out     []Finding
	// nested holds the SELECTs that are not the statement's own: a derived table, a CTE, a subquery. A protected column is not
	// selected in one, because what comes out of it can be named and used as anything.
	nested map[*pg.SelectStmt]bool
	// derived holds the names of the sources of the statement that are not tables (a derived table's alias, a CTE, a function's
	// alias); fromDerived says that one of them is read in a FROM clause.
	derived     map[string]bool
	fromDerived bool
	// compared holds the SELECTs whose rows a UNION, INTERSECT or EXCEPT compares with each other's: a protected column selected in
	// one is compared.
	compared map[*pg.SelectStmt]bool
	// rows holds the names by which the statement reads a table that has a protected column (the table's name, or its alias): a
	// reference to one of them alone is the whole row, protected column and all.
	rows map[string]bool
}

// newSealedReader finds the nested SELECTs and the derived sources of a statement.
func newSealedReader(where string, stmt *pg.Node, model *Model) *sealedReader {
	r := &sealedReader{where: where, model: model, allowed: map[*pg.ColumnRef]bool{}, nested: map[*pg.SelectStmt]bool{}, derived: map[string]bool{},
		compared: map[*pg.SelectStmt]bool{}, rows: map[string]bool{}}
	mark := func(n *pg.Node) {
		if s := n.GetSelectStmt(); s != nil {
			r.nested[s] = true
		}
	}
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		switch n := m.(type) {
		case *pg.RangeSubselect:
			mark(n.Subquery)
			r.fromDerived = true
			if n.Alias != nil {
				r.derived[n.Alias.Aliasname] = true
				r.renames(n.Alias.Aliasname, n.Alias.Colnames, n.Subquery)
			}
		case *pg.CommonTableExpr:
			mark(n.Ctequery)
			r.derived[n.Ctename] = true
			r.renames(n.Ctename, n.Aliascolnames, n.Ctequery)
		case *pg.SubLink:
			mark(n.Subselect)
		case *pg.RangeFunction:
			r.fromDerived = true
			if n.Alias != nil {
				r.derived[n.Alias.Aliasname] = true
			}
		}
	})
	visit(stmt.ProtoReflect(), r.relation)
	return r
}

// renames refuses a list of column names given to a derived table or a CTE that reads a table with a protected column: the rule
// does not follow a column through such a list, so a protected column renamed by one would no longer be seen as one.
func (r *sealedReader) renames(name string, colnames []*pg.Node, query *pg.Node) {
	if len(colnames) == 0 || query == nil {
		return
	}
	reads := false
	visit(query.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		if v, ok := m.(*pg.RangeVar); ok && r.hasProtected(relKey(v)) {
			reads = true
		}
	})
	if reads {
		r.add("%s is given a list of column names over a table with a protected column: a protected column renamed so is no longer seen as one; name the columns as they are", name)
	}
}

// relation notes a table the statement reads: whether it names a derived table, and the names by which its whole row is reached
// when it has a protected column. It marks the sides of a set operation that compares rows (all but UNION ALL).
func (r *sealedReader) relation(m protoreflect.ProtoMessage) {
	switch n := m.(type) {
	case *pg.RangeVar:
		if n.Schemaname == "" && r.derived[n.Relname] {
			r.fromDerived = true
		}
		if r.hasProtected(relKey(n)) {
			r.rows[n.Relname] = true
			if n.Alias != nil {
				r.rows[n.Alias.Aliasname] = true
				if len(n.Alias.Colnames) > 0 {
					r.add("%s is given a list of column names (%s AS %s(...)): a protected column renamed so is no longer seen as one; name the columns of a table with a protected column as they are", relKey(n), relKey(n), n.Alias.Aliasname)
				}
			}
		}
	case *pg.SelectStmt:
		if n.Op != pg.SetOperation_SETOP_NONE && (n.Op != pg.SetOperation_SETOP_UNION || !n.All) {
			r.markCompared(n)
		}
	}
}

// markCompared marks the SELECTs whose rows a set operation compares: its two sides, down through the set operations they are.
func (r *sealedReader) markCompared(n *pg.SelectStmt) {
	for _, side := range []*pg.SelectStmt{n.Larg, n.Rarg} {
		if side == nil {
			continue
		}
		if side.Op == pg.SetOperation_SETOP_NONE {
			r.compared[side] = true
		} else {
			r.markCompared(side)
		}
	}
}

// hasProtected says the model has a table of this name with a protected column.
func (r *sealedReader) hasProtected(key string) bool {
	return r.model != nil && slices.ContainsFunc(tableColumns(r.model, key), func(c *ColumnInfo) bool { return protectedName(c.Name) })
}

// resolves says whether a column reference names a column of a base table: the qualifier is not a derived source, and an unqualified
// name is not read in a statement that has one (it could be the derived source's column).
func (r *sealedReader) resolves(ref *pg.ColumnRef) bool {
	switch len(ref.Fields) {
	case 1:
		return !r.fromDerived
	case 0:
		return false
	}
	return !r.derived[ref.Fields[len(ref.Fields)-2].GetString_().GetSval()]
}

// allow marks a use of a protected column as an allowed one, when it names a column of a base table: a derived table, a CTE or an
// alias hides what is behind a name, so a protected column reached through one is refused.
func (r *sealedReader) allow(n *pg.Node) {
	ref := n.GetColumnRef()
	if ref == nil {
		return
	}
	r.allowed[ref] = true
	if protectedName(lastName(ref)) && !r.resolves(ref) {
		r.add("%s is read through a derived table, a CTE or a function: a protected column is used only where it names a column of a table, so that what happens to it can be told", lastName(ref))
	}
}

func (r *sealedReader) add(format string, args ...any) {
	r.out = append(r.out, Finding{Rule: RuleSealedQuery, Where: r.where, Message: fmt.Sprintf(format, args...)})
}

// assigned judges the value written into a column: for a protected one, a plain parameter, NULL, or another protected column.
func (r *sealedReader) assigned(target string, val *pg.Node) {
	if !protectedName(target) {
		return
	}
	switch {
	case val.GetAConst().GetIsnull():
		// NULL holds no plaintext
	case bareParameter(val):
		allowParameterName(r.allowed, val)
	case val.GetColumnRef() != nil && protectedName(lastName(val.GetColumnRef())):
		r.allow(val)
	case r.unnestOfParameter(target, val):
	default:
		r.add("%s is written from an expression: write a protected column from a plain parameter (@name, no cast), which the generated code types as crypt.Sealed or crypt.Wrapped", target)
	}
}

// allowAll allows the protected columns that a select list or RETURNING list names as they are, and refuses a protected name given to
// something else, and a protected column given another name: either way the name would no longer say what the value is.
func (r *sealedReader) allowAll(items []*pg.Node) {
	for _, item := range items {
		target := item.GetResTarget()
		ref := target.GetVal().GetColumnRef()
		isProtected := ref != nil && protectedName(lastName(ref))
		switch {
		case target.GetName() != "" && protectedName(target.GetName()) && !isProtected:
			r.add("%s names something that is not a protected column: a name ending _sealed or _wrapped is only for the column itself, so that the generated code types it as one", target.GetName())
		case isProtected && target.GetName() != "" && !protectedName(target.GetName()):
			r.add("%s is selected under the name %s: a protected column keeps a protected name, so that what is done with it can be told", lastName(ref), target.GetName())
		}
		r.allow(target.GetVal())
	}
}

func (r *sealedReader) assignAll(items []*pg.Node) {
	for _, item := range items {
		r.assigned(item.GetResTarget().GetName(), item.GetResTarget().GetVal())
	}
}

// node reads the statement forms that carry the allowed uses, and those that use a protected column without naming it as a column:
// through the whole row, by its place in the select list, or by its name alone in a join.
func (r *sealedReader) node(m protoreflect.ProtoMessage) {
	switch n := m.(type) {
	case *pg.SelectStmt:
		r.selectStmt(n)
	case *pg.A_Indirection:
		for _, field := range n.Indirection {
			if name := field.GetString_().GetSval(); protectedName(name) {
				r.add("%s is reached through a row, (row).%s: a protected column is only named as a column of its table, so that what is done with it can be told", name, name)
			}
		}
	case *pg.ColumnRef:
		r.wholeRow(n)
	case *pg.JoinExpr:
		r.join(n)
	case *pg.InferClause:
		for _, el := range n.IndexElems {
			if name := el.GetIndexElem().GetName(); protectedName(name) {
				r.add("%s is the target of ON CONFLICT: it is compared with the row written; a protected column has no unique index", name)
			}
		}
	case *pg.NullTest:
		r.allow(n.Arg)
	default:
		r.write(m)
	}
}

// write reads the statements that write: what they return, and what they assign.
func (r *sealedReader) write(m protoreflect.ProtoMessage) {
	switch n := m.(type) {
	case *pg.InsertStmt:
		r.allowAll(n.ReturningList)
		insertProblems(n, r.assigned, r.add, r.model)
		if n.OnConflictClause != nil {
			r.assignAll(n.OnConflictClause.TargetList)
		}
	case *pg.UpdateStmt:
		r.allowAll(n.ReturningList)
		r.assignAll(n.TargetList)
	case *pg.DeleteStmt:
		r.allowAll(n.ReturningList)
	}
}

// selectStmt reads a SELECT: its select list is allowed at the top, refused inside a subquery or a comparing set operation, and its
// ORDER BY, GROUP BY and DISTINCT must not reach a protected column by place.
func (r *sealedReader) selectStmt(n *pg.SelectStmt) {
	switch {
	case r.nested[n]:
		r.refuseNested(n)
	case r.compared[n]:
		r.refuseCompared(n)
	default:
		r.allowAll(n.TargetList)
	}
	r.positions(n)
	if len(n.DistinctClause) > 0 && slices.ContainsFunc(n.TargetList, r.protectedTarget) {
		r.add("a protected column is selected with DISTINCT: the rows are compared by it; select it without DISTINCT, or look rows up by a blind index (_bidx)")
	}
}

// join refuses a join that compares a protected column by its name alone: in USING, or by NATURAL.
func (r *sealedReader) join(n *pg.JoinExpr) {
	for _, name := range n.UsingClause {
		if protectedName(name.GetString_().GetSval()) {
			r.add("%s is in a USING clause: the join compares it; join on an identifier, or look rows up by a blind index (_bidx)", name.GetString_().GetSval())
		}
	}
	if n.IsNatural && (r.joinsProtected(n.Larg) || r.joinsProtected(n.Rarg)) {
		r.add("a NATURAL JOIN of a table with a protected column compares every column of the same name, a protected one too: name the columns of the join")
	}
}

// refuseCompared says a protected column is selected in a side of a UNION, INTERSECT or EXCEPT that compares rows.
func (r *sealedReader) refuseCompared(n *pg.SelectStmt) {
	for _, item := range n.TargetList {
		if ref := item.GetResTarget().GetVal().GetColumnRef(); ref != nil && protectedName(lastName(ref)) {
			r.allowed[ref] = true
			r.add("%s is selected in a UNION, INTERSECT or EXCEPT that compares the rows: select it in one SELECT, or with UNION ALL", lastName(ref))
		}
	}
}

// protectedTarget says an item of a select list is a protected column, or every column of a table that has one.
func (r *sealedReader) protectedTarget(item *pg.Node) bool {
	val := item.GetResTarget().GetVal()
	if ref := val.GetColumnRef(); ref != nil {
		if protectedName(lastName(ref)) {
			return true
		}
		if len(ref.Fields) > 0 && ref.Fields[len(ref.Fields)-1].GetAStar() != nil {
			return len(ref.Fields) == 1 && len(r.rows) > 0 || len(ref.Fields) > 1 && r.rows[ref.Fields[len(ref.Fields)-2].GetString_().GetSval()]
		}
		return len(ref.Fields) == 1 && r.rows[lastName(ref)] && !r.isColumn(lastName(ref))
	}
	if ind := val.GetAIndirection(); ind != nil {
		return slices.ContainsFunc(ind.Indirection, func(f *pg.Node) bool { return protectedName(f.GetString_().GetSval()) || f.GetAStar() != nil })
	}
	return false
}

// positions refuses ORDER BY, GROUP BY (inside GROUPING SETS, ROLLUP and CUBE too) and DISTINCT ON by the place of a protected
// column in the select list (ORDER BY 1): the rows are sorted or compared by it all the same. A star in the list counts as the
// columns it stands for. The select list of a UNION, INTERSECT or EXCEPT is its first side's.
func (r *sealedReader) positions(n *pg.SelectStmt) {
	targets := n
	for targets.Op != pg.SetOperation_SETOP_NONE && targets.Larg != nil {
		targets = targets.Larg
	}
	places, sure := r.places(targets)
	for _, s := range n.SortClause {
		r.place("ordered", s, places, sure)
	}
	for _, g := range n.GroupClause {
		r.place("grouped", g, places, sure)
	}
	for _, d := range n.DistinctClause {
		if d != nil && d.Node != nil {
			r.place("made distinct", d, places, sure)
		}
	}
}

// place refuses one item of ORDER BY, GROUP BY or DISTINCT ON that is the place of a protected column, looking inside a grouping
// set.
func (r *sealedReader) place(clause string, node *pg.Node, places []bool, sure bool) {
	if set := node.GetGroupingSet(); set != nil {
		for _, inner := range set.Content {
			r.place(clause, inner, places, sure)
		}
		return
	}
	if node.GetSortBy() != nil {
		node = node.GetSortBy().Node
	}
	v, ok := node.GetAConst().GetVal().(*pg.A_Const_Ival)
	if !ok {
		return
	}
	switch at := int(v.Ival.GetIval()); {
	case at >= 1 && at <= len(places) && places[at-1]:
		r.add("the rows are %s by place %d of the select list, which is a protected column: they are sorted or compared by it", clause, at)
	case !sure && len(r.rows) > 0:
		r.add("the rows are %s by place %d of a select list with a star whose columns cannot be told, over a table with a protected column: name the column", clause, at)
	}
}

// places says, for each column of the select list as PostgreSQL numbers them (a star counted as the columns it stands for), whether
// it is a protected column; sure is false when a star stands for columns the model cannot list (a derived table, a function, a
// join that merges columns by name).
func (r *sealedReader) places(n *pg.SelectStmt) (places []bool, sure bool) {
	sure = true
	for _, item := range n.TargetList {
		ref := item.GetResTarget().GetVal().GetColumnRef()
		if ref == nil || len(ref.Fields) == 0 || ref.Fields[len(ref.Fields)-1].GetAStar() == nil {
			places = append(places, r.protectedTarget(item))
			continue
		}
		var cols []*ColumnInfo
		var ok bool
		if len(ref.Fields) == 1 {
			cols, ok = r.fromColumns(n.FromClause)
		} else {
			cols, ok = r.relationColumns(n.FromClause, ref.Fields[len(ref.Fields)-2].GetString_().GetSval())
		}
		if !ok {
			return places, false
		}
		for _, c := range cols {
			places = append(places, protectedName(c.Name))
		}
	}
	return places, sure
}

// fromColumns lists the columns a star over the FROM list stands for, in order, when the model can tell.
func (r *sealedReader) fromColumns(from []*pg.Node) ([]*ColumnInfo, bool) {
	var out []*ColumnInfo
	for _, item := range from {
		switch {
		case item.GetRangeVar() != nil:
			t := r.tableOf(item.GetRangeVar())
			if t == nil {
				return nil, false
			}
			out = append(out, t.Columns...)
		case item.GetJoinExpr() != nil:
			j := item.GetJoinExpr()
			if len(j.UsingClause) > 0 || j.IsNatural {
				return nil, false // the joined columns are merged: the count cannot be told by adding
			}
			cols, ok := r.fromColumns([]*pg.Node{j.Larg, j.Rarg})
			if !ok {
				return nil, false
			}
			out = append(out, cols...)
		default:
			return nil, false
		}
	}
	return out, true
}

// relationColumns lists the columns of the relation a qualified star names, by its alias or its name.
func (r *sealedReader) relationColumns(from []*pg.Node, name string) ([]*ColumnInfo, bool) {
	var found []*ColumnInfo
	ok := false
	for _, item := range from {
		visit(item.ProtoReflect(), func(m protoreflect.ProtoMessage) {
			v, is := m.(*pg.RangeVar)
			if !is || (v.Relname != name && (v.Alias == nil || v.Alias.Aliasname != name)) {
				return
			}
			if t := r.tableOf(v); t != nil {
				found, ok = t.Columns, true
			}
		})
	}
	return found, ok
}

// tableOf is the model's table a range names, or nil.
func (r *sealedReader) tableOf(v *pg.RangeVar) *TableInfo {
	if r.model == nil {
		return nil
	}
	return r.model.Table(relKey(v))
}

// wholeRow refuses a reference to the whole row of a table that has a protected column: the row by its name (t), anywhere, since
// the row is one value of a record type with the protected column inside; and t.* anywhere but as an item of the statement's own
// select list or RETURNING, where it stands for every column, each typed by its name.
func (r *sealedReader) wholeRow(ref *pg.ColumnRef) {
	if len(ref.Fields) == 0 {
		return
	}
	last := ref.Fields[len(ref.Fields)-1]
	switch {
	case len(ref.Fields) == 1 && last.GetString_() != nil && r.rows[lastName(ref)] && !r.isColumn(lastName(ref)):
	case !r.allowed[ref] && last.GetAStar() != nil && len(ref.Fields) >= 2 && r.rows[ref.Fields[len(ref.Fields)-2].GetString_().GetSval()]:
	default:
		return
	}
	r.allowed[ref] = true
	r.add("the whole row of a table with a protected column is used as a value: name the columns, so that a protected one is only selected, returned, tested IS NULL or written from a parameter")
}

// isColumn says a table the statement reads has a column of this name: then a name alone is the column, not the row.
func (r *sealedReader) isColumn(name string) bool {
	if r.model == nil {
		return false
	}
	for _, t := range r.model.Tables {
		if r.rows[t.Name] && t.Column(name) != nil {
			return true
		}
	}
	return false
}

// joinsProtected says one side of a join reads a table with a protected column.
func (r *sealedReader) joinsProtected(side *pg.Node) bool {
	found := false
	visit(side.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		if v, ok := m.(*pg.RangeVar); ok && r.hasProtected(relKey(v)) {
			found = true
		}
	})
	return found
}

// refuseNested says a protected column is selected inside a derived table, a CTE or a subquery.
func (r *sealedReader) refuseNested(n *pg.SelectStmt) {
	for _, item := range n.TargetList {
		if ref := item.GetResTarget().GetVal().GetColumnRef(); ref != nil && protectedName(lastName(ref)) {
			r.allowed[ref] = true
			r.add("%s is selected inside a derived table, a CTE or a subquery: what comes out of it can be named and used as anything, so select a protected column only in the statement itself", lastName(ref))
		}
	}
}

// sealedQueryProblems reads one statement for the rule above.
func sealedQueryProblems(where string, stmt *pg.Node, model *Model) []Finding {
	r := newSealedReader(where, stmt, model)
	visit(stmt.ProtoReflect(), r.node)
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		if ref, ok := m.(*pg.ColumnRef); ok && protectedName(lastName(ref)) && !r.allowed[ref] {
			r.add("%s is used in an expression: a protected column is only selected, returned, tested IS NULL, or written from a plain parameter; to look a row up by it, use its blind index (_bidx)", lastName(ref))
		}
	})
	return r.out
}

// insertProblems pairs the columns of an INSERT with the values written to them.
func insertProblems(n *pg.InsertStmt, assigned func(string, *pg.Node), add func(string, ...any), model *Model) {
	sel := n.SelectStmt.GetSelectStmt()
	if sel == nil {
		return
	}
	names := make([]string, 0, len(n.Cols))
	for _, c := range n.Cols {
		names = append(names, c.GetResTarget().GetName())
	}
	if sel.Op != pg.SetOperation_SETOP_NONE && slices.ContainsFunc(names, protectedName) {
		add("an INSERT of a protected column from a UNION, INTERSECT or EXCEPT: the values come from more than one SELECT and none is checked; write it from one SELECT or from VALUES")
	}
	switch {
	case len(sel.ValuesLists) > 0:
		for _, row := range sel.ValuesLists {
			items := row.GetList().GetItems()
			for i, name := range names {
				if i < len(items) {
					assigned(name, items[i])
				}
			}
		}
	default:
		for i, name := range names {
			if i < len(sel.TargetList) {
				assigned(name, sel.TargetList[i].GetResTarget().GetVal())
			}
		}
	}
	if len(names) == 0 && model != nil && slices.ContainsFunc(tableColumns(model, relKey(n.Relation)), func(c *ColumnInfo) bool { return protectedName(c.Name) }) {
		add("an INSERT with no column list into a table that has a protected column: name the columns, so that what is written to it is checked")
	}
}

// protection is which protected kinds of column a set of names holds.
type protection struct{ sealed, wrapped bool }

func (p *protection) name(n string) {
	p.sealed = p.sealed || strings.HasSuffix(n, "_sealed")
	p.wrapped = p.wrapped || strings.HasSuffix(n, "_wrapped")
}

func (p *protection) merge(o protection) {
	p.sealed, p.wrapped = p.sealed || o.sealed, p.wrapped || o.wrapped
}

// protectedUse says what a statement names of the protected kinds: columns named for them, and `*` or sqlc.embed over a table that
// has one, according to the model of the migrations.
func protectedUse(stmt *pg.Node, model *Model) protection {
	var use protection
	tables := map[string]bool{}
	star := false
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		switch n := m.(type) {
		case *pg.ColumnRef:
			use.name(lastName(n))
			star = star || (len(n.Fields) > 0 && n.Fields[len(n.Fields)-1].GetAStar() != nil)
		case *pg.ResTarget:
			use.name(n.Name)
		case *pg.RangeVar:
			tables[relKey(n)] = true
		case *pg.FuncCall:
			if name, _ := callName(n); name == "sqlc.embed" {
				star = true
			}
		}
	})
	if star && model != nil {
		for key := range tables {
			for _, c := range tableColumns(model, key) {
				use.name(c.Name)
			}
		}
	}
	return use
}

func tableColumns(model *Model, key string) []*ColumnInfo {
	if t := model.Table(key); t != nil {
		return t.Columns
	}
	return nil
}

// sqlcOverride is one override of an entry of sqlc.yaml, as far as the check reads it.
type sqlcOverride struct {
	Column string `yaml:"column"`
	GoType any    `yaml:"go_type"`
}

// overrideProblems holds an entry whose queries touch a protected column to the two overrides that give the column its type.
func overrideProblems(where string, overrides []sqlcOverride, use protection) []Finding {
	sealedType := sealedGoType
	if strings.HasPrefix(where, "modules/") {
		sealedType = moduleSealedGoType
	}
	var out []Finding
	has := func(column, goType string) bool {
		return slices.ContainsFunc(overrides, func(o sqlcOverride) bool { return o.Column == column && o.GoType == goType })
	}
	if use.sealed && !has("*.*.*_sealed", sealedType) {
		out = append(out, Finding{Rule: RuleSealedOverride, Where: where, Message: `queries of this entry read or write a column named *_sealed: its overrides must hold { column: "*.*.*_sealed", go_type: "` + sealedType + `" }, so that the generated code types every such column as a sealed value`})
	}
	if use.wrapped && !has("*.*.*_wrapped", wrappedGoType) {
		out = append(out, Finding{Rule: RuleSealedOverride, Where: where, Message: `queries of this entry read or write a column named *_wrapped: its overrides must hold { column: "*.*.*_wrapped", go_type: "` + wrappedGoType + `" }, so that the generated code types every such column as crypt.Wrapped`})
	}
	return out
}

// flowProblems is the best-effort rule that nothing protected is copied into a column in the clear: an UPDATE or an INSERT ... SELECT whose
// value for a column of class operational or public reads a column of a sensitive class. It sees what the statement names, by column name
// within the tables the statement reads, and not what a function or a view would hide.
func flowProblems(where string, stmt *pg.Node, model *Model) []Finding {
	if model == nil {
		return nil
	}
	f := &flowReader{where: where, model: model}
	switch n := stmt.Node.(type) {
	case *pg.Node_UpdateStmt:
		if target := model.Table(relKey(n.UpdateStmt.Relation)); target != nil {
			scope := scopeOf(n.UpdateStmt.Relation, n.UpdateStmt.FromClause)
			for _, t := range n.UpdateStmt.TargetList {
				f.flow(target, t.GetResTarget().GetName(), t.GetResTarget().GetVal(), scope)
			}
		}
	case *pg.Node_InsertStmt:
		f.insert(n.InsertStmt)
	}
	return f.out
}

// flowReader collects the copies of a sensitive column into a clear one that a statement makes.
type flowReader struct {
	where string
	model *Model
	out   []Finding
}

// insert reads an INSERT ... SELECT: the columns written pair with the items selected.
func (f *flowReader) insert(n *pg.InsertStmt) {
	target := f.model.Table(relKey(n.Relation))
	sel := n.SelectStmt.GetSelectStmt()
	if target == nil || sel == nil || len(sel.ValuesLists) > 0 {
		return
	}
	scope := scopeOf(nil, sel.FromClause)
	for i, c := range n.Cols {
		if i < len(sel.TargetList) {
			f.flow(target, c.GetResTarget().GetName(), sel.TargetList[i].GetResTarget().GetVal(), scope)
		}
	}
}

// flow judges one value written into one column of the target, read from the tables of the scope.
func (f *flowReader) flow(target *TableInfo, name string, val *pg.Node, scope map[string]bool) {
	col := target.Column(name)
	if col == nil || !col.Declared || col.Decl.Class.sensitive() {
		return
	}
	for _, ref := range valuesIn(val) {
		for key := range scope {
			if src := tableOf(f.model, key).Column(ref); src != nil && src.Declared && src.Decl.Class.sensitive() {
				f.out = append(f.out, Finding{Rule: RuleOperationalFlow, Where: f.where, Message: fmt.Sprintf("%s.%s (class %s) is written from %s.%s (class %s): a value derived from protected data is as protected as the data", target.Key(), name, col.Decl.Class, key, ref, src.Decl.Class)})
			}
		}
	}
}

func tableOf(model *Model, key string) *TableInfo {
	if t := model.Table(key); t != nil {
		return t
	}
	return &TableInfo{}
}

// scopeOf lists the tables a statement reads: its own, and those of its FROM clause (joins included).
func scopeOf(own *pg.RangeVar, from []*pg.Node) map[string]bool {
	scope := map[string]bool{}
	if own != nil {
		scope[relKey(own)] = true
	}
	for _, f := range from {
		visit(f.ProtoReflect(), func(m protoreflect.ProtoMessage) {
			if r, ok := m.(*pg.RangeVar); ok {
				scope[relKey(r)] = true
			}
		})
	}
	return scope
}

// loadModel reads the migrations of the kernel (the copy built into this package, which is compiled with the check that runs it)
// and of every module of the repository at root, as the runner orders them.
func loadModel(root string) (*Model, error) {
	model, _, err := loadModelFiles(root, data.KernelSource())
	return model, err
}

// loadTreeModel reads every migration from the tree at root, the kernel's included, never a copy built into a program: a program
// built once and run later (the inventory) would otherwise read migrations as old as itself.
func loadTreeModel(root string) (*Model, []data.Migration, error) {
	return loadModelFiles(root, data.Source{Name: data.KernelName, FS: os.DirFS(filepath.Join(root, "kernel", "data"))})
}

func loadModelFiles(root string, kernel data.Source) (*Model, []data.Migration, error) {
	sources, err := Discover(root)
	if err != nil {
		return nil, nil, err
	}
	files, err := data.Load(append([]data.Source{kernel}, sources...)...)
	if err != nil {
		return nil, nil, err
	}
	return BuildModel(files), files, nil
}
