package git

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// testGit is the git program the clients of the tests are given: an absolute path, as the client requires. The test runner does not
// run it. It starts the git found on the search path, so a machine that keeps git elsewhere works, and a machine with no git fails
// every test that runs it.
const testGit = "/usr/bin/git"

// execRunner is the test runner: it runs git with os/exec. Only test files start a process in this package; the Station's streamed
// runner is made in cmd/station, and product code here never imports os/exec. The tests run git only, so the program is named as a
// constant and the arguments are set on the command, which keeps every process start in a test to a fixed program.
type execRunner struct{}

func (execRunner) Run(ctx context.Context, c Command) error {
	if !filepath.IsAbs(c.Program) || filepath.Base(c.Program) != "git" {
		return fmt.Errorf("the test runner runs git by an absolute path, not %q", c.Program)
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git")
	cmd.Args = append([]string{"git"}, c.Args...)
	cmd.Env = c.Env
	cmd.Dir = c.Dir
	cmd.Stdout = c.Stdout
	cmd.Stderr = c.Stderr
	return cmd.Run()
}

// recorder keeps every command it runs, and runs it on next.
type recorder struct {
	next Runner
	mu   sync.Mutex
	cmds []Command
}

func (r *recorder) Run(ctx context.Context, c Command) error {
	r.mu.Lock()
	r.cmds = append(r.cmds, c)
	r.mu.Unlock()
	return r.next.Run(ctx, c)
}

// calls returns the commands run so far, in order.
func (r *recorder) calls() []Command {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Command(nil), r.cmds...)
}

// testEnv is the environment of the repositories the tests make: an empty HOME, no system or user configuration, and an identity.
func testEnv(t *testing.T) []string {
	t.Helper()
	return []string{
		pathEnv, "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "LC_ALL=C",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid",
	}
}

// gitIn runs git in dir, with the test environment, and returns its standard output.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	var out, errOut capture
	out.limit, errOut.limit = maxOutput, maxOutput
	err := execRunner{}.Run(context.Background(), Command{
		Program: testGit, Args: append([]string{"-c", "init.defaultBranch=main"}, args...), Env: testEnv(t), Dir: dir,
		Stdout: &out, Stderr: &errOut, Timeout: localTimeout,
	})
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, errOut.buf.String())
	}
	return out.buf.String()
}

// writeFiles writes files (path to content) under dir, creating directories.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// commitIn writes files into the work repository and commits them with a message.
func commitIn(t *testing.T, work string, files map[string]string, msg string) {
	t.Helper()
	writeFiles(t, work, files)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "--quiet", "-m", msg)
}

// newOrigin makes a bare repository, the origin of a test, whose branch main holds files as one commit. It returns the path of the
// bare repository. The path is local, so git reads it over the file transport the way a server's address is read.
func newOrigin(t *testing.T, files map[string]string) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitIn(t, t.TempDir(), "init", "--quiet", "--bare", bare)
	work := t.TempDir()
	gitIn(t, work, "init", "--quiet")
	commitIn(t, work, files, "first")
	gitIn(t, work, "push", "--quiet", bare, "HEAD:refs/heads/main")
	return bare
}

// fakeVersion is what a fake git answers to `git version`.
const fakeVersion = "git version 2.56.1\n"

// versioned answers `git version` itself and passes every other command to next, so a fake runner need not know about the check New
// makes. A recorder behind it sees only the commands after New.
type versioned struct{ next Runner }

func (v versioned) Run(ctx context.Context, c Command) error {
	if subcommand(c) == "version" {
		_, err := c.Stdout.Write([]byte(fakeVersion))
		return err
	}
	return v.next.Run(ctx, c)
}

// newClient returns a client whose runner is run and whose scratch directory is the test's own. Tests read local origins, so it is
// allowed them; the refusal is tested with a client made without AllowLocal.
func newClient(t *testing.T, r Runner, stores map[string]secrets.Reader) *Client {
	t.Helper()
	c, err := New(context.Background(), Config{Runner: versioned{next: r}, Program: testGit, Scratch: t.TempDir(), Secrets: secrets.NewLayer(stores, wideCeiling(t)), AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// mustRead returns the file's contents, failing the test when it cannot be read.
func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := fs.ReadFile(os.DirFS(filepath.Dir(p)), filepath.Base(p))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fileURL is the address of a local bare repository as git reads a file URL. Git ignores --depth for a clone of a plain local path,
// so the tests that check depth clone through this address, as a remote is cloned.
func fileURL(p string) string {
	return "file://" + p
}

// wideCeiling is a ceiling that allows every store, key, use and destination, for the tests that are about the credential's own list.
func wideCeiling(t *testing.T) secrets.Ceiling {
	t.Helper()
	c, err := secrets.NewCeiling([]secrets.Rule{{Stores: []string{"*"}, Keys: []string{"*"}, Uses: []secrets.Use{secrets.UseGit}, Hosts: []string{"*"}}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}
