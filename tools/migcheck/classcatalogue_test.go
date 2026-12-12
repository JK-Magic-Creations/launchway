package migcheck

import (
	"context"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func TestTheMigratedDatabaseHoldsTheClassificationTheFilesDeclare(t *testing.T) {
	root := testlib.Root(t)
	model, err := loadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	sources := allSources(t)
	pool := testlib.DataPool(t, sources...)
	var found []Finding
	err = pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) (e error) {
		found, e = CheckClassificationCatalogue(ctx, tx, model)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		t.Error(f)
	}
	if len(model.Tables) < 10 {
		t.Fatalf("the model has %d tables: the comparison read nothing", len(model.Tables))
	}
}

// What the comparison refuses, on what a database could hold that the files do not say.
func TestTheComparisonOfTheClassificationRefusesEveryDifference(t *testing.T) {
	files := func(extra string) *Model {
		return BuildModel([]data.Migration{{Source: "probe", Name: "0001_t.sql", SQL: `CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    w_sealed bytea,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id)` + extra + `
);
COMMENT ON TABLE probe.t IS 'class=secret; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.w_sealed IS 'class=secret; enc=sealed';`}})
	}
	model := files(`, CONSTRAINT t_w_check CHECK (octet_length(w_sealed) >= 62 AND get_byte(w_sealed, 0) = 1)`)
	same := func() map[string]string {
		return map[string]string{
			"probe.t":          "class=secret; about=a test table",
			"probe.t.org_id":   "class=operational",
			"probe.t.id":       "class=operational",
			"probe.t.w_sealed": "class=secret; enc=sealed",
		}
	}
	cat := func(definition, dataType string) catalogue {
		return catalogue{1: &table{oid: 1, schema: "probe", name: "t",
			cols:        []column{{name: "w_sealed", dataType: dataType}},
			constraints: []constraint{{name: "t_w_check", kind: "c", definition: definition}}}}
	}
	const good = "CHECK (((octet_length(w_sealed) >= 62) AND (get_byte(w_sealed, 0) = 1)))"
	if got := compareClassification(model, same(), cat(good, "bytea")); len(got) != 0 {
		t.Fatalf("the database that holds what the files declare was refused: %v", got)
	}
	cases := map[string]struct {
		edit func(map[string]string)
		cat  catalogue
		want string
	}{
		"a comment changed":   {func(m map[string]string) { m["probe.t.w_sealed"] = "class=customer-content; enc=sealed" }, cat(good, "bytea"), "not the declaration"},
		"a comment missing":   {func(m map[string]string) { delete(m, "probe.t.id") }, cat(good, "bytea"), "no comment"},
		"a comment unwritten": {func(m map[string]string) { m["probe.t.ghost"] = "class=operational" }, cat(good, "bytea"), "make nothing"},
		"no envelope check":   {func(map[string]string) {}, cat("CHECK ((octet_length(w_sealed) >= 10))", "bytea"), "no CHECK"},
		"another type":        {func(map[string]string) {}, cat(good, "text"), "is bytea"},
	}
	for name, c := range cases {
		m := same()
		c.edit(m)
		found := compareClassification(model, m, c.cat)
		if len(found) == 0 || !strings.Contains(found[0].Message, c.want) || found[0].Rule != RuleClassCatalogue {
			t.Errorf("%s: %v", name, found)
		}
	}
}
