// Command server serves the platform: its programming interface under /v1 (the contract, api/openapi.yaml; health and readiness;
// the modules it is built with) and the built web application on every other path. It serves until it is told to stop, then lets
// the requests in flight and the running jobs finish.
//
// Usage:
//
//	server [-listen addr] [-cell name] [-trusted-proxies cidr,...] [-check] -database-url-file file -erase-database-url-file file
//	       -erase-login name -cursor-key-file file -keyring-file file -key-ref ref -web-dir dir -web-headers-file file
//	       (-blob-dir dir | -blob-s3-endpoint url -blob-s3-bucket name -blob-s3-region name -blob-s3-credentials-file file
//	        [-blob-s3-prefix p] [-blob-s3-allow-networks cidr,...]) [-blob-region name]
//	server migrate -owner-database-url-file file -owner-login name -app-login name -read-login name -erase-login name [-removing]
//	server database-script -owner-login name -app-login name -read-login name -erase-login name
//	server contract
//
// Serving, it checks the schema against the build first: a database behind the build, or one holding a removing migration the build
// does not know, is refused, naming the versions; migrations ahead that only add are accepted with a warning that names them. It
// then builds, in this order: the key service (the keyring file wraps the keys of the Organizations under the key -key-ref, and must
// wrap and unwrap a key under it), the cell, with the key service first and the blob store next among the parts that take part in
// the deletion of an Organization and the erase login that removes a deleted Organization's ledger, the ledger (which refuses to
// start with fewer than three months of partitions left ahead, and is checked again once a day by a schedule of the cell), the blob
// part, the job queue, and the server. Every blob store must pass its self-check. It refuses to start, naming what is missing or
// failed, without any of these; nothing is put in their place. -check does all of this, prints the schema and each check of
// readiness, and exits.
//
// Addresses, keys and the object store's access key are read from files (a mounted secret), never from the command line or the
// environment, and never logged. The keyring file is the one key provider built in: anyone who can read it can unwrap every key,
// so it must be readable by its owner only. migrate is the only command that holds the owner login; the server refuses it.
// database-script prints the scripts the database administrator runs once before the first migration. contract writes the
// bundled contract to standard output; the committed copy in api/openapi.yaml is that output, and a test fails when the two differ.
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
