//go:build linux

package proc

import (
	"errors"
	"syscall"
)

// groupAttrs start a process as the leader of a group of its own, killed with the thread that started it, and kill
// that group.
type groupAttrs struct{ sys *syscall.SysProcAttr }

func groupAttr() (*groupAttrs, error) {
	return &groupAttrs{sys: &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}}, nil
}

// kill sends SIGKILL to every process of the group led by pid; a group that is gone already is not an error.
func (*groupAttrs) kill(pid int) error {
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}
