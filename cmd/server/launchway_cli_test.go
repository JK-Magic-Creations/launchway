package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli"
)

// runCLI runs the launchway command line against the real server of the test, in folders of its own.
type runCLI struct {
	t             *testing.T
	config, cache string
}

func (c runCLI) run(stdin string, args ...string) (int, string, string) {
	c.t.Helper()
	var out, errOut bytes.Buffer
	code := cli.Run(c.t.Context(), cli.Env{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut, ConfigDir: c.config, CacheDir: c.cache, Version: "test",
	}, args)
	return code, out.String(), errOut.String()
}

// startWithGitDisk starts the real server with the Git transport on. The platform's Git server keeps its repositories on disk, so the
// server refuses to make one it could not keep.
func startWithGitDisk(t *testing.T) *running {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	s := prepared(t, "-git-listen", freeAddress(t), "-git-root", privateRoot(t), "-git-binary", testlib.NeedTool(t, "git"))
	return launch(ctx, t, s, wiring{gitRunner: versionRunner{}, clock: gitDoorClock{}, authenticator: bearer{}, authorizer: allowAll{}}, stop)
}

// The command line works against the real server end to end: it reads the contract the server serves, signs in with a token (the test's
// authenticator takes the token as the caller's id, and the caller holds every permission), and makes a repository, lists it and
// archives it, each through the server's own door, with the answers the contract describes.
func TestTheCommandLineMakesListsAndArchivesARepositoryOnTheRealServer(t *testing.T) {
	r := startWithGitDisk(t)
	c := runCLI{t: t, config: t.TempDir(), cache: t.TempDir()}
	if code, _, errOut := c.run(maintainer+"\n", "auth", "login", "--server", r.base, "--org", "acme", "--token-stdin"); code != 0 {
		t.Fatalf("login: %d %s", code, errOut)
	}
	code, out, errOut := c.run("", "git", "create-repository", "--yes", "--name", "payments", "--visibility", "private", "--output", "json")
	if code != 0 {
		t.Fatalf("create: %d %s", code, errOut)
	}
	var made struct {
		Name     string `json:"name"`
		Archived bool   `json:"archived"`
	}
	if err := json.Unmarshal([]byte(out), &made); err != nil || made.Name != "payments" || made.Archived {
		t.Fatalf("the repository that was made: %q %v", out, err)
	}
	code, out, errOut = c.run("", "git", "list-repositories", "--output", "table")
	if code != 0 || !strings.Contains(out, "payments") || !strings.HasPrefix(out, "ID") {
		t.Fatalf("list: %d %q %s", code, out, errOut)
	}
	code, out, errOut = c.run("", "git", "update-repository", "payments", "--yes", "--archived", "true", "--if-match", "*", "-o", "json")
	if code != 0 || !strings.Contains(out, `"archived": true`) && !strings.Contains(out, `"archived":true`) {
		t.Fatalf("archive: %d %q %s", code, out, errOut)
	}
	if status, body, _ := r.call("GET", repos+"/payments", maintainer, ""); status != 200 || !strings.Contains(body, `"archived":true`) {
		t.Errorf("the server's own view of the repository: %d %s", status, body)
	}
	refusals(t, c)
	r.stop()
	<-r.done
}

// Operations that no token could call before are commands against the real server: the rules of a repository's refs and the role
// servers are listed.
func TestTheCommandLineListsRulesOfRefsAndRoleServersOnTheRealServer(t *testing.T) {
	r := startWithGitDisk(t)
	c := runCLI{t: t, config: t.TempDir(), cache: t.TempDir()}
	if code, _, errOut := c.run(maintainer+"\n", "auth", "login", "--server", r.base, "--org", "acme", "--token-stdin"); code != 0 {
		t.Fatalf("login: %d %s", code, errOut)
	}
	if code, _, errOut := c.run("", "git", "create-repository", "--yes", "--name", "payments", "--visibility", "private"); code != 0 {
		t.Fatalf("create: %d %s", code, errOut)
	}
	code, out, errOut := c.run("", "git", "list-ref-rules", "payments", "-o", "json")
	if code != 0 || !strings.Contains(out, `"items"`) {
		t.Fatalf("the rules of refs: %d %q %s", code, out, errOut)
	}
	code, out, errOut = c.run("", "access", "list-role-servers", "-o", "json")
	if code != 0 || !strings.Contains(out, `"items"`) {
		t.Fatalf("the role servers: %d %q %s", code, out, errOut)
	}
	r.stop()
	<-r.done
}

// refusals checks what the command line says of the server's refusals: the code and the request id, and the exit codes.
func refusals(t *testing.T, c runCLI) {
	t.Helper()
	code, _, errOut := c.run("", "git", "get-repository", "missing")
	if code != 4 || !strings.Contains(errOut, "code=not_found") || !strings.Contains(errOut, "request_id=") {
		t.Errorf("a missing repository: %d %q", code, errOut)
	}
	if code, _, errOut = c.run("", "git", "create-repository", "--yes", "--name", "payments"); code != 1 || !strings.Contains(errOut, "code=") {
		t.Errorf("a repository made twice: %d %q", code, errOut)
	}
}

// The command line reads every page of a list, makes a retry the same change, reads an ETag before it changes, and asks before it
// removes: each against the real server and its own door, not a stand-in.
func TestTheCommandLinePagesRetriesFetchesETagsAndConfirmsOnTheRealServer(t *testing.T) {
	r := startWithGitDisk(t)
	c := runCLI{t: t, config: t.TempDir(), cache: t.TempDir()}
	if code, _, errOut := c.run(maintainer+"\n", "auth", "login", "--server", r.base, "--org", "acme", "--token-stdin"); code != 0 {
		t.Fatalf("login: %d %s", code, errOut)
	}
	for _, name := range []string{"alpha", "bravo", "charlie"} {
		if code, _, errOut := c.run("", "git", "create-repository", "--yes", "--name", name, "--idempotency-key", "make-"+name+"-0001"); code != 0 {
			t.Fatalf("create %s: %d %s", name, code, errOut)
		}
	}
	pagesAndRetry(t, c)
	etagsAndConfirmation(t, r, c)
	r.stop()
	<-r.done
}

// pagesAndRetry checks the lists and the key: a retry with one key is the first answer, and every page is read up to the bound.
func pagesAndRetry(t *testing.T, c runCLI) {
	t.Helper()
	// The same key again is the first answer, not a second repository.
	code, again, errOut := c.run("", "git", "create-repository", "--yes", "--name", "alpha", "--idempotency-key", "make-alpha-0001", "-o", "json")
	if code != 0 || !strings.Contains(again, `"alpha"`) {
		t.Fatalf("a retry with the same key: %d %q %s", code, again, errOut)
	}
	code, out, errOut := c.run("", "git", "list-repositories", "--all", "--limit", "1", "-o", "json")
	var all struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &all); err != nil || code != 0 || len(all.Items) != 3 {
		t.Fatalf("every page: %d %q %s (%v)", code, out, errOut, err)
	}
	code, out, _ = c.run("", "git", "list-repositories", "--all", "--limit", "1", "-o", "jsonl")
	if lines := strings.Split(strings.TrimSpace(out), "\n"); code != 0 || len(lines) != 3 || !strings.HasPrefix(lines[0], "{") {
		t.Errorf("jsonl: %d %q", code, out)
	}
	code, out, errOut = c.run("", "git", "list-repositories", "--all", "--limit", "1", "--max-pages", "2", "-o", "json")
	if code != 0 || strings.Count(out, `"visibility"`) != 2 || !strings.Contains(errOut, "--max-pages") {
		t.Errorf("a bound of two pages: %d %q %s", code, out, errOut)
	}
}

// etagsAndConfirmation checks the ETag read first and the question before a removal.
func etagsAndConfirmation(t *testing.T, r *running, c runCLI) {
	t.Helper()
	// An update that needs an ETag is refused without one, and goes through with the one read for it.
	var code int
	var errOut string
	if code, _, errOut = c.run("", "git", "update-repository", "alpha", "--yes", "--archived", "true"); code != 2 || !strings.Contains(errOut, "--fetch-etag") {
		t.Errorf("an update with no ETag: %d %q", code, errOut)
	}
	if code, _, errOut = c.run("", "git", "update-repository", "alpha", "--yes", "--fetch-etag", "--archived", "true"); code != 0 || !strings.Contains(errOut, "ETag") {
		t.Errorf("an update with the ETag read first: %d %q", code, errOut)
	}
	if status, body, _ := r.call("GET", repos+"/alpha", maintainer, ""); status != 200 || !strings.Contains(body, `"archived":true`) {
		t.Errorf("the server's own view of alpha: %d %s", status, body)
	}
	// A removal off a terminal is refused until --yes, and nothing is sent without it.
	if code, _, errOut = c.run("", "git", "delete-repository", "bravo", "--fetch-etag"); code != 2 || !strings.Contains(errOut, "--yes") {
		t.Errorf("a removal with no --yes: %d %q", code, errOut)
	}
	if status, _, _ := r.call("GET", repos+"/bravo", maintainer, ""); status != 200 {
		t.Errorf("bravo was removed without being confirmed: %d", status)
	}
	if code, _, errOut = c.run("", "git", "delete-repository", "bravo", "--fetch-etag", "--yes"); code != 0 {
		t.Errorf("a confirmed removal: %d %q", code, errOut)
	}
	if status, _, _ := r.call("GET", repos+"/bravo", maintainer, ""); status != 404 {
		t.Errorf("bravo after its removal: %d", status)
	}
}
