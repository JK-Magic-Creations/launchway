package wall

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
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

// Pool is how a test sizes the write pool of a cell; a zero field is the pool's default.
type Pool struct {
	// MaxConns is the most connections the pool opens.
	MaxConns int32
	// IdleInTx is how long a transaction may sit idle before the database ends it.
	IdleInTx time.Duration
	// AcquireTimeout is how long a transaction waits for a free connection.
	AcquireTimeout time.Duration
}

// NewCellWith is NewCellAt with the write pool sized as the test says.
func NewCellWith(t testing.TB, size Pool, sources ...data.Source) (cell *admin.Cell, appURL string) {
	t.Helper()
	url := testlib.DatabaseURL(t, sources...)
	write, err := data.Open(t.Context(), data.Config{URL: url, Name: "launchway-wall", MaxConns: size.MaxConns, IdleInTxTimeout: size.IdleInTx, AcquireTimeout: size.AcquireTimeout})
	if err != nil {
		t.Fatalf("wall: open the pool: %v", err)
	}
	t.Cleanup(write.Close)
	read, err := data.Open(t.Context(), data.Config{URL: testlib.ReadURL(t, url), Name: "launchway-wall-read"})
	if err != nil {
		t.Fatalf("wall: open the read pool: %v", err)
	}
	t.Cleanup(read.Close)
	cell, err = admin.New(admin.Config{Name: "wall", Pool: write, ReadPool: read, Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))})
	if err != nil {
		t.Fatalf("wall: make the cell: %v", err)
	}
	return cell, url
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

// Watcher looks at what the other sessions of one test database are doing, as the test server's superuser: the owner and the
// application login see no state or wait of a session that is not theirs. A test uses it to know that a statement is held up by
// a lock, or that the pool has ended an idle transaction, instead of guessing from a pause.
type Watcher struct {
	t testing.TB
	h data.DBTX
}

// Watch is a Watcher of the database at appURL.
func Watch(t testing.TB, appURL string) *Watcher {
	t.Helper()
	return &Watcher{t: t, h: testlib.AdministratorHandle(t, appURL)}
}

// LockWaiting says whether some session is waiting for a lock right now.
func (w *Watcher) LockWaiting(ctx context.Context) bool {
	w.t.Helper()
	doc, err := walldb.New(w.h).LockWaiters(ctx)
	if err != nil {
		w.t.Fatalf("wall: look for a waiting session: %v", err)
	}
	return !strings.Contains(doc, "<waiting>0</waiting>")
}

// IdleInTransaction says whether some session sits idle inside an open transaction right now.
func (w *Watcher) IdleInTransaction(ctx context.Context) bool {
	w.t.Helper()
	doc, err := walldb.New(w.h).IdleInTransaction(ctx)
	if err != nil {
		w.t.Fatalf("wall: look for idle transactions: %v", err)
	}
	return !strings.Contains(doc, "<idle>0</idle>")
}

// RowVersions is the version stamp of every row of schema.table, in one text. It differs between two looks when a statement wrote a
// row in between, even one that gave a column the value it had.
func (w *Watcher) RowVersions(ctx context.Context, schema, table string) string {
	w.t.Helper()
	doc, err := walldb.New(w.h).RowVersions(ctx, walldb.RowVersionsParams{SchemaName: schema, TableName: table})
	if err != nil {
		w.t.Fatalf("wall: read the row versions of %s.%s: %v", schema, table, err)
	}
	return doc
}

// NewOrganization makes an Organization in the cell and returns its scope, for a test of what a module does for one Organization.
func NewOrganization(t testing.TB, cell *admin.Cell, slug string) tenancy.Scope {
	t.Helper()
	o, err := cell.Create(t.Context(), admin.CreateParams{Slug: slug, Name: slug})
	if err != nil {
		t.Fatalf("wall: make an Organization: %v", err)
	}
	return admin.OrgScope(o)
}
