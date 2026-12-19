package migcheck

import (
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// indexKeyTypes are the types an index on an older table may have as a key or an included column: each value is small and of a
// fixed size, so no row an older build writes is too large for a b-tree. The column types a migration may use hold no bounded text
// type, so text, bytea, jsonb, numeric and arrays are never keys there, whatever CHECK they carry.
func indexKeyTypes() map[string]bool {
	return map[string]bool{"uuid": true, "bool": true, "int2": true, "int4": true, "int8": true, "date": true, "timestamptz": true}
}

// olderTableIndex says why an index that is not unique, built on a table an older build writes, could make that build's insert
// fail, or "": it is a b-tree, its keys and included columns are plain columns of a type on indexKeyTypes, and its predicate is a
// list of tests that cannot raise.
func (fc *fileCheck) olderTableIndex(key string, s *pg.IndexStmt) string {
	if s.AccessMethod != "" && s.AccessMethod != "btree" {
		return "is a " + s.AccessMethod + " index, whose entries can be larger than an index row holds"
	}
	for _, p := range append(append([]*pg.Node{}, s.IndexParams...), s.IndexIncludingParams...) {
		e := p.GetIndexElem()
		if e == nil || e.Name == "" {
			return "has an expression for a key, which is worked out for every row written"
		}
		if t, ok := fc.st.shape.typeOf(key, e.Name); !ok || t.typmod || !indexKeyTypes()[t.name] {
			return "has the column " + e.Name + ", which is not of a small fixed-size type (uuid, bool, int2, int4, int8, date, timestamptz), so a value can be too large for the index"
		}
	}
	if s.WhereClause != nil && !fc.safePredicate(key, s.WhereClause) {
		return "has a predicate other than column IS [NOT] NULL or a column compared with a literal of its own type"
	}
	return ""
}

// safePredicate says whether an index predicate cannot raise: tests of the form column IS [NOT] NULL, or a column compared with a
// literal of the column's own type, joined by AND.
func (fc *fileCheck) safePredicate(key string, e *pg.Node) bool {
	switch n := e.GetNode().(type) {
	case *pg.Node_BoolExpr:
		if n.BoolExpr.Boolop != pg.BoolExprType_AND_EXPR {
			return false
		}
		for _, a := range n.BoolExpr.Args {
			if !fc.safePredicate(key, a) {
				return false
			}
		}
		return true
	case *pg.Node_NullTest:
		return plainColumn(n.NullTest.Arg) != ""
	case *pg.Node_AExpr:
		x := n.AExpr
		if x.Kind != pg.A_Expr_Kind_AEXPR_OP || len(x.Name) != 1 {
			return false
		}
		switch x.Name[0].GetString_().GetSval() {
		case "=", "<>", "<", "<=", ">", ">=":
		default:
			return false
		}
		col, lit := plainColumn(x.Lexpr), x.Rexpr.GetAConst()
		t, ok := fc.st.shape.typeOf(key, col)
		return col != "" && lit != nil && ok && !t.typmod && constFits(t.name, lit)
	}
	return false
}

// plainColumn is the name of a column an expression is, unqualified, or "".
func plainColumn(e *pg.Node) string {
	ref := e.GetColumnRef()
	if ref == nil || len(ref.Fields) != 1 {
		return ""
	}
	return ref.Fields[0].GetString_().GetSval()
}

// follow moves what the check knows of a table or column to the name a rename gives it, so a later file still finds it.
func (fc *fileCheck) follow(s *pg.RenameStmt) {
	if s.Relation == nil {
		return
	}
	from := s.Relation.Schemaname + "." + s.Relation.Relname
	if s.RenameType == pg.ObjectType_OBJECT_COLUMN {
		fc.st.shape.renameColumn(from, s.Subname, s.Newname)
		moveKey(fc.added, from+"."+s.Subname, from+"."+s.Newname)
		return
	}
	to := s.Relation.Schemaname + "." + s.Newname
	for _, m := range []map[string]bool{fc.st.tables, fc.fresh, fc.partitioned, fc.st.partitioned, fc.attached} {
		moveKey(m, from, to)
	}
	movePrefix(fc.added, from, to)
	fc.st.shape.renameTable(from, to)
}

// dropped forgets a dropped column's type, and a dropped primary key.
func (s shapes) dropped(key string, cmd *pg.AlterTableCmd) {
	if cmd.Subtype == pg.AlterTableType_AT_DropConstraint {
		if _, table, _ := strings.Cut(key, "."); cmd.Name == table+"_pkey" {
			delete(s.pkeys, key)
		}
		delete(s.checks, key+"."+cmd.Name)
		return
	}
	delete(s.types, key+"."+cmd.Name)
}
