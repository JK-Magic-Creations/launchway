//go:build unix

package alembic

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

// runGroup runs cmd in its own process group. When ctx ends, the group gets
// SIGTERM, so Alembic (and anything it started) can close its database
// connection and let the server abort the open transaction; after grace it
// gets SIGKILL.
func runGroup(ctx context.Context, cmd *exec.Cmd, grace time.Duration) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	pgid := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		select {
		case err := <-done:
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
