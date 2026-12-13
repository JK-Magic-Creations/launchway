package migcheck

import (
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// shapes is what the rules for older tables read of the tables a source made: each table's primary key, the type of each column,
// the length a CHECK holds a column to, and the parent of each partition. It follows renames.
type shapes struct {
	pkeys    map[string][]string // schema.table: the columns of its primary key
	types    map[string]colType  // schema.table.column
	bounds   map[string]int      // schema.table.column: the most bytes a CHECK lets it hold
	boundBy  map[string]string   // schema.table.constraint: the column whose bound it is
	parentOf map[string]string   // schema.table of a partition: its parent
}

// colType is the type of a column: its name, and whether it carries a modifier (numeric(p, s)).
type colType struct {
	name   string
	typmod bool
}

func newShapes() shapes {
	return shapes{pkeys: map[string][]string{}, types: map[string]colType{}, bounds: map[string]int{}, boundBy: map[string]string{}, parentOf: map[string]string{}}
}

// column records the type of a column and the constraints written with it.
func (s shapes) column(key string, def *pg.ColumnDef) {
	if def.TypeName != nil && len(def.TypeName.Names) > 0 && len(def.TypeName.ArrayBounds) == 0 {
		s.types[key+"."+def.Colname] = colType{name: def.TypeName.Names[len(def.TypeName.Names)-1].GetString_().GetSval(), typmod: len(def.TypeName.Typmods) > 0}
	}
	for _, c := range def.Constraints {
		s.constraint(key, c.GetConstraint(), def.Colname)
	}
}

// constraint records a primary key, and the bound a length CHECK puts on a column.
func (s shapes) constraint(key string, con *pg.Constraint, inline string) {
	switch con.GetContype() {
	case pg.ConstrType_CONSTR_PRIMARY:
		s.pkeys[key] = orInline(names(con.Keys), inline)
	case pg.ConstrType_CONSTR_CHECK:
		col, bytes := lengthBound(con.RawExpr)
		if col == "" || (inline != "" && col != inline) {
			return
		}
		if old, ok := s.bounds[key+"."+col]; !ok || bytes < old {
			s.bounds[key+"."+col] = bytes
		}
		if con.Conname != "" {
			s.boundBy[key+"."+con.Conname] = col
		}
	}
}

// dropConstraint forgets the bound a dropped CHECK put on a column.
func (s shapes) dropConstraint(key, name string) {
	if col, ok := s.boundBy[key+"."+name]; ok {
		delete(s.bounds, key+"."+col)
		delete(s.boundBy, key+"."+name)
	}
	if _, table, _ := strings.Cut(key, "."); name == table+"_pkey" {
		delete(s.pkeys, key)
	}
}

// lengthBound reads a CHECK that bounds the length of one column: length(col), char_length(col) (four bytes a character) or
// octet_length(col) compared with < or <= to a whole number, alone or in an AND. It returns the column and the most bytes.
func lengthBound(e *pg.Node) (string, int) {
	if b := e.GetBoolExpr(); b != nil && b.Boolop == pg.BoolExprType_AND_EXPR {
		for _, a := range b.Args {
			if col, n := lengthBound(a); col != "" {
				return col, n
			}
		}
		return "", 0
	}
	return boundTest(e.GetAExpr())
}

// boundTest reads one test fn(col) < n or fn(col) <= n of a length bound.
func boundTest(x *pg.A_Expr) (string, int) {
	if x == nil || x.Kind != pg.A_Expr_Kind_AEXPR_OP || len(x.Name) != 1 {
		return "", 0
	}
	op := x.Name[0].GetString_().GetSval()
	f, lim := x.Lexpr.GetFuncCall(), x.Rexpr.GetAConst().GetIval()
	if f == nil || lim == nil || (op != "<" && op != "<=") || len(f.Funcname) != 1 || len(f.Args) != 1 {
		return "", 0
	}
	col := plainColumn(f.Args[0])
	n := int(lim.Ival)
	if op == "<" {
		n--
	}
	switch f.Funcname[0].GetString_().GetSval() {
	case "octet_length":
	case "length", "char_length":
		n *= 4
	default:
		return "", 0
	}
	return col, n
}

// root is the table a partition belongs to: its parent's parent, up to the table that is no partition.
func (s shapes) root(key string) string {
	for seen := 0; s.parentOf[key] != "" && seen < 64; seen++ {
		key = s.parentOf[key]
	}
	return key
}

// typeOf is the type of a column, read on the partition's root when the table is a partition.
func (s shapes) typeOf(key, col string) (colType, bool) {
	t, ok := s.types[s.root(key)+"."+col]
	if !ok {
		t, ok = s.types[key+"."+col]
	}
	return t, ok
}

// boundOf is the bound a CHECK puts on a column, on the table or the partition's root.
func (s shapes) boundOf(key, col string) (int, bool) {
	for _, k := range []string{key, s.root(key)} {
		if n, ok := s.bounds[k+"."+col]; ok {
			return n, true
		}
	}
	return 0, false
}

// pkeyOf is the primary key of a table, or of the partition's root.
func (s shapes) pkeyOf(key string) []string {
	if pk := s.pkeys[key]; len(pk) > 0 {
		return pk
	}
	return s.pkeys[s.root(key)]
}

// renameTable moves everything known of a table to its new name.
func (s shapes) renameTable(from, to string) {
	moveKey(s.pkeys, from, to)
	moveKey(s.parentOf, from, to)
	for k, v := range s.parentOf {
		if v == from {
			s.parentOf[k] = to
		}
	}
	movePrefix(s.types, from, to)
	movePrefix(s.bounds, from, to)
	movePrefix(s.boundBy, from, to)
}

// renameColumn moves what is known of a column to its new name.
func (s shapes) renameColumn(key, from, to string) {
	moveKey(s.types, key+"."+from, key+"."+to)
	moveKey(s.bounds, key+"."+from, key+"."+to)
	for k, v := range s.boundBy {
		if v == from && strings.HasPrefix(k, key+".") {
			s.boundBy[k] = to
		}
	}
	if i := slices.Index(s.pkeys[key], from); i >= 0 {
		s.pkeys[key][i] = to
	}
}

func moveKey[V any](m map[string]V, from, to string) {
	if v, ok := m[from]; ok {
		delete(m, from)
		m[to] = v
	}
}

func movePrefix[V any](m map[string]V, from, to string) {
	var keys []string
	for k := range m {
		if strings.HasPrefix(k, from+".") {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		moveKey(m, k, to+"."+strings.TrimPrefix(k, from+"."))
	}
}
