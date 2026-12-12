package migcheck

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The model names a constraint, and an index the migration leaves unnamed, as PostgreSQL does: each shape of testdata/constraint-names
// is migrated into a real database, and the names the server chose are the names the model chose, constraint by constraint. A
// later ALTER TABLE names a constraint by that name, so a model that names it otherwise follows the wrong one.
func TestTheModelNamesConstraintsAsPostgreSQLDoes(t *testing.T) {
	dirs, err := filepath.Glob("testdata/constraint-names/*")
	if err != nil || len(dirs) < 8 {
		t.Fatalf("%d shapes, %v", len(dirs), err)
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			source := data.Source{Name: "probe", FS: os.DirFS(dir)}
			files, err := data.Load(source)
			if err != nil {
				t.Fatal(err)
			}
			model := BuildModel(files)
			pool := testlib.DataPool(t, source)
			var cat catalogue
			if err = pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) (e error) {
				cat, e = loadCatalogue(ctx, tx)
				return e
			}); err != nil {
				t.Fatal(err)
			}
			tables := 0
			for _, tb := range cat {
				if tb.schema == "probe" {
					tables++
					sameNames(t, model, tb)
				}
			}
			if tables == 0 {
				t.Fatal("the shape made no table")
			}
		})
	}
}

// sameNames compares the names of one table's constraints, and of the indexes that hold none, as the server and the model have them.
func sameNames(t *testing.T, model *Model, tb *table) {
	t.Helper()
	mt := model.Table(tb.key())
	if mt == nil {
		t.Fatalf("the model has no table %s", tb.key())
	}
	var server []string
	for _, k := range tb.constraints {
		server = append(server, k.name)
	}
	modelled := mt.ConstraintNames()
	slices.Sort(server)
	slices.Sort(modelled)
	if !slices.Equal(server, modelled) {
		t.Errorf("%s: the server named its constraints %v, the model %v", tb.key(), server, modelled)
	}
	var indexes, modelIndexes []string
	for _, ix := range tb.indexes {
		if !ix.backs {
			indexes = append(indexes, ix.name)
		}
	}
	for name, table := range model.indexes["probe"] {
		if table == tb.name {
			modelIndexes = append(modelIndexes, name)
		}
	}
	slices.Sort(indexes)
	slices.Sort(modelIndexes)
	if !slices.Equal(indexes, modelIndexes) {
		t.Errorf("%s: the server named its indexes %v, the model %v", tb.key(), indexes, modelIndexes)
	}
}
