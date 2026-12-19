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
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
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
	refused := false
	probe, endProbe := context.WithTimeout(t.Context(), 10*time.Second)
	defer endProbe()
	err := wait.Every(probe, time.Millisecond, func(context.Context) {
		conn, dialErr := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
		if dialErr != nil {
			refused = true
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
	return done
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
	_, err := io.WriteString(p.Stdout, packet("unpack ok\n")+packet("ok refs/heads/main\n")+"0000")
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
	push := send(t, address, http.MethodPost, "/git/acme/open/git-receive-pack", pushBody("refs/heads/main"))
	<-gate.entered // Git has acknowledged the push; its record is not yet written
	done := stopBegun(t, address, stop)
	notDone(t, done, "an acknowledged push had no record")
	close(gate.release)
	push.must(t, "the push")
	if err := <-done; err != nil {
		t.Fatalf("the stop: %v", err)
	}
	if entries := pushEntries(w.rec.Entries()); len(entries) != 1 || decodePushRef(t, entryFacts(t, entries[0])) != "refs/heads/main" {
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
	fetch := send(t, address, http.MethodGet, "/git/acme/open/info/refs?service=git-upload-pack", "")
	push := send(t, address, http.MethodPost, "/git/acme/open/git-receive-pack", pushBody("refs/heads/main"))
	<-fetching
	<-pushing
	done := stopBegun(t, address, stop)
	notDone(t, done, "a fetch and a push were still running inside the grace")
	close(release)
	fetch.must(t, "the fetch")
	if a := push.must(t, "the push"); !strings.Contains(a.body, "ok refs/heads/main") {
		t.Fatalf("the push was answered without its acknowledgment: %q", a.body)
	}
	if err := <-done; err != nil {
		t.Fatalf("the stop: %v", err)
	}
	if entries := pushEntries(w.rec.Entries()); len(entries) != 1 {
		t.Fatalf("the push in flight at the stop has %d records, want 1", len(entries))
	}
}

// The Git listener stops on the signal, with the API's drain; the probe listener only once the API has drained and the Git listener
// has stopped.
func TestTheProbeListenerStopsOnlyAfterTheAPIAndTheGitListenerHaveDrained(t *testing.T) {
	ctx, signal := context.WithCancel(t.Context())
	gitIn, gitRelease := make(chan struct{}), make(chan struct{})
	var gitDone, apiDrained, probeEarly atomic.Bool
	git := func(context.Context) error {
		close(gitIn)
		<-gitRelease
		gitDone.Store(true)
		return nil
	}
	probe := func(context.Context) error {
		if !gitDone.Load() || !apiDrained.Load() {
			probeEarly.Store(true)
		}
		return nil
	}
	drained := auxiliaryDrain(ctx, t.Context(), git, probe)
	signal()
	<-gitIn // the Git stop began on the signal, while the API is still draining
	// Give the probe every chance to run early: the scheduler runs everything runnable before this returns.
	for range 100 {
		runtime.Gosched()
	}
	if probeEarly.Load() {
		t.Fatal("the probe listener was stopped before the API and the Git listener had drained")
	}
	close(gitRelease)
	apiDrained.Store(true)
	if err := drained(); err != nil {
		t.Fatal(err)
	}
	if probeEarly.Load() {
		t.Fatal("the probe listener was stopped before the API and the Git listener had drained")
	}
}
