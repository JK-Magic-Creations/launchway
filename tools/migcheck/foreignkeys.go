package migcheck

import (
	"slices"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// fileKeys is what the foreign-key rule reads of one expanding file: the foreign keys of its new tables, which of their columns are
// NOT NULL, and which a CHECK reads.
type fileKeys struct {
	keys    []foreignKey
	notNull map[string]bool // schema.table.column
	checked map[string]bool // schema.table.column read by a CHECK of the table
}

type foreignKey struct {
	raw      *pg.RawStmt
	from, to string
	con      *pg.Constraint
	cols     []string
}

// foreignKeys holds a foreign key from a new table to a table whose rows an older build may delete to an action that lets the
// delete go on: ON DELETE CASCADE, or ON DELETE SET NULL on columns that are nullable and that no CHECK of the table reads. An
// older build may delete the rows of a table an earlier file made, and of a new table whose own foreign key cascades from one.
// Statements are read in any order: the rule looks at the whole file.
func (fc *fileCheck) foreignKeys(tree *pg.ParseResult) {
	if !fc.strict() || fc.contract {
		return
	}
	fk := fileKeys{notNull: map[string]bool{}, checked: map[string]bool{}}
	fk.read(tree)
	deletable := fc.deletable(fk.keys)
	for _, k := range fk.keys {
		if !fc.fresh[k.from] || fc.attached[k.from] || !deletable[k.to] {
			continue
		}
		if !fk.letsDeleteGoOn(k) {
			fc.tightening(k.raw, "a foreign key from %s to %s, whose rows an older build may delete, would refuse that delete: make it ON DELETE CASCADE, or ON DELETE SET NULL on nullable columns no CHECK reads", k.from, k.to)
		}
	}
}

// read collects the foreign keys, NOT NULL columns and CHECKed columns of every table the file's statements touch.
func (fk *fileKeys) read(tree *pg.ParseResult) {
	for _, raw := range tree.Stmts {
		switch n := raw.Stmt.Node.(type) {
		case *pg.Node_CreateStmt:
			key := relKey(n.CreateStmt.Relation)
			for _, elt := range n.CreateStmt.TableElts {
				fk.element(raw, key, elt)
			}
		case *pg.Node_AlterTableStmt:
			key := relKey(n.AlterTableStmt.Relation)
			for _, c := range n.AlterTableStmt.Cmds {
				cmd := c.GetAlterTableCmd()
				switch {
				case cmd == nil:
				case cmd.Subtype == pg.AlterTableType_AT_SetNotNull:
					fk.notNull[key+"."+cmd.Name] = true
				case cmd.Subtype == pg.AlterTableType_AT_AddColumn || cmd.Subtype == pg.AlterTableType_AT_AddConstraint:
					fk.element(raw, key, cmd.Def)
				}
			}
		}
	}
}

// deletable are the tables whose rows an older build may delete: those an earlier file made, and new ones that cascade from one.
func (fc *fileCheck) deletable(keys []foreignKey) map[string]bool {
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
			if !out[k.from] && out[k.to] && k.con.FkDelAction == "c" {
				out[k.from], grew = true, true
			}
		}
	}
	return out
}

// letsDeleteGoOn says whether the action of a foreign key lets a delete of the row it references go on.
func (fk *fileKeys) letsDeleteGoOn(k foreignKey) bool {
	switch k.con.FkDelAction {
	case "c":
		return true
	case "n":
		cols := k.cols
		if set := names(k.con.FkDelSetCols); len(set) > 0 {
			cols = set
		}
		return !slices.ContainsFunc(cols, func(c string) bool { return fk.notNull[k.from+"."+c] || fk.checked[k.from+"."+c] })
	}
	return false
}

// element reads a column or a constraint of a table.
func (fk *fileKeys) element(raw *pg.RawStmt, key string, n *pg.Node) {
	if def := n.GetColumnDef(); def != nil {
		if def.IsNotNull {
			fk.notNull[key+"."+def.Colname] = true
		}
		for _, c := range def.Constraints {
			fk.constraint(raw, key, c.GetConstraint(), def.Colname)
		}
		return
	}
	fk.constraint(raw, key, n.GetConstraint(), "")
}

func (fk *fileKeys) constraint(raw *pg.RawStmt, key string, con *pg.Constraint, inline string) {
	if con == nil {
		return
	}
	switch con.Contype {
	case pg.ConstrType_CONSTR_NOTNULL:
		fk.notNull[key+"."+inline] = true
	case pg.ConstrType_CONSTR_PRIMARY:
		for _, c := range orInline(names(con.Keys), inline) {
			fk.notNull[key+"."+c] = true
		}
	case pg.ConstrType_CONSTR_CHECK:
		cols := columnRefs(con.RawExpr)
		if inline != "" {
			cols = append(cols, inline)
		}
		for _, c := range cols {
			fk.checked[key+"."+c] = true
		}
	case pg.ConstrType_CONSTR_FOREIGN:
		fk.keys = append(fk.keys, foreignKey{raw: raw, from: key, to: relKey(con.Pktable), con: con, cols: orInline(names(con.FkAttrs), inline)})
	}
}
