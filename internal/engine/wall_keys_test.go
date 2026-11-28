package engine

import (
	"context"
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
