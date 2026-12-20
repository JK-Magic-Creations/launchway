package main

import (
	"context"
	"errors"
	"io"
	"net"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// sshReadyWait is how long the readiness check of the SSH listener waits to connect and hear the server's banner.
const sshReadyWait = 800 * time.Millisecond

// errSSHBanner is a listener that answered, but not as an SSH server.
var errSSHBanner = errors.New("server: the Git over SSH port did not answer with an SSH banner")

// sshReadyCheck is the check of readiness for Git over SSH: the pod is ready only while its SSH port accepts a connection and the server on it says it
// is an SSH server (it speaks first). Without it the pod is ready by its API alone, and a port that is not served, or that the cluster does not
// reach (a load balancer announcement that did not follow a restarted pod), is found only by the first person who clones.
func sshReadyCheck(listen string) api.ReadyCheck {
	return api.ReadyCheck{Name: "git-ssh", Check: func(ctx context.Context) error { return dialSSH(ctx, localAddress(listen)) }}
}

// localAddress is the address of this machine that a listener on listen answers on: an empty or unspecified host is the loopback.
func localAddress(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return listen
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func dialSSH(ctx context.Context, address string) error {
	ctx, cancel := context.WithTimeout(ctx, sshReadyWait)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	// The read ends with the context's time, as the connection does.
	if at, ok := ctx.Deadline(); ok {
		err = conn.SetDeadline(at)
	}
	banner := make([]byte, len("SSH-"))
	if err == nil {
		_, err = io.ReadFull(conn, banner)
	}
	err = errors.Join(err, conn.Close())
	switch {
	case err != nil:
		return err
	case string(banner) != "SSH-":
		return errSSHBanner
	}
	return nil
}
