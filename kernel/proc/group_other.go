//go:build !linux

package proc

import "syscall"

// groupAttrs are not available here: RunLong refuses with ErrNoGroup.
type groupAttrs struct{ sys *syscall.SysProcAttr }

func groupAttr() (*groupAttrs, error) { return nil, ErrNoGroup }

func (*groupAttrs) kill(int) error { return nil }
