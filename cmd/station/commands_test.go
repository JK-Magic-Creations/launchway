package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
	// gate, if set, holds each join: it tells entered a join arrived, and answers when gate is closed or sent to. joins counts them.
	gate, entered chan struct{}
	joins         *atomic.Int64
}

// reply writes the text of an answer. A write the client no longer reads has nothing to report to the program.
func reply(w http.ResponseWriter, text string) {
	if _, err := io.WriteString(w, text); err != nil {
		return
	}
}

// refuse answers with a problem as the server writes it: the Station takes nothing else for the server's word.
func refuse(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	reply(w, fmt.Sprintf(`{"type":"urn:launchway:problem:%s","title":"t","status":%d,"code":%q}`, code, status, code))
}

func (f fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/stations/join":
		f.join(w)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/station-claims"):
		if f.revoked != nil && f.revoked.Load() {
			reply(w, "event: close\ndata: {\"reason\":\"identity_revoked\"}\n\n")
			return
		}
		reply(w, "event: empty\ndata: {}\n\n")
	case f.revoked != nil && f.revoked.Load():
		refuse(w, http.StatusUnauthorized, "unauthenticated")
	case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/station-losses"):
		reply(w, `{"items":0}`)
	case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/station-key"):
		reply(w, `{"key_version":2}`)
	default:
		refuse(w, http.StatusNotFound, "not_found")
	}
}

// join takes a Station in, or refuses it.
func (f fakeServer) join(w http.ResponseWriter) {
	if f.refuseJoin {
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	if f.joins != nil {
		f.joins.Add(1)
	}
	if f.gate != nil {
		f.entered <- struct{}{}
		<-f.gate
	}
	reply(w, `{"station":"`+f.station.String()+`","organization":"`+f.org.String()+`","pool":"`+f.pool.String()+`","key_version":1,"labels":["linux"]}`)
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

// TestJoinningAgainIsAnIdempotentSuccess: a Station that has joined this server and Organization does nothing and succeeds, without
// reading the join code (the file is gone) or reaching the server (the address leads nowhere), and keeps its identity and key.
func TestJoinningAgainIsAnIdempotentSuccess(t *testing.T) {
	f := fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New()}
	server := serverAt(t, f)
	dir := filepath.Join(t.TempDir(), "state")
	code, _ := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t))
	if code != exitOK {
		t.Fatalf("the first join: exit %d", code)
	}
	d, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, firstKey, err := d.Load()
	if err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "no-such-code")
	code, errs := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", gone)
	if code != exitOK || !strings.Contains(errs, "already joined acme, in pool "+f.pool.String()) {
		t.Fatalf("the second join: exit %d, %q", code, errs)
	}
	id, key, err := d.Load()
	if err != nil || id.Station != f.station || !key.Equal(firstKey) {
		t.Fatalf("the second join changed the identity or the key: %+v, %v", id, err)
	}
	// The same server written with a trailing slash is the same server.
	code, errs = runWith(t, "join", "--state-dir", dir, "--server", server+"/", "--organization", "acme", "--join-code-file", gone)
	if code != exitOK || !strings.Contains(errs, "already joined") {
		t.Fatalf("a join with a trailing slash: exit %d, %q", code, errs)
	}
}

// TestAStationThatJoinedAnotherOrganizationOrServerIsNotMoved: the same state directory, another Organization or another server, is a
// failure that changes nothing.
func TestAStationThatJoinedAnotherOrganizationOrServerIsNotMoved(t *testing.T) {
	f := fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New()}
	server := serverAt(t, f)
	dir := filepath.Join(t.TempDir(), "state")
	if code, _ := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t)); code != exitOK {
		t.Fatalf("the first join: exit %d", code)
	}
	for name, args := range map[string][]string{
		"another Organization": {"--server", server, "--organization", "globex"},
		"another server":       {"--server", serverAt(t, f), "--organization", "acme"},
	} {
		code, errs := runWith(t, append([]string{"join", "--state-dir", dir, "--join-code-file", joinCodeFile(t)}, args...)...)
		if code != exitFailed || !strings.Contains(errs, "already joined another") {
			t.Errorf("%s: exit %d, %q", name, code, errs)
		}
	}
	d, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if id, _, err := d.Load(); err != nil || id.Organization != "acme" || id.Server != server {
		t.Fatalf("the identity changed: %+v, %v", id, err)
	}
}

// TestRejoinMakesANewKeyAndTakesTheNewIdentity: --rejoin is the way back for a revoked Station: a new code, a new key, the new identity.
func TestRejoinMakesANewKeyAndTakesTheNewIdentity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	first := fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New()}
	server := serverAt(t, first)
	if code, _ := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t)); code != exitOK {
		t.Fatalf("the first join: exit %d", code)
	}
	d, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, oldKey, err := d.Load()
	if err != nil {
		t.Fatal(err)
	}
	second := fakeServer{org: first.org, station: uuid.New(), pool: first.pool}
	other := serverAt(t, second)
	code, errs := runWith(t, "join", "--rejoin", "--state-dir", dir, "--server", other, "--organization", "acme", "--join-code-file", joinCodeFile(t))
	if code != exitOK || !strings.Contains(errs, "joined acme") {
		t.Fatalf("the rejoin: exit %d, %q", code, errs)
	}
	id, key, err := d.Load()
	if err != nil || id.Station != second.station || id.Server != other || key.Equal(oldKey) {
		t.Fatalf("after the rejoin: %+v, same key %v, %v", id, key.Equal(oldKey), err)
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
	code, errs := runWith(t, append([]string{"run", "--state-dir", filepath.Join(t.TempDir(), "state")}, flightArgs(t)...)...)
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
	code, errs := runWith(t, append([]string{"run", "--state-dir", dir}, flightArgs(t)...)...)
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
	if code, _ := runWith(t, append([]string{"run", "--state-dir", dir, "--log-format", "yaml"}, flightArgs(t)...)...); code != exitFailed {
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
	code, errs := runWith(t, append([]string{"run", "--state-dir", filepath.Join(t.TempDir(), "state"), "--secret-stores", stores, "--ceiling", ceiling}, executorArgs(t)...)...)
	if code != exitFailed || strings.Contains(errs, "not joined") || strings.Contains(errs, "test-only-not-a-secret") {
		t.Fatalf("a readable store file stops the start, and its content is not shown: exit %d, %q", code, errs)
	}
}

func TestRunReadsAPrivateStoreFileAndCeilingThenNeedsTheIdentity(t *testing.T) {
	stores, ceiling := secretFiles(t, 0o600)
	code, errs := runWith(t, append([]string{"run", "--state-dir", filepath.Join(t.TempDir(), "state"), "--secret-stores", stores, "--ceiling", ceiling}, executorArgs(t)...)...)
	if code != exitFailed || !strings.Contains(errs, "not joined") {
		t.Fatalf("both files are accepted and the run goes on to the identity: exit %d, %q", code, errs)
	}
}

func TestStoresWithNoCeilingAreAUsageError(t *testing.T) {
	stores, ceiling := secretFiles(t, 0o600)
	stateDir := filepath.Join(t.TempDir(), "state")
	if code, errs := runWith(t, append([]string{"run", "--state-dir", stateDir, "--secret-stores", stores}, executorArgs(t)...)...); code != exitUsage || !strings.Contains(errs, "--ceiling") {
		t.Fatalf("stores without a ceiling do not start: exit %d, %q", code, errs)
	}
	if code, errs := runWith(t, append([]string{"run", "--state-dir", stateDir, "--ceiling", ceiling}, executorArgs(t)...)...); code != exitUsage {
		t.Fatalf("a ceiling alone is a usage error: exit %d, %q", code, errs)
	}
}

// TestTwoJoinsOnOneStateDirectoryNeverRace: the second join waits for the first, then finds the identity and succeeds without reaching
// the server: the server saw one join, and the identity is whole.
func TestTwoJoinsOnOneStateDirectoryNeverRace(t *testing.T) {
	var joins atomic.Int64
	f := fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New(), gate: make(chan struct{}), entered: make(chan struct{}, 4), joins: &joins}
	server := serverAt(t, f)
	dir := filepath.Join(t.TempDir(), "state")
	args := []string{"join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t)}
	type result struct {
		code int
		errs string
	}
	first := make(chan result, 1)
	go func() { c, e := runWith(t, args...); first <- result{c, e} }()
	<-f.entered
	second := make(chan result, 1)
	go func() { c, e := runWith(t, args...); second <- result{c, e} }()
	quiet, stopQuiet := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stopQuiet()
	select {
	case r := <-second:
		t.Fatalf("the second join did not wait: exit %d, %q", r.code, r.errs)
	case <-quiet.Done():
	}
	close(f.gate)
	r1, r2 := <-first, <-second
	if r1.code != exitOK || !strings.Contains(r1.errs, "joined acme") {
		t.Errorf("the first join: exit %d, %q", r1.code, r1.errs)
	}
	if r2.code != exitOK || !strings.Contains(r2.errs, "already joined") {
		t.Errorf("the second join: exit %d, %q", r2.code, r2.errs)
	}
	if joins.Load() != 1 {
		t.Errorf("the server saw %d joins, want 1", joins.Load())
	}
	d, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if id, _, err := d.Load(); err != nil || id.Station != f.station {
		t.Fatalf("the identity: %+v, %v", id, err)
	}
}

// TestRunWaitsForAJoinInProgress: run does not read the identity while a join holds the directory; it waits, then runs on the whole one.
func TestRunWaitsForAJoinInProgress(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	d, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := d.TryLock(false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.TryLock(true); !errors.Is(err, state.ErrLocked) {
		t.Fatalf("a shared lock beside an exclusive one: %v", err)
	}
	done := make(chan int, 1)
	go func() {
		c, _ := runWith(t, append([]string{"run", "--state-dir", dir}, flightArgs(t)...)...)
		done <- c
	}()
	quiet, stopQuiet := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stopQuiet()
	select {
	case c := <-done:
		t.Fatalf("run did not wait for the join: exit %d", c)
	case <-quiet.Done():
	}
	if err = unlock(); err != nil {
		t.Fatal(err)
	}
	if c := <-done; c != exitFailed { // the identity is not there: run fails after the lock, not before
		t.Fatalf("run after the join ended: exit %d", c)
	}
}

// flightArgs are the flags of pipeline work that a run needs, for the tests that are about something else: a container executor whose
// runtime says that it has no containers, and the git program of the machine.
func flightArgs(t *testing.T) []string {
	t.Helper()
	return append(executorArgs(t), "--no-secrets")
}

// executorArgs are the flags of an executor and a Git, with nothing said about secrets.
func executorArgs(t *testing.T) []string {
	t.Helper()
	return []string{"--executor", "container", "--runtime", "podman", "--socket", emptyRuntime(t), "--work-dir", t.TempDir(), "--git", testGit}
}

// emptyRuntime is the socket of a container runtime that has no containers, which a Station asks before it claims anything.
func emptyRuntime(t *testing.T) string {
	t.Helper()
	return runtimeSaying(t, "[]")
}

// runtimeSaying is the socket of a container runtime that gives one answer to every request.
func runtimeSaying(t *testing.T, answer string) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "rt") // short: a socket's path has a limit that a test's own directory can pass
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			t.Error(rmErr)
		}
	})
	socket := filepath.Join(dir, "podman.sock")
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := io.WriteString(w, answer); err != nil {
			t.Error(err)
		}
	}))
	if err := srv.Listener.Close(); err != nil {
		t.Fatal(err)
	}
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	return socket
}

// Podman behind Docker's socket is not taken for Docker, nor changed over to: the Station does not start and says what to set.
func TestAStationSetToDockerDoesNotStartOnPodman(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	server := serverAt(t, fakeServer{org: uuid.New(), station: uuid.New(), pool: uuid.New()})
	if code, errs := runWith(t, "join", "--state-dir", dir, "--server", server, "--organization", "acme", "--join-code-file", joinCodeFile(t)); code != exitOK {
		t.Fatalf("join: exit %d, %q", code, errs)
	}
	socket := runtimeSaying(t, `{"Components":[{"Name":"Podman Engine","Version":"5.3.2"},{"Name":"Conmon"}]}`)
	code, errs := runWith(t, "run", "--state-dir", dir, "--executor", "container", "--runtime", "docker", "--socket", socket,
		"--work-dir", t.TempDir(), "--git", testGit, "--no-secrets", "--block-metadata", "off")
	if code != exitFailed || !strings.Contains(errs, "start the Station with --runtime podman") {
		t.Errorf("exit %d, %q", code, errs)
	}
}

// testGit is the git program the tests give a Station.
const testGit = "/usr/bin/git"

func TestRunNeedsItsExecutorAndWhatItNeeds(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	for name, args := range map[string][]string{
		"no executor":                  {"--work-dir", t.TempDir(), "--git", testGit},
		"an executor that is unknown":  {"--executor", "nomad", "--work-dir", t.TempDir(), "--git", testGit},
		"a work dir that is relative":  {"--executor", "container", "--runtime", "podman", "--socket", "/x.sock", "--work-dir", "work", "--git", testGit},
		"git that is not a path":       {"--executor", "container", "--runtime", "podman", "--socket", "/x.sock", "--work-dir", t.TempDir(), "--git", "git"},
		"no runtime":                   {"--executor", "container", "--socket", "/x.sock", "--work-dir", t.TempDir(), "--git", testGit},
		"kubernetes with no helper":    {"--executor", "kubernetes", "--namespace", "ci", "--work-dir", t.TempDir(), "--git", testGit},
		"kubernetes with no namespace": {"--executor", "kubernetes", "--helper-image", "registry.example.invalid/h:1", "--work-dir", t.TempDir(), "--git", testGit},
	} {
		if code, errs := runWith(t, append([]string{"run", "--state-dir", dir}, args...)...); code != exitUsage {
			t.Errorf("%s: exit %d, %q; want a usage error", name, code, errs)
		}
	}
}

func TestAStationThatRunsStepsNeedsItsSecretFilesOrSaysItReadsNone(t *testing.T) {
	stores, ceiling := secretFiles(t, 0o600)
	base := []string{"run", "--state-dir", filepath.Join(t.TempDir(), "state")}
	for name, extra := range map[string][]string{
		"neither":                   nil,
		"no secrets with a ceiling": {"--no-secrets", "--ceiling", ceiling},
		"no secrets with stores":    {"--no-secrets", "--secret-stores", stores},
	} {
		code, errs := runWith(t, append(append(base, extra...), executorArgs(t)...)...)
		if code != exitUsage || !strings.Contains(errs, "secrets") {
			t.Errorf("%s: exit %d, errors %q; want a usage error about secrets", name, code, errs)
		}
	}
}
