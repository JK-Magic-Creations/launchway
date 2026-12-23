package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// gatedRecorder holds the push entry until the test lets it go, and then writes it only if the context it was given is still live,
// as the database does.
type gatedRecorder struct {
	*recordtest.MemoryRecorder
	entered chan struct{}
	release chan struct{}
}

func (g *gatedRecorder) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if e.Kind == gitmodule.KindPushRefUpdated {
		select {
		case g.entered <- struct{}{}:
		default:
		}
		select {
		case <-g.release:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return g.MemoryRecorder.Record(ctx, tx, scope, e)
}

// shutdownListener starts the Git transport on a real listener with the door in front, and returns its address and its stop.
func shutdownListener(t *testing.T, w *gitDoorWorld, parts gitDoorParts, runner role.Runner) (string, func(context.Context) error) {
	t.Helper()
	w.handOver(t)
	var log lockedBuffer
	wrap := func(srv *role.Server) (http.Handler, error) {
		return tuneGitDoor(parts, gitDoorAuthn{}, pushPermission{}, gitDoorClock{}, srv, allowPush)
	}
	stop, err := startGit(t.Context(), slog.New(slog.NewTextHandler(&log, nil)), gitDoorClock{},
		gitArgs{listen: "127.0.0.1:0", root: w.root, binary: w.binary}, runner, wrap)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("listener log: %s", log.String())
		}
	})
	match := listenerAddress.FindStringSubmatch(log.String())
	if match == nil {
		t.Fatalf("the listener log has no address: %q", log.String())
	}
	if match[1] != "" {
		return match[1], stop
	}
	return match[2], stop
}

// exchange is one request over its own connection, answered in the background.
type exchange struct{ answer chan answered }

type answered struct {
	status int
	body   string
	err    error
}

func send(t *testing.T, address, method, target, body string) *exchange {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	x := &exchange{answer: make(chan answered, 1)}
	go func() {
		var a answered
		defer func() {
			a.err = errors.Join(a.err, conn.Close())
			x.answer <- a
		}()
		if a.err = conn.SetDeadline(time.Now().Add(20 * time.Second)); a.err != nil {
			return
		}
		head := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: transport.test\r\nContent-Length: %d\r\nAuthorization: test-only-not-a-secret\r\n", method, target, len(body))
		if method == http.MethodPost {
			head += "Content-Type: application/x-git-receive-pack-request\r\n"
		}
		if _, a.err = io.WriteString(conn, head+"\r\n"+body); a.err != nil {
			return
		}
		req, err := http.NewRequestWithContext(t.Context(), method, "http://transport.test"+target, nil)
		if err != nil {
			a.err = err
			return
		}
		res, err := http.ReadResponse(bufio.NewReader(conn), req)
		if err != nil {
			a.err = err
			return
		}
		raw, readErr := io.ReadAll(res.Body)
		a.status, a.body, a.err = res.StatusCode, string(raw), errors.Join(readErr, res.Body.Close())
	}()
	return x
}

// stopBegun starts the stop and returns once the listener takes no new connection, which is the first thing the stop does, with the
// stop's answer still to come.
func stopBegun(t *testing.T, address string, stop func(context.Context) error) <-chan error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- stop(ctx) }()
	waitRefused(t, address)
	return done
}

// waitRefused returns once the listener at address refuses a connection, which is the first thing a stop does. Any other failure to
// connect is a failure of the test.
func waitRefused(t *testing.T, address string) {
	t.Helper()
	refused := false
	probe, endProbe := context.WithTimeout(t.Context(), 10*time.Second)
	defer endProbe()
	err := wait.Every(probe, time.Millisecond, func(ctx context.Context) {
		conn, dialErr := (&net.Dialer{}).DialContext(ctx, "tcp", address)
		if dialErr != nil {
			if !errors.Is(dialErr, syscall.ECONNREFUSED) {
				t.Errorf("dialing the listener failed otherwise than by a refusal: %v", dialErr)
			}
			refused = errors.Is(dialErr, syscall.ECONNREFUSED)
			endProbe()
			return
		}
		if closeErr := conn.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	if !refused {
		t.Fatalf("the stop never closed the listener: %v", err)
	}
}

func notDone(t *testing.T, done <-chan error, what string) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("the stop returned (%v) while %s", err, what)
	default:
	}
}

func (x *exchange) must(t *testing.T, what string) answered {
	t.Helper()
	a := <-x.answer
	if a.err != nil || a.status != http.StatusOK {
		t.Fatalf("%s was answered %d %q (%v), want it completed", what, a.status, a.body, a.err)
	}
	return a
}

func acknowledgment(p role.Process) error {
	_, err := io.WriteString(p.Stdout, packet("unpack ok\n")+packet("ok refs/heads/topic\n")+"0000")
	return err
}

func TestAPushAcknowledgedBeforeTheStopIsRecordedEvenWhileItsRecordIsStillBeingWritten(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	gate := &gatedRecorder{MemoryRecorder: w.rec, entered: make(chan struct{}, 1), release: make(chan struct{})}
	parts := w.parts
	parts.rec = gate
	w.runner.set(false, func(_ context.Context, p role.Process) error { return acknowledgment(p) })
	address, stop := shutdownListener(t, w, parts, w.runner)
	push := send(t, address, http.MethodPost, "/acme/open/git-receive-pack", pushBody("refs/heads/topic"))
	<-gate.entered // Git has acknowledged the push; its record is not yet written
	done := stopBegun(t, address, stop)
	notDone(t, done, "an acknowledged push had no record")
	close(gate.release)
	push.must(t, "the push")
	if err := <-done; err != nil {
		t.Fatalf("the stop: %v", err)
	}
	if entries := pushEntries(w.rec.Entries()); len(entries) != 1 || decodePushRef(t, entryFacts(t, entries[0])) != "refs/heads/topic" {
		t.Fatalf("the acknowledged push was not recorded before the stop finished: %+v", entries)
	}
}

func TestAFetchAndAPushInFlightWhenTheStopBeginsBothCompleteWithinTheGrace(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	release := make(chan struct{})
	fetching, pushing := make(chan struct{}), make(chan struct{})
	w.runner.set(false, func(ctx context.Context, p role.Process) error {
		started := fetching
		if strings.Contains(strings.Join(p.Args, " "), "receive-pack") {
			started = pushing
		}
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
		if strings.Contains(strings.Join(p.Args, " "), "receive-pack") {
			return acknowledgment(p)
		}
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	address, stop := shutdownListener(t, w, w.parts, w.runner)
	fetch := send(t, address, http.MethodGet, "/acme/open/info/refs?service=git-upload-pack", "")
	push := send(t, address, http.MethodPost, "/acme/open/git-receive-pack", pushBody("refs/heads/topic"))
	<-fetching
	<-pushing
	done := stopBegun(t, address, stop)
	notDone(t, done, "a fetch and a push were still running inside the grace")
	close(release)
	fetch.must(t, "the fetch")
	if a := push.must(t, "the push"); !strings.Contains(a.body, "ok refs/heads/topic") {
		t.Fatalf("the push was answered without its acknowledgment: %q", a.body)
	}
	if err := <-done; err != nil {
		t.Fatalf("the stop: %v", err)
	}
	if entries := pushEntries(w.rec.Entries()); len(entries) != 1 {
		t.Fatalf("the push in flight at the stop has %d records, want 1", len(entries))
	}
}

// The Git listener's stop begins when the API's own stop does, not before, and not on the signal.
func TestTheGitStopBeginsOnlyWhenTheAPIsStopBegins(t *testing.T) {
	entered := make(chan struct{})
	var stops atomic.Int64
	begin, stopped := gitDrain(t.Context(), func(context.Context) error {
		stops.Add(1)
		close(entered)
		return nil
	})
	if stops.Load() != 0 {
		t.Fatal("the Git stop began before it was asked to")
	}
	begin()
	<-entered
	if err := stopped(); err != nil || stops.Load() != 1 {
		t.Fatalf("the Git stop returned %v after %d stops, want nil after 1", err, stops.Load())
	}
}

// givenAddresses are those freeAddress has handed out: a server that listens on two takes them one after the other, and the system may
// offer the port of the first again once it is let go.
var givenAddresses sync.Map

// freeAddress is an address on the machine's own interface that nothing listens on just now, and that no other call was given.
func freeAddress(t *testing.T) string {
	t.Helper()
	for {
		address := unusedAddress(t)
		if _, given := givenAddresses.LoadOrStore(address, true); !given {
			return address
		}
	}
}

func unusedAddress(t *testing.T) string {
	t.Helper()
	// The port is let go before the server takes it. Each test process has a loopback address of its own, made from its process id, so
	// that another suite on the same machine cannot take the port meanwhile.
	pid := os.Getpid()
	own := net.IPv4(127, byte(1+pid>>16&0x3f), byte(pid>>8&0xff), byte(pid&0xff)).String()
	var lc net.ListenConfig
	hold, err := lc.Listen(t.Context(), "tcp", net.JoinHostPort(own, "0"))
	if err != nil {
		t.Fatal(err)
	}
	address := hold.Addr().String()
	if err = hold.Close(); err != nil {
		t.Fatal(err)
	}
	return address
}

// realFetch asks the Git listener at address for the advertisement of a repository that does not exist, as a client that is not
// signed in, and returns the answer's status. The door answers it the same as a private repository: a request to sign in.
func realFetch(t *testing.T, address string) int {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatalf("the Git listener did not take the connection: %v", err)
	}
	res := socketResponse(t, conn, http.MethodGet, "/acme/open/info/refs?service=git-upload-pack")
	if closeErr := errors.Join(res.Body.Close(), conn.Close()); closeErr != nil {
		t.Error(closeErr)
	}
	return res.StatusCode
}

// The full server, with the Git listener on, answers a fetch of a repository that is not there with the door's refusal, well formed.
// Its clock moves with the machine's: the transport sets deadlines on real connections from it, and a fixed clock puts them in the past.
func TestTheFullServerRefusesAFetchOfAMissingRepositoryWithAWellFormedAnswer(t *testing.T) {
	address := freeAddress(t)
	w := newGitDoorWorld(t)
	s := prepared(t, "-git-listen", address, "-git-root", privateRoot(t), "-git-binary", w.binary)
	ctx, stop := context.WithCancel(t.Context())
	r := launch(ctx, t, s, wiring{gitRunner: versionRunner{}, clock: gitDoorClock{}}, stop)
	if status := realFetch(t, address); status != http.StatusUnauthorized {
		t.Errorf("the fetch of a missing repository was answered %d, want 401", status)
	}
	r.stop()
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
}

// Told to stop, the server keeps serving Git through the drain, as it keeps serving the API, while routing settles.
func TestTheGitListenerStillServesWhileTheAPIDrains(t *testing.T) {
	address := freeAddress(t)
	release := make(chan struct{})
	pause := func(ctx context.Context, _ time.Duration) error {
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	w := newGitDoorWorld(t)
	_, steps := signalled(t, wiring{pause: pause, gitRunner: versionRunner{}, clock: gitDoorClock{}}, "-drain", "5s",
		"-git-listen", address, "-git-root", privateRoot(t), "-git-binary", w.binary)
	terminate(t)
	if step := <-steps; step != "drain" {
		t.Fatalf("the first step of the stop is %q", step)
	}
	if status := realFetch(t, address); status != http.StatusUnauthorized {
		t.Fatalf("the fetch during the drain was answered %d, want the door's 401", status)
	}
	close(release)
}

// The expiry of the grace, with a push acknowledged and its record still being written, does not end the record: the audit has a
// window of its own, and the record is written in it.
func TestAPushWhoseRecordIsStillBeingWrittenWhenTheGraceExpiresIsRecordedInTheAuditWindow(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	gate := &gatedRecorder{MemoryRecorder: w.rec, entered: make(chan struct{}, 1), release: make(chan struct{})}
	parts := w.parts
	parts.rec = gate
	w.runner.set(false, func(_ context.Context, p role.Process) error { return acknowledgment(p) })
	address, stop := shutdownListener(t, w, parts, w.runner)
	push := send(t, address, http.MethodPost, "/acme/open/git-receive-pack", pushBody("refs/heads/topic"))
	<-gate.entered
	grace, expire := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- stop(grace) }()
	expire() // the grace is over while the record is still being written
	waitRefused(t, address)
	close(gate.release)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("the stop returned %v; it ran past its grace and must say so", err)
	}
	<-push.answer
	if entries := pushEntries(w.rec.Entries()); len(entries) != 1 {
		t.Fatalf("the acknowledged push has %d records after the grace expired, want 1 written in the audit window", len(entries))
	}
}

// The longest ref name a push may record, with bytes that are not UTF-8, goes through the door the server uses into the real ledger:
// the database takes the entry whole, within its limit on the size of an entry's facts, and it reads back as it was sent.
func TestTheLongestAcknowledgedRefNameIsRecordedInTheRealLedger(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	reg := entry.NewRegistry()
	if err := errors.Join(api.DeclareKinds(reg), w.started.Set.DeclareKinds(reg)); err != nil {
		t.Fatal(err)
	}
	ledger, err := records.New(t.Context(), reg, wall.Housekeep(w.cell), entry.WithClock(gitDoorClock{}))
	if err != nil {
		t.Fatal(err)
	}
	parts := w.parts
	parts.rec = ledger
	const prefix = "refs/heads/"
	ref := prefix + "z\xff\xc3\x80\xfe" + strings.Repeat("m", 1024-len(prefix)-5)
	if len(ref) != 1024 {
		t.Fatalf("the test ref is %d bytes, want 1024", len(ref))
	}
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, writeErr := io.WriteString(p.Stdout, packet("unpack ok\n")+packet("ok "+ref+"\n")+"0000")
		return writeErr
	})
	address, stop := shutdownListener(t, w, parts, w.runner)
	x := send(t, address, http.MethodPost, "/acme/open/git-receive-pack", pushBody(ref))
	x.must(t, "the push")
	stopCtx, endStop := context.WithTimeout(t.Context(), 20*time.Second)
	defer endStop()
	if stopErr := stop(stopCtx); stopErr != nil {
		t.Fatal(stopErr)
	}
	var rows []entry.Row
	if err = wall.InOrg(t.Context(), w.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		page, readErr := records.Read(ctx, tx, w.scope, records.Query{Kind: gitmodule.KindPushRefUpdated, From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour)})
		rows = page.Rows
		return readErr
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || decodePushRef(t, entryFacts(t, rows[0])) != ref {
		t.Fatalf("the ledger holds %d push entries; the ref did not come back as it was sent", len(rows))
	}
	if len(rows[0].Facts) > entry.MaxFactsBytes {
		t.Errorf("the stored facts take %d bytes", len(rows[0].Facts))
	}
}

// challengeFrom fetches through the Git listener as a proxy would, saying the protocol it was reached by, and returns the sign-in
// challenge the answer carries.
func challengeFrom(t *testing.T, address, proto string) (int, string) {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatalf("the Git listener did not take the connection: %v", err)
	}
	res := socketResponseWith(t, conn, http.MethodGet, "/acme/open/info/refs?service=git-upload-pack", "X-Forwarded-Proto: "+proto+"\r\n")
	if closeErr := errors.Join(res.Body.Close(), conn.Close()); closeErr != nil {
		t.Error(closeErr)
	}
	return res.StatusCode, res.Header.Get("WWW-Authenticate")
}

// With the network of the ingress given to -trusted-proxies, a request it says came over HTTPS is asked for Basic credentials; with
// no trusted proxy, the same header changes nothing and no credential is asked for in clear.
func TestTheGitListenerAsksForBasicOnlyBehindATrustedProxy(t *testing.T) {
	for name, flags := range map[string][]string{"trusted": {"-trusted-proxies", "127.0.0.0/8"}, "not trusted": nil} {
		address := freeAddress(t)
		w := newGitDoorWorld(t)
		s := prepared(t, append([]string{"-git-listen", address, "-git-root", privateRoot(t), "-git-binary", w.binary}, flags...)...)
		ctx, stop := context.WithCancel(t.Context())
		r := launch(ctx, t, s, wiring{gitRunner: versionRunner{}, clock: gitDoorClock{}}, stop)
		status, challenge := challengeFrom(t, address, "https")
		if status != http.StatusUnauthorized || (challenge != "") != (flags != nil) {
			t.Errorf("%s: answered %d with challenge %q", name, status, challenge)
		}
		r.stop()
		if code := <-r.done; code != 0 {
			t.Errorf("%s: the server stopped with %d", name, code)
		}
	}
}
