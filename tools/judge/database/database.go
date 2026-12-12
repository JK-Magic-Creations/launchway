// Package database gives one run of the judge a PostgreSQL server of its own.
//
// The tests need a server whose login is a superuser, and a superuser can start programs (COPY ... TO PROGRAM). So
// the server is never shared: the judge starts one for the verdict run and another for the change's own run, each
// with a login and password the judge draws at random for that run, with no network at all, and stops it when the run
// ends. The gates reach it through a Unix socket in a directory the judge mounts into each gate's sandbox, so a gate
// with no network can still use it, and nothing outside the run can.
//
// Starter is the interface the judge uses; Podman is its one real implementation. Where Podman is missing and a run
// needs a server, the judge refuses: it never falls back to a server it did not start.
package database

import "context"

// Server is a running server of one run.
type Server struct {
	// Socket is the host directory that holds the server's Unix socket; the judge mounts it into each gate.
	Socket string
	// URL is the address a gate uses, with the run's login and password, naming the socket directory as the
	// gate sees it.
	URL string
	// TCP is the same server's address on a port of the judge's loopback interface, for a gate that shares the
	// host's network: a client sees a connection the server ends the same way the pipeline's server shows it, which
	// over a socket it does not (a write fails before the server's message is read).
	TCP string
}

// Starter starts a server for one run. Stop ends it and removes everything it held; it is safe to call more than once.
type Starter interface {
	Start(ctx context.Context, dir, socketInside string) (Server, func(context.Context) error, error)
}
