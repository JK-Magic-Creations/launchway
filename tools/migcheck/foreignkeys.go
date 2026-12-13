package migcheck

import (
	"slices"

	pg "github.com/pganalyze/pg_query_go/v6"
)

type foreignKey struct {
	raw      *pg.RawStmt
	from, to string
	con      *pg.Constraint
}

// foreignKeys holds a foreign key from a new table to a table whose rows an older build may delete or update (one an earlier file
// made, a new partition of one, or a new table whose own foreign key cascades from one) to what lets the older build's write go
// on: it references the primary key, ON DELETE CASCADE and ON UPDATE CASCADE (no rule keeps a primary key from changing).
// Statements are read in any order: the rule looks at the whole file.
func (fc *fileCheck) foreignKeys(tree *pg.ParseResult) {
	if !fc.strict() || fc.contract {
		return
	}
	keys := readForeignKeys(tree)
	reached := fc.reached(keys)
	for _, k := range keys {
		if !fc.fresh[k.from] || fc.attached[k.from] || !reached[k.to] {
			continue
		}
		if k.con.FkDelAction != "c" || k.con.FkUpdAction != "c" || !fc.toPrimaryKey(k) {
			fc.tightening(k.raw, "a foreign key from %s to %s, whose rows an older build deletes and updates, would refuse those writes: reference its primary key, ON DELETE CASCADE ON UPDATE CASCADE", k.from, k.to)
		}
	}
}

// toPrimaryKey says whether a foreign key references the primary key of its table.
func (fc *fileCheck) toPrimaryKey(k foreignKey) bool {
	pk := fc.st.shape.pkeyOf(k.to)
	ref := names(k.con.PkAttrs)
	return len(pk) > 0 && (len(ref) == 0 || slices.Equal(ref, pk))
}

// reached are the tables whose rows an older build may delete or update: those an earlier file made, the new partitions of them,
// and new tables that cascade from one.
func (fc *fileCheck) reached(keys []foreignKey) map[string]bool {
	out := map[string]bool{}
	for t := range fc.st.tables {
		if fc.existing(t) {
			out[t] = true
		}
	}
	for t := range fc.attached {
		out[t] = true
	}
	for grew := true; grew; {
		grew = false
		for _, k := range keys {
			if !out[k.from] && out[k.to] && (k.con.FkDelAction == "c" || k.con.FkUpdAction == "c") {
				out[k.from], grew = true, true
			}
		}
	}
	return out
}

// readForeignKeys collects the foreign keys the file's statements write, on new tables and old.
func readForeignKeys(tree *pg.ParseResult) []foreignKey {
	var out []foreignKey
	add := func(raw *pg.RawStmt, key string, n *pg.Node) {
		cons := []*pg.Constraint{n.GetConstraint()}
		if def := n.GetColumnDef(); def != nil {
			cons = cons[:0]
			for _, c := range def.Constraints {
				cons = append(cons, c.GetConstraint())
			}
		}
		for _, con := range cons {
			if con.GetContype() == pg.ConstrType_CONSTR_FOREIGN {
				out = append(out, foreignKey{raw: raw, from: key, to: relKey(con.Pktable), con: con})
			}
		}
	}
	for _, raw := range tree.Stmts {
		switch n := raw.Stmt.Node.(type) {
		case *pg.Node_CreateStmt:
			for _, elt := range n.CreateStmt.TableElts {
				add(raw, relKey(n.CreateStmt.Relation), elt)
			}
		case *pg.Node_AlterTableStmt:
			for _, c := range n.AlterTableStmt.Cmds {
				if cmd := c.GetAlterTableCmd(); cmd != nil && (cmd.Subtype == pg.AlterTableType_AT_AddColumn || cmd.Subtype == pg.AlterTableType_AT_AddConstraint) {
					add(raw, relKey(n.AlterTableStmt.Relation), cmd.Def)
				}
			}
		}
	}
	return out
}
