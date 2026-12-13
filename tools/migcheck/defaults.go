package migcheck

import (
	"strconv"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// columnType is the type of a column as typedDefault reads it: its name, or empty when it carries a modifier or array bounds, or a
// schema other than pg_catalog.
func columnType(t *pg.TypeName) string {
	if t == nil || len(t.Names) == 0 || len(t.Typmods) > 0 || len(t.ArrayBounds) > 0 || t.Setof || t.PctType {
		return ""
	}
	if len(t.Names) > 2 || (len(t.Names) == 2 && t.Names[0].GetString_().GetSval() != "pg_catalog") {
		return ""
	}
	return t.Names[len(t.Names)-1].GetString_().GetSval()
}

// integerRange is the range of each integer type.
func integerRange(typ string) (lo, hi int64, ok bool) {
	switch typ {
	case "int2":
		return -1 << 15, 1<<15 - 1, true
	case "int4":
		return -1 << 31, 1<<31 - 1, true
	case "int8":
		return -1 << 63, 1<<63 - 1, true
	}
	return 0, 0, false
}

// clockDefaults are the functions a timestamptz column added to a table with rows may default to: the time of the transaction.
func clockDefaults() map[string]bool {
	return map[string]bool{"now": true, "transaction_timestamp": true}
}

// typedDefault refuses the default of a column added to a table an older build writes unless it is on the closed list for the
// column's type: the older build's inserts store it, so it must be a value of the column's own type as written, with no cast.
func (fc *fileCheck) typedDefault(raw *pg.RawStmt, key, col, typ string, e *pg.Node) {
	if !defaultFits(typ, e) {
		fc.add(RuleColumnDefault, raw, "the default of %s.%s, added to a table an older build writes, is not on the list for its type: an integer literal in range on int2, int4 or int8, true or false on bool, a string literal on text, '{}' or '[]' on jsonb, now() or CURRENT_TIMESTAMP on timestamptz, with no cast", key, col)
	}
}

// defaultFits says whether a default is on the closed list for the type.
func defaultFits(typ string, e *pg.Node) bool {
	switch n := e.GetNode().(type) {
	case *pg.Node_AConst:
		return constFits(typ, n.AConst)
	case *pg.Node_FuncCall:
		f := n.FuncCall
		return typ == "timestamptz" && len(f.Funcname) == 1 && len(f.Args) == 0 && !f.AggStar && f.Over == nil &&
			clockDefaults()[f.Funcname[0].GetString_().GetSval()]
	case *pg.Node_SqlvalueFunction:
		return typ == "timestamptz" && n.SqlvalueFunction.Op == pg.SQLValueFunctionOp_SVFOP_CURRENT_TIMESTAMP
	}
	return false
}

// constFits says whether a literal is a value of the type as written: no NULL (write no default), no text for a number.
func constFits(typ string, c *pg.A_Const) bool {
	if c.Isnull {
		return false
	}
	switch v := c.Val.(type) {
	case *pg.A_Const_Ival:
		lo, hi, ok := integerRange(typ)
		return ok && int64(v.Ival.Ival) >= lo && int64(v.Ival.Ival) <= hi
	case *pg.A_Const_Fval:
		// An integer too long for int4 is read as a float literal: only int8 holds it, when it is digits that fit.
		n, err := strconv.ParseInt(v.Fval.Fval, 10, 64)
		lo, hi, ok := integerRange(typ)
		return err == nil && ok && typ == "int8" && n >= lo && n <= hi
	case *pg.A_Const_Boolval:
		return typ == "bool"
	case *pg.A_Const_Sval:
		switch typ {
		case "text":
			return true
		case "jsonb":
			return v.Sval.Sval == "{}" || v.Sval.Sval == "[]"
		}
	}
	return false
}
