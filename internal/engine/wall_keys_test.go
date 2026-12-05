package engine

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/keyring"
	"github.com/jk-magic-creations/launchway/internal/sealing"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The wall, stage S4: each Organization has its own key-encryption key under the installation's root key, what is
// sealed for one does not open for another, one can be rotated or shredded without touching the rest.

func startSealing(t *testing.T, e *Engine, h keyring.Holder) *sealing.Service {
	t.Helper()
	svc, err := sealing.Start(context.Background(), sealing.Options{DB: e.Database(), Holder: h, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Instance: "t"})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func rootHolder(t *testing.T) keyring.Holder {
	t.Helper()
	k, err := keyring.NewRandomKey()
	if err != nil {
		t.Fatal(err)
	}
	h, err := keyring.FromKey("key_file", "test", k)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func countWhere(t *testing.T, e *Engine, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func TestEachOrganizationSealsUnderItsOwnKeys(t *testing.T) {
	ctx := context.Background()
	addr, h := testdb.New(t), rootHolder(t)
	e := openMulti(t, addr, newClock())
	tb := newTwoBases(t, e)
	svc := startSealing(t, e, h)
	orgA, orgB := store.BindingOrg(tb.a), store.BindingOrg(tb.b)
	bind := func(org string) keyring.Binding {
		return keyring.Binding{Purpose: keyring.PurposeSecrets, Org: org, Table: "t", Column: "c", Row: "r"}
	}
	a, err := svc.Keys().Seal(ctx, bind(orgA), []byte("canary-of-acme"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := svc.Keys().Seal(ctx, bind(orgB), []byte("canary-of-bravo"))
	d, _ := svc.Keys().Seal(ctx, bind(""), []byte("canary-of-default"))

	// Each opens only for its own.
	for _, c := range []struct{ org, sealed, want string }{{orgA, a, "canary-of-acme"}, {orgB, b, "canary-of-bravo"}, {"", d, "canary-of-default"}} {
		if got, err := svc.Keys().Open(ctx, bind(c.org), c.sealed); err != nil || string(got) != c.want {
			t.Fatalf("%q: %q %v", c.org, got, err)
		}
	}
	for name, c := range map[string]struct{ org, sealed string }{"acme's value with bravo's keys": {orgB, a}, "bravo's value with acme's keys": {orgA, b},
		"acme's value with the default's keys": {"", a}, "the default's value with acme's keys": {orgA, d}} {
		if got, err := svc.Keys().Open(ctx, bind(c.org), c.sealed); err == nil {
			t.Errorf("%s opened: %q", name, got)
		}
	}
	// The keys are rows of their Organization, wrapped by their Organization's key-encryption key; the default's stay
	// under the installation's.
	if n := countWhere(t, e, `SELECT count(*) FROM encryption_base_keks WHERE base_id = ?`, string(tb.a.ID())); n != 1 {
		t.Errorf("acme has %d key-encryption keys", n)
	}
	if n := countWhere(t, e, `SELECT count(*) FROM encryption_base_keks WHERE base_id = ?`, string(store.DefaultBaseID)); n != 0 {
		t.Errorf("the default Organization has %d keys of its own", n)
	}
	if n := countWhere(t, e, `SELECT count(*) FROM encryption_deks WHERE base_id = ? AND org = ?`, string(tb.b.ID()), string(tb.b.ID())); n != 1 {
		t.Errorf("bravo's data keys: %d", n)
	}
	if n := countWhere(t, e, `SELECT count(*) FROM encryption_base_keks WHERE base_id = ?`, string(tb.c.ID())); n != 0 {
		t.Errorf("the control Organization has %d keys it never used", n)
	}
	// A restarted server opens it all again from the database and the root key.
	svc2 := startSealing(t, e, h)
	if got, err := svc2.Keys().Open(ctx, bind(orgA), a); err != nil || string(got) != "canary-of-acme" {
		t.Fatalf("after a restart: %q %v", got, err)
	}
	// Opened with another installation's root key, nothing opens.
	if _, err := sealing.Start(ctx, sealing.Options{DB: e.Database(), Holder: rootHolder(t), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}); err == nil {
		t.Error("another root key opened the keys")
	}
}

func TestRotatingAndShreddingOneOrganizationsKeys(t *testing.T) {
	ctx := context.Background()
	addr, h := testdb.New(t), rootHolder(t)
	e := openMulti(t, addr, newClock())
	tb := newTwoBases(t, e)
	svc := startSealing(t, e, h)
	orgA, orgB := store.BindingOrg(tb.a), store.BindingOrg(tb.b)
	bind := func(org string) keyring.Binding {
		return keyring.Binding{Purpose: keyring.PurposeSecrets, Org: org, Table: "t", Column: "c", Row: "r"}
	}
	a, _ := svc.Keys().Seal(ctx, bind(orgA), []byte("canary-of-acme"))
	b, _ := svc.Keys().Seal(ctx, bind(orgB), []byte("canary-of-bravo"))
	wrapped := func(base store.Scope) string {
		var w string
		if err := e.db.QueryRow(`SELECT wrapped FROM encryption_base_keks WHERE base_id = ? AND retired_at = 0`, string(base.ID())).Scan(&w); err != nil {
			t.Fatal(err)
		}
		return w
	}
	bravoBefore := wrapped(tb.b)

	// Rotating acme's key re-wraps acme's data keys only.
	res, err := svc.RotateBase(ctx, orgA)
	if err != nil || res.KEKVersion != 2 || res.Rewrapped != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if wrapped(tb.b) != bravoBefore {
		t.Error("bravo's key-encryption key changed when acme's was rotated")
	}
	if n := countWhere(t, e, `SELECT count(*) FROM encryption_base_keks WHERE base_id = ?`, string(tb.a.ID())); n != 2 {
		t.Errorf("acme's key-encryption keys after the rotation: %d", n)
	}
	svc2 := startSealing(t, e, h)
	for _, c := range []struct{ org, sealed, want string }{{orgA, a, "canary-of-acme"}, {orgB, b, "canary-of-bravo"}} {
		if got, err := svc2.Keys().Open(ctx, bind(c.org), c.sealed); err != nil || string(got) != c.want {
			t.Fatalf("after the rotation, %q: %q %v", c.org, got, err)
		}
	}
	// The installation-wide rotation covers every Organization's keys and still loses nothing.
	if _, err := svc2.Rotate(ctx, true); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ org, sealed, want string }{{orgA, a, "canary-of-acme"}, {orgB, b, "canary-of-bravo"}} {
		if got, err := startSealing(t, e, h).Keys().Open(ctx, bind(c.org), c.sealed); err != nil || string(got) != c.want {
			t.Fatalf("after the full rotation, %q: %q %v", c.org, got, err)
		}
	}
	// Shredding acme destroys its keys; nothing sealed for it opens again, here or after a restart; bravo is untouched.
	if _, _, err := svc2.ShredBase(ctx, orgA); err == nil {
		t.Fatal("an active Organization's keys were shredded")
	}
	if err := e.Bases().SetStatus(ctx, tb.a.ID(), "suspended"); err != nil {
		t.Fatal(err)
	}
	deks, keks, err := svc2.ShredBase(ctx, orgA)
	if err != nil || deks == 0 || keks == 0 {
		t.Fatalf("shredded %d data keys and %d key-encryption keys: %v", deks, keks, err)
	}
	if n := countWhere(t, e, `SELECT count(*) FROM encryption_deks WHERE base_id = ?`, string(tb.a.ID())); n != 0 {
		t.Errorf("acme still has %d data keys", n)
	}
	svc3 := startSealing(t, e, h)
	if _, err := svc3.Keys().Open(ctx, bind(orgA), a); err == nil {
		t.Fatal("a shredded Organization's value opened")
	}
	if got, err := svc3.Keys().Open(ctx, bind(orgB), b); err != nil || string(got) != "canary-of-bravo" {
		t.Fatalf("bravo after acme was shredded: %q %v", got, err)
	}
	// Nothing makes new keys for the shredded Organization, even if something tries to seal for it.
	if _, err := svc3.Keys().Seal(ctx, bind(orgA), []byte("again")); err == nil {
		t.Error("a key was made for a suspended, shredded Organization")
	}
	if n := countWhere(t, e, `SELECT count(*) FROM encryption_base_keks WHERE base_id = ?`, string(tb.a.ID())); n != 0 {
		t.Errorf("%d key-encryption keys were made again for the shredded Organization", n)
	}
	if _, _, err := svc3.ShredBase(ctx, ""); err == nil {
		t.Error("the default Organization's keys were shredded")
	}
}

// Second factors of the same name in two Organizations: each is sealed with its Organization bound in, the sealing
// passes walk both (the same name is two rows), and a value cannot be moved from one Organization's row to the other's.
func TestSecondFactorsOfTheSameNameInTwoOrganizations(t *testing.T) {
	ctx := context.Background()
	addr, h := testdb.New(t), rootHolder(t)
	e := openMulti(t, addr, newClock())
	tb := newTwoBases(t, e)
	svc := startSealing(t, e, h)
	box := svc.TOTP()
	for _, c := range []struct {
		sc     store.Scope
		secret string
	}{{tb.a, "SECRET-OF-ACME-AAAA"}, {tb.b, "SECRET-OF-BRAVO-BBBB"}} {
		if err := tb.id.CreateLocalAccount(c.sc, &store.LocalAccount{Username: "alice", Role: "admin", PasswordHash: "h", CreatedAt: 1}, nil); err != nil {
			t.Fatal(err)
		}
		if err := tb.id.SetTOTP(c.sc, "alice", c.secret, true, box); err != nil {
			t.Fatal(err)
		}
	}
	raw := func(sc store.Scope) string {
		var s string
		if err := e.db.QueryRow(`SELECT totp_secret FROM local_accounts WHERE base_id = ? AND username = 'alice'`, string(sc.ID())).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	a, b := raw(tb.a), raw(tb.b)
	if strings.Contains(a+b, "SECRET-OF") {
		t.Fatal("a second factor is stored in the clear")
	}
	if got, err := box.OpenRowIn(store.BindingOrg(tb.a), "alice", a); err != nil || string(got) != "SECRET-OF-ACME-AAAA" {
		t.Fatalf("acme's: %q %v", got, err)
	}
	if _, err := box.OpenRowIn(store.BindingOrg(tb.b), "alice", a); err == nil {
		t.Error("acme's second factor opened as bravo's")
	}
	if _, err := box.OpenRowIn("", "alice", a); err == nil {
		t.Error("acme's second factor opened as the default Organization's")
	}
	// Moved to the other Organization's row, it does not open there either.
	if _, err := e.db.Exec(`UPDATE local_accounts SET totp_secret = ? WHERE base_id = ? AND username = 'alice'`, a, string(tb.b.ID())); err != nil {
		t.Fatal(err)
	}
	if _, err := box.OpenRowIn(store.BindingOrg(tb.b), "alice", raw(tb.b)); err == nil {
		t.Error("a second factor moved between Organizations opened")
	}
	if _, err := e.db.Exec(`UPDATE local_accounts SET totp_secret = ? WHERE base_id = ? AND username = 'alice'`, b, string(tb.b.ID())); err != nil {
		t.Fatal(err)
	}
	// A pass that re-seals under new data keys walks both rows, each under its own Organization's keys.
	rot, err := svc.Rotate(ctx, true)
	if err != nil || rot.Resealed < 2 {
		t.Fatalf("the pass re-sealed %d values: %+v %v", rot.Resealed, rot, err)
	}
	res, err := svc.Migrate(ctx, true)
	if err != nil || res.Failed != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if got, err := box.OpenRowIn(store.BindingOrg(tb.a), "alice", raw(tb.a)); err != nil || string(got) != "SECRET-OF-ACME-AAAA" {
		t.Fatalf("acme's after the pass: %q %v", got, err)
	}
	if got, err := box.OpenRowIn(store.BindingOrg(tb.b), "alice", raw(tb.b)); err != nil || string(got) != "SECRET-OF-BRAVO-BBBB" {
		t.Fatalf("bravo's after the pass: %q %v", got, err)
	}
	d, err := svc.VerifyAll(ctx)
	if err != nil || d.Failed != 0 || d.Opened < 2 {
		t.Fatalf("the restore drill: %+v %v", d, err)
	}
}

// Key operations walk every Organization, a suspended one too: the root-key replacement re-wraps its keys, the orphan
// search looks at them, the restore drill opens its values.
func TestKeyOperationsCoverSuspendedOrganizations(t *testing.T) {
	ctx := context.Background()
	addr, oldH := testdb.New(t), rootHolder(t)
	e := openMulti(t, addr, newClock())
	tb := newTwoBases(t, e)
	svc := startSealing(t, e, oldH)
	bind := keyring.Binding{Purpose: keyring.PurposeSecrets, Org: store.BindingOrg(tb.a), Table: "t", Column: "c", Row: "r"}
	sealed, err := svc.Keys().Seal(ctx, bind, []byte("canary-of-acme"))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Bases().SetStatus(ctx, tb.a.ID(), "suspended"); err != nil {
		t.Fatal(err)
	}
	// The rewrap to a new root key reaches the suspended Organization's key.
	newH := rootHolder(t)
	svc2, err := sealing.Start(ctx, sealing.Options{DB: e.Database(), Holder: newH, Previous: []keyring.Holder{oldH}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Instance: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := svc2.Rewrap(ctx); err != nil || n < 2 {
		t.Fatalf("rewrapped %d: %v", n, err)
	}
	svc3 := startSealing(t, e, newH) // only the new root key
	if got, err := svc3.Keys().Open(ctx, bind, sealed); err != nil || string(got) != "canary-of-acme" {
		t.Fatalf("a suspended Organization's value with only the new root key: %q %v", got, err)
	}
	// Its keys are listed, and an orphan search with a root key that cannot open them finds them.
	if ks, err := svc3.Keyring().DataKeys(ctx); err != nil || len(ks) == 0 {
		t.Fatalf("data keys: %v %v", ks, err)
	}
	orphans, err := keyring.FindOrphans(ctx, e.Database(), e.Database().KeyStore(), rootHolder(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range orphans {
		found = found || o.Org == store.BindingOrg(tb.a)
	}
	if !found {
		t.Errorf("the orphan search did not look at the suspended Organization's key: %+v", orphans)
	}
}

// appSealingDB is the sealing service's database as the application's role has it: no ownership of the tables and no
// BYPASSRLS, so a statement that does not set the Organization finds nothing in an Organization's table.
type appSealingDB struct {
	db  *sql.DB
	reg *store.Registry
	env *store.Env
}

func newAppSealingDB(app *sql.DB) *appSealingDB {
	env := &store.Env{DB: store.SQLConn{DB: app, PG: true}, PG: true}
	return &appSealingDB{db: app, env: env, reg: store.NewRegistry(env, true)}
}

func (a *appSealingDB) Exec(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return a.db.ExecContext(ctx, store.Rebind(true, q), args...)
}
func (a *appSealingDB) Query(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return a.db.QueryContext(ctx, store.Rebind(true, q), args...)
}
func (a *appSealingDB) QueryRow(ctx context.Context, q string, args ...any) *sql.Row {
	return a.db.QueryRowContext(ctx, store.Rebind(true, q), args...)
}
func (a *appSealingDB) WriteLock() func() { return func() {} }
func (a *appSealingDB) Postgres() bool    { return true }
func (a *appSealingDB) KeyStore() keyring.KeyStore {
	return keyStore{store.NewKeys(a.env, a.reg)}
}
func (a *appSealingDB) BaseIDs(ctx context.Context) ([]string, error) {
	bs, err := a.reg.List(ctx)
	var out []string
	for _, b := range bs {
		out = append(out, string(b.ID))
	}
	return out, err
}
func (a *appSealingDB) InBase(ctx context.Context, base string, fn func(keyring.DB) error) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.base_id', $1, true)`, base); err != nil {
		return err
	}
	if err := fn(appTx{tx}); err != nil {
		return err
	}
	return tx.Commit()
}

type appTx struct{ tx *sql.Tx }

func (a appTx) Exec(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return a.tx.ExecContext(ctx, store.Rebind(true, q), args...)
}
func (a appTx) Query(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return a.tx.QueryContext(ctx, store.Rebind(true, q), args...)
}
func (a appTx) QueryRow(ctx context.Context, q string, args ...any) *sql.Row {
	return a.tx.QueryRowContext(ctx, store.Rebind(true, q), args...)
}

// Under the application's role, which the wall's row-level security binds, the sealing passes still walk every
// Organization's secrets, one Organization at a time through its scope, a suspended one included.
func TestSealingPassesWorkAsTheApplicationRole(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	ctx := context.Background()
	addr, h := testdb.New(t), rootHolder(t)
	e := openMultiRLS(t, addr, newClock())
	tb := newTwoBases(t, e)
	owner := startSealing(t, e, h)
	for _, c := range []struct {
		sc     store.Scope
		secret string
	}{{tb.a, "SECRET-OF-ACME-AAAA"}, {tb.b, "SECRET-OF-BRAVO-BBBB"}} {
		if err := tb.id.CreateLocalAccount(c.sc, &store.LocalAccount{Username: "alice", Role: "admin", PasswordHash: "h", CreatedAt: 1}, nil); err != nil {
			t.Fatal(err)
		}
		if err := tb.id.SetTOTP(c.sc, "alice", c.secret, true, owner.TOTP()); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Bases().SetStatus(ctx, tb.b.ID(), "suspended"); err != nil {
		t.Fatal(err)
	}
	app := newAppSealingDB(appRole(t, e, addr))
	svc, err := sealing.Start(ctx, sealing.Options{DB: app, Holder: h, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Instance: "app"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := svc.VerifyAll(ctx)
	if err != nil || d.Failed != 0 || d.Opened < 2 {
		t.Fatalf("the restore drill as the application role: %+v %v", d, err)
	}
	rep, err := svc.Report(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Sealed < 2 || rep.Remaining != 0 {
		t.Errorf("the report as the application role: sealed %d, remaining %d", rep.Sealed, rep.Remaining)
	}
	rot, err := svc.Rotate(ctx, true)
	if err != nil || rot.Resealed < 2 {
		t.Fatalf("the rotation as the application role: %+v %v", rot, err)
	}
	// Opened afterwards by the owner's service: each under its own Organization's keys.
	for _, sc := range []store.Scope{tb.a, tb.b} {
		var stored string
		if err := e.db.QueryRow(`SELECT totp_secret FROM local_accounts WHERE base_id = ? AND username = 'alice'`, string(sc.ID())).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if _, err := startSealing(t, e, h).TOTP().OpenRowIn(store.BindingOrg(sc), "alice", stored); err != nil {
			t.Errorf("after the pass as the application role: %v", err)
		}
	}
}

// The application's role is granted on the tables before several Organizations are turned on; the one-way step that
// drops and makes the tables again gives the grants back.
func TestGrantsSurviveTheContractionOfTheKeys(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("privileges are PostgreSQL's: set " + testdb.EnvVar)
	}
	addr, clk := testdb.New(t), newClock()
	single := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	app := appRole(t, single, addr)
	single.Close()
	e := openMultiRLS(t, addr, clk)
	_ = e
	for _, name := range store.Names(store.Scoped) {
		if _, err := app.Exec(`SELECT 1 FROM ` + name + ` LIMIT 0`); err != nil {
			t.Errorf("the application role lost its privileges on %s: %v", name, err)
		}
	}
}
