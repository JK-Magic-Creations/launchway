//go:build linux

package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

type lifecycleReader struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (r *lifecycleReader) Read([]byte) (int, error) {
	r.once.Do(func() { close(r.entered) })
	<-r.release
	return 0, io.EOF
}

// TestStreamNeverSignalsAGroupAfterItsLeaderIsReaped stresses the ordering directly at the system-call boundary. It does not claim
// to force the kernel to recycle a particular pid; the instrumentation proves the stronger ordering that makes recycling harmless.
func TestStreamNeverSignalsAGroupAfterItsLeaderIsReaped(t *testing.T) {
	cat := testlib.NeedTool(t, "cat")
	for iteration := range 24 {
		t.Run(fmt.Sprintf("iteration-%02d", iteration), func(t *testing.T) {
			reader := &lifecycleReader{entered: make(chan struct{}), release: make(chan struct{})}
			ctx, cancel := context.WithCancel(t.Context())
			var events []string
			hooks := streamHooks{
				signal: func(pid int, signal syscall.Signal) error {
					events = append(events, "signal "+signal.String())
					return (&groupAttrs{}).signal(pid, signal)
				},
				reap: func(cmd *exec.Cmd) error {
					events = append(events, "reap")
					err := cmd.Wait()
					events = append(events, "reaped")
					return err
				},
			}
			c, err := (StreamCommand{Program: cat, Env: []string{}, Stdin: reader, Timeout: time.Minute, MaxTimeout: time.Hour,
				Grace: time.Millisecond, UnblockStdin: func() error { close(reader.release); return nil }}).check()
			if err != nil {
				t.Fatal(err)
			}
			bounded, stop := context.WithTimeout(t.Context(), boundForInternalTest)
			defer stop()
			done := make(chan error, 1)
			go func() {
				_, err := runStreamWithHooks(ctx, c, hooks)
				done <- err
			}()
			select {
			case <-reader.entered:
			case <-bounded.Done():
				t.Fatal("the stdin pump did not start")
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("got %v, want cancellation", err)
				}
			case <-bounded.Done():
				t.Fatal("Stream did not finish")
			}
			want := []string{"signal terminated", "signal killed", "reap", "reaped"}
			if len(events) != len(want) {
				t.Fatalf("lifecycle events %q, want %q", events, want)
			}
			for i := range want {
				if events[i] != want[i] {
					t.Fatalf("lifecycle events %q, want %q", events, want)
				}
			}
			// The exact order proves both that no signal follows the reap and that no signal even starts after reaping begins.
		})
	}
}

const boundForInternalTest = 30 * time.Second

func TestStreamObserverLossDisablesNumericGroupSignals(t *testing.T) {
	var signals []syscall.Signal
	c, err := (StreamCommand{Program: testlib.NeedTool(t, "true"), Env: []string{}, Timeout: time.Minute, MaxTimeout: time.Hour,
		Grace: time.Millisecond}).check()
	if err != nil {
		t.Fatal(err)
	}
	_, err = runStreamWithHooks(t.Context(), c, streamHooks{
		observe: func(int) error { return syscall.ECHILD },
		signal: func(pid int, signal syscall.Signal) error {
			signals = append(signals, signal)
			return (&groupAttrs{}).signal(pid, signal)
		},
	})
	if !errors.Is(err, syscall.ECHILD) {
		t.Fatalf("got %v, want ECHILD", err)
	}
	if len(signals) != 0 {
		t.Fatalf("numeric group signals after ownership was lost: %v", signals)
	}
}

type persistentReader struct {
	aborted chan struct{}
	entered chan struct{}
	once    sync.Once
}

func (r *persistentReader) Read([]byte) (int, error) {
	r.once.Do(func() { close(r.entered) })
	select {
	case <-r.aborted:
		return 0, io.EOF
	default:
	}
	<-r.aborted
	return 0, io.EOF
}

func TestStreamPersistentAbortCoversAdmissionBeforeRead(t *testing.T) {
	reader := &persistentReader{aborted: make(chan struct{}), entered: make(chan struct{})}
	admitted, allowRead := make(chan struct{}), make(chan struct{})
	c, err := (StreamCommand{Program: testlib.NeedTool(t, "cat"), Env: []string{}, Stdin: reader, Timeout: time.Minute,
		MaxTimeout: time.Hour, Grace: time.Millisecond}).check()
	if err != nil {
		t.Fatal(err)
	}
	c.UnblockStdin = func() error {
		close(reader.aborted)
		close(allowRead)
		return nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	bounded, stop := context.WithTimeout(t.Context(), boundForInternalTest)
	defer stop()
	done := make(chan error, 1)
	go func() {
		_, err := runStreamWithHooks(ctx, c, streamHooks{admitted: func() {
			close(admitted)
			<-allowRead
		}})
		done <- err
	}()
	select {
	case <-admitted: // the gate is active, but the caller's Read has not started.
	case <-bounded.Done():
		t.Fatal("the Read was not admitted")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want cancellation", err)
		}
	case <-bounded.Done():
		t.Fatal("the persistent abort did not release the admitted Read")
	}
	select {
	case <-reader.entered:
	case <-bounded.Done():
		t.Fatal("the test did not reach the underlying Read after the hook")
	}
}

func TestStreamOwnedPipeErrorsHaveTheirOwnSentinel(t *testing.T) {
	r := &streamRun{in: &inGuard{}, out: &outGuard{}}
	pipeErr := errors.New("owned pipe failure")
	for _, kind := range []streamKind{streamStdin, streamStdout, streamStderr} {
		err := r.pumpError(kind, pipeErr)
		if !errors.Is(err, ErrStreamPipe) || errors.Is(err, ErrStdinFailed) || errors.Is(err, ErrStdoutFailed) {
			t.Fatalf("kind %d: got %v, want only ErrStreamPipe", kind, err)
		}
	}
}
