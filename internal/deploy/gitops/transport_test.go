package gitops

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// The samples are the messages git (2.56, libcurl) printed against a local
// server that was made to fail in each way, ports replaced; the timeout forms
// are the ones git documents for libcurl and were not recorded.
func TestTransientOutput(t *testing.T) {
	const u = "http://127.0.0.1:41901/shop.git/"
	for _, c := range []struct {
		name, out string
		want      bool
	}{
		{"fetch, 502", "remote: bad gateway\nfatal: unable to access '" + u + "': The requested URL returned error: 502", true},
		{"fetch, 503", "remote: x\nfatal: unable to access '" + u + "': The requested URL returned error: 503", true},
		{"push, 502 at the start", "remote: bad gateway\nfatal: unable to access '" + u + "': The requested URL returned error: 502", true},
		{"push, 502 with the objects", "error: RPC failed; HTTP 502 curl 22 The requested URL returned error: 502\nsend-pack: unexpected disconnect while reading sideband packet\nfatal: the remote end hung up unexpectedly", true},
		{"push, answer cut", "send-pack: protocol error: bad band #117\nfatal: the remote end hung up unexpectedly\nerror: RPC failed; curl 18 end of response with 486 bytes missing", true},
		{"connection closed without an answer", "fatal: unable to access '" + u + "': Empty reply from server", true},
		{"answer cut short", "fatal: unable to access '" + u + "': end of response with 470 bytes missing", true},
		{"connection refused", "fatal: unable to access '" + u + "': Failed to connect to 127.0.0.1 port 41901 after 0 ms: Could not connect to server", true},
		{"connection refused, older curl", "fatal: unable to access '" + u + "': Failed to connect to git.example port 443: Connection refused", true},
		{"connection reset", "fatal: unable to access '" + u + "': Recv failure: Connection reset by peer", true},
		{"name does not resolve", "fatal: unable to access 'http://nonexistent.invalid/shop.git/': Could not resolve host: nonexistent.invalid", true},
		{"timeout", "fatal: unable to access '" + u + "': Connection timed out after 10001 milliseconds", true},
		{"timeout, operation", "fatal: unable to access '" + u + "': Operation timed out after 30000 milliseconds with 0 bytes received", true},
		{"early eof", "error: 1234 bytes of body are still expected\nfetch-pack: unexpected disconnect while reading sideband packet\nfatal: early EOF\nfatal: fetch-pack: invalid index-pack output", true},

		{"older git, 403", "error: RPC failed; result=22, HTTP code = 403\nfatal: the remote end hung up unexpectedly", false},
		{"older git, 502", "error: RPC failed; result=22, HTTP code = 502\nfatal: the remote end hung up unexpectedly", true},
		{"older libcurl, cannot connect", "fatal: unable to access '" + u + "': couldn't connect to server", true},
		{"older libcurl, cannot resolve", "fatal: unable to access '" + u + "': Couldn't resolve host 'git.example'", true},
		{"proxy 404 (final: indistinguishable from a wrong address)", "fatal: unable to access '" + u + "': The requested URL returned error: 404", false},
		{"repository not found", "fatal: repository '" + u + "' not found", false},
		{"a message that only says not found, with a transport fault", "error: RPC failed; curl 56 recv failure\nhint: pager not found\nfatal: the remote end hung up unexpectedly", true},
		{"403", "remote: forbidden\nfatal: unable to access '" + u + "': The requested URL returned error: 403", false},
		{"401", "fatal: unable to access '" + u + "': The requested URL returned error: 401", false},
		{"push, 403 with the objects", "error: RPC failed; HTTP 403 curl 22 The requested URL returned error: 403\nfatal: the remote end hung up unexpectedly", false},
		{"404", "fatal: unable to access '" + u + "': The requested URL returned error: 404", false},
		{"authentication failed", "fatal: Authentication failed for '" + u + "'", false},
		{"no username", "fatal: could not read Username for 'http://host': terminal prompts disabled", false},
		{"hook declined", "remote: denied by policy\nTo " + u + "\n ! [remote rejected] HEAD -> main (pre-receive hook declined)\nerror: failed to push some refs\nfatal: the remote end hung up unexpectedly", false},
		{"branch moved", "To " + u + "\n ! [rejected]        HEAD -> main (fetch first)\nerror: failed to push some refs", false},
		{"a refusal printed with a hang up", "remote: error: refusing to update\nfatal: the remote end hung up unexpectedly\n ! [remote rejected] HEAD -> main (branch is currently checked out)", false},
		{"nothing said", "", false},
		{"a merge conflict", "error: could not revert abc123... Deploy\nhint: after resolving the conflicts", false},
	} {
		if got := transientOutput(c.out); got != c.want {
			t.Errorf("%s: transient = %v, want %v\n%s", c.name, got, c.want, c.out)
		}
	}
}

func TestGitFailureWrapsOnlyTransportFailures(t *testing.T) {
	r := &Repo{}
	if err := r.gitFailure("git push", "fatal: unable to access 'http://h/': The requested URL returned error: 502"); !errors.Is(err, ErrTransport) {
		t.Errorf("502 is not a transport failure: %v", err)
	}
	if err := r.gitFailure("git push", "fatal: unable to access 'http://h/': The requested URL returned error: 403"); errors.Is(err, ErrTransport) {
		t.Errorf("403 is a transport failure: %v", err)
	}
}

// A Git host that does not answer says nothing about the clone: it is kept,
// not thrown away and cloned again (which would only fail the same way).
func TestTransportFailureKeepsTheClone(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}))
	defer down.Close()
	for name, use := range map[string]func(*Repo, context.Context) error{
		"fetch":   func(r *Repo, ctx context.Context) error { return r.fetch(ctx) },
		"refresh": func(r *Repo, ctx context.Context) error { _, err := r.refresh(ctx); return err },
	} {
		t.Run(name, func(t *testing.T) {
			r := &Repo{URL: down.URL + "/shop.git", Branch: "main", Dir: filepath.Join(t.TempDir(), "clone"),
				Author: Author{Name: "Bot", Email: "bot@example.com"}}
			ctx := context.Background()
			if _, err := r.open(ctx); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(r.Dir, ".git", "marker")
			if err := os.WriteFile(marker, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			err := use(r, ctx)
			if !errors.Is(err, ErrTransport) {
				t.Fatalf("got %v, want a transport failure", err)
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatalf("the clone was thrown away: %v", err)
			}
		})
	}
}
