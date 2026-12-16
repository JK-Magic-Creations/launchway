package git

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// procRunner is the test runner: it runs git through kernel/proc.Run, which buffers the output, and then writes it to the command's
// writers. The Station's streamed runner lives in cmd/station; these tests need only a runner that runs git.
type procRunner struct{}

func (procRunner) Run(ctx context.Context, c Command) error {
	res, err := proc.Run(ctx, proc.Command{Program: c.Program, Args: c.Args, Env: c.Env, Dir: c.Dir, Timeout: c.Timeout})
	_, werr := c.Stdout.Write(res.Stdout)
	_, eerr := c.Stderr.Write(res.Stderr)
	return errors.Join(err, werr, eerr)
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
	err := procRunner{}.Run(context.Background(), Command{
		Program: "git", Args: append([]string{"-c", "init.defaultBranch=main"}, args...), Env: testEnv(t), Dir: dir,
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

// newClient returns a client whose runner is run and whose scratch directory is the test's own.
func newClient(t *testing.T, r Runner, resolvers map[string]Resolver) *Client {
	t.Helper()
	c, err := New(Config{Runner: r, Program: "git", Scratch: t.TempDir(), Resolvers: resolvers})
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
