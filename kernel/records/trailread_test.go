package records_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func month(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }

func TestThirteenMonthsCanBeSearchedAndAnOlderStartIsRefusedNotEmptied(t *testing.T) {
	now := time.Date(2028, 2, 10, 12, 0, 0, 0, time.UTC)
	if got := records.SearchableFrom(now); !got.Equal(month(2027, 2)) {
		t.Fatalf("searchable from %v", got)
	}
	from, until, err := records.Window(now, time.Time{}, time.Time{})
	if err != nil || !from.Equal(month(2027, 2)) || !until.Equal(now.Add(24*time.Hour)) {
		t.Errorf("the default window is %v to %v (%v)", from, until, err)
	}
	if _, _, err = records.Window(now, month(2027, 2).Add(-time.Nanosecond), time.Time{}); !errors.Is(err, records.ErrArchived) {
		t.Errorf("a start a moment before the first searchable month: %v", err)
	}
	if _, _, err = records.Window(now, month(2027, 2), month(2027, 2)); !errors.Is(err, records.ErrBadWindow) {
		t.Errorf("an empty window: %v", err)
	}
	cases := []struct {
		made time.Time
		want error
	}{
		{month(2027, 1).Add(-48 * time.Hour), records.ErrArchived},
		{month(2027, 2).Add(-25 * time.Hour), records.ErrArchived},
		{month(2027, 2).Add(-time.Hour), nil},
		{month(2027, 6), nil},
	}
	for _, c := range cases {
		from, until, werr := records.EntryWindow(now, ledgerfix.IDAt(c.made, 1))
		if !errors.Is(werr, c.want) || (c.want == nil && (!from.Equal(month(2027, 2)) || !until.Equal(c.made.Add(24*time.Hour)))) {
			t.Errorf("an id made at %v: %v to %v, %v", c.made, from, until, werr)
		}
	}
	for _, id := range []uuid.UUID{uuid.Nil, uuid.NewSHA1(uuid.NameSpaceURL, []byte("v5")), uuid.Must(uuid.NewRandom())} {
		if _, _, werr := records.EntryWindow(now, id); !errors.Is(werr, records.ErrNoEntry) {
			t.Errorf("an id that is not a UUIDv7 (%s): %v", id, werr)
		}
	}
}

// read reads one page in a read-only transaction of the scope.
func read(t *testing.T, scope tenancy.Scope, q records.Query) records.Page {
	t.Helper()
	var p records.Page
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		p, err = records.Read(ctx, tx, scope, q)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func idsOf(rows []entry.Row) []uuid.UUID {
	out := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func TestAPageOfOneRequestLooksAtABoundedStretchAndTheNextPageGoesOn(t *testing.T) {
	w := newWorld(t)
	const n = 2*records.ScanSize + 500
	var mine []ledgerfix.Entry
	var want []uuid.UUID
	for i := range uint32(n) {
		at := month(2027, 3).Add(time.Duration(i) * time.Minute) // runs over into April
		e := ledgerfix.Entry{N: i, TxnAt: at}
		if i == 10 || i == records.ScanSize+100 || i == n-5 {
			e.Request = "req-wanted"
			want = append(want, ledgerfix.IDAt(at, i))
		}
		mine = append(mine, e)
	}
	ledgerfix.Write(t, w.url, w.a.Organization().ID(), mine)
	// The other Organization has entries of a request with the same id, newer than all of them.
	ledgerfix.Write(t, w.url, w.b.Organization().ID(), []ledgerfix.Entry{{N: 1, TxnAt: month(2027, 6), Request: "req-wanted"}})
	slices.Reverse(want)
	q := records.Query{Request: "req-wanted", From: month(2027, 1), Until: month(2027, 7), Limit: 50}
	var got []uuid.UUID
	pages := 0
	for {
		p := read(t, w.a, q)
		pages++
		got = append(got, idsOf(p.Rows)...)
		if p.Next == uuid.Nil {
			break
		}
		if pages > 10 {
			t.Fatal("the pages do not end")
		}
		q.Before = p.Next
	}
	if !slices.Equal(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
	// Each page looked at no more than ScanSize entries, so 2*ScanSize+500 take three pages (the last of which finds the end).
	if pages != 3 {
		t.Errorf("%d pages", pages)
	}
	full := read(t, w.a, records.Query{Request: "req-wanted", From: month(2027, 1), Until: month(2027, 7), Limit: 1})
	// The page is as full as asked; the next starts at the newest entry not yet read or, when the stretch held no more, below it.
	if len(full.Rows) != 1 || full.Next == uuid.Nil || compareIDs(full.Next, full.Rows[0].ID) > 0 {
		t.Errorf("a full page: %v, next %v", idsOf(full.Rows), full.Next)
	}
	if _, err := records.Read(t.Context(), nil, w.a, records.Query{Request: "r", Kind: tombstoned}); !errors.Is(err, entry.ErrNotInTx) {
		t.Errorf("no transaction: %v", err)
	}
	err := tenancy.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		_, rerr := records.Read(ctx, tx, w.a, records.Query{Request: "r", Kind: tombstoned})
		return rerr
	})
	if !errors.Is(err, records.ErrBadQuery) {
		t.Errorf("a request and a kind: %v", err)
	}
}

func TestPagesStayWholeAcrossAMonthWhileEntriesAreWritten(t *testing.T) {
	w := newWorld(t)
	org := w.a.Organization().ID()
	var first []ledgerfix.Entry
	for i := range uint32(5) {
		first = append(first, ledgerfix.Entry{N: i, TxnAt: month(2027, 6).Add(-time.Duration(5-i) * time.Minute)}, ledgerfix.Entry{N: 100 + i, TxnAt: month(2027, 6).Add(time.Duration(i) * time.Minute)})
	}
	written := ledgerfix.Write(t, w.url, org, first)
	q := records.Query{From: month(2027, 5), Until: month(2027, 8), Limit: 3}
	p := read(t, w.a, q)
	got := idsOf(p.Rows)
	// While the reader pages: newer entries are written (they belong to a later read), and one whose id was made before the
	// reader's position, by a writer whose clock was behind, which a later page must not skip.
	late := ledgerfix.Write(t, w.url, org, []ledgerfix.Entry{
		{N: 200, TxnAt: month(2027, 6).Add(time.Hour)}, {N: 201, TxnAt: month(2027, 6).Add(2 * time.Hour)},
		{ID: ledgerfix.IDAt(month(2027, 5).Add(-time.Hour), 7), TxnAt: month(2027, 6).Add(3 * time.Hour)},
	})
	for p.Next != uuid.Nil {
		q.Before = p.Next
		p = read(t, w.a, q)
		got = append(got, idsOf(p.Rows)...)
	}
	want := append(slices.Clone(written), late[2])
	slices.SortFunc(want, func(a, b uuid.UUID) int { return -compareIDs(a, b) })
	if !slices.Equal(got, want) {
		t.Errorf("read %v\nwant %v", got, want)
	}
}

func compareIDs(a, b uuid.UUID) int {
	for i := range a {
		if a[i] != b[i] {
			return int(a[i]) - int(b[i])
		}
	}
	return 0
}

// sealedEntry writes an entry of the scope's Organization with private fields sealed under its keys, and returns its id.
func sealedEntry(t *testing.T, w *world, keys *crypt.Service, scope tenancy.Scope, at time.Time, n uint32, fields string, store bool) uuid.UUID {
	t.Helper()
	id := ledgerfix.IDAt(at, n)
	plain := append([]byte("0123456789abcdef"), fields...)
	commit := sha256.Sum256(plain)
	col, err := crypt.SealedColumn("kernel.record_private", "fields_sealed")
	if err != nil {
		t.Fatal(err)
	}
	var sealed crypt.Sealed
	err = tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (serr error) {
		sealed, serr = keys.Seal(ctx, tx, scope, col, id, plain)
		return serr
	})
	if err != nil {
		t.Fatal(err)
	}
	var side []ledgerfix.Private
	if store {
		side = append(side, ledgerfix.Private{ID: id, TxnAt: at, Subject: person, Sealed: sealed.Bytes()})
	}
	ledgerfix.Write(t, w.url, scope.Organization().ID(), []ledgerfix.Entry{{N: n, TxnAt: at, PrivateCommit: commit[:]}}, side...)
	return id
}

// open reads the entry and opens its private fields with the key service given.
func open(t *testing.T, scope tenancy.Scope, keys records.Opener, id uuid.UUID) (records.Private, error) {
	t.Helper()
	var out records.Private
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		row, gerr := records.Get(ctx, tx, scope, id, month(2027, 1), month(2028, 1))
		if gerr != nil {
			return gerr
		}
		var oerr error
		out, oerr = records.OpenPrivate(ctx, tx, scope, keys, row)
		return oerr
	})
	return out, err
}

func TestPrivateFieldsOpenOnlyForTheirEntryAndEachRefusalIsItsOwn(t *testing.T) {
	w := newWorld(t)
	ring := crypttest.Ring(t)
	keys := crypttest.NewWith(t, ring, clock.NewFake(fakeStart))
	crypttest.Provision(t, keys, w.a)
	at := month(2027, 5).Add(10 * 24 * time.Hour)
	kept := sealedEntry(t, w, keys, w.a, at, 1, `{"email":"someone@example.com"}`, true)
	erased := sealedEntry(t, w, keys, w.a, at, 2, `{"email":"gone@example.com"}`, false)
	plainEntry := ledgerfix.Write(t, w.url, w.a.Organization().ID(), []ledgerfix.Entry{{N: 3, TxnAt: at}})[0]

	got, err := open(t, w.a, keys, kept)
	if err != nil || string(got.Fields) != `{"email":"someone@example.com"}` || got.Subject != person {
		t.Fatalf("opened %q about %v: %v", got.Fields, got.Subject, err)
	}
	if _, err = open(t, w.a, keys, erased); !errors.Is(err, records.ErrPrivateErased) {
		t.Errorf("erased: %v", err)
	}
	if _, err = open(t, w.a, keys, plainEntry); !errors.Is(err, records.ErrNoPrivate) {
		t.Errorf("no private fields: %v", err)
	}
	// Sealed fields of one entry put under another (the side row moved) do not open: the seal is bound to its row.
	moved := ledgerfix.IDAt(at, 4)
	sealedFor := sealedEntry(t, w, keys, w.a, at, 5, `{"email":"x@example.com"}`, true)
	var sealed []byte
	err = tenancy.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		row, gerr := records.Get(ctx, tx, w.a, sealedFor, month(2027, 1), month(2028, 1))
		if gerr != nil {
			return gerr
		}
		sealed, gerr = sealedBytes(ctx, tx, w.a, keys, row)
		return gerr
	})
	if err != nil {
		t.Fatal(err)
	}
	commit := sha256.Sum256([]byte("0123456789abcdef{}"))
	ledgerfix.Write(t, w.url, w.a.Organization().ID(), []ledgerfix.Entry{{N: 4, TxnAt: at, PrivateCommit: commit[:]}}, ledgerfix.Private{ID: moved, TxnAt: at, Sealed: sealed})
	if _, err = open(t, w.a, keys, moved); !errors.Is(err, records.ErrPrivateAltered) {
		t.Errorf("moved: %v", err)
	}
	if _, err = records.OpenPrivate(t.Context(), nil, w.a, keys, entry.Row{}); !errors.Is(err, entry.ErrNotInTx) {
		t.Errorf("no transaction: %v", err)
	}

	// The key is gone: revoked at the customer's key service (a server that has not cached it), then the keys destroyed.
	ring.Revoke(crypttest.Ref)
	fresh := crypttest.NewWith(t, ring, clock.NewFake(fakeStart))
	if _, err = open(t, w.a, fresh, kept); !errors.Is(err, records.ErrPrivateUnreadable) || !errors.Is(err, crypt.ErrKeyRevoked) {
		t.Errorf("revoked: %v", err)
	}
	if err = keys.Shred(t.Context(), w.a); err != nil {
		t.Fatal(err)
	}
	if _, err = open(t, w.a, keys, kept); !errors.Is(err, records.ErrPrivateUnreadable) || !errors.Is(err, crypt.ErrDestroyed) {
		t.Errorf("destroyed: %v", err)
	}
}

// sealedBytes is the side row of an entry as stored, read through the opener that keeps it: what an attacker who moves rows has.
func sealedBytes(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, keys *crypt.Service, row entry.Row) ([]byte, error) {
	var out []byte
	_, err := records.OpenPrivate(ctx, tx, scope, capture{keys, &out}, row)
	return out, err
}

// capture is an opener that keeps the sealed bytes it is handed.
type capture struct {
	inner records.Opener
	into  *[]byte
}

func (c capture) Open(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, col crypt.Column, row uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
	*c.into = sealed.Bytes()
	return c.inner.Open(ctx, tx, scope, col, row, sealed)
}

func TestFieldsThatDoNotMatchTheCommitmentAreRefused(t *testing.T) {
	w := newWorld(t)
	keys := crypttest.New(t)
	crypttest.Provision(t, keys, w.a)
	at := month(2027, 5)
	id := sealedEntry(t, w, keys, w.a, at, 1, `{"email":"someone@example.com"}`, true)
	for name, opener := range map[string]records.Opener{
		"other bytes":   fixedOpener(append([]byte("0123456789abcdef"), `{"email":"other@example.com"}`...)),
		"only a salt":   fixedOpener([]byte("0123456789abcdef")),
		"not canonical": fixedOpener(append([]byte("0123456789abcdef"), `{ "email": "someone@example.com" }`...)),
	} {
		if _, err := open(t, w.a, opener, id); !errors.Is(err, records.ErrPrivateAltered) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Bytes that match the commitment yet are not one canonical object are refused as well.
	array := []byte("0123456789abcdef[1]")
	commit := sha256.Sum256(array)
	other := ledgerfix.Write(t, w.url, w.a.Organization().ID(), []ledgerfix.Entry{{N: 2, TxnAt: at, PrivateCommit: commit[:]}},
		ledgerfix.Private{ID: ledgerfix.IDAt(at, 2), TxnAt: at, Sealed: crypttest.Envelope().Bytes()})[0]
	if _, err := open(t, w.a, fixedOpener(array), other); !errors.Is(err, records.ErrPrivateAltered) {
		t.Errorf("an array: %v", err)
	}
	if _, err := open(t, w.a, failingOpener{crypt.ErrCannotOpen}, id); !errors.Is(err, records.ErrPrivateAltered) {
		t.Errorf("a seal that does not open: %v", err)
	}
	unavailable := errors.New("the key service is down")
	if _, err := open(t, w.a, failingOpener{unavailable}, id); !errors.Is(err, unavailable) || errors.Is(err, records.ErrPrivateAltered) {
		t.Errorf("the key service down: %v", err)
	}
	// An entry row of another Organization is refused before anything is read.
	err := tenancy.InOrg(t.Context(), w.b, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		_, oerr := records.OpenPrivate(ctx, tx, w.b, keys, entry.Row{OrgID: w.a.Organization().ID(), ID: id, PrivateCommit: commit[:]})
		return oerr
	})
	if !errors.Is(err, entry.ErrWrongOrganization) {
		t.Errorf("another Organization's row: %v", err)
	}
}

type fixedOpener []byte

func (f fixedOpener) Open(context.Context, tenancy.Tx, tenancy.Scope, crypt.Column, uuid.UUID, crypt.Sealed) ([]byte, error) {
	return slices.Clone(f), nil
}

type failingOpener struct{ err error }

func (f failingOpener) Open(context.Context, tenancy.Tx, tenancy.Scope, crypt.Column, uuid.UUID, crypt.Sealed) ([]byte, error) {
	return nil, f.err
}

func TestAnEntryIsReadByItsIdOnlyInItsOrganizationAndItsWindow(t *testing.T) {
	w := newWorld(t)
	at := month(2027, 7)
	id := ledgerfix.Write(t, w.url, w.a.Organization().ID(), []ledgerfix.Entry{{N: 1, TxnAt: at, Request: "req-1", Facts: []byte(`{"n":1}`)}})[0]
	get := func(scope tenancy.Scope, from, until time.Time) (entry.Row, error) {
		var row entry.Row
		err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (gerr error) {
			row, gerr = records.Get(ctx, tx, scope, id, from, until)
			return gerr
		})
		return row, err
	}
	row, err := get(w.a, month(2027, 1), at.Add(24*time.Hour))
	if err != nil || row.ID != id || row.Request != "req-1" || string(row.Facts) != `{"n":1}` || !row.TxnAt.Equal(at) {
		t.Fatalf("read %+v: %v", row, err)
	}
	for name, c := range map[string]struct {
		scope       tenancy.Scope
		from, until time.Time
	}{
		"another Organization":     {w.b, month(2027, 1), at.Add(24 * time.Hour)},
		"a window after it":        {w.a, month(2027, 8), month(2027, 9)},
		"a window that ends at it": {w.a, month(2027, 1), at},
	} {
		if _, err = get(c.scope, c.from, c.until); !errors.Is(err, records.ErrNoEntry) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err = records.Get(t.Context(), nil, w.a, id, month(2027, 1), month(2028, 1)); !errors.Is(err, entry.ErrNotInTx) {
		t.Errorf("no transaction: %v", err)
	}
}

func TestAKindIsReadOnlyWhenAPartDeclaredIt(t *testing.T) {
	reg := entry.NewRegistry()
	declare(t, reg)
	reg.Freeze()
	if k, ok := records.DeclaredKind(reg, string(tombstoned)); !ok || k != tombstoned {
		t.Errorf("a declared kind: %q %v", k, ok)
	}
	if _, ok := records.DeclaredKind(reg, "blob.object.vanished"); ok {
		t.Error("a kind nobody declared was taken")
	}
}

// partitionMonth names the month of a partition of the ledger in the name of one of its indexes.
func partitionMonth() *regexp.Regexp {
	return regexp.MustCompile(`^record_(?:entries|private)_(\d{4}_\d{2})_`)
}

// monthsOf is the months whose partitions a plan read.
func monthsOf(t *testing.T, plan testlib.Plan) []string {
	t.Helper()
	if len(plan.SeqScans) != 0 {
		t.Errorf("seq scans %v", plan.SeqScans)
	}
	var out []string
	for _, ix := range plan.Indexes {
		m := partitionMonth().FindStringSubmatch(ix)
		if m == nil {
			t.Errorf("the index %s is not of a partition of the ledger", ix)
			continue
		}
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}

func monthNames(from time.Time, n int) []string {
	out := make([]string, n)
	for i := range out {
		m := from.AddDate(0, i, 0)
		out[i] = fmt.Sprintf("%04d_%02d", m.Year(), int(m.Month()))
	}
	return out
}

func TestTheReadsOfTheTrailReadOnlyTheMonthsOfTheirWindow(t *testing.T) {
	w := newWorld(t)
	org := w.a.Organization().ID()
	var all []ledgerfix.Entry
	for m := range 20 { // 2026-12 to 2028-07: every month of the window and some on each side
		perMonth := uint32(40)
		if m == 6 {
			perMonth = 3000 // June 2027 is large enough that reading it whole costs more than its index
		}
		for i := range perMonth {
			at := month(2026, 12).AddDate(0, m, 0).Add(time.Duration(i) * time.Minute)
			e := ledgerfix.Entry{N: i, TxnAt: at}
			if i%10 == 0 {
				e.Request = "req-plan"
			}
			all = append(all, e)
		}
	}
	ids := ledgerfix.Write(t, w.url, org, all)
	testlib.Analyze(t, w.url, "kernel.record_entries")
	now := time.Date(2028, 2, 10, 12, 0, 0, 0, time.UTC)
	from, until, err := records.Window(now, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	lit := func(s string) string { return "'" + s + "'" }
	ts := func(at time.Time) string { return lit(at.Format(time.RFC3339Nano)) + "::timestamptz" }
	uid := func(id uuid.UUID) string { return lit(id.String()) + "::uuid" }
	orgLit := uid(org)
	top := uid(uuid.Max)
	dir := "kernel/records/internal/recordsdb"
	newest := monthNames(month(2027, 2), 13)
	june := monthNames(month(2027, 6), 1)
	inJune := ids[6*40+1500]
	cases := []struct {
		name, query string
		args        []string
		want        []string
	}{
		{"the default search", "listEntries", []string{orgLit, top, uid(uuid.Nil), ts(from), ts(until), "51"}, newest},
		{"one month", "listEntries", []string{orgLit, top, uid(uuid.Nil), ts(month(2027, 6)), ts(month(2027, 7)), "51"}, june},
		{"a request, its entries", "listEntriesOfRequest", []string{orgLit, top, uid(uuid.Nil), ts(month(2027, 6)), ts(month(2027, 7)), lit("req-plan"), "51"}, june},
		{"an entry by its id", "getEntry", []string{orgLit, uid(inJune), ts(month(2027, 6)), ts(month(2027, 6).Add(48 * time.Hour))}, june},
		{"its private fields", "getPrivate", []string{orgLit, uid(inJune), ts(month(2027, 6).Add(1500 * time.Minute))}, june},
	}
	for _, c := range cases {
		plan := testlib.ExplainBound(t, w.url, org.String(), testlib.Generic, planByIndex(t), dir, c.query, c.args...)
		got := monthsOf(t, plan)
		t.Logf("%-24s months %v, rows %d, discarded %d", c.name, got, plan.Returned, plan.Discarded)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s read the months %v, want %v", c.name, got, c.want)
		}
	}
}

// pagesOf reads every page of a query to the end and returns the ids in the order read and how many requests it took.
func pagesOf(t *testing.T, scope tenancy.Scope, q records.Query, most int) ([]uuid.UUID, int) {
	t.Helper()
	var got []uuid.UUID
	for pages := 1; ; pages++ {
		p := read(t, scope, q)
		got = append(got, idsOf(p.Rows)...)
		if p.Next == uuid.Nil {
			return got, pages
		}
		if pages >= most {
			t.Fatalf("still a next page after %d requests", pages)
		}
		if compareIDs(p.Next, q.Before) >= 0 && q.Before != uuid.Nil {
			t.Fatalf("the next page starts at %v, not below %v", p.Next, q.Before)
		}
		q.Before = p.Next
	}
}

// A search of one kind in one hour of twenty busy days starts near the hour, not at the newest entry of the kind, and pages to the
// end within the stated number of requests: one per ScanSize entries of the kind between the hour less a day and the hour plus a
// day, one per page of what it finds, and one more. Each next page starts below the last.
func TestANarrowWindowStartsNearItsEntriesAndPagesToTheEndInBoundedRequests(t *testing.T) {
	w := newWorld(t)
	start := month(2027, 5)
	const days = 20
	var mine []ledgerfix.Entry
	var want []uuid.UUID
	from := start.Add(240 * time.Hour)
	until := from.Add(time.Hour)
	inMargin := 0
	for i := range uint32(days * 24 * 60) {
		at := start.Add(time.Duration(i) * time.Minute)
		mine = append(mine, ledgerfix.Entry{N: i, TxnAt: at, Kind: "api.busy"})
		if !at.Before(from) && at.Before(until) {
			want = append(want, ledgerfix.IDAt(at, i))
		}
		if !at.Before(from.Add(-24*time.Hour)) && at.Before(until.Add(24*time.Hour)) {
			inMargin++
		}
	}
	ledgerfix.Write(t, w.url, w.a.Organization().ID(), mine)
	slices.Reverse(want)
	const limit = 50
	most := (inMargin+records.ScanSize-1)/records.ScanSize + (len(want)+limit-1)/limit + 1
	got, pages := pagesOf(t, w.a, records.Query{Kind: "api.busy", From: from, Until: until, Limit: limit}, most)
	t.Logf("%d entries in %d requests (at most %d)", len(got), pages, most)
	if !slices.Equal(got, want) {
		t.Errorf("read %d entries, want %d", len(got), len(want))
	}
}
