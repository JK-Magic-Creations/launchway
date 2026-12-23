package core

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// foreignKey is a foreign key from one table to another, or to itself: tables are named schema.table.
type foreignKey struct {
	name, child, parent string
	// cascades is true when deleting the row referred to deletes the rows that refer to it.
	// deferred is true when the key is checked at the end of the transaction (DEFERRABLE INITIALLY DEFERRED, and not ON DELETE
	// RESTRICT, which PostgreSQL never puts off).
	cascades, deferred bool
	// paired is true when the key holds a row to a row of its own Organization.
	paired bool
}

// sweepStep is what the sweep empties at one time: one table, or the tables of a circle of deferred keys, which only one
// transaction for all of them can empty.
type sweepStep struct {
	tables []Table
	// whole is true when the rows go in one statement for each table, not in batches: a table that refers to itself, whose rows a
	// batch could leave referring to rows it removed, or a circle of tables. A single table that refers to itself loses the rows
	// nobody refers to in batches first, so only rows that refer to each other in a circle are left for the one statement.
	whole bool
	// selfReferring is true when the step is one table that has a key to itself.
	selfReferring bool
}

// foreignKeys reads the foreign keys from the catalogue.
func (c *Cell) foreignKeys(ctx context.Context) ([]foreignKey, error) {
	var out []foreignKey
	err := c.housekeep(ctx, true, func(ctx context.Context, tx data.DBTX) error {
		rows, err := tenancydb.New(tx).ListForeignKeys(ctx)
		for _, r := range rows {
			out = append(out, foreignKey{name: r.Name, child: r.ChildSchema + "." + r.ChildTable, parent: r.ParentSchema + "." + r.ParentTable,
				cascades: r.OnDelete == "c", deferred: r.IsDeferred && r.OnDelete != "r", paired: r.IsPaired})
		}
		return err
	})
	return out, err
}

// sweepOrder is the order in which the tables are emptied: a table after every table of the list that refers to it, and otherwise
// in the order given. A key that cascades orders them too where it can, so that one batch never removes more rows than its own.
// Keys that form a circle are served when all of them are deferred to the end of the transaction, and refused (ErrCannotSweep) when
// one is not: the sweep changes no setting of its transaction to put a check off.
func sweepOrder(tables []Table, keys []foreignKey) ([]sweepStep, error) {
	g := newKeyGraph(tables, keys)
	g.findCircles()
	if err := g.refuseCircles(); err != nil {
		return nil, err
	}
	g.addCascades()
	return g.steps(), nil
}

// tableKey is a key between two tables of the list, by their places in it.
type tableKey struct {
	foreignKey
	from, to int
}

// keyGraph is which table is emptied before which.
type keyGraph struct {
	tables []Table
	keys   []tableKey
	// before[i][j] says table i is emptied before table j.
	before []map[int]bool
	// whole says a table refers to itself.
	whole []bool
	// circle is the first table of the circle of keys each table is in, itself when it is in none.
	circle []int
}

// newKeyGraph orders the tables by the keys that do not cascade.
func newKeyGraph(tables []Table, keys []foreignKey) *keyGraph {
	g := &keyGraph{tables: tables, before: make([]map[int]bool, len(tables)), whole: make([]bool, len(tables)), circle: make([]int, len(tables))}
	index := make(map[string]int, len(tables))
	for i, tb := range tables {
		index[tb.Schema+"."+tb.Name] = i
		g.before[i] = map[int]bool{}
	}
	for _, k := range keys {
		from, ok := index[k.child]
		to, known := index[k.parent]
		if !ok || !known {
			continue
		}
		g.keys = append(g.keys, tableKey{k, from, to})
		switch {
		case k.cascades:
		case from == to:
			g.whole[from] = true
		default:
			g.before[from][to] = true
		}
	}
	return g
}

func (g *keyGraph) reaches(from, to int) bool {
	seen := make([]bool, len(g.tables))
	todo := []int{from}
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for next := range g.before[at] {
			if next == to {
				return true
			}
			if !seen[next] {
				seen[next] = true
				todo = append(todo, next)
			}
		}
	}
	return false
}

// findCircles puts together the tables that reach each other.
func (g *keyGraph) findCircles() {
	for i := range g.circle {
		g.circle[i] = i
		for j := range i {
			if g.circle[j] == j && g.reaches(i, j) && g.reaches(j, i) {
				g.circle[i] = j
				break
			}
		}
	}
}

// refuseCircles refuses a key inside a circle that is checked before the transaction ends.
func (g *keyGraph) refuseCircles() error {
	for _, k := range g.keys {
		if k.from != k.to && !k.cascades && !k.deferred && g.circle[k.from] == g.circle[k.to] {
			var members []string
			for i, tb := range g.tables {
				if g.circle[i] == g.circle[k.from] {
					members = append(members, tb.Schema+"."+tb.Name)
				}
			}
			return fmt.Errorf("%w: the foreign keys form a circle, and %s of %s is not deferred (%s)", ErrCannotSweep, k.name, k.child,
				strings.Join(members, ", "))
		}
	}
	return nil
}

// addCascades orders by the keys that cascade, where that closes no circle.
func (g *keyGraph) addCascades() {
	for _, k := range g.keys {
		if k.cascades && g.circle[k.from] != g.circle[k.to] && !g.reaches(k.to, k.from) {
			g.before[k.from][k.to] = true
		}
	}
}

// ready says whether everything emptied before the circle of root has been taken.
func (g *keyGraph) ready(root int, done []bool) bool {
	for i := range g.tables {
		if done[i] || g.circle[i] == root {
			continue
		}
		for j := range g.before[i] {
			if g.circle[j] == root {
				return false
			}
		}
	}
	return true
}

// steps takes the circles one at a time, the first ready one in the order of the list.
func (g *keyGraph) steps() []sweepStep {
	var out []sweepStep
	done := make([]bool, len(g.tables))
	for slices.Contains(done, false) {
		for root := range g.tables {
			if done[root] || g.circle[root] != root || !g.ready(root, done) {
				continue
			}
			var step sweepStep
			for i := range g.tables {
				if g.circle[i] == root {
					step.tables, step.whole, done[i] = append(step.tables, g.tables[i]), step.whole || g.whole[i], true
				}
			}
			step.selfReferring = step.whole && len(step.tables) == 1
			step.whole = step.whole || len(step.tables) > 1
			out = append(out, step)
			break
		}
	}
	return out
}
