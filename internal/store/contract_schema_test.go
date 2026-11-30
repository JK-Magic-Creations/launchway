package store_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A contraction rebuilds a table from a description written by hand. The description must give back the table the migrations
// made: the same columns, types, nullability and defaults (except that base_id loses its default and the primary key's columns
// become NOT NULL), and every key and index that begins with base_id. A column, a default or a unique key that the description
// forgets is lost for good, silently, on the first database that is contracted.

type colInfo struct {
	typ, dflt string
	notNull   bool
}

type tableSchema struct {
	cols    map[string]colInfo
	pk      []string
	indexes map[string]bool // "unique:a,b" or "index:a,b", for the indexes that begin with base_id
}

func dumpSchema(t *testing.T, env *store.Env, table string) tableSchema {
	t.Helper()
	ts := tableSchema{cols: map[string]colInfo{}, indexes: map[string]bool{}}
	if env.PG {
		rows, err := env.DB.Query(`SELECT column_name, data_type, COALESCE(column_default, ''), is_nullable = 'NO' FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ?`, table)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var n string
			var c colInfo
			if err := rows.Scan(&n, &c.typ, &c.dflt, &c.notNull); err != nil {
				t.Fatal(err)
			}
			ts.cols[n] = c
		}
		rows.Close()
		rows, err = env.DB.Query(`SELECT ix.indisunique, ix.indisprimary, array_to_string(ARRAY(SELECT a.attname FROM unnest(ix.indkey) WITH ORDINALITY k(attnum, ord) JOIN pg_attribute a ON a.attrelid = ix.indrelid AND a.attnum = k.attnum ORDER BY k.ord), ',')
			FROM pg_index ix WHERE ix.indrelid = ?::regclass`, table)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var uniq, primary bool
			var cols string
			if err := rows.Scan(&uniq, &primary, &cols); err != nil {
				t.Fatal(err)
			}
			if primary {
				ts.pk = strings.Split(cols, ",")
			}
			ts.indexes[kindOf(uniq)+":"+cols] = true
		}
		rows.Close()
		return ts
	}
	rows, err := env.DB.Query(`SELECT name, type, COALESCE(dflt_value, ''), "notnull", pk FROM pragma_table_info('` + table + `')`)
	if err != nil {
		t.Fatal(err)
	}
	pks := map[int]string{}
	for rows.Next() {
		var n string
		var c colInfo
		var nn, pk int
		if err := rows.Scan(&n, &c.typ, &c.dflt, &nn, &pk); err != nil {
			t.Fatal(err)
		}
		c.typ, c.notNull = strings.ToLower(c.typ), nn == 1
		ts.cols[n] = c
		if pk > 0 {
			pks[pk] = n
		}
	}
	rows.Close()
	for i := 1; i <= len(pks); i++ {
		ts.pk = append(ts.pk, pks[i])
	}
	rows, err = env.DB.Query(`SELECT name, "unique" FROM pragma_index_list('` + table + `')`)
	if err != nil {
		t.Fatal(err)
	}
	type ix struct {
		name string
		uniq bool
	}
	var ixs []ix
	for rows.Next() {
		var x ix
		var u int
		if err := rows.Scan(&x.name, &u); err != nil {
			t.Fatal(err)
		}
		x.uniq = u == 1
		ixs = append(ixs, x)
	}
	rows.Close()
	for _, x := range ixs {
		rows, err := env.DB.Query(`SELECT name FROM pragma_index_info('` + x.name + `') ORDER BY seqno`)
		if err != nil {
			t.Fatal(err)
		}
		var cols []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			cols = append(cols, n)
		}
		rows.Close()
		ts.indexes[kindOf(x.uniq)+":"+strings.Join(cols, ",")] = true
	}
	return ts
}

func kindOf(unique bool) string {
	if unique {
		return "unique"
	}
	return "index"
}

func TestEveryContractedTableIsTheMigratedTableWithBaseIDFirst(t *testing.T) {
	migrated := openPlain(t)
	contracted := openPlain(t)
	for _, g := range store.ContractionGroups() {
		if err := g.Run(contracted); err != nil {
			t.Fatalf("%s: %v", g.Name, err)
		}
	}
	checked := 0
	for _, g := range store.ContractionGroups() {
		for _, table := range g.Tables {
			checked++
			before, after := dumpSchema(t, migrated, table), dumpSchema(t, contracted, table)
			var diff []string
			pk := map[string]bool{}
			for _, c := range after.pk {
				pk[c] = true
			}
			if len(after.pk) == 0 || after.pk[0] != "base_id" {
				diff = append(diff, fmt.Sprintf("the primary key is %v, it must begin with base_id", after.pk))
			}
			for name, b := range before.cols {
				a, ok := after.cols[name]
				if !ok {
					diff = append(diff, "the column "+name+" is gone")
					continue
				}
				if a.typ != b.typ {
					diff = append(diff, fmt.Sprintf("%s: type %s became %s", name, b.typ, a.typ))
				}
				if name != "base_id" && a.dflt != b.dflt {
					diff = append(diff, fmt.Sprintf("%s: default %q became %q", name, b.dflt, a.dflt))
				}
				if name == "base_id" && a.dflt != "" {
					diff = append(diff, "base_id keeps a default")
				}
				if a.notNull != b.notNull && !(a.notNull && pk[name]) {
					diff = append(diff, fmt.Sprintf("%s: not null was %v and is %v", name, b.notNull, a.notNull))
				}
			}
			for name := range after.cols {
				if _, ok := before.cols[name]; !ok {
					diff = append(diff, "the column "+name+" is new")
				}
			}
			for ix := range before.indexes {
				if cols := strings.SplitN(ix, ":", 2)[1]; strings.HasPrefix(cols, "base_id,") || cols == "base_id" {
					if !after.indexes[ix] {
						diff = append(diff, "the "+ix+" of the migrated table is gone")
					}
				}
			}
			sort.Strings(diff)
			if len(diff) > 0 {
				t.Errorf("%s (%s) after the contraction differs from the migrated table:\n  %s", table, g.Name, strings.Join(diff, "\n  "))
			}
		}
	}
	if checked < 60 {
		t.Errorf("only %d tables were compared; the 8 groups rebuild 67", checked)
	}
}

// openPlain is a migrated database whose keys are not contracted (several Organizations off).
func openPlain(t *testing.T) *store.Env {
	t.Helper() // the tests that use it run the key rebuild, which changes tables: the owner's work
	e, err := engine.Open(engine.Options{Database: testdb.AsOwner(testdb.New(t))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e.StoreEnv()
}

// The test notices a description that forgets a unique key (the two on api_tokens once were).
func TestTheSchemaTestNoticesAForgottenUniqueKey(t *testing.T) {
	store.DropConstraintsOf(t, "api_tokens")
	migrated, contracted := openPlain(t), openPlain(t)
	g := store.ContractionGroups()[0]
	if err := g.Run(contracted); err != nil {
		t.Fatal(err)
	}
	before, after := dumpSchema(t, migrated, "api_tokens"), dumpSchema(t, contracted, "api_tokens")
	missing := 0
	for ix := range before.indexes {
		if cols := strings.SplitN(ix, ":", 2)[1]; strings.HasPrefix(cols, "base_id,") && !after.indexes[ix] {
			missing++
		}
	}
	if missing == 0 {
		t.Error("the base_id-led unique keys of api_tokens were removed from the description and nothing noticed")
	}
}
