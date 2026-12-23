//go:build linux

package proc

import (
	"errors"
	"io"
	"os"
	"syscall"
)

// groupAttrs start a process as the leader of a group of its own, killed with the thread that started it, and kill
// that group.
type groupAttrs struct{ sys *syscall.SysProcAttr }

func groupAttr() (*groupAttrs, error) {
	return &groupAttrs{sys: &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}}, nil
}

// ownSession starts the process as the leader of a session of its own, which makes it the leader of a group of its own too.
func (a *groupAttrs) ownSession() { a.sys.Setpgid, a.sys.Setsid = false, true }

// signal sends a signal to every process of the group led by pid; a group that is gone already is not an error.
func (*groupAttrs) signal(pid int, signal syscall.Signal) error {
	if err := syscall.Kill(-pid, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

// kill sends SIGKILL to every process of the group led by pid; a group that is gone already is not an error.
func (a *groupAttrs) kill(pid int) error { return a.signal(pid, syscall.SIGKILL) }

// noCgroup is what inCgroup returns when there is no cgroup to close.
type noCgroup struct{}

func (noCgroup) Close() error { return nil }

// inCgroup makes the process start in the cgroup directory dir (clone3 with CLONE_INTO_CGROUP), when dir is set. The
// returned directory must stay open until the process has started.
func (a *groupAttrs) inCgroup(dir string) (io.Closer, error) {
	if dir == "" {
		return noCgroup{}, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	f, err := root.Open(".")
	if err = errors.Join(err, root.Close()); err != nil {
		return nil, err
	}
	a.sys.UseCgroupFD = true
	a.sys.CgroupFD = int(f.Fd())
	return f, nil
}
