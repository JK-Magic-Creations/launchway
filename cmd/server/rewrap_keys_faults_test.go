package main

import (
	"bytes"
	"context"
	"flag"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// rootKeyIs gives the setup's server another -key-ref.
func rootKeyIs(s setup, ref string) setup {
	out := s
	out.args = slices.Clone(s.args)
	out.args[slices.Index(out.args, "-key-ref")+1] = ref
	return out
}

// members is the Owner's read of the Organization, which needs the Organization's keys.
func members(t *testing.T, r *running, token, when string) {
	t.Helper()
	if status, body, _ := r.call("GET", "/v1/organizations/acme/members", token, ""); status != 200 {
		t.Errorf("%s: the members: %d %s", when, status, body)
	}
}

// The documented order of a change of the root key, with two servers that go on serving through it: the new key beside the old
// one, both restarted, rewrap, both restarted on the new key, rewrap again, and only then the old key gone.
func TestTheDocumentedOrderKeepsTwoServersServing(t *testing.T) {
	s := newSetup(t)
	a, b := startOn(t, s, wiring{}), startOn(t, s, wiring{})
	code, token, errOut := createOrganizationOf(t, s, "-slug", "acme", "-name", "Acme", "-reason", "first run")
	if code != 0 {
		t.Fatalf("create-organization: %d %s", code, errOut)
	}
	token = strings.TrimSpace(token)
	restart := func(r *running, on setup) *running {
		r.stop()
		<-r.done
		return startOn(t, on, wiring{})
	}
	serve := func(when string) {
		t.Helper()
		members(t, a, token, when)
		members(t, b, token, when)
	}
	run := func(on setup, want string) {
		t.Helper()
		code, out, errOut := hostCommandAs(t, "rewrap-keys", on.hostArgs())
		if code != 0 || !strings.Contains(out, want) || !strings.Contains(out, "Load both keys on every server first") {
			t.Fatalf("rewrap-keys: exit %d, %q, %s", code, out, errOut)
		}
		if may := strings.Contains(out, "may leave the keyring"); may != strings.HasPrefix(want, "No key") {
			t.Errorf("says the old key may go: %v, after %q", may, out)
		}
	}

	keyringOf(t, s, map[string]string{keyRef: "r", "next": "n"})
	a, b = restart(a, s), restart(b, s)
	serve("both keys, the old -key-ref")
	next := rootKeyIs(s, "next")
	run(next, "Keys moved under next: 1 of the installation, 2 of Organizations.")
	serve("after rewrap, before the restart")
	a = restart(a, next)
	serve("one server on the new -key-ref")
	b = restart(b, next)
	serve("both on the new -key-ref")
	run(next, "No key had to be moved")
	keyringOf(t, s, map[string]string{"next": "n"})
	a, b = restart(a, next), restart(b, next)
	serve("the old key gone")
	wantRunsRecorded(t, next, `"installation_keys":1`, `"organization_keys":2`, `"key_ref":"next"`)
	for _, r := range []*running{a, b} {
		r.stop()
		<-r.done
	}
}

// wantRunsRecorded checks the installation's trail: one entry for each of the two runs, the first with the facts given.
func wantRunsRecorded(t *testing.T, s setup, facts ...string) {
	t.Helper()
	trail, err := onTheHost(t, s).Trail(t.Context(), uuid.Nil, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var runs []string
	started := 0
	for _, e := range trail {
		if e.Kind == access.KindRewrapStarted {
			started++
		}
		if e.Kind == access.KindKeysRewrapped {
			runs = append(runs, string(e.Facts))
		}
	}
	if started != 2 {
		t.Errorf("%d entries say a run began, want 2", started)
	}
	if len(runs) != 2 {
		t.Fatalf("entries of the runs: %q", runs)
	}
	for _, want := range facts {
		if !strings.Contains(runs[0], want) {
			t.Errorf("the first run's entry does not say %s: %s", want, runs[0])
		}
	}
}

// A run that leaves a key behind, or cannot open one, ends with 1, says where, and never says that the old key may go.
func TestRewrapKeysSaysWhatItLeft(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	for _, slug := range []string{"acme", "umbrella"} {
		if code, _, errOut := createOrganizationOf(t, s, "-slug", slug, "-name", slug, "-reason", "first run", "-no-token"); code != 0 {
			t.Fatalf("create-organization: %d %s", code, errOut)
		}
	}
	r.stop()
	<-r.done
	keyringOf(t, s, map[string]string{keyRef: "r", "next": "n"})
	next := rootKeyIs(s, "next")
	wrong := next.hostArgs()
	wrong[slices.Index(wrong, "-cell")+1] = "elsewhere"
	wantLeft := func(args []string, wants ...string) {
		t.Helper()
		code, out, errOut := hostCommandAs(t, "rewrap-keys", args)
		if code != 1 || strings.Contains(out+errOut, "may leave") {
			t.Errorf("rewrap-keys: exit %d, %q, %s", code, out, errOut)
		}
		for _, want := range wants {
			if !strings.Contains(errOut, want) {
				t.Errorf("does not say %q: %s", want, errOut)
			}
		}
	}
	// No Organization lives in the cell named: the installation's keys move, the Organizations' are counted.
	wantLeft(wrong, "4 of Organizations of cell "+s.args[slices.Index(s.args, "-cell")+1])
	if code, out, errOut := hostCommandAs(t, "rewrap-keys", next.hostArgs()); code != 0 || !strings.Contains(out, "0 of the installation, 4 of Organizations") {
		t.Fatalf("with the right cell: exit %d, %q, %s", code, out, errOut)
	}
	// Other bytes under the same name open nothing: the run finds it out, for every Organization, and does not stop at one.
	keyringOf(t, s, map[string]string{"next": "x"})
	wantLeft(next.hostArgs(), "organization acme", "organization umbrella", "the keys of the installation")
}

// A key that cannot be opened holds back its own Organization and no other.
func TestOneOrganizationThatDoesNotOpenBlocksNoOther(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	for _, slug := range []string{"acme", "umbrella"} {
		if code, _, errOut := createOrganizationOf(t, s, "-slug", slug, "-name", slug, "-reason", "first run", "-no-token"); code != 0 {
			t.Fatalf("create-organization: %d %s", code, errOut)
		}
	}
	r.stop()
	<-r.done
	damageKeys(t, s, "acme")
	keyringOf(t, s, map[string]string{keyRef: "r", "next": "n"})
	code, out, errOut := hostCommandAs(t, "rewrap-keys", rootKeyIs(s, "next").hostArgs())
	if code != 1 || strings.Contains(out+errOut, "may leave") || !strings.Contains(errOut, "organization acme") || strings.Contains(errOut, "organization umbrella") {
		t.Fatalf("rewrap-keys: exit %d, %q, %s", code, out, errOut)
	}
	if !strings.Contains(errOut, "2 of Organizations.\n") || !strings.Contains(errOut, "2 of Organizations of cell") {
		t.Errorf("the other Organization's keys: %s", errOut)
	}
}

// onTheHost parses the flags a host command takes and opens what such a command works with.
func onTheHost(t *testing.T, s setup) hostCell {
	t.Helper()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	a := hostCommandFlags(fs)
	if err := fs.Parse(s.hostArgs()); err != nil {
		t.Fatal(err)
	}
	if err := checkHostFlags(a); err != nil {
		t.Fatal(err)
	}
	_, at, done, err := onHost(t.Context(), *a, wiring{}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(done)
	return at
}

// damageKeys puts bytes that open nothing in place of every key of the Organization.
func damageKeys(t *testing.T, s setup, slug string) {
	t.Helper()
	at := onTheHost(t, s)
	o, err := at.GetBySlug(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	store := keystore.New()
	err = admin.Operate(t.Context(), admin.OrgScope(o), tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		recs, lerr := store.List(ctx, tx, o.ID())
		if lerr != nil {
			return lerr
		}
		for _, rec := range recs {
			if werr := store.Rewrap(ctx, tx, o.ID(), rec.ID, rec.Ref, crypt.NewWrapped(bytes.Repeat([]byte{1}, 60))); werr != nil {
				return werr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
