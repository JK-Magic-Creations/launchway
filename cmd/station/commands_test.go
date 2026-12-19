package main

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/state"
)

// fakeServer answers the Station's calls the way the server does for a Station that joins, is revoked, or rotates its key.
// revoked says whether the claim stream ends with the revocation.
type fakeServer struct {
	org, station, pool uuid.UUID
	refuseJoin         bool
	// revoked is shared, so a test can revoke the Station after it joined.
	revoked *atomic.Bool
}

// reply writes the text of an answer. A write the client no longer reads has nothing to report to the program.
func reply(w http.ResponseWriter, text string) {
	if _, err := io.WriteString(w, text); err != nil {
		return
	}
}

func (f fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/stations/join":
		if f.refuseJoin {
			w.WriteHeader(http.StatusUnauthorized)
			reply(w, `{"title":"t","code":"unauthenticated"}`)
			return
		}
		reply(w, `{"station":"`+f.station.String()+`","organization":"`+f.org.String()+`","pool":"`+f.pool.String()+`","key_version":1,"labels":["linux"]}`)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/station-claims"):
		if f.revoked != nil && f.revoked.Load() {
			reply(w, "event: close\ndata: {\"reason\":\"identity_revoked\"}\n\n")
			return
		}
		reply(w, "event: empty\ndata: {}\n\n")
	case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/station-key"):
		reply(w, `{"key_version":2}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// serverAt starts the fake server and returns it with its address.
func serverAt(t *testing.T, f fakeServer) string {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return srv.URL
}

// joinCodeFile writes a join code the owner alone can read and returns its path.
func joinCodeFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "code")
	writeWithMode(t, path, "lwj_test-only-code\n", 0o600)
	return path
}

// runWith runs the program with the arguments and returns its exit code and what it wrote to standard error.
func runWith(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var errs bytes.Buffer
	code := run(args, nil, io.Discard, &errs, fakeClock())
	return code, errs.String()
}

func TestAJoinSavesTheIdentityAndTheKeyAndNamesThePool(t *testing.T) {
	f := fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New()}
	server := serverAt(t, f)
	dir := filepath.Join(t.TempDir(), "state")
	code, errs := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t))
	if code != exitOK || !strings.Contains(errs, "joined acme, in pool "+f.pool.String()) {
		t.Fatalf("join: exit %d, %q", code, errs)
	}
	d, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, key, err := d.Load()
	if err != nil {
		t.Fatal(err)
	}
	if id.Station != f.station || id.OrganizationID != f.org || id.Pool != f.pool || id.KeyVersion != 1 || id.Organization != "acme" || len(key) != ed25519.PrivateKeySize {
		t.Fatalf("the saved identity is %+v", id)
	}
}

func TestAJoinThatIsRefusedSavesNothing(t *testing.T) {
	server := serverAt(t, fakeServer{refuseJoin: true})
	dir := filepath.Join(t.TempDir(), "state")
	code, errs := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t))
	if code != exitFailed || !strings.Contains(errs, "refused the join") {
		t.Fatalf("a refused join: exit %d, %q", code, errs)
	}
	d, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Load(); !errors.Is(err, state.ErrNotJoined) {
		t.Fatalf("a refused join left an identity: %v", err)
	}
}

func TestAStationJoinsOnlyOnce(t *testing.T) {
	server := serverAt(t, fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New()})
	dir := filepath.Join(t.TempDir(), "state")
	code, _ := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t))
	if code != exitOK {
		t.Fatalf("the first join: exit %d", code)
	}
	code, errs := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t))
	if code != exitFailed || !strings.Contains(errs, "already joined") {
		t.Fatalf("the second join: exit %d, %q", code, errs)
	}
}

// TestACommandsFlagsAndArgumentsAreChecked: a command with an unknown flag, or with an argument it does not take, is a usage error, before
// it touches the state directory.
func TestACommandsFlagsAndArgumentsAreChecked(t *testing.T) {
	for _, args := range [][]string{{"run", "--no-such-flag"}, {"run", "extra"}, {"rotate-key", "--no-such-flag"}, {"rotate-key", "extra"}} {
		if code, errs := runWith(t, args...); code != exitUsage {
			t.Fatalf("%v: exit %d, %q; want a usage error", args, code, errs)
		}
	}
}

func TestRunWithoutAnIdentityIsAFailure(t *testing.T) {
	code, errs := runWith(t, "run", "--state-dir", filepath.Join(t.TempDir(), "state"))
	if code != exitFailed || !strings.Contains(errs, "not joined") {
		t.Fatalf("run before a join: exit %d, %q", code, errs)
	}
}

func TestRunEndsWithTheRefusalWhenTheServerRevokesTheStation(t *testing.T) {
	var revoked atomic.Bool
	server := serverAt(t, fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New(), revoked: &revoked})
	dir := filepath.Join(t.TempDir(), "state")
	if code, errs := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t)); code != exitOK {
		t.Fatalf("join: exit %d, %q", code, errs)
	}
	revoked.Store(true)
	code, errs := runWith(t, "run", "--state-dir", dir)
	if code != exitRefused || !strings.Contains(errs, "no longer accepts this Station") {
		t.Fatalf("a revoked Station's run: exit %d, %q", code, errs)
	}
}

func TestRotateKeyKeepsTheNewKeyAndItsVersion(t *testing.T) {
	server := serverAt(t, fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New()})
	dir := filepath.Join(t.TempDir(), "state")
	if code, errs := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t)); code != exitOK {
		t.Fatalf("join: exit %d, %q", code, errs)
	}
	d, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, before, err := d.Load()
	if err != nil {
		t.Fatal(err)
	}
	code, errs := runWith(t, "rotate-key", "--state-dir", dir)
	if code != exitOK || !strings.Contains(errs, "key version 2") {
		t.Fatalf("rotate-key: exit %d, %q", code, errs)
	}
	id, after, err := d.Load()
	if err != nil {
		t.Fatal(err)
	}
	if id.KeyVersion != 2 || bytes.Equal(before, after) {
		t.Fatalf("after the rotation the version is %d and the key is unchanged: %v", id.KeyVersion, bytes.Equal(before, after))
	}
}

func TestAJoinCodeFileThatIsMissingOrACAFileThatIsMissingFails(t *testing.T) {
	server := serverAt(t, fakeServer{})
	dir := filepath.Join(t.TempDir(), "state")
	missing := filepath.Join(t.TempDir(), "absent")
	if code, _ := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", missing); code != exitFailed {
		t.Errorf("a missing join code file: exit %d", code)
	}
	if code, _ := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t), "--ca-file", missing); code != exitFailed {
		t.Errorf("a missing CA file: exit %d", code)
	}
	if code, _ := runWith(t, "run", "--state-dir", dir, "--log-format", "yaml"); code != exitFailed {
		t.Errorf("a log format that is not known: exit %d", code)
	}
}

// TestTheStdinJoinCodeReachesTheServer reads the code from standard input and joins with it.
func TestTheStdinJoinCodeReachesTheServer(t *testing.T) {
	server := serverAt(t, fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New()})
	dir := filepath.Join(t.TempDir(), "state")
	var errs bytes.Buffer
	code := run([]string{"join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", "-"}, strings.NewReader(" lwj_test-only-code \n"), io.Discard, &errs, fakeClock())
	if code != exitOK {
		t.Fatalf("join from standard input: exit %d, %q", code, errs.String())
	}
}

// secretFiles writes a store file and a ceiling file the Station accepts and returns their paths.
func secretFiles(t *testing.T, storeMode os.FileMode) (stores, ceiling string) {
	t.Helper()
	dir := t.TempDir()
	stores, ceiling = filepath.Join(dir, "stores.json"), filepath.Join(dir, "ceiling.json")
	writeWithMode(t, stores, `{"stores":[{"name":"inline","kind":"inline","values":{"deploy":"test-only-not-a-secret"}}]}`, storeMode)
	writeWithMode(t, ceiling, `{"rules":[{"stores":["inline"],"keys":["*"],"uses":["env"]}]}`, 0o600)
	return stores, ceiling
}

func TestRunRefusesAStoreFileOthersCanReadBeforeItReadsTheIdentity(t *testing.T) {
	stores, ceiling := secretFiles(t, 0o644)
	code, errs := runWith(t, "run", "--state-dir", filepath.Join(t.TempDir(), "state"), "--secret-stores", stores, "--ceiling", ceiling)
	if code != exitFailed || strings.Contains(errs, "not joined") || strings.Contains(errs, "test-only-not-a-secret") {
		t.Fatalf("a readable store file stops the start, and its content is not shown: exit %d, %q", code, errs)
	}
}

func TestRunReadsAPrivateStoreFileAndCeilingThenNeedsTheIdentity(t *testing.T) {
	stores, ceiling := secretFiles(t, 0o600)
	code, errs := runWith(t, "run", "--state-dir", filepath.Join(t.TempDir(), "state"), "--secret-stores", stores, "--ceiling", ceiling)
	if code != exitFailed || !strings.Contains(errs, "not joined") {
		t.Fatalf("both files are accepted and the run goes on to the identity: exit %d, %q", code, errs)
	}
}

func TestStoresWithNoCeilingAreAUsageError(t *testing.T) {
	stores, ceiling := secretFiles(t, 0o600)
	stateDir := filepath.Join(t.TempDir(), "state")
	if code, errs := runWith(t, "run", "--state-dir", stateDir, "--secret-stores", stores); code != exitUsage || !strings.Contains(errs, "--ceiling") {
		t.Fatalf("stores without a ceiling do not start: exit %d, %q", code, errs)
	}
	if code, errs := runWith(t, "run", "--state-dir", stateDir, "--ceiling", ceiling); code != exitUsage {
		t.Fatalf("a ceiling alone is a usage error: exit %d, %q", code, errs)
	}
}
