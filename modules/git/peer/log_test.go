package peer_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	git "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/peer"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// written keeps what several goroutines write.
type written struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *written) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

// take is what was written since the last time.
func (w *written) take() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	defer w.buf.Reset()
	return w.buf.String()
}

// mortalGit runs Git, and once dying is set kills each before it ends, as a system does whose memory or disk fails.
type mortalGit struct{ dying atomic.Bool }

func (m *mortalGit) Run(ctx context.Context, p role.Process) error {
	cmd := exec.CommandContext(ctx, "/bin/true")
	cmd.Path, cmd.Args, cmd.Env, cmd.Dir = p.Path, append([]string{p.Path}, p.Args...), slices.Clone(p.Env), p.Dir
	if !m.dying.Load() {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = p.Stdin, p.Stdout, p.Stderr
		return cmd.Run()
	}
	cmd.Args = []string{p.Path, "hash-object", "--stdin"} // it waits for a line that never comes
	if _, err := cmd.StdinPipe(); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := cmd.Process.Kill(); err != nil {
		return err
	}
	return cmd.Wait()
}

type noDoor struct{}

func (noDoor) Authorize(context.Context, role.Access) (role.Decision, error) {
	return role.Decision{}, nil
}

// logged starts a Git server of b that writes its log, from Debug on, to the first and its answers to the second.
func logged(t *testing.T, b git.Browser) (c *peer.Client, log, wire *written) {
	t.Helper()
	log, wire = &written{}, &written{}
	h := peer.Handler(func() (git.Browser, bool) { return b, b != nil }, slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	c, _ = serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		w.Header().Set("Content-Type", rec.Header().Get("Content-Type"))
		w.WriteHeader(rec.Code)
		if _, err := io.MultiWriter(wire, w).Write(rec.Body.Bytes()); err != nil {
			t.Errorf("the answer: %v", err)
		}
	}), 4)
	return c, log, wire
}

// failedLine is the line of the log that says a call failed.
func failedLine(log string) string {
	for line := range strings.Lines(log) {
		if strings.Contains(line, "a call of a cell peer failed") {
			return line
		}
	}
	return ""
}

// mortalServer is a Git server with one empty repository, whose reader is who.
func mortalServer(t *testing.T) (srv *role.Server, runner *mortalGit, who gitview.Caller) {
	t.Helper()
	binary, root, runner := testlib.NeedTool(t, "git"), filepath.Join(t.TempDir(), "storage"), &mortalGit{}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	storage, err := role.NewStorage(t.Context(), root, binary, runner)
	if err != nil {
		t.Fatal(err)
	}
	who = gitview.Caller{Key: "k", Organization: uuid.New(), Repository: uuid.New()}
	if err = storage.Create(t.Context(), who.Organization, who.Repository, "trunk"); err != nil {
		t.Fatal(err)
	}
	srv, err = role.NewServer(role.Config{Storage: storage, Authorizer: noDoor{}, Clock: clock.NewFake(time.Unix(1_800_000_000, 0)), Context: t.Context()})
	if err != nil {
		t.Fatal(err)
	}
	return srv, runner, who
}

// The server that asks is told that Git did not answer and not why, so the Git server says it: at Warn, with what became of Git.
func TestAKilledGitIsInTheLogOfTheGitServerAndNotInItsAnswer(t *testing.T) {
	srv, runner, who := mortalServer(t)
	c, log, wire := logged(t, srv)
	runner.dying.Store(true)
	for name, ask := range map[string]func() error{
		"commits": func() error {
			_, aerr := c.Commits(t.Context(), who, gitview.CommitQuery{Rev: "refs/heads/trunk", Limit: 1})
			return aerr
		},
		"archive": func() error {
			_, _, aerr := c.Archive(t.Context(), who, gitview.ArchiveQuery{Rev: "refs/heads/trunk", Format: "zip", Folder: "x"})
			return aerr
		},
	} {
		got, asker := ask(), &written{}
		slog.New(slog.NewTextHandler(asker, nil)).Error("a call failed", "error", got)
		if line := asker.take(); !errors.Is(got, gitview.ErrNotReady) || !strings.Contains(line, "not_ready") || strings.Contains(line, "killed") {
			t.Errorf("%s: the server that asked logs %q", name, line)
		}
		if line := failedLine(log.take()); !strings.Contains(line, "level=WARN") || !strings.Contains(line, "signal: killed") || !strings.Contains(line, "operation="+name) ||
			!strings.Contains(line, who.Repository.String()) {
			t.Errorf("%s: the log says %q", name, line)
		}
		if sent := wire.take(); !strings.Contains(sent, "not_ready") || strings.Contains(sent, "killed") || strings.Contains(sent, "failed:") {
			t.Errorf("%s: the answer %s", name, sent)
		}
	}
}

// Only what is wrong with Git or its storage is a warning. A refusal is an answer, and a Git that was ended since its caller left is no fault.
func TestARefusalAndACallerThatLeftAreNoWarnings(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		warn bool
	}{
		"a command that failed": {gitview.ErrCommandFailed, true}, "not ready": {gitview.ErrNotReady, true},
		"too slow":  {gitview.ErrTooSlow, true},
		"not found": {gitview.ErrNotFound, false}, "busy": {gitview.ErrBusy, false}, "too large": {gitview.ErrTooLarge, false},
	} {
		failure := c.err
		if name == "too slow" { // as the role says it
			failure = fmt.Errorf("%w: %w: the read took longer than 10s", gitview.ErrTooSlow, gitview.ErrTooLarge)
		}
		client, log, _ := logged(t, failing{err: failure})
		if _, err := client.Raw(t.Context(), gitview.Caller{}, "main", "a"); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", name, err)
		}
		if line := failedLine(log.take()); strings.Contains(line, "level=WARN") != c.warn || line == "" {
			t.Errorf("%s: the log says %q, want a warning: %v", name, line, c.warn)
		}
	}
	none, silent, _ := logged(t, nil)
	if _, err := none.Raw(t.Context(), gitview.Caller{}, "main", "a"); !errors.Is(err, gitview.ErrNotReady) || !strings.Contains(failedLine(silent.take()), "level=WARN") {
		t.Errorf("a server with no storage answers %v and does not warn of it", err)
	}
	log := &written{}
	h := peer.Handler(func() (git.Browser, bool) { return failing{err: gitview.ErrNotReady}, true }, slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	for _, op := range []string{"raw", "archive"} {
		left, leave := context.WithCancel(t.Context())
		leave()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(left, http.MethodPost, "/v1/"+op, io.NopCloser(strings.NewReader("{}"))))
		if line := failedLine(log.take()); !strings.Contains(line, "level=DEBUG") {
			t.Errorf("%s of a caller that left: the log says %q", op, line)
		}
	}
}
