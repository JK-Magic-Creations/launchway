package gitops

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrTransport marks a failure to talk to the Git server that is likely to
// pass: the server is restarting, a proxy in front of it answered 5xx, the
// connection was refused, reset or cut. Nothing is known to be wrong with what
// was asked for, so the same call can be made again later. Failures that
// will not pass by waiting (credentials refused, a path refused, a branch
// that moved) never carry it.
var ErrTransport = errors.New("the Git server could not be reached")

var (
	// A 4xx status is the server's answer to this request, not a fault of the
	// connection: git prints it as "returned error: 403" (HTTP transport),
	// "RPC failed; HTTP 403" (push and fetch bodies) or, older, "RPC failed;
	// result=22, HTTP code = 403".
	clientStatus = regexp.MustCompile(`(returned error: |http(?: code =)? )4\d\d`)
	serverStatus = regexp.MustCompile(`(returned error: |http(?: code =)? )5\d\d`)
)

// Every 4xx is final, a 404 included. A proxy that answers 404 while the Git
// host restarts looks the same as a repository that is not there, and
// waiting for a mistyped address is worse than giving up on a restart that
// does not look like one. A bare "not found" is not matched (it also ends
// "command not found" and the like): only git's own "repository not found".
//
// answered are signs that the server read the request and decided about it.
// They win over any transport sign in the same output (git often ends a
// refused push with "the remote end hung up unexpectedly").
var answered = []string{
	"[rejected]", "[remote rejected]", "authentication failed", "permission denied",
	"could not read username", "could not read password", "access denied",
	"repository not found", "(fetch first)", "(non-fast-forward)",
}

// transportSigns are the stable forms git and libcurl print when the
// connection, not the request, failed. They are matched in lower case.
var transportSigns = []string{
	"could not resolve host", "temporary failure in name resolution", "name or service not known",
	"could not connect to server", "couldn't connect", "couldn't resolve", "connection refused", "connection reset", "connection timed out",
	"operation timed out", "timed out", "network is unreachable", "no route to host",
	"empty reply from server", "end of response with", "transfer closed with",
	"recv failure", "send failure", "ssl_error_syscall", "tls connection was non-properly terminated",
	"rpc failed", "early eof", "remote end hung up", "unexpected disconnect", "broken pipe",
}

// transientOutput says whether the output of a failed git command (standard
// error and output together) shows a transport failure that may pass.
func transientOutput(out string) bool {
	s := strings.ToLower(out)
	if clientStatus.MatchString(s) {
		return false
	}
	for _, a := range answered {
		if strings.Contains(s, a) {
			return false
		}
	}
	if serverStatus.MatchString(s) {
		return true
	}
	for _, t := range transportSigns {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}

// gitFailure is the error for a git command that exited non-zero with out as
// its messages: wrapping ErrTransport when out shows a transport failure.
func (r *Repo) gitFailure(what, out string) error {
	if transientOutput(out) {
		return fmt.Errorf("%w: %s: %s", ErrTransport, what, r.clean(out))
	}
	return fmt.Errorf("%s: %s", what, r.clean(out))
}
