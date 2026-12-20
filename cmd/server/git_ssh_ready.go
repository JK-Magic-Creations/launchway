package main

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitssh"
)

// errSSHNotStarted is the SSH listener before the Git role has started it.
var errSSHNotStarted = errors.New("server: the Git over SSH listener has not started")

// sshReadiness is where the readiness check finds the SSH server once the Git role has started it.
type sshReadiness struct{ server atomic.Pointer[gitssh.Server] }

// set gives the check the server it asks.
func (r *sshReadiness) set(s *gitssh.Server) {
	if r != nil {
		r.server.Store(s)
	}
}

// check is the check of readiness for Git over SSH: the pod is ready only while the SSH server is accepting connections and has room for
// one more. It reads the server's own state (gitssh.Server.Ready) and opens no connection, so a probe is no sign-in attempt and cannot ban
// an address. Whether the cluster routes to the pod, which the pod cannot see, is the check from outside that the documentation names.
func (r *sshReadiness) check(context.Context) error {
	s := r.server.Load()
	if s == nil {
		return errSSHNotStarted
	}
	return s.Ready()
}

func sshReadyCheck(r *sshReadiness) api.ReadyCheck {
	return api.ReadyCheck{Name: "git-ssh", Check: r.check}
}

// withSSHReadiness gives the Git role the place to tell the check of readiness about its SSH server, and adds the check when SSH is on. A
// run that only checks (-check) starts no listener, so it gets no check.
func withSSHReadiness(a *serveArgs, ready []api.ReadyCheck) []api.ReadyCheck {
	r := &sshReadiness{}
	a.more.git.ssh.ready = r
	if a.more.git.ssh.listen == "" || a.more.check {
		return ready
	}
	return append(ready, sshReadyCheck(r))
}
