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
