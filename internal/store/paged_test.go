package store_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/store/pgpipe"
)

// Reads that return every row of a table for an Organization are made in pages, so that no statement returns more than a bound
// read may hold. The ceiling and the page are lowered below the number of rows (ties in the order columns included), and every
// row must still come back once, in the order the read had before it was paged.
func TestPagedReadsReturnEveryRowOnceInOrder(t *testing.T) {
	pt := openPathBases(t)
	sc := pt.a
	const n = 23
	inv, roster, ident := store.NewInventory(pt.env), store.NewRoster(pt.env), store.NewIdentity(pt.env)

	var handles []string
	var comps []string
	for i := 0; i < n; i++ {
		h := fmt.Sprintf("member%02d", i)
		handles = append(handles, h)
		if _, err := ident.AddMember(sc, h, "member", "", 1); err != nil {
			t.Fatal(err)
		}
		// five kinds, so that the order columns (kind, name) tie often enough to need the identifier
		id := fmt.Sprintf("cmp%02d", i)
		comps = append(comps, id)
		if err := inv.UpsertComponent(sc, store.Component{ID: id, Kind: fmt.Sprintf("kind%d", i%5), Name: "same", Ref: "ref-" + id, Source: "test", SeenAt: 1, UpdatedAt: 1}); err != nil {
			t.Fatal(err)
		}
		if err := inv.LinkComponent(sc, id, "proj", "manual", false); err != nil {
			t.Fatal(err)
		}
		if err := inv.SetAllowedEnvironments(sc, id, []string{"prod"}); err != nil {
			t.Fatal(err)
		}
		// every runner was seen at one of three times, so the descending order ties
		if err := roster.Touch(sc, store.RosterIdentity, store.RosterRow{ID: fmt.Sprintf("run%02d", i), Name: "r", LastSeen: int64(100 + i%3)}, false); err != nil {
			t.Fatal(err)
		}
	}

	was := pgpipe.MaxBufferedRows
	pgpipe.MaxBufferedRows = 10
	t.Cleanup(func() { pgpipe.MaxBufferedRows = was })
	store.LowerPagedReads(t, 4, 1000)

	members, err := ident.Members(sc)
	if err != nil {
		t.Fatal(err)
	}
	if got := make([]string, 0, n); true {
		for _, m := range members {
			got = append(got, m.Handle)
		}
		if !slices.Equal(got, handles) {
			t.Fatalf("members: %v", got)
		}
	}

	got, err := inv.Components(sc, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != n {
		t.Fatalf("components: %d of %d", len(got), n)
	}
	var order []string
	for _, c := range got {
		order = append(order, c.Kind+"/"+c.ID)
		if !slices.Equal(c.Projects, []string{"proj"}) || !slices.Equal(c.Allowed, []string{"prod"}) {
			t.Fatalf("component %s: projects %v, environments %v", c.ID, c.Projects, c.Allowed)
		}
	}
	if !slices.IsSorted(order) {
		t.Fatalf("components are not in the order of kind, name, id: %v", order)
	}
	if one, err := inv.Components(sc, "proj"); err != nil || len(one) != n {
		t.Fatalf("components of a project: %d, %v", len(one), err)
	}

	list, err := roster.List(sc, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != n {
		t.Fatalf("roster: %d of %d", len(list), n)
	}
	seen := map[string]bool{}
	for i, r := range list {
		if seen[r.ID] {
			t.Fatalf("runner %s came twice", r.ID)
		}
		seen[r.ID] = true
		if i > 0 && (list[i-1].LastSeen < r.LastSeen || (list[i-1].LastSeen == r.LastSeen && list[i-1].ID > r.ID)) {
			t.Fatalf("roster is not newest first, then by id, at %s", r.ID)
		}
	}
	if live, err := roster.Live(sc, 101); err != nil || len(live) != 15 {
		t.Fatalf("live runners: %d, %v", len(live), err)
	}

	// Past the total one call may read, it says so.
	store.LowerPagedReads(t, 4, 10)
	if _, err := ident.Members(sc); !errors.Is(err, store.ErrTooManyRows) {
		t.Fatalf("members past the total: %v", err)
	}
}
