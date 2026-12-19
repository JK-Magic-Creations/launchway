// Package cli is the launchway command line: the program of cmd/launchway, held in a package so the server's tests can run it against
// a real server. It makes one command of each operation a bearer token can reach, from the contract the server serves (package
// faces), signs in with a token it keeps in a private file, and prints the answer as a table, JSON or YAML.
//
// # Sign-in and the token
//
// "launchway auth login --server URL --org SLUG --token-stdin" reads the token from standard input, checks it against the server and
// keeps it in credentials.json, in the launchway folder of the user's configuration folder. The file and the folder are for their
// owner only (0600 and 0700); a program that finds either open to the group or to others refuses to read it and says so, since a
// token is a credential. A token is never an argument (an argument that has the shape of a credential is refused before anything is
// done), never in a URL, never printed: the output, the debug lines and the errors pass through the same scrubber the server's logs
// do. For a script that keeps no profile, --token-file names a file of the same kind, with --server and --org.
//
// # Reaching the server
//
// Every request goes through kernel/httpclient, so each has a time limit, and the server's certificate is checked against the system's
// roots; nothing turns that off. The server's address must be https; plain http is refused unless the host is this machine's own
// (loopback) or --allow-http says the network between is trusted. The contract is read from GET /v1/openapi.json and kept in the
// cache folder by server; it is parsed and linted by the contract package before any command runs from it, and a contract that does not
// pass stops the program. When the server cannot be reached, the saved copy is used and the program says so.
//
// # Answers and exit codes
//
// A table is the default on a terminal and JSON otherwise (--output table, json or yaml). A server's refusal prints the problem's code,
// its title and its request id. The exit code is 0 for success, 1 for a refusal by the server (4xx), 2 for a command line that does
// not fit, 3 for a failure of the server or the network, and 4 for a missing thing (404).
package cli
