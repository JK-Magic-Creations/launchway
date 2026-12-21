package ledgerfix_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func TestIdsAreMadeAtTheTimeGivenAndGrowWithTheNumber(t *testing.T) {
	at := time.Date(2027, 5, 6, 7, 8, 9, 123_000_000, time.UTC)
	a, b := ledgerfix.IDAt(at, 1), ledgerfix.IDAt(at, 2)
	if a.Version() != 7 || a.Variant() != uuid.RFC4122 {
		t.Fatalf("%s is not a UUIDv7", a)
	}
	sec, nsec := a.Time().UnixTime()
	if !time.Unix(sec, nsec).UTC().Equal(at) {
		t.Errorf("made at %v", time.Unix(sec, nsec).UTC())
	}
	if a.String() >= b.String() {
		t.Errorf("%s is not below %s", a, b)
	}
}

func TestTheEntriesAreWrittenInTheMonthsGiven(t *testing.T) {
	cell, url := wall.NewCellAt(t)
	scope := wall.NewOrganization(t, cell, "fix")
	at := time.Date(2027, 5, 6, 0, 0, 0, 0, time.UTC)
	operator := uuid.NewSHA1(uuid.NameSpaceURL, []byte("operator"))
	ids := ledgerfix.Write(t, url, scope.Organization().ID(), []ledgerfix.Entry{
		{N: 1, TxnAt: at, Request: "req-1", PrivateCommit: make([]byte, 32)},
		{ID: ledgerfix.IDAt(at, 9), TxnAt: at.AddDate(0, 1, 0), Kind: "api.denied", Facts: []byte(`{"n":1}`)},
	}, ledgerfix.Private{ID: ledgerfix.IDAt(at, 1), TxnAt: at, Subject: operator, Sealed: sealedShape()})
	var page records.Page
	err := wall.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (rerr error) {
		page, rerr = records.Read(ctx, tx, scope, records.Query{From: at, Until: at.AddDate(0, 2, 0)})
		return rerr
	})
	if err != nil || len(page.Rows) != 2 || page.Rows[0].ID != ids[1] || !page.Rows[0].TxnAt.Equal(at.AddDate(0, 1, 0)) || page.Rows[1].Request != "req-1" {
		t.Fatalf("read %+v: %v", page.Rows, err)
	}
	cellIDs := ledgerfix.WriteCell(t, url, []ledgerfix.CellEntry{{N: 1, TxnAt: at, Kind: "organization.suspend", Operator: operator, Organization: scope.Organization().ID()}})
	trail, err := cell.Trail(t.Context(), uuid.Nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range trail {
		found = found || (e.ID == cellIDs[0] && e.OperatorRef == operator && e.SubjectOrg == scope.Organization().ID())
	}
	if !found {
		t.Errorf("the cell entry %s is not in the trail", cellIDs[0])
	}
}

// sealedShape is bytes of the shape the column takes (a version byte of 1 and enough of them).
func sealedShape() []byte {
	b := make([]byte, 64)
	b[0], b[1], b[5] = 1, 1, 1
	return b
}

func TestTheEntriesWrittenInBulkAreEachTheirOwnAndStepThroughTime(t *testing.T) {
	cell, url := wall.NewCellAt(t)
	scope := wall.NewOrganization(t, cell, "bulk")
	at := time.Date(2027, 5, 6, 0, 0, 0, 0, time.UTC)
	actor := uuid.NewSHA1(uuid.NameSpaceURL, []byte("actor"))
	ledgerfix.WriteBulk(t, url, scope.Organization().ID(), ledgerfix.Bulk{Count: 3, Start: at, Step: time.Minute, Kinds: []string{"api.denied", "api.call"}, Actor: actor})
	ledgerfix.WriteBulk(t, url, scope.Organization().ID(), ledgerfix.Bulk{Count: 1, Start: at.Add(time.Hour), Request: "req-1"})
	var page records.Page
	err := wall.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (rerr error) {
		page, rerr = records.Read(ctx, tx, scope, records.Query{From: at, Until: at.AddDate(0, 1, 0)})
		return rerr
	})
	if err != nil || len(page.Rows) != 4 {
		t.Fatalf("read %d: %v", len(page.Rows), err)
	}
	if r := page.Rows[0]; r.Request != "req-1" || r.Kind != "api.call" || r.Actor.Ref == uuid.Nil || r.Actor.Ref == actor {
		t.Errorf("the entry with a request: %+v", r)
	}
	seen := map[uuid.UUID]bool{}
	for i, r := range page.Rows[1:] {
		want := at.Add(time.Duration(2-i) * time.Minute)
		if !r.TxnAt.Equal(want) || r.Actor.Ref != actor || r.Kind != []entry.Kind{"api.denied", "api.call"}[(2-i)%2] || seen[r.ID] {
			t.Errorf("entry %d: %+v, want it at %v", i, r, want)
		}
		seen[r.ID] = true
	}
}

func TestTheFactsOfATopicAreReadInTheOrderTheyHappenedAndOnlyOfTheOrganizationsAsked(t *testing.T) {
	cell, url := wall.NewCellAt(t)
	a := wall.NewOrganization(t, cell, "facts-a").Organization().ID()
	b := wall.NewOrganization(t, cell, "facts-b").Organization().ID()
	at := time.Date(2027, 5, 6, 0, 0, 0, 0, time.UTC)
	// Written out of order: the read orders by when each happened, not by when it was written.
	ledgerfix.Write(t, url, a, []ledgerfix.Entry{
		{N: 1, TxnAt: at, HappenedAt: at.Add(2 * time.Minute), Kind: "vault.entry_created", Facts: []byte(`{"name":"late"}`)},
		{N: 2, TxnAt: at, HappenedAt: at.Add(time.Minute), Kind: "vault.entry_created", Facts: []byte(`{"name":"early"}`)},
		{N: 3, TxnAt: at, Kind: "vault.entry_removed", Facts: []byte(`{"name":"other-topic"}`)},
	})
	ledgerfix.Write(t, url, b, []ledgerfix.Entry{{N: 1, TxnAt: at, Kind: "vault.entry_created", Facts: []byte(`{"name":"theirs"}`)}})

	got := ledgerfix.FactsOf(t, url, []uuid.UUID{a}, "vault.entry_created")
	if len(got) != 2 || !strings.Contains(got[0], `"early"`) || !strings.Contains(got[1], `"late"`) {
		t.Errorf("the facts of one Organization: %v", got)
	}
	both := ledgerfix.FactsOf(t, url, []uuid.UUID{a, b}, "vault.entry_created")
	if len(both) != 3 || !strings.Contains(both[2], `"theirs"`) {
		t.Errorf("the facts of both: %v", both)
	}
	if none := ledgerfix.FactsOf(t, url, []uuid.UUID{a}, "vault.no_such_topic"); len(none) != 0 {
		t.Errorf("a topic with no entries: %v", none)
	}
	if none := ledgerfix.FactsOf(t, url, nil, "vault.entry_created"); len(none) != 0 {
		t.Errorf("no Organizations: %v", none)
	}
}

func TestTheTablesHoldingATextAreFoundOnlyThroughTheOrganizationsAskedAndOnceEach(t *testing.T) {
	cell, url := wall.NewCellAt(t)
	a := wall.NewOrganization(t, cell, "hold-a").Organization().ID()
	b := wall.NewOrganization(t, cell, "hold-b").Organization().ID()
	at := time.Date(2027, 5, 6, 0, 0, 0, 0, time.UTC)
	const needle = "needle-4c0e91d7-planted"
	ledgerfix.Write(t, url, a, []ledgerfix.Entry{{N: 1, TxnAt: at, Kind: "vault.entry_created", Facts: []byte(`{"name":"` + needle + `"}`)}})

	if got := ledgerfix.TablesHolding(t, url, []uuid.UUID{a}, needle); !slices.Contains(got, "kernel.record_entries") {
		t.Errorf("the table that holds the text: %v", got)
	}
	// Seen through each Organization in turn, a table is named once; another Organization's rows are behind the wall.
	twice := ledgerfix.TablesHolding(t, url, []uuid.UUID{a, a}, needle)
	for _, name := range twice {
		if n := strings.Count(strings.Join(twice, ",")+",", name+","); n != 1 {
			t.Errorf("%s named %d times in %v", name, n, twice)
		}
	}
	if got := ledgerfix.TablesHolding(t, url, []uuid.UUID{b}, needle); slices.Contains(got, "kernel.record_entries") {
		t.Errorf("a text of another Organization was found: %v", got)
	}
	if got := ledgerfix.TablesHolding(t, url, []uuid.UUID{a}, "absent-9b2d-never-written"); len(got) != 0 {
		t.Errorf("a text that is nowhere: %v", got)
	}
}
