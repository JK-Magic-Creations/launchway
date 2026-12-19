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

// The command line works against the real server end to end: it reads the contract the server serves, signs in with a token (the test's
// authenticator takes the token as the caller's id, and the caller holds every permission), and makes a repository, lists it and
// archives it, each through the server's own door, with the answers the contract describes.
func TestTheCommandLineMakesListsAndArchivesARepositoryOnTheRealServer(t *testing.T) {
	// The platform's Git server keeps its repositories on disk, so the server runs with the transport on: it refuses a repository it
	// could not keep.
	ctx, stop := context.WithCancel(t.Context())
	s := prepared(t, "-git-listen", freeAddress(t), "-git-root", privateRoot(t), "-git-binary", testlib.NeedTool(t, "git"))
	r := launch(ctx, t, s, wiring{gitRunner: versionRunner{}, clock: gitDoorClock{}, authenticator: bearer{}, authorizer: allowAll{}}, stop)
	c := runCLI{t: t, config: t.TempDir(), cache: t.TempDir()}
	if code, _, errOut := c.run(maintainer+"\n", "auth", "login", "--server", r.base, "--org", "acme", "--token-stdin"); code != 0 {
		t.Fatalf("login: %d %s", code, errOut)
	}
	code, out, errOut := c.run("", "git", "create-repository", "--name", "payments", "--visibility", "private", "--output", "json")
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
	code, out, errOut = c.run("", "git", "update-repository", "payments", "--archived", "true", "--if-match", "*", "-o", "json")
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

// refusals checks what the command line says of the server's refusals: the code and the request id, and the exit codes.
func refusals(t *testing.T, c runCLI) {
	t.Helper()
	code, _, errOut := c.run("", "git", "get-repository", "missing")
	if code != 4 || !strings.Contains(errOut, "code=not_found") || !strings.Contains(errOut, "request_id=") {
		t.Errorf("a missing repository: %d %q", code, errOut)
	}
	if code, _, errOut = c.run("", "git", "create-repository", "--name", "payments"); code != 1 || !strings.Contains(errOut, "code=") {
		t.Errorf("a repository made twice: %d %q", code, errOut)
	}
}
