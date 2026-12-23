package role

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// execRunner is the Runner of the tests: it follows the contract of Runner with the standard library, which the tests may use and
// the product code may not (the server's wiring supplies the product's).
type execRunner struct{ binary string }

func (r execRunner) Run(ctx context.Context, p Process) error {
	if p.Path != r.binary {
		return fmt.Errorf("the test runner runs only %s, not %s", r.binary, p.Path)
	}
	cmd := &exec.Cmd{Path: r.binary, Args: append([]string{r.binary}, p.Args...), Env: append([]string{}, p.Env...), Dir: p.Dir,
		Stdin: p.Stdin, Stdout: p.Stdout, Stderr: p.Stderr, SysProcAttr: &syscall.SysProcAttr{Setpgid: true}, WaitDelay: 5 * time.Second}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		killErr := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // the whole group: Git starts helpers of its own
		return errors.Join(ctx.Err(), killErr, <-done)
	}
}

// recordingRunner remembers every process the server asked for.
type recordingRunner struct {
	inner Runner
	mu    sync.Mutex
	runs  []Process
}

func (r *recordingRunner) Run(ctx context.Context, p Process) error {
	r.mu.Lock()
	r.runs = append(r.runs, p)
	r.mu.Unlock()
	return r.inner.Run(ctx, p)
}

func (r *recordingRunner) processes() []Process {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Process{}, r.runs...)
}

// machineClock is a clock that reads the machine's time, for tests that set a deadline on a real connection. The product code is
// handed the machine's clock by its wiring; the rule that keeps tests from asking for it by name is about tests that could use a
// fake.
type machineClock struct{}

func (machineClock) Now() time.Time                  { return time.Now() }
func (machineClock) Since(t time.Time) time.Duration { return time.Since(t) }
func (machineClock) Until(t time.Time) time.Duration { return time.Until(t) }

// policy says who may do what to one repository.
type policy struct {
	public  bool
	readers map[string]bool
	writers map[string]bool
}

// fakeAuth is the Authorizer of the tests. A caller signs in with Basic credentials user:user (a user's password is their name),
// and anything else is anonymous. It answers as the Authorizer contract says: NotFound for a caller who cannot read, Deny for one
// who can read and cannot write.
type fakeAuth struct {
	mu       sync.Mutex
	policies map[[2]uuid.UUID]policy
	asked    []Access
	err      error
	allowAll bool
	// judge is the request's judgement of a push, which every allowed decision carries.
	judge Judge
	// still is what every allowed decision answers while its transfer runs.
	still func(context.Context) error
}

func (a *fakeAuth) Authorize(_ context.Context, acc Access) (Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked = append(a.asked, acc)
	if a.err != nil {
		return Decision{}, a.err
	}
	caller := ""
	if user, pass, ok := (&http.Request{Header: acc.Header}).BasicAuth(); ok && user == pass && user != "" {
		caller = user
	}
	if a.allowAll {
		return Decision{Verdict: Allow, Caller: caller, Judge: a.judge, Still: a.still}, nil
	}
	p, known := a.policies[[2]uuid.UUID{acc.Organization, acc.Repository}]
	canWrite := known && p.writers[caller]
	canRead := known && (p.public || p.readers[caller] || canWrite)
	switch {
	case acc.Operation == Write && canWrite, acc.Operation == Read && canRead:
		return Decision{Verdict: Allow, Caller: caller, Judge: a.judge, Still: a.still}, nil
	case canRead:
		return Decision{Verdict: Deny, Caller: caller}, nil
	}
	return Decision{Verdict: NotFound, Caller: caller}, nil
}

type recorder struct {
	mu     sync.Mutex
	pushes []PushResult
	seen   []Observation
	// changed is closed, and replaced, each time something is recorded, so that a test waits for an event and does not poll.
	changed chan struct{}
}

// signal wakes the tests that wait. It is called with the lock held.
func (r *recorder) signal() {
	if r.changed != nil {
		close(r.changed)
	}
	r.changed = make(chan struct{})
}

func (r *recorder) PushReceived(_ context.Context, p PushResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pushes = append(r.pushes, p)
	r.signal()
	return nil
}

func (r *recorder) Observe(o Observation) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, o)
	r.signal()
}

// until waits until cond holds of what was recorded, or fails the test when the time is up.
func (r *recorder) until(t *testing.T, within time.Duration, what string, cond func(pushes int, seen int) bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), within)
	defer cancel()
	for {
		r.mu.Lock()
		if cond(len(r.pushes), len(r.seen)) {
			r.mu.Unlock()
			return
		}
		if r.changed == nil {
			r.changed = make(chan struct{})
		}
		changed := r.changed
		r.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatalf("after %s: %s did not happen", within, what)
		}
	}
}

func (r *recorder) received() []PushResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]PushResult{}, r.pushes...)
}

func (r *recorder) observed() []Observation {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Observation{}, r.seen...)
}

// harness is a Git server on a test HTTP server, with one Authorizer, one recorder and a place on disk.
type harness struct {
	t       *testing.T
	git     string
	storage *Storage
	runner  *recordingRunner
	auth    *fakeAuth
	rec     *recorder
	srv     *Server
	http    *httptest.Server
	log     *bytes.Buffer
}

func storageRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "storage")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func newHarness(t *testing.T, tune ...func(*Config)) *harness {
	t.Helper()
	h := newHarnessOn(t, nil, tune...)
	return h
}

// newHarnessOn is newHarness with a storage that is opened with the options.
func newHarnessOn(t *testing.T, opts []StorageOption, tune ...func(*Config)) *harness {
	t.Helper()
	gitPath := testlib.NeedTool(t, "git")
	runner := &recordingRunner{inner: execRunner{binary: gitPath}}
	storage, err := NewStorage(t.Context(), storageRoot(t), gitPath, runner, opts...)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, git: gitPath, storage: storage, runner: runner, auth: &fakeAuth{policies: map[[2]uuid.UUID]policy{}}, rec: &recorder{}, log: &bytes.Buffer{}}
	cfg := Config{Storage: storage, Authorizer: h.auth, Notifier: h.rec, Observer: h.rec, Clock: machineClock{}, Context: t.Context()}
	for _, f := range tune {
		f(&cfg)
	}
	srv, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.srv = srv
	h.http = httptest.NewServer(srv)
	t.Cleanup(h.http.Close)
	return h
}

// repository makes a repository on disk and a policy for it.
func (h *harness) repository(org, repo uuid.UUID, branch string, p policy) {
	h.t.Helper()
	if err := h.storage.Create(h.t.Context(), org, repo, branch); err != nil {
		h.t.Fatal(err)
	}
	h.auth.mu.Lock()
	h.auth.policies[[2]uuid.UUID{org, repo}] = p
	h.auth.mu.Unlock()
}

// repositoryFormat is repository with a format.
func (h *harness) repositoryFormat(org, repo uuid.UUID, branch string, f Format, p policy) {
	h.t.Helper()
	if err := h.storage.CreateFormat(h.t.Context(), org, repo, branch, f); err != nil {
		h.t.Fatal(err)
	}
	h.auth.mu.Lock()
	h.auth.policies[[2]uuid.UUID{org, repo}] = p
	h.auth.mu.Unlock()
}

func people(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

func (h *harness) url(org, repo uuid.UUID) string {
	return h.http.URL + "/" + org.String() + "/" + repo.String() + ".git"
}

// client runs the real git binary the way a person would, as one user (or none).
type client struct {
	t    *testing.T
	git  string
	home string
	user string
	env  []string
}

func (h *harness) client(user string) *client {
	return &client{t: h.t, git: h.git, home: h.t.TempDir(), user: user}
}

// run runs git in dir and returns what it printed. The error is the exit status.
func (c *client) run(dir string, args ...string) (string, error) {
	c.t.Helper()
	pre := []string{}
	if c.user != "" {
		pre = append(pre, "-c", "http.extraHeader=Authorization: Basic "+base64.StdEncoding.EncodeToString([]byte(c.user+":"+c.user)))
	}
	ctx, cancel := context.WithTimeout(c.t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/true")
	cmd.Path, cmd.Args = c.git, append([]string{c.git}, append(pre, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{
		"PATH=" + filepath.Dir(c.git), "HOME=" + c.home, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/false", "LC_ALL=C",
		"GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@example.test", "GIT_COMMITTER_NAME=A", "GIT_COMMITTER_EMAIL=a@example.test",
	}, c.env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// must runs git and fails the test if it fails.
func (c *client) must(dir string, args ...string) string {
	c.t.Helper()
	out, err := c.run(dir, args...)
	if err != nil {
		c.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// commit makes a commit in a working directory that holds the file, and returns the id.
func (c *client) commit(dir, file, content, message string) string {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
		c.t.Fatal(err)
	}
	c.must(dir, "add", file)
	c.must(dir, "commit", "--quiet", "-m", message)
	return strings.TrimSpace(c.must(dir, "rev-parse", "HEAD"))
}

// workdir makes a working repository on branch main with the remote as origin.
func (c *client) workdir(remote string) string {
	c.t.Helper()
	dir := c.t.TempDir()
	c.must(dir, "init", "--quiet", "--initial-branch=main")
	c.must(dir, "remote", "add", "origin", remote)
	return dir
}

// raw sends one HTTP request and returns the status, the headers and the body.
func (h *harness) raw(t *testing.T, method, url string, header map[string]string, body []byte) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := h.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_, readErr := buf.ReadFrom(res.Body)
	if err = errors.Join(readErr, res.Body.Close()); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header, buf.String()
}

func newID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}
