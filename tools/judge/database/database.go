// Package database gives one run of the judge a PostgreSQL server of its own.
//
// The tests need a server whose login is a superuser, and a superuser can start programs (COPY ... TO PROGRAM). So
// the server is never shared: the judge starts one for the verdict run and another for the change's own run, each
// with a login and a 256-bit password the judge draws for that run, and stops it when the run ends. The server is a
// process of the judge: the pinned release's own programs, run in a sandbox on the pinned image's files, with no
// network, listening on a Unix socket only, in a directory the judge mounts into each gate's sandbox. Its process
// namespace dies with the judge, so a judge that is killed leaves no server behind.
//
// Starter is the interface the judge uses; Postgres is its one real implementation. Where the pinned server's files
// are missing, or are another release than the pin, the judge refuses: it never uses a server it did not start.
package database

import "context"

// Server is a running server of one run.
type Server struct {
	// Socket is the host directory that holds the server's Unix socket; the judge mounts it into each gate.
	Socket string
	// URL is the address a gate uses, with the run's login and password, naming the socket directory as the
	// gate sees it.
	URL string
	// Running ends when the server ends; its cause says why (a limit it went past, or how it ended). Nil for a
	// server that cannot end on its own.
	Running context.Context
}

// Starter starts a server for one run. Stop ends it and removes everything it held; it is safe to call more than once.
type Starter interface {
	Start(ctx context.Context, dir, socketInside string) (Server, func(context.Context) error, error)
}
