package migcheck

import (
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// shapes is what the rules for older tables read of the tables a source made: each table's primary key, the type of each column,
// and the parent of each partition. It follows renames.
type shapes struct {
	pkeys    map[string][]string // schema.table: the columns of its primary key
	types    map[string]colType  // schema.table.column
	parentOf map[string]string   // schema.table of a partition: its parent
	// partIndexes are the indexes of partitioned tables, schema.index to schema.table. PostgreSQL gives every partition of the
	// table, one made later included, an index of the same definition attached to it, so no file names those.
	partIndexes map[string]string
	// checks are the CHECKs that list the words of a column (see widen.go), schema.table.constraint to their list.
	checks map[string]wordList
}

// colType is the type of a column: its name, and whether it carries a modifier (numeric(p, s)).
type colType struct {
	name   string
	typmod bool
}

func newShapes() shapes {
	return shapes{pkeys: map[string][]string{}, types: map[string]colType{}, parentOf: map[string]string{}, partIndexes: map[string]string{}, checks: map[string]wordList{}}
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

// constraint records a primary key.
func (s shapes) constraint(key string, con *pg.Constraint, inline string) {
	if con.GetContype() == pg.ConstrType_CONSTR_PRIMARY {
		s.pkeys[key] = orInline(names(con.Keys), inline)
	}
	if con.GetContype() == pg.ConstrType_CONSTR_CHECK && con.Conname != "" {
		if list, ok := wordsOf(con.RawExpr); ok {
			s.checks[key+"."+con.Conname] = list
		}
	}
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
	for k, v := range s.partIndexes {
		if v == from {
			s.partIndexes[k] = to
		}
	}
	movePrefix(s.types, from, to)
	forgetPrefix(s.checks, from)
}

// renameColumn moves what is known of a column to its new name.
func (s shapes) renameColumn(key, from, to string) {
	moveKey(s.types, key+"."+from, key+"."+to)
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

// forgetPrefix removes what is known of a table's columns or constraints, so nothing read of it is taken for the table that now has its name.
func forgetPrefix[V any](m map[string]V, table string) {
	for k := range m {
		if strings.HasPrefix(k, table+".") {
			delete(m, k)
		}
	}
}
