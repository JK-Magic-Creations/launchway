// Command server serves the platform's programming interface: the contract (api/openapi.yaml), health and readiness, and the
// modules it is built with. It serves until it is told to stop, then lets the requests in flight and the running jobs finish.
//
// Usage:
//
//	server [-listen addr] [-cell name] [-trusted-proxies cidr,...] -database-url-file file -erase-database-url-file file
//	       -erase-login name -cursor-key-file file -keyring-file file -key-ref ref
//	server contract
//
// It builds, in this order: the key service (the keyring file wraps the keys of the Organizations under the key -key-ref), the
// cell, with the key service first among the parts that take part in the deletion of an Organization and the erase login that
// removes a deleted Organization's ledger, the ledger (which refuses to start with fewer than three months of partitions left
// ahead, and is checked again once a day), the job queue with the API part's jobs, and the server. It refuses to start, naming
// what is missing, without the database, the erase login, the cursor key or the key service; nothing is put in their place.
//
// Addresses and keys are read from files (a mounted secret), never from the command line or the environment. The keyring file is
// the one key provider built in: anyone who can read it can unwrap every key, so it must be readable by its owner only. The second
// form writes the bundled contract to standard output; the committed copy in api/openapi.yaml is that output, and a test fails
// when the two differ.
//
// No authenticator is built in yet, so every request that needs a credential is refused; only the routes that declare they need
// none (health, readiness, the contract, ping) answer.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	code := run(ctx, context.Background(), os.Args[1:], os.Stdout, os.Stderr, wiring{})
	stop()
	os.Exit(code)
}
