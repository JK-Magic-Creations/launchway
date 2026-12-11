package tenancy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// cellOn makes a cell of this name on a pool, with a recorder to read.
func cellOn(t testing.TB, pool *data.Pool, name string) (*Cell, *MemoryRecorder) {
	t.Helper()
	rec := &MemoryRecorder{}
	c, err := New(Config{Name: name, Pool: pool, Recorder: rec})
	if err != nil {
		t.Fatal(err)
	}
	return c, rec
}

func newCell(t testing.TB) (*Cell, *MemoryRecorder) {
	t.Helper()
	return cellOn(t, testlib.DataPool(t), "c1")
}

func mustCreate(t testing.TB, c *Cell, slug string) Organization {
	t.Helper()
	o, err := c.Create(t.Context(), CreateParams{Slug: slug, Name: "Org " + slug})
	if err != nil {
		t.Fatalf("create %s: %v", slug, err)
	}
	return o
}

func TestNewRefusesAConfigurationThatLacksAPart(t *testing.T) {
	pool := testlib.DataPool(t)
	rec := &MemoryRecorder{}
	for name, c := range map[string]struct {
		cfg  Config
		want error
	}{
		"no pool":     {Config{Name: "c1", Recorder: rec}, ErrNoPool},
		"no recorder": {Config{Name: "c1", Pool: pool}, ErrNoRecorder},
		"no name":     {Config{Pool: pool, Recorder: rec}, ErrNoCell},
		"bad name":    {Config{Name: "Cell One", Pool: pool, Recorder: rec}, ErrNoCell},
	} {
		if _, err := New(c.cfg); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	cell, _ := cellOn(t, pool, "c1")
	if cell.Name() != "c1" {
		t.Errorf("the cell is called %q", cell.Name())
	}
}

func TestCreateMakesAnActiveOrganizationInThisCell(t *testing.T) {
	c, rec := newCell(t)
	o, err := c.Create(t.Context(), CreateParams{Slug: "acme", Name: "Acme Corp"})
	if err != nil {
		t.Fatal(err)
	}
	if o.IsZero() || o.Slug() != "acme" || o.Name() != "Acme Corp" || o.State() != Active || o.ID().Version() != 7 || o.CreatedAt().IsZero() {
		t.Fatalf("got %+v", o)
	}
	got, err := c.GetByID(t.Context(), o.ID())
	if err != nil || got != o {
		t.Fatalf("looked up %+v, %v", got, err)
	}
	wantEvents := []Event{{Cell: "c1", Reason: "organization.create", Phase: Began, Subject: o.ID()}, {Cell: "c1", Reason: "organization.create", Phase: Ended, Subject: o.ID()}}
	for i, e := range rec.Events() {
		e.At = time.Time{}
		if e != wantEvents[i] {
			t.Errorf("event %d is %+v, want %+v", i, e, wantEvents[i])
		}
	}
}

func TestCreateRefusesBadInputWithTypedErrors(t *testing.T) {
	c, rec := newCell(t)
	ctx := t.Context()
	cases := []struct {
		name string
		p    CreateParams
		want error
	}{
		{"short slug", CreateParams{Slug: "ab", Name: "N"}, ErrInvalidSlug},
		{"capitals", CreateParams{Slug: "Acme", Name: "N"}, ErrInvalidSlug},
		{"uuid-shaped", CreateParams{Slug: uuid.NewString(), Name: "N"}, ErrInvalidSlug},
		{"reserved", CreateParams{Slug: "admin", Name: "N"}, ErrReservedSlug},
		{"empty name", CreateParams{Slug: "fine", Name: ""}, ErrInvalidName},
		{"padded name", CreateParams{Slug: "fine", Name: " x"}, ErrInvalidName},
		{"short key", CreateParams{Slug: "fine", Name: "N", Key: "k"}, ErrInvalidKey},
	}
	for _, tc := range cases {
		if _, err := c.Create(ctx, tc.p); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
	if n := len(rec.Events()); n != 0 {
		t.Errorf("refused input reached the database: %d events", n)
	}
}

func TestEveryReservedSlugAndEveryGoodOneAgreeWithTheTable(t *testing.T) {
	pool := testlib.DataPool(t)
	for _, slug := range reservedSlugs() {
		_, err := insertRaw(t, pool, slug, "N", "c1", nil)
		if kind, name, ok := data.Violation(err); !ok || kind != data.CheckViolation || name != "organizations_slug_check" {
			t.Errorf("the table lets the reserved slug %q through: %v", slug, err)
		}
		// A reserved name shorter than the least a slug may be is refused for its length first.
		if err = ValidateSlug(slug); !errors.Is(err, ErrReservedSlug) && (len(slug) >= minSlug || !errors.Is(err, ErrInvalidSlug)) {
			t.Errorf("the code lets the reserved slug %q through: %v", slug, err)
		}
	}
	// The code and the table give the same answer on the same cases.
	for _, slug := range []string{"abc", "a-b", "a--b", "-ab", "ab-", "9ab", "a_b", "ABC", "ab", strings.Repeat("a", 40), strings.Repeat("a", 41), uuid.NewString()} {
		_, err := insertRaw(t, pool, slug, "N", "c1", nil)
		codeOK := ValidateSlug(slug) == nil
		if codeOK != (err == nil) {
			t.Errorf("%q: the code says ok=%v, the table says %v", slug, codeOK, err)
		}
	}
}

func TestACreateThatIsRetriedReturnsTheSameOrganization(t *testing.T) {
	c, _ := newCell(t)
	p := CreateParams{Slug: "retry", Name: "Retry", Key: "create-key-0001"}
	first, err := c.Create(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	again, err := c.Create(t.Context(), p)
	if err != nil || again != first {
		t.Fatalf("a retry made %+v, %v; want %+v", again, err, first)
	}
	page, err := c.List(t.Context(), ListParams{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("the retry made a second row: %d, %v", len(page.Items), err)
	}
	for name, other := range map[string]CreateParams{
		"another slug": {Slug: "other", Name: "Retry", Key: p.Key},
		"another name": {Slug: "retry", Name: "Other", Key: p.Key},
	} {
		if _, err = c.Create(t.Context(), other); !errors.Is(err, ErrConflict) {
			t.Errorf("%s with the same key: got %v, want ErrConflict", name, err)
		}
	}
}

func TestASlugTakenIsAConflict(t *testing.T) {
	c, _ := newCell(t)
	mustCreate(t, c, "taken")
	if _, err := c.Create(t.Context(), CreateParams{Slug: "taken", Name: "Other"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
}

func TestLookupsFindByIDAndSlugAndSayWhenThereIsNone(t *testing.T) {
	c, _ := newCell(t)
	o := mustCreate(t, c, "findme")
	byID, err1 := c.GetByID(t.Context(), o.ID())
	bySlug, err2 := c.GetBySlug(t.Context(), "findme")
	if err1 != nil || err2 != nil || byID != o || bySlug != o {
		t.Fatalf("got %+v %v / %+v %v", byID, err1, bySlug, err2)
	}
	if _, err := c.GetByID(t.Context(), newID(t)); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	if _, err := c.GetBySlug(t.Context(), "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown slug: %v", err)
	}
}

type principal struct{ id uuid.UUID }

func (p principal) OrganizationID() uuid.UUID { return p.id }

func TestThePrincipalSeamFindsTheOrganizationAHolderBelongsTo(t *testing.T) {
	c, _ := newCell(t)
	o := mustCreate(t, c, "member")
	got, err := c.ForPrincipal(t.Context(), principal{o.ID()})
	if err != nil || got != o {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err = c.ForPrincipal(t.Context(), principal{newID(t)}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a principal of no Organization: %v", err)
	}
}

func TestTheLifecycleWalksTheLineAndRefusesTheRest(t *testing.T) {
	c, rec := newCell(t)
	ctx := t.Context()
	o := mustCreate(t, c, "walker")
	check := func(name string, got Organization, err error, want State) {
		t.Helper()
		if err != nil || got.State() != want {
			t.Fatalf("%s: got %s, %v; want %s", name, got.State(), err, want)
		}
	}
	got, err := c.Suspend(ctx, o.ID())
	check("suspend", got, err, Suspended)
	got, err = c.Suspend(ctx, o.ID())
	check("suspend again", got, err, Suspended)
	got, err = c.Resume(ctx, o.ID())
	check("resume", got, err, Active)
	got, err = c.Resume(ctx, o.ID())
	check("resume again", got, err, Active)
	got, err = c.Suspend(ctx, o.ID())
	check("suspend once more", got, err, Suspended)
	got, err = c.BeginDeletion(ctx, o.ID())
	check("begin deletion from suspended", got, err, Deleting)
	got, err = c.BeginDeletion(ctx, o.ID())
	check("begin deletion again", got, err, Deleting)
	for name, step := range map[string]func(context.Context, uuid.UUID) (Organization, error){"suspend": c.Suspend, "resume": c.Resume} {
		if _, err = step(ctx, o.ID()); !errors.Is(err, ErrInvalidState) {
			t.Errorf("%s while deleting: %v", name, err)
		}
	}
	if _, err = c.Rename(ctx, o.ID(), "New name"); !errors.Is(err, ErrInvalidState) {
		t.Errorf("rename while deleting: %v", err)
	}
	for _, step := range []func(context.Context, uuid.UUID) (Organization, error){c.Suspend, c.Resume, c.BeginDeletion} {
		if _, err = step(ctx, newID(t)); !errors.Is(err, ErrNotFound) {
			t.Errorf("an unknown Organization: %v", err)
		}
	}
	var began int
	for _, e := range rec.Events() {
		if e.Phase == Began {
			began++
		}
	}
	if began < 9 {
		t.Errorf("only %d uses of global work were recorded", began)
	}
}

func TestRenameChangesTheNameAndKeepsTheSlug(t *testing.T) {
	c, _ := newCell(t)
	o := mustCreate(t, c, "namer")
	got, err := c.Rename(t.Context(), o.ID(), "A Better Name")
	if err != nil || got.Name() != "A Better Name" || got.Slug() != "namer" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err = c.Suspend(t.Context(), o.ID()); err != nil {
		t.Fatal(err)
	}
	if got, err = c.Rename(t.Context(), o.ID(), "While Suspended"); err != nil || got.Name() != "While Suspended" {
		t.Errorf("rename while suspended: %+v, %v", got, err)
	}
	if _, err = c.Rename(t.Context(), o.ID(), " "); !errors.Is(err, ErrInvalidName) {
		t.Errorf("a blank name: %v", err)
	}
	if _, err = c.Rename(t.Context(), newID(t), "Nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("rename of nobody: %v", err)
	}
}

// listAll reads every page and returns the ids in the order they came and how many pages it took.
func listAll(t *testing.T, c *Cell, size int32) ([]uuid.UUID, int) {
	t.Helper()
	var got []uuid.UUID
	pages := 0
	for after := uuid.Nil; ; {
		page, err := c.List(t.Context(), ListParams{After: after, PageSize: size})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, o := range page.Items {
			got = append(got, o.ID())
		}
		if page.Next == uuid.Nil {
			return got, pages
		}
		if len(page.Items) != int(size) {
			t.Fatalf("a page that is not the last has %d items", len(page.Items))
		}
		after = page.Next
	}
}

func TestListPagesByKeysetInTheOrderTheOrganizationsWereMade(t *testing.T) {
	c, _ := newCell(t)
	var made []uuid.UUID
	for i := range 25 {
		made = append(made, mustCreate(t, c, fmt.Sprintf("page-%02d", i)).ID())
	}
	if _, err := c.Suspend(t.Context(), made[3]); err != nil {
		t.Fatal(err)
	}
	got, pages := listAll(t, c, 10)
	if pages != 3 || !slices.Equal(got, made) {
		t.Fatalf("got %d Organizations in %d pages, in the order made: %v", len(got), pages, slices.Equal(got, made))
	}
	suspended := Suspended
	page, err := c.List(t.Context(), ListParams{State: &suspended})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID() != made[3] || page.Next != uuid.Nil {
		t.Fatalf("the suspended: %+v, %v", page, err)
	}
	if page, err = c.List(t.Context(), ListParams{PageSize: 100000}); err != nil || len(page.Items) != 25 {
		t.Errorf("an oversized page: %d, %v", len(page.Items), err)
	}
}

func TestAnOrganizationOfAnotherCellIsNotServedHere(t *testing.T) {
	pool := testlib.DataPool(t)
	one, _ := cellOn(t, pool, "c1")
	two, _ := cellOn(t, pool, "c2")
	o := mustCreate(t, one, "far-away")
	_, err := two.GetByID(t.Context(), o.ID())
	var here *NotHereError
	if !errors.Is(err, ErrNotHere) || !errors.As(err, &here) || here.HomeCell != "c1" {
		t.Fatalf("got %v, want not here, home c1", err)
	}
	if _, err = two.Rename(t.Context(), o.ID(), "Stolen"); !errors.Is(err, ErrNotHere) {
		t.Errorf("rename from the other cell: %v", err)
	}
	if _, err = two.Suspend(t.Context(), o.ID()); !errors.Is(err, ErrNotHere) {
		t.Errorf("suspend from the other cell: %v", err)
	}
	if page, lerr := two.List(t.Context(), ListParams{}); lerr != nil || len(page.Items) != 0 {
		t.Errorf("the other cell lists %d, %v", len(page.Items), lerr)
	}
	if got, gerr := one.GetByID(t.Context(), o.ID()); gerr != nil || got.Name() != o.Name() || got.State() != Active {
		t.Errorf("the home cell sees %+v, %v", got, gerr)
	}
}

func TestGlobalWorkThatCannotBeRecordedDoesNotRun(t *testing.T) {
	c, rec := newCell(t)
	rec.Err = errors.New("the audit trail is down")
	if _, err := c.Create(t.Context(), CreateParams{Slug: "unrecorded", Name: "N"}); !errors.Is(err, rec.Err) {
		t.Fatalf("got %v, want the recorder's error", err)
	}
	rec.Err = nil
	if _, err := c.GetBySlug(t.Context(), "unrecorded"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the work ran without a record: %v", err)
	}
	if err := Global(t.Context(), c, "", func(context.Context, data.DBTX) error { return nil }); !errors.Is(err, ErrNoReason) {
		t.Errorf("no reason: %v", err)
	}
	if err := Global(t.Context(), nil, "x.y", func(context.Context, data.DBTX) error { return nil }); !errors.Is(err, ErrNoCell) {
		t.Errorf("no cell: %v", err)
	}
}

func TestAFailedGlobalWorkIsRecordedAsFailed(t *testing.T) {
	c, rec := newCell(t)
	boom := errors.New("boom")
	if err := Global(t.Context(), c, "test.fail", func(context.Context, data.DBTX) error { return boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	events := rec.Events()
	if len(events) != 2 || !events[1].Failed || events[0].Failed || events[1].Phase != Ended {
		t.Fatalf("events %+v", events)
	}
}
