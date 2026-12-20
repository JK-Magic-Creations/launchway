package api_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// An entry recorded apart is in the Organization's ledger, in the system's name and under the operation given, in a transaction of
// its own; an Organization that does not exist takes none.
func TestAnEntryRecordedApartIsWrittenInTheSystemsNameInATransactionOfItsOwn(t *testing.T) {
	cell, _ := wall.NewCellAt(t)
	scope := wall.NewOrganization(t, cell, "acme")
	mem := recordtest.Memory()
	if err := mem.Registry().Declare("apart", entry.Spec{Kind: "apart.noted", Explain: "Something was noted apart from a change."}); err != nil {
		t.Fatal(err)
	}
	record := api.RecordApart(cell, mem)
	e := entry.Entry{Kind: "apart.noted", Target: entry.Ref{Kind: "apart.thing", ID: uuid.New()}, Outcome: entry.Failed}
	if err := record(context.WithoutCancel(t.Context()), scope.Organization().ID(), "apart.note", e); err != nil {
		t.Fatal(err)
	}
	rows := mem.Entries()
	if len(rows) != 1 || rows[0].Kind != "apart.noted" || rows[0].Actor.Kind != entry.ActorSystem || rows[0].Operation != "apart.note" {
		t.Fatalf("the ledger after the record: %+v", rows)
	}
	if err := record(t.Context(), uuid.New(), "apart.note", e); err == nil {
		t.Fatal("an Organization that does not exist took an entry")
	}
	if err := api.RecordApart(cell, nil)(t.Context(), scope.Organization().ID(), "apart.note", e); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("no recorder: %v", err)
	}
}
