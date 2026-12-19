package main

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
)

// signalled starts the server as main does: it stops when the process is sent SIGTERM. The test sends the signal to itself.
func signalled(t *testing.T, w wiring, more ...string) (*running, <-chan string) {
	t.Helper()
	steps := make(chan string, 4)
	w.stage = func(s string) { steps <- s }
	s := prepared(t, more...)
	ctx, stop := signal.NotifyContext(t.Context(), syscall.SIGTERM)
	r := launch(ctx, t, s, w, stop)
	t.Cleanup(stop)
	return r, steps
}

func terminate(t *testing.T) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
}

// slowJob is a schedule of the cell that runs once a second and, the first time, waits until it is let go or cancelled.
type slowJob struct {
	once    sync.Once
	started chan struct{}
	release chan struct{}
	ended   chan error
}

func newSlowJob() *slowJob {
	return &slowJob{started: make(chan struct{}), release: make(chan struct{}), ended: make(chan error, 1)}
}

func (j *slowJob) register(reg *operate.Registry) error {
	return reg.Every("test.slow", time.Second, func(ctx context.Context, _ operate.Lease) error {
		first := false
		j.once.Do(func() { first = true })
		if !first {
			return nil
		}
		close(j.started)
		select {
		case <-j.release:
			j.ended <- ctx.Err()
			return nil
		case <-ctx.Done():
			j.ended <- ctx.Err()
			return ctx.Err()
		}
	})
}

func TestASignalLetsTheRunningJobFinishBeforeTheServerStops(t *testing.T) {
	job := newSlowJob()
	r, steps := signalled(t, wiring{jobs: job.register})
	<-job.started
	terminate(t)
	if step := <-steps; step != "drain" {
		t.Fatalf("the first step of the stop is %q", step)
	}
	if step := <-steps; step != "requests" {
		t.Fatalf("the second step of the stop is %q", step)
	}
	if step := <-steps; step != "jobs" {
		t.Fatalf("the third step of the stop is %q", step)
	}
	select {
	case err := <-job.ended:
		t.Fatalf("the signal ended the running job: %v", err)
	default:
	}
	close(job.release)
	if err := <-job.ended; err != nil {
		t.Errorf("the job was cancelled before it finished: %v", err)
	}
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
}

func TestAJobThatOutlivesItsGraceIsCancelledAndTheServerStillStops(t *testing.T) {
	job := newSlowJob()
	r, steps := signalled(t, wiring{jobs: job.register, jobsGrace: 50 * time.Millisecond})
	<-job.started
	terminate(t)
	<-steps
	<-steps
	<-steps
	if err := <-job.ended; err == nil {
		t.Error("the job ran on past the grace")
	}
	if code := <-r.done; code == 0 {
		t.Error("the server said the stop was clean when a job had to be cancelled")
	}
}

func TestASignalLetsARequestInFlightFinish(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(testWebDir(t))); err != nil {
		t.Fatal(err)
	}
	// Larger than the buffers of both ends of the connection: the answer is still being written when the signal comes.
	big := make([]byte, 32<<20)
	if _, err := rand.Read(big); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "big-0123456789.bin"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	r, steps := signalled(t, wiring{}, "-web-dir", dir)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.base+"/assets/big-0123456789.bin", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	first := make([]byte, 1)
	if _, err = io.ReadFull(res.Body, first); err != nil {
		t.Fatal(err)
	}
	terminate(t)
	if step := <-steps; step != "drain" {
		t.Fatalf("the first step of the stop is %q", step)
	}
	if step := <-steps; step != "requests" {
		t.Fatalf("the second step of the stop is %q", step)
	}
	rest, rerr := io.ReadAll(res.Body)
	if rerr != nil || len(rest)+1 != len(big) {
		t.Fatalf("the answer in flight was cut short: %d of %d bytes, %v", len(rest)+1, len(big), rerr)
	}
	if step := <-steps; step != "jobs" {
		t.Fatalf("the third step of the stop is %q", step)
	}
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
}

// Told to stop, the server first says it is not ready and goes on serving, new connections too, until the drain ends; only then
// does it close its listener.
func TestASignalMakesTheServerNotReadyWhileItStillServesForTheDrain(t *testing.T) {
	release := make(chan struct{})
	pause := func(ctx context.Context, _ time.Duration) error {
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r, steps := signalled(t, wiring{pause: pause}, "-drain", "5s")
	terminate(t)
	if step := <-steps; step != "drain" {
		t.Fatalf("the first step of the stop is %q", step)
	}
	if code, _, _ := r.call(http.MethodGet, "/v1/ready", "", ""); code != http.StatusServiceUnavailable {
		t.Errorf("ready during the drain: %d", code)
	}
	r.client.HTTPClient().CloseIdleConnections()
	if code, _, _ := r.call(http.MethodGet, "/v1/health", "", ""); code != http.StatusOK {
		t.Errorf("a new request during the drain: %d", code)
	}
	close(release)
	if step := <-steps; step != "requests" {
		t.Fatalf("the second step of the stop is %q", step)
	}
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
}

// The probe port is the last listener to close: while the API is still draining it answers, as the orchestrator's check of a pod
// that is stopping depends on it.
func TestTheProbePortStillAnswersWhileTheAPIDrains(t *testing.T) {
	release := make(chan struct{})
	pause := func(ctx context.Context, _ time.Duration) error {
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	addr := make(chan string, 1)
	r, steps := signalled(t, wiring{pause: pause, probe: func(a string) { addr <- a }}, "-drain", "5s", "-probe-listen", "127.0.0.1:0")
	probe := "http://" + <-addr
	terminate(t)
	if step := <-steps; step != "drain" {
		t.Fatalf("the first step of the stop is %q", step)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, probe+"/ready", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.client.Do(t.Context(), req)
	if err != nil {
		t.Fatalf("the probe port did not answer during the drain: %v", err)
	}
	body, err := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	// Not ready, and saying so: the answer is the probe's, not a refused connection.
	if res.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), `"stopping"`) {
		t.Errorf("the probe during the drain answered %d %s", res.StatusCode, body)
	}
	close(release)
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
}

// The probe port is the last thing to close: it still answers while the running jobs have their grace, after the API has stopped.
func TestTheProbePortStillAnswersWhileTheRunningJobsHaveTheirGrace(t *testing.T) {
	job := newSlowJob()
	addr := make(chan string, 1)
	r, steps := signalled(t, wiring{jobs: job.register, probe: func(a string) { addr <- a }}, "-probe-listen", "127.0.0.1:0", "-drain", "0s")
	probe := "http://" + <-addr
	<-job.started
	terminate(t)
	for step := range steps {
		if step == "jobs" {
			break
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, probe+"/ready", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.client.Do(t.Context(), req)
	if err != nil {
		t.Fatalf("the probe port did not answer while the jobs had their grace: %v", err)
	}
	if err = res.Body.Close(); err != nil {
		t.Fatal(err)
	}
	close(job.release)
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
}
