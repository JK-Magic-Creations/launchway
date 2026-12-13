package migcheck

import (
	"strconv"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// The evaluation of a CHECK on the row an older build inserts: each column the CHECK reads holds its default, or NULL. A CHECK
// passes a row when it is true or NULL. The evaluator knows constants of three kinds (integers, text and booleans), casts of them to
// a type of the same kind, comparisons, AND, OR, NOT and IS [NOT] NULL, with SQL's three-valued logic. Anything else, or values of
// two kinds compared, cannot be proved, and a CHECK that cannot be proved to pass is judged a tightening.

// valueKind is the kind of a value the evaluator knows.
type valueKind int

const (
	kindNull valueKind = iota
	kindInt
	kindText
	kindBool
)

// value is a constant: NULL, an integer, a text or a boolean.
type value struct {
	kind valueKind
	i    int64
	s    string
	b    bool
}

// passes says whether a CHECK of expr is proved to pass the row whose columns hold row (a column absent from row is NULL).
func passes(expr *pg.Node, row map[string]*pg.Node) bool {
	v, ok := evaluate(expr, row, 0)
	return ok && (v.kind == kindNull || v.kind == kindBool && v.b)
}

// evalDepth bounds the evaluation of a default that names another expression.
const evalDepth = 32

func evaluate(n *pg.Node, row map[string]*pg.Node, depth int) (value, bool) {
	if n == nil || depth > evalDepth {
		return value{}, false
	}
	switch e := n.Node.(type) {
	case *pg.Node_AConst:
		return constant(e.AConst)
	case *pg.Node_TypeCast:
		v, ok := evaluate(e.TypeCast.Arg, row, depth+1)
		if !ok {
			return value{}, false
		}
		return cast(v, e.TypeCast.TypeName)
	case *pg.Node_ColumnRef:
		cols := columnRefs(n)
		if len(cols) != 1 {
			return value{}, false
		}
		def, ok := row[cols[0]]
		if !ok || def == nil {
			return value{kind: kindNull}, true
		}
		return evaluate(def, map[string]*pg.Node{}, depth+1)
	case *pg.Node_NullTest:
		v, ok := evaluate(e.NullTest.Arg, row, depth+1)
		if !ok {
			return value{}, false
		}
		isNull := v.kind == kindNull
		if e.NullTest.Nulltesttype == pg.NullTestType_IS_NOT_NULL {
			isNull = !isNull
		}
		return value{kind: kindBool, b: isNull}, true
	case *pg.Node_BoolExpr:
		return logic(e.BoolExpr, row, depth)
	case *pg.Node_AExpr:
		return compare(e.AExpr, row, depth)
	}
	return value{}, false
}

func constant(c *pg.A_Const) (value, bool) {
	switch {
	case c.Isnull:
		return value{kind: kindNull}, true
	case c.GetIval() != nil:
		return value{kind: kindInt, i: int64(c.GetIval().GetIval())}, true
	case c.GetSval() != nil:
		return value{kind: kindText, s: c.GetSval().GetSval()}, true
	case c.GetBoolval() != nil:
		return value{kind: kindBool, b: c.GetBoolval().GetBoolval()}, true
	}
	return value{}, false
}

// cast casts a constant to an integer, text or boolean type; a cast to any other type, or one that would fail, cannot be proved.
func cast(v value, t *pg.TypeName) (value, bool) {
	if t == nil || len(t.ArrayBounds) > 0 || len(t.Names) == 0 {
		return value{}, false
	}
	name := t.Names[len(t.Names)-1].GetString_().GetSval()
	if v.kind == kindNull {
		return v, true
	}
	switch name {
	case "int2", "int4", "int8":
		if v.kind == kindText {
			i, err := strconv.ParseInt(v.s, 10, 64)
			return value{kind: kindInt, i: i}, err == nil
		}
		return v, v.kind == kindInt
	case "text", "varchar":
		return v, v.kind == kindText
	case "bool":
		if v.kind == kindText {
			b, err := strconv.ParseBool(v.s)
			return value{kind: kindBool, b: b}, err == nil
		}
		return v, v.kind == kindBool
	}
	return value{}, false
}

func logic(e *pg.BoolExpr, row map[string]*pg.Node, depth int) (value, bool) {
	var vals []value
	for _, a := range e.Args {
		v, ok := evaluate(a, row, depth+1)
		if !ok || v.kind != kindBool && v.kind != kindNull {
			return value{}, false
		}
		vals = append(vals, v)
	}
	switch e.Boolop {
	case pg.BoolExprType_NOT_EXPR:
		if len(vals) != 1 {
			return value{}, false
		}
		if vals[0].kind == kindNull {
			return vals[0], true
		}
		return value{kind: kindBool, b: !vals[0].b}, true
	case pg.BoolExprType_AND_EXPR:
		return fold(vals, false), len(vals) > 0
	case pg.BoolExprType_OR_EXPR:
		return fold(vals, true), len(vals) > 0
	}
	return value{}, false
}

// fold is AND (decisive false) or OR (decisive true) over values, in three-valued logic.
func fold(vals []value, decisive bool) value {
	sawNull := false
	for _, v := range vals {
		if v.kind == kindNull {
			sawNull = true
		} else if v.b == decisive {
			return value{kind: kindBool, b: decisive}
		}
	}
	if sawNull {
		return value{kind: kindNull}
	}
	return value{kind: kindBool, b: !decisive}
}

func compare(e *pg.A_Expr, row map[string]*pg.Node, depth int) (value, bool) {
	if e.Kind != pg.A_Expr_Kind_AEXPR_OP || len(e.Name) != 1 {
		return value{}, false
	}
	op := e.Name[0].GetString_().GetSval()
	l, lok := evaluate(e.Lexpr, row, depth+1)
	r, rok := evaluate(e.Rexpr, row, depth+1)
	if !lok || !rok {
		return value{}, false
	}
	if l.kind == kindNull || r.kind == kindNull {
		return value{kind: kindNull}, true
	}
	if l.kind != r.kind {
		return value{}, false
	}
	c, ok := order(l, r, op)
	if !ok {
		return value{}, false
	}
	return value{kind: kindBool, b: c}, true
}

// order compares two values of one kind with a comparison operator; booleans compare only for equality, and texts only for
// equality unless they are equal (only equality is the same in every collation).
func order(l, r value, op string) (bool, bool) {
	equality := op == "=" || op == "<>" || op == "!="
	var cmp int
	switch l.kind {
	case kindInt:
		cmp = intOrder(l.i, r.i)
	case kindText:
		if l.s != r.s {
			cmp = 1
		}
	case kindBool:
		if l.b != r.b {
			cmp = 1
		}
	}
	if !equality && l.kind != kindInt && cmp != 0 || l.kind == kindBool && !equality {
		return false, false
	}
	return apply(op, cmp)
}

// apply reads a comparison operator against the order of two values.
func apply(op string, cmp int) (bool, bool) {
	switch op {
	case "=":
		return cmp == 0, true
	case "<>", "!=":
		return cmp != 0, true
	case "<":
		return cmp < 0, true
	case "<=":
		return cmp <= 0, true
	case ">":
		return cmp > 0, true
	case ">=":
		return cmp >= 0, true
	}
	return false, false
}

func intOrder(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
