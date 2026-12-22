package wall

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/walldb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// NewCell makes a cell on a fresh, migrated database that only this test uses, with the sources migrated after the
// kernel's. It connects the way the server does: the application login, and the read login for read-only work. Tests of
// the tenancy part and of modules use it.
func NewCell(t testing.TB, sources ...data.Source) *admin.Cell {
	t.Helper()
	cell, _ := NewCellAt(t, sources...)
	return cell
}

// NewCellAt is NewCell that also returns the address of the database (as the application login), for a test that looks at
// the database from outside, such as the plan of a statement (testlib.ExplainGenericBound).
func NewCellAt(t testing.TB, sources ...data.Source) (cell *admin.Cell, appURL string) {
	t.Helper()
	return NewCellWith(t, Pool{}, sources...)
}

// Pool is how a test sizes the write pool of a cell and says who takes part in the deletion of an Organization; a zero field is
// the default.
type Pool struct {
	// MaxConns is the most connections the pool opens.
	MaxConns int32
	// IdleInTx is how long a transaction may sit idle before the database ends it.
	IdleInTx time.Duration
	// AcquireTimeout is how long a transaction waits for a free connection.
	AcquireTimeout time.Duration
	// Participants are the parts that take part in the deletion of an Organization, in the order they erase.
	Participants []tenancy.Participant
	// Transport is how the write pool reaches the server (testlib.Over); "" as the test server is reached.
	Transport testlib.Transport
	// Erase gives the cell the erase login's pool, which the sweep of a deleted Organization needs to remove its ledger.
	Erase bool
	// Database is the address, as the application login, of a database the test made (testlib.DatabaseURLBefore); "" makes a fresh,
	// fully migrated one with the sources.
	Database string
	// Settings checks the values the cell gives Organizations for the settings of modules (a module.Set); nil writes none.
	Settings admin.SettingRule
}

// NewCellWith is NewCellAt with the write pool sized as the test says.
func NewCellWith(t testing.TB, size Pool, sources ...data.Source) (cell *admin.Cell, appURL string) {
	t.Helper()
	url := size.Database
	if url == "" {
		url = testlib.DatabaseURL(t, sources...)
	}
	testlib.Guard(t, url) // every database test is scanned: a sealed column holds an envelope in every row
	writeURL := url
	if size.Transport != "" {
		writeURL = testlib.Over(t, url, size.Transport)
	}
	write, err := data.Open(t.Context(), data.Config{URL: writeURL, Name: "launchway-wall", MaxConns: size.MaxConns, IdleInTxTimeout: size.IdleInTx, AcquireTimeout: size.AcquireTimeout})
	if err != nil {
		t.Fatalf("wall: open the pool: %v", err)
	}
	t.Cleanup(write.Close)
	read, err := data.Open(t.Context(), data.Config{URL: testlib.ReadURL(t, url), Name: "launchway-wall-read"})
	if err != nil {
		t.Fatalf("wall: open the read pool: %v", err)
	}
	t.Cleanup(read.Close)
	cfg := admin.Config{Name: "wall", Pool: write, ReadPool: read, Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)), Participants: size.Participants, Settings: size.Settings}
	if size.Erase {
		erase, eerr := data.OpenErase(t.Context(), data.Config{URL: testlib.EraseURL(t, url), Name: "launchway-wall-erase"}, testlib.EraseLogin)
		if eerr != nil {
			t.Fatalf("wall: open the erase pool: %v", eerr)
		}
		t.Cleanup(erase.Close)
		cfg.ErasePool = erase
	}
	cell, err = admin.New(cfg)
	if err != nil {
		t.Fatalf("wall: make the cell: %v", err)
	}
	return cell, url
}

// RefusesParticipants says whether a cell made with these participants, in this order, is refused as a wrong list of participants.
// It fails the test on any other failure to make the cell.
func RefusesParticipants(t testing.TB, parts []tenancy.Participant) bool {
	t.Helper()
	_, err := admin.New(admin.Config{Name: "wall-participants", Pool: testlib.DataPool(t), Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)), Participants: parts})
	if err != nil && !errors.Is(err, admin.ErrBadParticipant) {
		t.Fatalf("wall: make the cell: %v", err)
	}
	return err != nil
}

// dumpOf reads every row of a table the Organization can see, as the JSON text the database makes of it.
func dumpOf(ctx context.Context, t testing.TB, scope tenancy.Scope, table string) string {
	t.Helper()
	var out string
	err := tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = dump(ctx, tx, table)
		return err
	})
	if err != nil {
		t.Fatalf("wall: read %s: %v", table, err)
	}
	return out
}

// dump reads a table through a handle.
func dump(ctx context.Context, tx tenancy.Tx, table string) (string, error) {
	schema, name, _ := strings.Cut(table, ".")
	doc, err := walldb.New(tx).DumpTable(ctx, walldb.DumpTableParams{SchemaName: schema, TableName: name})
	if err != nil {
		return "", err
	}
	var row struct {
		Dump string `xml:"dump"`
	}
	if err = xml.Unmarshal([]byte(doc), &row); err != nil {
		return "", err
	}
	return row.Dump, nil
}

func dumpAll(ctx context.Context, t testing.TB, o tenancy.Organization, tables []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range tables {
		out[table] = dumpOf(ctx, t, admin.OrgScope(o), table)
	}
	return out
}

// unboundFindings proves a transaction bound to no Organization sees nothing of any table.
func unboundFindings(ctx context.Context, t testing.TB, cell *admin.Cell, tables []string) []Finding {
	t.Helper()
	var out []Finding
	for _, table := range tables {
		var got string
		err := admin.Global(ctx, cell, "wall.unbound_look", func(ctx context.Context, tx data.DBTX) (err error) {
			got, err = dump(ctx, tx, table)
			return err
		})
		if err != nil {
			t.Fatalf("wall: unbound read of %s: %v", table, err)
		}
		if got != "[]" {
			out = append(out, Finding{Kind: UnboundSeesRows, Table: table, Detail: "a transaction bound to no Organization read rows"})
		}
	}
	return out
}

// What each check of the owner login finds, as the Detail of a Finding of kind OwnerReachesWall.
const (
	DetailUnboundRead   = "the owner login, bound to no Organization, read rows"
	DetailBoundRead     = "the owner login, bound to Organization A, read rows other than A's"
	DetailUnboundDelete = "the owner login, bound to no Organization, removed rows or the delete failed otherwise"
	DetailUnboundUpdate = "the owner login, bound to no Organization, changed rows or the update failed otherwise"
	DetailUnboundInsert = "the owner login, bound to no Organization, inserted a row"
	DetailInsertOther   = "the owner login, bound to Organization A, inserted a row of Organization B"
	DetailMoveOther     = "the owner login, bound to Organization A, moved a row of A to Organization B"
)

// ownerFindings proves the owner login, which owns every table, is held by the wall as well: FORCE ROW LEVEL SECURITY makes
// the policy apply to the owner of a table, and this reads and writes every table as that login to see that it does. Every
// attempt is in a transaction that is rolled back. For each table:
//   - unbound, a read sees no row, a delete and an update change none (or are refused) and an insert is refused;
//   - bound to Organization A, a read sees exactly A's rows (the dump the application login sees), and an insert of a row of
//     Organization B, or an UPDATE that moves a row of A to B, is refused.
func ownerFindings(ctx context.Context, t testing.TB, appURL string, tables []string, a, b *side) []Finding {
	t.Helper()
	owner := testlib.OwnerAccessTo(ctx, t, appURL)
	var out []Finding
	report := func(table, detail string) {
		out = append(out, Finding{Kind: OwnerReachesWall, Table: table, Detail: detail})
	}
	for _, table := range tables {
		schema, name, _ := strings.Cut(table, ".")
		bind := func(org string) func(ctx context.Context, tx data.DBTX) error {
			return func(ctx context.Context, tx data.DBTX) error {
				if org == "" {
					return nil
				}
				return walldb.New(tx).BindOrganization(ctx, org)
			}
		}
		read := func(org string) (got string) {
			err := owner.Try(ctx, func(ctx context.Context, tx data.DBTX) (err error) {
				if err = bind(org)(ctx, tx); err == nil {
					got, err = dump(ctx, tx, table)
				}
				return err
			})
			if err != nil {
				t.Fatalf("wall: read %s as the owner: %v", table, err)
			}
			return got
		}
		if got := read(""); got != "[]" {
			report(table, DetailUnboundRead)
		}
		if got := read(a.org.ID().String()); got != a.before[table] {
			report(table, DetailBoundRead)
		}
		unbound := ""
		for _, c := range []struct{ write, detail string }{
			{testlib.OwnerDeleteAll, DetailUnboundDelete},
			{testlib.OwnerUpdateAll, DetailUnboundUpdate},
		} {
			if err := owner.Write(ctx, c.write, unbound, schema, name, ""); err != nil && !testlib.RefusedByPolicy(err) {
				report(table, c.detail+" (the statement ended with: "+testlib.Describe(err)+")")
			}
		}
		for _, c := range []struct{ write, bindTo, rowOf, detail string }{
			{testlib.OwnerInsertRow, unbound, a.org.ID().String(), DetailUnboundInsert},
			{testlib.OwnerInsertRow, a.org.ID().String(), b.org.ID().String(), DetailInsertOther},
			{testlib.OwnerMoveRow, a.org.ID().String(), b.org.ID().String(), DetailMoveOther},
		} {
			if err := owner.Write(ctx, c.write, c.bindTo, schema, name, c.rowOf); !testlib.RefusedByPolicy(err) {
				report(table, c.detail+" (the statement ended with: "+testlib.Describe(err)+")")
			}
		}
	}
	return out
}

// tokenSet is the values of an Organization's rows.
type tokenSet map[string]bool

// tokensOf collects every text value of the dumps, walking into nested JSON, so ids (which a dump shows as text) and names
// are both there.
func tokensOf(t testing.TB, dumps map[string]string) tokenSet {
	t.Helper()
	out := tokenSet{}
	for table, text := range dumps {
		var rows any
		if err := json.Unmarshal([]byte(text), &rows); err != nil {
			t.Fatalf("wall: the dump of %s is not JSON: %v", table, err)
		}
		collect(rows, out)
	}
	return out
}

func collect(v any, into tokenSet) {
	switch x := v.(type) {
	case string:
		if x != "" {
			into[x] = true
		}
	case []any:
		for _, e := range x {
			collect(e, into)
		}
	case map[string]any:
		for _, e := range x {
			collect(e, into)
		}
	}
}

// onlyIn are the tokens of s that o does not have: what tells s's rows from o's.
func (s tokenSet) onlyIn(o tokenSet) []string {
	var out []string
	for tok := range s {
		if !o[tok] && !looksLikeATime(tok) {
			out = append(out, tok)
		}
	}
	sort.Strings(out)
	return out
}

func looksLikeATime(s string) bool {
	return len(s) > 19 && s[4] == '-' && s[7] == '-' && s[10] == 'T'
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil && len(s) == 36
}

// NewOrganization makes an Organization in the cell and returns its scope, for a test of what a module does for one Organization.
func NewOrganization(t testing.TB, cell *admin.Cell, slug string) tenancy.Scope {
	t.Helper()
	o, err := cell.Create(t.Context(), admin.CreateParams{Slug: slug})
	if err != nil {
		t.Fatalf("wall: make an Organization: %v", err)
	}
	return admin.OrgScope(o)
}

// Cell is the cell the helpers of this package make, for a test that holds one and may not import the admin part.
type Cell = admin.Cell

// SweepBatches runs at most maxBatches transactions of the sweep of an Organization that is being deleted, and says whether it is done.
func SweepBatches(ctx context.Context, cell *Cell, id uuid.UUID, maxBatches int) (bool, error) {
	res, err := cell.Sweep(ctx, id, admin.SweepOptions{MaxBatches: maxBatches})
	return res.Done, err
}

// DeleteOrganization deletes an Organization of the cell as an operator does, sweeping until every part has erased what it kept
// of it, for a test of a module's part in the deletion that may not import the admin part. It fails the test when the sweep does
// not end within maxSweeps transactions.
func DeleteOrganization(t testing.TB, cell *Cell, scope tenancy.Scope, maxSweeps int) {
	t.Helper()
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	id := scope.Organization().ID()
	if _, err := cell.BeginDeletion(op, id); err != nil {
		t.Fatalf("wall: begin the deletion: %v", err)
	}
	for range maxSweeps {
		res, err := cell.Sweep(op, id, admin.SweepOptions{})
		if err != nil {
			t.Fatalf("wall: sweep: %v", err)
		}
		if res.Done {
			return
		}
	}
	t.Fatalf("wall: the deletion did not end in %d sweeps", maxSweeps)
}

// ScopeOf is the scope of an Organization that already exists in the cell (made by a seed, say), found by its id.
func ScopeOf(ctx context.Context, cell *admin.Cell, id uuid.UUID) (tenancy.Scope, error) {
	o, err := cell.GetByID(ctx, id)
	if err != nil {
		return tenancy.Scope{}, err
	}
	return admin.OrgScope(o), nil
}

// InOrg opens a transaction of the Organization of scope through the raw door (tenancy.InOrg), for a test of a kernel part that
// reads its Organization's ledger, makes its catalogue's recorder or delivers what the part itself delivers outside a unit. The raw
// door is kept to its homes (rule org-door); a test reaches it through this helper, which is one of them.
func InOrg(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return tenancy.InOrg(ctx, scope, opts, fn)
}

// LocksHeld lists what the transaction's own session holds so far, to ask after what a unit of work touched: the relations of the schema
// whose names begin with the prefix (a statement that names a table, a read as much as a write, holds a lock on it, and its indexes, to the
// end of the transaction) as "relation <name>", and the advisory locks as "advisory". A table that is not listed was named by no statement.
func LocksHeld(ctx context.Context, t testing.TB, tx tenancy.Tx, schema, prefix string) []string {
	t.Helper()
	doc, err := walldb.New(tx).LocksOfThisSession(ctx, walldb.LocksOfThisSessionParams{SchemaName: schema, Prefix: prefix})
	if err != nil {
		t.Fatalf("wall: read the locks of the session: %v", err)
	}
	var out []string
	for _, row := range strings.Split(doc, "</row>") {
		_, rest, found := strings.Cut(row, "<locktype>")
		if !found {
			continue
		}
		locktype, rest, _ := strings.Cut(rest, "</locktype>")
		if locktype == "advisory" {
			out = append(out, "advisory")
			continue
		}
		_, rest, _ = strings.Cut(rest, "<relation>")
		name, _, _ := strings.Cut(rest, "</relation>")
		out = append(out, "relation "+name)
	}
	return out
}

// StatementsThatWrote is how many statements of the transaction wrote the rows of the table that stand now: one for a statement that wrote
// thousands, and as many as the rows when each was written by its own.
func StatementsThatWrote(ctx context.Context, t testing.TB, tx tenancy.Tx, schema, table string) int {
	t.Helper()
	doc, err := walldb.New(tx).StatementsThatWrote(ctx, walldb.StatementsThatWroteParams{SchemaName: schema, TableName: table})
	if err != nil {
		t.Fatalf("wall: count the statements that wrote %s.%s: %v", schema, table, err)
	}
	_, rest, _ := strings.Cut(doc, "<statements>")
	count, _, _ := strings.Cut(rest, "</statements>")
	n, err := strconv.Atoi(count)
	if err != nil {
		t.Fatalf("wall: the count of the statements that wrote %s.%s is %q", schema, table, doc)
	}
	return n
}

// CannotBeSlug says no Organization can hold a word, as a protocol door's prefix must be, for a test that may not import the
// admin part.
func CannotBeSlug(word string) bool { return admin.CannotBeSlug(word) }
