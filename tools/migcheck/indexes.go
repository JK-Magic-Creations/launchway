package migcheck

import (
	pg "github.com/pganalyze/pg_query_go/v6"
)

// btreeKeyBytes is the most bytes the columns of a b-tree index on an older table may hold together: under the size of an index
// row PostgreSQL refuses (2704 bytes), with room for the row's header and the fixed-size columns.
const btreeKeyBytes = 2000

// fixedSize are the types whose values have a fixed, small size.
func fixedSize() map[string]bool {
	return map[string]bool{"uuid": true, "bool": true, "int2": true, "int4": true, "int8": true, "float4": true, "float8": true,
		"date": true, "timestamptz": true, "interval": true}
}

// olderTableIndex says why an index that is not unique, built on a table an older build writes, could make that build's insert
// fail, or "": its keys are plain columns, its predicate is a list of tests that cannot raise, and a b-tree's columns are of fixed
// size or held by a CHECK to a length its rows fit in.
func (fc *fileCheck) olderTableIndex(key string, s *pg.IndexStmt) string {
	var cols []string
	for _, p := range append(append([]*pg.Node{}, s.IndexParams...), s.IndexIncludingParams...) {
		e := p.GetIndexElem()
		if e == nil || e.Name == "" {
			return "has an expression for a key, which is worked out for every row written"
		}
		cols = append(cols, e.Name)
	}
	if s.WhereClause != nil && !fc.safePredicate(key, s.WhereClause) {
		return "has a predicate other than column IS [NOT] NULL or a column compared with a literal of its own type"
	}
	if s.AccessMethod != "" && s.AccessMethod != "btree" {
		return ""
	}
	total := 0
	for _, c := range cols {
		t, ok := fc.st.shape.typeOf(key, c)
		switch {
		case !ok:
			return "has a key column " + c + " whose type the check does not know"
		case fixedSize()[t.name]:
		case t.name == "numeric" && t.typmod:
			total += 512
		default:
			n, bounded := fc.st.shape.boundOf(key, c)
			if !bounded {
				return "has a b-tree key on " + c + ", whose length nothing bounds, so a long value is too large for the index"
			}
			total += n
		}
	}
	if total > btreeKeyBytes {
		return "has b-tree keys whose bounds add up to more than an index row holds"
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

// dropped forgets a dropped column's type and bound, and a dropped constraint's bound or key.
func (s shapes) dropped(key string, cmd *pg.AlterTableCmd) {
	if cmd.Subtype == pg.AlterTableType_AT_DropConstraint {
		s.dropConstraint(key, cmd.Name)
		return
	}
	delete(s.types, key+"."+cmd.Name)
	delete(s.bounds, key+"."+cmd.Name)
}
