package migcheck

import (
	"fmt"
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
}

// newSealedReader finds the nested SELECTs and the derived sources of a statement.
func newSealedReader(where string, stmt *pg.Node, model *Model) *sealedReader {
	r := &sealedReader{where: where, model: model, allowed: map[*pg.ColumnRef]bool{}, nested: map[*pg.SelectStmt]bool{}, derived: map[string]bool{}}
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
			}
		case *pg.CommonTableExpr:
			mark(n.Ctequery)
			r.derived[n.Ctename] = true
		case *pg.SubLink:
			mark(n.Subselect)
		case *pg.RangeFunction:
			r.fromDerived = true
			if n.Alias != nil {
				r.derived[n.Alias.Aliasname] = true
			}
		}
	})
	visit(stmt.ProtoReflect(), func(m protoreflect.ProtoMessage) {
		if v, ok := m.(*pg.RangeVar); ok && v.Schemaname == "" && r.derived[v.Relname] {
			r.fromDerived = true
		}
	})
	return r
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

// node reads the statement forms that carry the allowed uses.
func (r *sealedReader) node(m protoreflect.ProtoMessage) {
	switch n := m.(type) {
	case *pg.SelectStmt:
		if r.nested[n] {
			r.refuseNested(n)
		} else {
			r.allowAll(n.TargetList)
		}
	case *pg.NullTest:
		r.allow(n.Arg)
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
	var out []Finding
	has := func(column, goType string) bool {
		return slices.ContainsFunc(overrides, func(o sqlcOverride) bool { return o.Column == column && o.GoType == goType })
	}
	if use.sealed && !has("*.*.*_sealed", sealedGoType) {
		out = append(out, Finding{Rule: RuleSealedOverride, Where: where, Message: `queries of this entry read or write a column named *_sealed: its overrides must hold { column: "*.*.*_sealed", go_type: "` + sealedGoType + `" }, so that the generated code types every such column as crypt.Sealed`})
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

// loadModel reads the migrations of the kernel and of every module of the repository at root, as the runner orders them.
func loadModel(root string) (*Model, error) {
	model, _, err := loadModelFiles(root)
	return model, err
}

func loadModelFiles(root string) (*Model, []data.Migration, error) {
	sources, err := Discover(root)
	if err != nil {
		return nil, nil, err
	}
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		return nil, nil, err
	}
	return BuildModel(files), files, nil
}
