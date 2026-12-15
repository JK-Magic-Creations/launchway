//go:build !linux

package proc

import (
	"io"
	"syscall"
)

// groupAttrs are not available here: RunLong refuses with ErrNoGroup.
type groupAttrs struct{ sys *syscall.SysProcAttr }

func groupAttr() (*groupAttrs, error) { return nil, ErrNoGroup }

func (*groupAttrs) kill(int) error { return nil }

func (*groupAttrs) term(int) error { return nil }

func (*groupAttrs) inCgroup(string) (io.Closer, error) { return nil, ErrNoGroup }
