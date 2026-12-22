// Command server serves the platform: its programming interface under /v1 (the contract, api/openapi.yaml; health and readiness;
// the modules it is built with) and the built web application on every other path. It serves until it is told to stop, then lets
// the requests in flight and the running jobs finish.
//
// Usage:
//
//	server [-listen addr] [-cell name] [-trusted-proxies cidr,...] [-check] [-probe-listen addr] [-drain duration]
//	       -database-url-file file -erase-database-url-file file -erase-login name -cursor-key-file file -keyring-file file
//	       -key-ref ref -public-origin url -web-dir dir -web-headers-file file
//	       (-blob-dir dir | -blob-s3-endpoint url -blob-s3-bucket name -blob-s3-region name -blob-s3-credentials-file file
//	        [-blob-s3-prefix p] [-blob-s3-allow-networks cidr,...]) [-blob-region name]
//	       [-project-depth-ceiling n] [-project-depth n] [-project-limit n] [-project-alias-limit n] [-project-subtree-limit n]
//	       [-mcp-closed] [-mcp-calls-per-token n] [-mcp-calls n] [-mcp-max-answer bytes]
//	server migrate -owner-database-url-file file -owner-login name -app-login name -read-login name -erase-login name
//	       [-removing -older-builds-stopped]
//	server database-script -owner-login name -app-login name -read-login name -erase-login name
//	server contract
//	server setup-code -database-url-file file -keyring-file file -key-ref ref -public-origin url [-cell name]
//	server recovery-code -operator id -reason text -database-url-file file -keyring-file file -key-ref ref -public-origin url [-cell name]
//
// Serving, it checks the schema against the build first: a database behind the build, or one holding a removing migration the build
// does not know, is refused, naming the versions; migrations ahead that only add are accepted with a warning that names them. It
// then builds, in this order: the key service (the keyring file wraps the keys of the Organizations under the key -key-ref, and must
// wrap and unwrap a key under it), the cell, with the key service first and the blob store next among the parts that take part in
// the deletion of an Organization and the erase login that removes a deleted Organization's ledger, the ledger (which refuses to
// start with fewer than three months of partitions left ahead, and is checked again once a day by a schedule of the cell), the blob
// part, the job queue, the identity part (which makes the directory's key if there is none), and the server. Every blob store must pass its self-check. It refuses to start, naming what is missing or
// failed, without any of these; nothing is put in their place. -check does all of this, prints the schema, whether the first
// operator is set up and each check of readiness, and exits.
//
// Addresses, keys and the object store's access key are read from files (a mounted secret), never from the command line or the
// environment, and never logged. The keyring file is the one key provider built in: anyone who can read it can unwrap every key,
// so it must be readable by its owner only. migrate is the only command that holds the owner login; the server refuses it.
// database-script prints the scripts the database administrator runs once before the first migration. contract writes the
// bundled contract to standard output; the committed copy in api/openapi.yaml is that output, and a test fails when the two differ.
//
// The identity part (kernel/access) is the authenticator: operators sign in with a passkey under /v1/access, and a request is an
// operator's only through the session cookie that gives, sent from the installation's own pages (-public-origin). A signed-in
// operator may call the routes that are not inside an Organization; the routes inside one are refused to every caller until the
// Organizations have members and roles. setup-code prints the one-time code that registers the first operator, and recovery-code one
// for an operator who lost every passkey; both run on the host with the server's files, refuse a schema the build does not fit, and
// write the code to standard output only.
//
// Told to stop, it fails its readiness check and goes on serving for -drain, then stops taking connections and lets the requests in
// flight finish, then stops claiming jobs and lets the running ones finish, cancelling and handing back the rest, and exits non-zero
// when any had to be cancelled.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth/awsenv"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	code := run(ctx, context.Background(), os.Args[1:], os.Stdout, os.Stderr, wiring{gitRunner: gitRunner{clk: clock.Real()}, aws: awsenv.Identity()})
	stop()
	os.Exit(code)
}
