//go:build unix

package alembic

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"syscall"
	"time"
)

// runGroup runs cmd in its own process group. When ctx ends, the group gets
// SIGTERM, so Alembic (and anything it started) can close its database
// connection and let the server abort the open transaction; after grace it
// gets SIGKILL.
func runGroup(ctx context.Context, cmd *exec.Cmd, grace time.Duration) error {
	// Pdeathsig: if the helper itself is killed (SIGKILL cannot be caught), the
	// kernel kills the engine, so it does not keep changing a database whose
	// lock has just been freed. The signal is tied to the thread that started
	// the child, so the goroutine stays on its thread until the child is done.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		return err
	}
	pgid := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		// The command is over. Anything it left running in its group (a
		// background process, a connection holder) is killed now; one that
		// started its own session with setsid is out of reach.
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		if errors.Is(err, exec.ErrWaitDelay) {
			err = nil // a grandchild held the pipes open; the command itself succeeded
		}
		return err
	case <-ctx.Done():
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		select {
		case err := <-done:
			_ = syscall.Kill(-pgid, syscall.SIGKILL) // whatever else is left in the group
			if err == nil {
				err = ctx.Err()
			}
			return err
		case <-time.After(grace):
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			<-done
			return ctx.Err()
		}
	}
}
