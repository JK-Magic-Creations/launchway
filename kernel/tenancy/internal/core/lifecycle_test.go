package core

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
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// cellOn makes a cell of this name on a pool.
func cellOn(t testing.TB, pool *data.Pool, name string) *Cell {
	t.Helper()
	c, err := New(Config{Name: name, Pool: pool, Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func newCell(t testing.TB) *Cell {
	t.Helper()
	return cellOn(t, testlib.DataPool(t), "c1")
}

// eventsOf reads every event the cell's global work has left in the outbox.
func eventsOf(t testing.TB, c *Cell) []Event {
	t.Helper()
	var out []Event
	for after := uuid.Nil; ; {
		page, err := c.Pending(t.Context(), after, 500)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, page...)
		if len(page) < 500 {
			return out
		}
		after = page[len(page)-1].ID
	}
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
	for name, c := range map[string]struct {
		cfg  Config
		want error
	}{
		"no pool":  {Config{Name: "c1"}, ErrNoPool},
		"no name":  {Config{Pool: pool}, ErrNoCell},
		"bad name": {Config{Name: "Cell One", Pool: pool}, ErrNoCell},
		"no clock": {Config{Name: "c1", Pool: pool}, ErrNoClock},
	} {
		if _, err := New(c.cfg); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	cell := cellOn(t, pool, "c1")
	if cell.Name() != "c1" {
		t.Errorf("the cell is called %q", cell.Name())
	}
}

func TestCreateMakesAnActiveOrganizationInThisCell(t *testing.T) {
	c := newCell(t)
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
	assertOneCreateEvent(t, c, o)
}

func assertOneCreateEvent(t *testing.T, c *Cell, o Organization) {
	t.Helper()
	var creates []Event
	for _, e := range eventsOf(t, c) {
		if e.Reason == reasonCreate {
			creates = append(creates, e)
		}
	}
	if len(creates) != 1 || creates[0].Cell != "c1" || creates[0].Subject != o.ID() || creates[0].At.IsZero() || creates[0].ID.Version() != 7 {
		t.Errorf("the create left %+v, want one event about %s", creates, o.ID())
	}
}

func TestCreateRefusesBadInputWithTypedErrors(t *testing.T) {
	c := newCell(t)
	ctx := t.Context()
	cases := []struct {
		name string
		p    CreateParams
		want error
	}{
		{"short slug", CreateParams{Slug: "ab", Name: "N"}, ErrInvalidSlug},
		{"capitals", CreateParams{Slug: "Acme", Name: "N"}, ErrInvalidSlug},
		{"uuid-shaped", CreateParams{Slug: uuid.NewString(), Name: "N"}, ErrInvalidSlug},
		{"empty name", CreateParams{Slug: "fine", Name: ""}, ErrInvalidName},
		{"padded name", CreateParams{Slug: "fine", Name: " x"}, ErrInvalidName},
		{"short key", CreateParams{Slug: "fine", Name: "N", Key: "k", By: "p"}, ErrInvalidKey},
		{"key without a principal", CreateParams{Slug: "fine", Name: "N", Key: "long-enough-key"}, ErrInvalidKey},
	}
	for _, tc := range cases {
		if _, err := c.Create(ctx, tc.p); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
	if n := len(eventsOf(t, c)); n != 0 {
		t.Errorf("refused input reached the database: %d events", n)
	}
}

func TestEveryReservedWordIsRefusedByTheTableOnceTheCellHasSeededIt(t *testing.T) {
	c := newCell(t)
	if _, err := c.Create(t.Context(), CreateParams{Slug: "seeds-the-words", Name: "N"}); err != nil {
		t.Fatal(err)
	}
	pool := testlib.DataPool(t)
	_ = pool
	for _, slug := range reservedSlugs() {
		if len(slug) < minSlug {
			continue
		}
		_, err := c.Create(t.Context(), CreateParams{Slug: slug, Name: "N"})
		if !errors.Is(err, ErrReservedSlug) {
			t.Errorf("the reserved word %q: %v", slug, err)
		}
	}
	for _, want := range []string{"launchway", "about", "security", "abuse", "oauth", "graphql", "webhooks", "well-known", "api", "admin", "login", "static", "assets", "health"} {
		if !slices.Contains(reservedSlugs(), want) {
			t.Errorf("%q is not reserved", want)
		}
	}
}

func TestAReservedWordCanBeAddedLaterAndBlocksOnlyNewOrganizations(t *testing.T) {
	c := newCell(t)
	holder := mustCreate(t, c, "newcomer-word")
	if err := c.ReserveSlug(t.Context(), "newcomer-word", "kept for a new product page"); err != nil {
		t.Fatal(err)
	}
	if got, err := c.GetBySlug(t.Context(), "newcomer-word"); err != nil || got != holder {
		t.Errorf("the holder of the word was changed: %+v, %v", got, err)
	}
	if _, err := c.Create(t.Context(), CreateParams{Slug: "newcomer-word", Name: "Second"}); !errors.Is(err, ErrReservedSlug) {
		t.Errorf("the word its holder has and is now reserved: %v", err)
	}
	if err := c.ReserveSlug(t.Context(), "later-word", "a word added after the first Organizations"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Create(t.Context(), CreateParams{Slug: "later-word", Name: "N"}); !errors.Is(err, ErrReservedSlug) {
		t.Errorf("the word added later: %v", err)
	}
	for _, bad := range []struct{ word, reason string }{{"Bad Word", "x"}, {"fine-word", ""}} {
		if err := c.ReserveSlug(t.Context(), bad.word, bad.reason); !errors.Is(err, ErrInvalidSlug) {
			t.Errorf("reserving %+v: %v", bad, err)
		}
	}
}

func TestTheCodeAndTheTableAgreeOnTheGrammarOfASlug(t *testing.T) {
	pool := testlib.DataPool(t)
	for _, slug := range []string{"abc", "a-b", "a--b", "-ab", "ab-", "9ab", "a_b", "ABC", "ab", strings.Repeat("a", 40), strings.Repeat("a", 41), uuid.NewString()} {
		_, err := insertRaw(t, pool, slug, "N", "c1")
		codeOK := ValidateSlug(slug) == nil
		if codeOK != (err == nil) {
			t.Errorf("%q: the code says ok=%v, the table says %v", slug, codeOK, err)
		}
	}
}

func TestACreateThatIsRetriedReturnsTheSameOrganization(t *testing.T) {
	c := newCell(t)
	p := CreateParams{Slug: "retry", Name: "Retry", Key: "create-key-0001", By: "operator-1"}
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
		"another slug": {Slug: "other", Name: "Retry", Key: p.Key, By: p.By},
		"another name": {Slug: "retry", Name: "Other", Key: p.Key, By: p.By},
	} {
		if _, err = c.Create(t.Context(), other); !errors.Is(err, ErrConflict) {
			t.Errorf("%s with the same key: got %v, want ErrConflict", name, err)
		}
	}
}

// The reviewer's replay: another principal sends the same key and the same slug and name. It must never be handed the first
// principal's Organization.
func TestAnotherPrincipalReplayingAKeyNeverGetsTheFirstOrganization(t *testing.T) {
	c := newCell(t)
	first, err := c.Create(t.Context(), CreateParams{Slug: "private-one", Name: "Private", Key: "shared-key-0001", By: "operator-1"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Create(t.Context(), CreateParams{Slug: "private-one", Name: "Private", Key: "shared-key-0001", By: "operator-2"})
	if err == nil || got == first || !errors.Is(err, ErrConflict) {
		t.Fatalf("the replay by another principal got %+v, %v", got, err)
	}
	// With another slug the other principal's request is a request of its own: its own Organization, and the first is untouched.
	second, err := c.Create(t.Context(), CreateParams{Slug: "private-two", Name: "Other", Key: "shared-key-0001", By: "operator-2"})
	if err != nil || second.ID() == first.ID() {
		t.Fatalf("the other principal's own create: %+v, %v", second, err)
	}
	if again, aerr := c.Create(t.Context(), CreateParams{Slug: "private-one", Name: "Private", Key: "shared-key-0001", By: "operator-1"}); aerr != nil || again != first {
		t.Errorf("the first principal's retry: %+v, %v", again, aerr)
	}
}

func TestAKeyExpiresAndIsClearedAndGoesWhenDeletionBegins(t *testing.T) {
	pool := testlib.DataPool(t)
	clk := clock.NewFake(time.Now().UTC())
	c, err := New(Config{Name: "c1", Pool: pool, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	p := CreateParams{Slug: "expiring", Name: "Expiring", Key: "expiring-key-01", By: "op"}
	first, err := c.Create(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(CreateKeyTTL - time.Minute)
	if again, aerr := c.Create(t.Context(), p); aerr != nil || again != first {
		t.Fatalf("a retry just before the key expires: %+v, %v", again, aerr)
	}
	clk.Advance(2 * time.Minute)
	// The key is expired: the same request is a new request, and the slug is taken by the first.
	if _, aerr := c.Create(t.Context(), p); !errors.Is(aerr, ErrConflict) {
		t.Fatalf("a retry after the key expired: %v", aerr)
	}
	if n, cerr := c.ClearExpiredCreateKeys(t.Context(), 10); cerr != nil || n != 1 {
		t.Fatalf("clearing: %d, %v", n, cerr)
	}
	if n, cerr := c.ClearExpiredCreateKeys(t.Context(), 10); cerr != nil || n != 0 {
		t.Fatalf("clearing again: %d, %v", n, cerr)
	}
	// A key that has not expired goes when the deletion of its Organization begins.
	live := CreateParams{Slug: "deleting-soon", Name: "Soon", Key: "deleting-key-01", By: "op"}
	o, err := c.Create(t.Context(), live)
	if err != nil {
		t.Fatal(err)
	}
	if _, derr := c.BeginDeletion(t.Context(), o.ID()); derr != nil {
		t.Fatal(derr)
	}
	if n, cerr := c.ClearExpiredCreateKeys(t.Context(), 10); cerr != nil || n != 0 {
		t.Errorf("the key of a deleting Organization was still there to expire: %d, %v", n, cerr)
	}
	clk.Advance(time.Minute)
	if _, aerr := c.Create(t.Context(), live); !errors.Is(aerr, ErrConflict) {
		t.Errorf("a replay after deletion began returned an Organization: %v", aerr)
	}
}

func TestASlugTakenIsAConflict(t *testing.T) {
	c := newCell(t)
	mustCreate(t, c, "taken")
	if _, err := c.Create(t.Context(), CreateParams{Slug: "taken", Name: "Other"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
}

func TestLookupsFindByIDAndSlugAndSayWhenThereIsNone(t *testing.T) {
	c := newCell(t)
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
	c := newCell(t)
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
	c := newCell(t)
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
	if n := len(eventsOf(t, c)); n < 9 {
		t.Errorf("only %d uses of global work were recorded", n)
	}
}

func TestRenameChangesTheNameAndKeepsTheSlug(t *testing.T) {
	c := newCell(t)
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
	c := newCell(t)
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
	one := cellOn(t, pool, "c1")
	two := cellOn(t, pool, "c2")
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

func TestGlobalWorkNeedsAReasonAndACell(t *testing.T) {
	c := newCell(t)
	if err := Global(t.Context(), c, "", func(context.Context, data.DBTX) error { return nil }); !errors.Is(err, ErrNoReason) {
		t.Errorf("no reason: %v", err)
	}
	if err := Global(t.Context(), nil, "x.y", func(context.Context, data.DBTX) error { return nil }); !errors.Is(err, ErrNoCell) {
		t.Errorf("no cell: %v", err)
	}
}

// The record is written by the transaction of the work: it exists if and only if the work committed, so a failure of the
// audit trail cannot leave a committed change reported as an error, and a rolled-back change leaves no event.
func TestTheEventOfGlobalWorkCommitsWithTheWorkAndOnlyWithIt(t *testing.T) {
	c := newCell(t)
	boom := errors.New("boom")
	if err := Global(t.Context(), c, "test.fail", func(context.Context, data.DBTX) error { return boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if n := len(eventsOf(t, c)); n != 0 {
		t.Fatalf("failed work left %d events", n)
	}
	if err := Global(t.Context(), c, "test.ok", func(context.Context, data.DBTX) error { return nil }); err != nil {
		t.Fatal(err)
	}
	got := eventsOf(t, c)
	if len(got) != 1 || got[0].Reason != "test.ok" || got[0].Subject != uuid.Nil {
		t.Fatalf("events %+v", got)
	}
	// What the events part does with them: read after an id, then remove up to it.
	if more, err := c.Pending(t.Context(), got[0].ID, 10); err != nil || len(more) != 0 {
		t.Errorf("after the last: %d, %v", len(more), err)
	}
	if n, err := c.Trim(t.Context(), got[0].ID, 10); err != nil || n != 1 {
		t.Errorf("trim: %d, %v", n, err)
	}
	// The trim itself is global work, and left its own event.
	if left := eventsOf(t, c); len(left) != 1 || left[0].Reason != reasonTrimOutbox {
		t.Errorf("after the trim: %+v", left)
	}
}

func TestEachStateHasItsOwnListAndAnUnknownStateIsRefused(t *testing.T) {
	c := newCell(t)
	byState := map[State]uuid.UUID{Active: mustCreate(t, c, "listed-active").ID()}
	for _, s := range []State{Suspended, Deleting, Deleted} {
		o := mustCreate(t, c, "listed-"+string(s))
		byState[s] = o.ID()
		steps := map[State][]State{Suspended: {Suspended}, Deleting: {Deleting}, Deleted: {Deleting, Deleted}}[s]
		for _, step := range steps {
			if _, err := c.stepWith(t.Context(), reasonSuspend, o.ID(), step, nil, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	for state, id := range byState {
		page, err := c.List(t.Context(), ListParams{State: &state})
		if err != nil || len(page.Items) != 1 || page.Items[0].ID() != id || page.Items[0].State() != state {
			t.Errorf("the %s: %+v, %v", state, page, err)
		}
	}
	unknown := State("unknown")
	if _, err := c.List(t.Context(), ListParams{State: &unknown}); !errors.Is(err, ErrInvalidState) {
		t.Errorf("an unknown state: %v", err)
	}
}
