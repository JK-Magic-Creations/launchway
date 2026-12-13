package records_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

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
	if _, until, werr := records.Window(now, time.Time{}, month(2100, 1)); werr != nil || !until.Equal(now.Add(24*time.Hour)) {
		t.Errorf("an end far ahead is cut to a day after now: %v, %v", until, werr)
	}
	if from, until := records.SearchWindow(now); !from.Equal(month(2027, 2)) || !until.Equal(now.Add(24*time.Hour)) {
		t.Errorf("the window of a read by id: %v to %v", from, until)
	}
	if f, u := records.SearchWindow(now); len(records.Months(f, u, nil)) != records.MaxMonths-1 {
		t.Errorf("the searchable window is %d months", len(records.Months(f, u, nil)))
	}
	if n := len(records.Months(month(2027, 2), month(2028, 3).Add(time.Hour), nil)); n != records.MaxMonths {
		t.Errorf("a window of %d months", n)
	}
}

// The months of a window are walked newest first, each cut to the window, and a cursor starts the walk in its own month.
func TestAWindowIsWalkedMonthByMonthFromTheCursor(t *testing.T) {
	from, until := month(2027, 3).Add(time.Hour), month(2027, 5).Add(2*time.Hour)
	got := records.Months(from, until, nil)
	want := []records.Month{
		{From: month(2027, 5), Until: until, Cursor: records.Position{At: until, ID: uuid.Max}},
		{From: month(2027, 4), Until: month(2027, 5), Cursor: records.Position{At: month(2027, 5), ID: uuid.Max}},
		{From: from, Until: month(2027, 4), Cursor: records.Position{At: month(2027, 4), ID: uuid.Max}},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("months %v", got)
	}
	at := records.Position{At: month(2027, 4).Add(3 * time.Hour), ID: uuid.New()}
	got = records.Months(from, until, &at)
	if len(got) != 2 || got[0].Cursor != at || !got[0].Until.Equal(at.At.Add(time.Microsecond)) || got[1].Until != month(2027, 4) {
		t.Fatalf("months below a cursor %v", got)
	}
	if got := records.Months(from, until, &records.Position{At: from.Add(-time.Hour)}); len(got) != 0 {
		t.Fatalf("a cursor below the window leaves %v", got)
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

// pages reads every page of a query to the end: each page full but the last, each next position below the one before.
func pages(t *testing.T, scope tenancy.Scope, q records.Query) []uuid.UUID {
	t.Helper()
	var got []uuid.UUID
	for n := 0; ; n++ {
		p := read(t, scope, q)
		got = append(got, idsOf(p.Rows)...)
		if p.Next == nil {
			return got
		}
		if len(p.Rows) != int(q.Limit) {
			t.Fatalf("a page of %d with a next page", len(p.Rows))
		}
		if q.After != nil && !before(*p.Next, *q.After) {
			t.Fatalf("the next page starts at %v, not below %v", p.Next, q.After)
		}
		if n > 1000 {
			t.Fatal("the pages do not end")
		}
		q.After = p.Next
	}
}

func before(a, b records.Position) bool {
	return a.At.Before(b.At) || a.At.Equal(b.At) && compareIDs(a.ID, b.ID) < 0
}

func TestAPageOfOneRequestReadsItsEntriesNewestFirstToTheEnd(t *testing.T) {
	w := newWorld(t)
	var mine []ledgerfix.Entry
	var want []uuid.UUID
	for i := range uint32(500) {
		at := month(2027, 3).Add(time.Duration(i) * 3 * time.Hour) // runs over into May
		e := ledgerfix.Entry{N: i, TxnAt: at}
		if i%7 == 0 {
			e.Request = "req-wanted"
			want = append(want, ledgerfix.IDAt(at, i))
		}
		mine = append(mine, e)
	}
	ledgerfix.Write(t, w.url, w.a.Organization().ID(), mine)
	// The other Organization has entries of a request with the same id, newer than all of them.
	ledgerfix.Write(t, w.url, w.b.Organization().ID(), []ledgerfix.Entry{{N: 1, TxnAt: month(2027, 6), Request: "req-wanted"}})
	slices.Reverse(want)
	got := pages(t, w.a, records.Query{Request: "req-wanted", From: month(2027, 1), Until: month(2027, 7), Limit: 7})
	if !slices.Equal(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
	if _, err := records.Read(t.Context(), nil, w.a, records.Query{Request: "r", Kind: tombstoned}); !errors.Is(err, entry.ErrNotInTx) {
		t.Errorf("no transaction: %v", err)
	}
	for name, q := range map[string]records.Query{
		"a request and a kind":       {Request: "r", Kind: tombstoned, From: month(2027, 1), Until: month(2027, 7)},
		"an actor and a thing":       {Actor: uuid.New(), Target: uuid.New(), From: month(2027, 1), Until: month(2027, 7)},
		"no window":                  {Request: "r"},
		"a window of fifteen months": {From: month(2027, 1), Until: month(2028, 4)},
	} {
		err := tenancy.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
			_, rerr := records.Read(ctx, tx, w.a, q)
			return rerr
		})
		if !errors.Is(err, records.ErrBadQuery) && !errors.Is(err, records.ErrBadWindow) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Many entries written by one transaction share their recording time: the id orders them, and a page that ends among them is
// followed by the rest.
func TestEntriesOfOneTransactionArePagedByTheirIds(t *testing.T) {
	w := newWorld(t)
	at := month(2027, 4).Add(5 * time.Hour)
	var same []ledgerfix.Entry
	for i := range uint32(25) {
		same = append(same, ledgerfix.Entry{N: i, TxnAt: at})
	}
	ids := ledgerfix.Write(t, w.url, w.a.Organization().ID(), same)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return -compareIDs(a, b) })
	if got := pages(t, w.a, records.Query{From: month(2027, 4), Until: month(2027, 5), Limit: 4}); !slices.Equal(got, ids) {
		t.Errorf("read %v\nwant %v", got, ids)
	}
}

// The order and the window are the ledger's recording time: an entry whose writer's clock was days off is found where it was
// recorded, and shows its writer's time.
func TestAnEntryIsFoundByWhenItWasRecordedWhateverItsWriterSaid(t *testing.T) {
	w := newWorld(t)
	at := month(2027, 4).Add(5 * time.Hour)
	ids := ledgerfix.Write(t, w.url, w.a.Organization().ID(), []ledgerfix.Entry{
		{N: 1, TxnAt: at, HappenedAt: at.Add(-9 * 24 * time.Hour)},
		{N: 2, TxnAt: at.Add(time.Minute), HappenedAt: at.Add(6 * 24 * time.Hour)},
		{ID: uuid.New(), TxnAt: at.Add(2 * time.Minute)},
	})
	p := read(t, w.a, records.Query{From: at, Until: at.Add(time.Hour), Limit: 10})
	slices.Reverse(ids)
	if !slices.Equal(idsOf(p.Rows), ids) || !p.Rows[2].At.Equal(at.Add(-9*24*time.Hour)) || !p.Rows[2].TxnAt.Equal(at) {
		t.Fatalf("read %v", p.Rows)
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
	// While the reader pages: newer entries are recorded (they belong to a later read), and one recorded below the reader's
	// position, which a later page must not skip.
	late := ledgerfix.Write(t, w.url, org, []ledgerfix.Entry{
		{N: 200, TxnAt: month(2027, 6).Add(time.Hour)}, {N: 201, TxnAt: month(2027, 6).Add(2 * time.Hour)},
		{N: 202, TxnAt: month(2027, 6).Add(-90 * time.Second)},
	})
	for p.Next != nil {
		q.After = p.Next
		p = read(t, w.a, q)
		got = append(got, idsOf(p.Rows)...)
	}
	// The entries come newest first by recording time; the late ones recorded after the reader's position belong to a later read,
	// and the one recorded below it (a transaction that began before the reader's first page and committed after) is found.
	want := []uuid.UUID{written[9], written[7], written[5], written[3], written[1], written[8], late[2], written[6], written[4], written[2], written[0]}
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
	// Nothing about the month is worked out from the id: an id that carries no time is found in its month too.
	random := ledgerfix.Write(t, w.url, w.a.Organization().ID(), []ledgerfix.Entry{{ID: uuid.New(), TxnAt: month(2027, 3).Add(time.Hour)}})[0]
	err = tenancy.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		r, gerr := records.Get(ctx, tx, w.a, random, month(2027, 1), month(2028, 1))
		if gerr == nil && r.ID != random {
			t.Errorf("read %v for %v", r.ID, random)
		}
		return gerr
	})
	if err != nil {
		t.Fatalf("an id that carries no time: %v", err)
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
