package testlib

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// OrgRows writes a row of the Organization in every table of the kernel it finds, two where rows of a table name each other, counts
// one Organization's rows and not the other's, and removes those of the tables it is asked for.
func TestOrgRowsFillCountAndRemoveOneOrganizationsRows(t *testing.T) {
	rows := NewOrgRows(t, DatabaseURL(t), "kernel.")
	if rows.Tables() < 20 {
		t.Fatalf("only %d tables of the kernel were found", rows.Tables())
	}
	one, other := uuid.New(), uuid.New()
	rows.Fill(t, one)
	rows.Fill(t, other)
	for name, n := range rows.Count(t, one) {
		if n == 0 {
			t.Errorf("%s was not filled", name)
		}
	}
	picked := func(table string) bool { return strings.HasPrefix(table, "kernel.graph_") }
	rows.Delete(t, one, picked)
	for name, n := range rows.Count(t, one) {
		if picked(name) != (n == 0) {
			t.Errorf("%s holds %d rows of the Organization after the removal", name, n)
		}
	}
	for name, n := range rows.Count(t, other) {
		if n == 0 {
			t.Errorf("%s lost the rows of the other Organization", name)
		}
	}
}

// A column of a type OrgRows cannot make a value of fails the test, and is not left out in silence.
func TestOrgRowsNamesAColumnItCannotFill(t *testing.T) {
	r := &recorder{TB: t}
	if !catch(func() { madeValue(r, "kernel.things", orgColumn{name: "shape", kind: "polygon"}) }) || !strings.Contains(r.failed, "does not know how to make") {
		t.Fatalf("an unknown type was filled (failed=%q)", r.failed)
	}
}
