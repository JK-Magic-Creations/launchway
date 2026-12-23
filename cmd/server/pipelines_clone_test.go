package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// cloneWorld is the real server with its Git transport behind a TLS front, as a Station reaches it: the public address of the server's
// Git is the front's, and the Station's Git trusts its certificate.
type cloneWorld struct {
	*gitTokenWorld
	front, caFile string
	// secrets is what a Station that runStation starts reads secrets from; nil is none.
	secrets *secrets.Layer
}

func newCloneWorld(t *testing.T) *cloneWorld {
	t.Helper()
	return newCloneWorldOn(t, newSetup(t))
}

// newCloneWorldOn is newCloneWorld on a setup made by the test, with further arguments of the server.
func newCloneWorldOn(t *testing.T, s setup, extra ...string) *cloneWorld {
	t.Helper()
	var target atomic.Pointer[string]
	front, certificate := tlsRelay(t, &target)
	w := &cloneWorld{gitTokenWorld: newGitTokenWorldOn(t, s, front, extra...), front: front, caFile: filepath.Join(t.TempDir(), "ca.pem")}
	target.Store(&w.addr)
	if err := os.WriteFile(w.caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate}), 0o600); err != nil {
		t.Fatal(err)
	}
	return w
}

// tlsRelay is the server's https front, as an ingress is: it ends TLS and carries the bytes of each connection to the address of target.
// It returns its address and its certificate.
func tlsRelay(t *testing.T, target *atomic.Pointer[string]) (address string, certificate []byte) {
	t.Helper()
	borrowed := httptest.NewTLSServer(http.NotFoundHandler()) // for its certificate, which is good for the loopback
	config, certificate := borrowed.TLS.Clone(), borrowed.Certificate().Raw
	borrowed.Close()
	config.NextProtos = []string{"http/1.1"}
	raw, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	front := tls.NewListener(raw, config)
	ctx, stop := context.WithCancel(t.Context())
	var mu sync.Mutex
	var carried []*spawn.Task
	served := spawn.Go(ctx, "tls relay", func(ctx context.Context) error {
		for {
			from, aerr := front.Accept()
			if aerr != nil {
				return notHungUp(aerr) // the listener is closed when the test ends
			}
			one := spawn.Go(ctx, "tls relay connection", func(ctx context.Context) error { return carry(ctx, from, *target.Load()) })
			mu.Lock()
			carried = append(carried, one)
			mu.Unlock()
		}
	})
	t.Cleanup(func() {
		defer stop()
		if cerr := front.Close(); cerr != nil {
			t.Errorf("close the relay: %v", cerr)
		}
		ending, ended := context.WithTimeout(context.Background(), 20*time.Second) // the test's own context has ended by now
		defer ended()
		if werr := served.Wait(ending); werr != nil {
			t.Errorf("the relay: %v", werr)
		}
		mu.Lock()
		defer mu.Unlock()
		for _, one := range carried {
			if werr := one.Wait(ending); werr != nil {
				t.Errorf("a connection of the relay: %v", werr)
			}
		}
	})
	return "https://" + raw.Addr().String(), certificate
}

// notHungUp is the error of a connection that says more than that it was closed, by this side or by the other: that is how a
// connection ends.
func notHungUp(err error) error {
	if errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return nil
	}
	return err
}

// carry copies the bytes of one connection to the server and back, until either side is done.
func carry(ctx context.Context, from net.Conn, address string) error {
	to, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		if ctx.Err() != nil {
			err = nil // the test is ending
		}
		return errors.Join(err, notHungUp(from.Close()))
	}
	closeBoth := sync.OnceValue(func() error { return errors.Join(notHungUp(from.Close()), notHungUp(to.Close())) })
	back := spawn.Go(ctx, "tls relay answer", func(context.Context) error {
		_, cerr := io.Copy(from, to)
		return errors.Join(notHungUp(cerr), closeBoth())
	})
	_, err = io.Copy(to, from)
	err = errors.Join(notHungUp(err), closeBoth())
	// The answer's copy ends with the connections; a test that is ending does not wait for it.
	if werr := back.Wait(ctx); ctx.Err() == nil {
		err = errors.Join(err, werr)
	}
	return err
}

// hosted makes a private repository that holds the pipeline file and a file beside it, pushed with the Owner's token.
func (w *cloneWorld) hosted(t *testing.T, name, definition string) (repositoryID string) {
	t.Helper()
	w.repository(t, name, gitmodule.Private)
	dir, _ := w.local(t)
	if err := os.MkdirAll(filepath.Join(dir, ".launchway"), 0o700); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{".launchway/pipeline.yaml": definition, "hello.txt": "hello from the commit\n"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w.must(t, dir, "", "add", "-A")
	w.must(t, dir, "", "commit", "-q", "-m", "pipeline")
	w.must(t, dir, w.owner.Text, "push", "-q", w.url("acme", name), "HEAD:refs/heads/main")
	status, got := w.callAs(t, w.owner.Text, "GET", "/v1/organizations/acme/git/repositories/"+name, "", "")
	if status != 200 {
		t.Fatalf("read the repository: %d %v", status, got)
	}
	return textOf(t, got, "id")
}

// station joins a new pool of acme with a code the Owner issues in the browser, and returns the Station's client.
func (w *cloneWorld) station(t *testing.T, pool string) (*client.Client, string) {
	t.Helper()
	cfg, pool := w.joinStation(t, pool)
	cl, err := client.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return cl, pool
}

// joinStation joins a Station to the pool, making the pool when none is given, and returns what a client of it is made with.
func (w *cloneWorld) joinStation(t *testing.T, pool string) (client.Config, string) {
	t.Helper()
	w.session.stepUp(t, w.r)
	if pool == "" {
		status, made := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/station-pools", `{"name":"builders"}`, "make-the-pool-1")
		if status != 201 {
			t.Fatalf("the pool: %d %v", status, made)
		}
		pool = textOf(t, made, "id")
	}
	status, body := w.r.browse(w.session.cookies, "POST", "/v1/organizations/acme/station-pools/"+pool+"/join-codes", map[string]any{"labels": []string{"linux"}, "uses": 1})
	var code struct {
		Code string `json:"code"`
	}
	decodeInto(t, body, &code)
	if status != 201 {
		t.Fatalf("the join code: %d %s", status, body)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clk := gitDoorClock{}
	first, err := client.New(client.Config{Server: w.base, Organization: "acme", Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := first.Join(t.Context(), code.Code, key)
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	return client.Config{Server: w.base, Organization: "acme", Clock: clk, Key: key, OrganizationID: joined.OrganizationID, Station: joined.Station, KeyVersion: joined.KeyVersion}, pool
}

func decodeInto(t *testing.T, raw []byte, out any) {
	t.Helper()
	if err := json.Unmarshal(raw, out); err != nil {
		t.Errorf("an answer that is not the JSON wanted: %v: %s", err, raw)
	}
}

// stationGit is the Station's git, the real program, keeping the credentials it was run with.
type stationGit struct {
	mu   sync.Mutex
	sent []string
}

func (g *stationGit) Run(ctx context.Context, c git.Command) error {
	g.mu.Lock()
	for _, e := range c.Env {
		if _, token, ok := strings.Cut(e, "=Authorization: Bearer "); ok {
			g.sent = append(g.sent, token)
		}
	}
	g.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, c.Timeout) // the server's runner runs a process only under a deadline
	defer cancel()
	return (gitRunner{clk: gitDoorClock{}}).Run(ctx, role.Process{Path: c.Program, Args: c.Args, Env: c.Env, Dir: c.Dir, Stdout: c.Stdout, Stderr: c.Stderr})
}

// tokens are the credentials git was run with, each once, in the order first used.
func (g *stationGit) tokens() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	seen := map[string]bool{}
	for _, t := range g.sent {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// watchingExecutor runs no container: it shows what a step would be given, and lets the test act while the step runs.
type watchingExecutor struct {
	during func(s agent.Step)
}

func (*watchingExecutor) Pull(context.Context, string) (string, error) {
	return "sha256:" + strings.Repeat("a", 64), nil
}
func (e *watchingExecutor) Run(_ context.Context, stdout, _ io.Writer, s agent.Step) (agent.Outcome, error) {
	e.during(s)
	_, err := io.WriteString(stdout, strings.Join(s.Env, "\n")+"\n")
	return agent.Outcome{}, err
}
func (*watchingExecutor) Cancel(string)                                  {}
func (*watchingExecutor) Cleanup(context.Context, agent.Step) error      { return nil }
func (*watchingExecutor) ForceCleanup(context.Context, agent.Step) error { return nil }
func (*watchingExecutor) EndLeft(context.Context, string) error          { return nil }

// runStation runs a Station with no secret store, as the default install does, until the test ends.
func (w *cloneWorld) runStation(t *testing.T, cl *client.Client, g *stationGit, during func(agent.Step)) (logs string, stationLog *lockedBuffer) {
	t.Helper()
	return w.runStationWith(t, cl, g, &watchingExecutor{during: during})
}

// runStationWith is runStation with the executor given.
func (w *cloneWorld) runStationWith(t *testing.T, cl *client.Client, g *stationGit, exec agent.Executor) (logs string, stationLog *lockedBuffer) {
	t.Helper()
	dir := t.TempDir()
	gc, err := git.New(t.Context(), git.Config{Runner: g, Program: w.binary, Scratch: filepath.Join(dir, "git"), CAFile: w.caFile})
	if err != nil {
		t.Fatal(err)
	}
	logs = filepath.Join(dir, "logs")
	if err = os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	stationLog = &lockedBuffer{}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the Station's log:\n%s", stationLog.String())
		}
	})
	log := slog.New(slog.NewTextHandler(stationLog, nil))
	a, err := agent.New(agent.Config{Server: &programServer{Client: cl}, Client: cl, Secrets: w.secrets, Clock: gitDoorClock{}, Slots: 1, Grace: 5 * time.Second, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.plan", &flight.PlanHandler{Git: gc, Log: log})
	steps := flight.NewStepHandler(exec, gc, nil, filepath.Join(dir, "work"), logs)
	steps.Log = log
	a.Register("pipelines.step", steps)
	done := make(chan error, 1)
	root := untilStopped()
	go func() { done <- a.Run(root) }()
	t.Cleanup(func() {
		a.Stop()
		if err := <-done; err != nil {
			t.Errorf("the Station ended: %v", err)
		}
	})
	return logs, stationLog
}

// untilStopped is the context a Station of a test runs under: Stop ends the Station, and waits for its steps. The context of the test ends before
// its clean-up begins, which would leave a step writing into the directory that is being removed.
func untilStopped() context.Context { return context.Background() }

// lookUntil looks on a beat, so that a token's rate is not used up, until what is looked for is there.
func lookUntil(t *testing.T, what string, is func() bool) {
	t.Helper()
	within, stop := context.WithTimeout(t.Context(), 40*time.Second)
	defer stop()
	beat := make(chan struct{})
	beating := spawn.Go(within, "the looks for "+what, func(ctx context.Context) error {
		return wait.Every(ctx, 200*time.Millisecond, func(ctx context.Context) {
			select {
			case beat <- struct{}{}:
			case <-ctx.Done():
			}
		})
	})
	for {
		select {
		case <-within.Done():
			t.Fatalf("%s did not come (%v)", what, beating.Wait(t.Context()))
		case <-beat:
		}
		if is() {
			return
		}
	}
}

// stepLog is the log of a step as the server gives it to a viewer: the Station removes its own when the server has it. It is empty when
// the server says there is none.
func (w *cloneWorld) stepLog(t *testing.T, flight, step string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, w.base+flightsOfAcme+flight+"/steps/"+step+"/log", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.viewer.Text)
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(res.Body)
	if err = errors.Join(err, res.Body.Close()); err != nil {
		t.Fatal(err)
	}
	switch res.StatusCode {
	case http.StatusOK:
		return string(raw)
	case http.StatusNotFound:
		return ""
	}
	t.Fatalf("the log of %s: %d %s", step, res.StatusCode, raw)
	return ""
}

// ended waits for the Flight to end and returns it.
func (w *cloneWorld) ended(t *testing.T, token, id string) map[string]any {
	t.Helper()
	within, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	// The token has a rate of its own, which a tight loop would use up, so the Flight is looked at on a beat.
	beat := make(chan struct{})
	beating := spawn.Go(within, "the looks at a Flight", func(ctx context.Context) error {
		return wait.Every(ctx, 200*time.Millisecond, func(ctx context.Context) {
			select {
			case beat <- struct{}{}:
			case <-ctx.Done():
			}
		})
	})
	var got map[string]any
	for {
		select {
		case <-within.Done():
			t.Fatalf("the Flight did not end: %v (%v)", got, beating.Wait(t.Context()))
		case <-beat:
		}
		status, body := w.callAs(t, token, "GET", "/v1/organizations/acme/flights/"+id, "", "")
		got = body
		if status != 200 {
			t.Fatalf("read the Flight with a token: %d %v", status, body)
		}
		if body["status"] == "succeeded" || body["status"] == "failed" {
			return got
		}
	}
}

// fetches says whether the credential is let read the advertisement of the service of the repository.
func (w *cloneWorld) fetches(t *testing.T, org, repository, service, token string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, w.url(org, repository)+"/info/refs?service="+service, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	_, cerr := io.Copy(io.Discard, res.Body)
	if err = errors.Join(cerr, res.Body.Close()); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode
}

// treeHolds says whether a file under dir holds the text. A file that goes while it looks holds nothing any more.
func treeHolds(t *testing.T, dir, text string) bool {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	found := false
	if err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, werr error) error {
		if errors.Is(werr, fs.ErrNotExist) || werr == nil && d.IsDir() {
			return nil
		}
		if werr != nil {
			return werr
		}
		raw, rerr := fs.ReadFile(root.FS(), path)
		found = found || strings.Contains(string(raw), text)
		if errors.Is(rerr, fs.ErrNotExist) {
			return nil
		}
		return rerr
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

// textOf is the text of a field of an answer.
func textOf(t *testing.T, got map[string]any, field string) string {
	t.Helper()
	text, ok := got[field].(string)
	if !ok {
		t.Fatalf("no %s in %v", field, got)
	}
	return text
}

// countOf is how many items a page of a list holds.
func countOf(t *testing.T, got map[string]any) int {
	t.Helper()
	items, ok := got["items"].([]any)
	if !ok {
		t.Fatalf("no items in %v", got)
	}
	return len(items)
}

// register makes the pipeline payments linked to the hosted repository, naming no pool and no credential.
func (w *cloneWorld) register(t *testing.T, repo string) map[string]any {
	t.Helper()
	body := `{"name":"payments","repository_url":"` + w.front + `/acme/payments.git","repository_id":"` + repo + `"}`
	status, made := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, "register-payments-1")
	if status != 201 {
		t.Fatalf("register: %d %v", status, made)
	}
	return made
}

// start starts a Flight of payments with the Owner's token and returns its id.
func (w *cloneWorld) start(t *testing.T) string {
	t.Helper()
	status, started := w.callAs(t, w.owner.Text, "POST", paymentsFlights, "", "start-payments-1")
	if status != 201 {
		t.Fatalf("start a Flight with a token: %d %v", status, started)
	}
	return textOf(t, started, "id")
}

const paymentsFlights = "/v1/organizations/acme/pipelines/payments/flights"

// duringAStep is what a step was given and what its item's credential did while it ran.
type duringAStep struct {
	env, workspace string
	wrong          []string
}

// probe checks, while the step runs, what the step holds and what the credential of its item may do.
func (w *cloneWorld) probe(t *testing.T, g *stationGit, s agent.Step, saw *duringAStep) {
	t.Helper()
	saw.env = strings.Join(slices.Concat(s.Env, s.Notes, s.Commands, s.Secrets), "\n")
	saw.workspace = s.Workspace
	tokens := g.tokens()
	token := tokens[len(tokens)-1]
	if !treeHolds(t, s.Workspace, "hello from the commit") {
		t.Error("the workspace of the step does not hold the commit")
	}
	if treeHolds(t, s.Workspace, token) {
		t.Error("the workspace holds the credential")
	}
	for name, got := range map[string][2]int{
		"its repository":            {w.fetches(t, "acme", "payments", "git-upload-pack", token), 200},
		"another repository":        {w.fetches(t, "acme", "other", "git-upload-pack", token), 404},
		"another Organization":      {w.fetches(t, "beta", "payments", "git-upload-pack", token), 404},
		"a push to its repository":  {w.fetches(t, "acme", "payments", "git-receive-pack", token), 403},
		"the API with a credential": {apiStatus(t, w.gitTokenWorld, token, "/v1/organizations/acme/pipelines"), 401},
	} {
		if got[0] != got[1] {
			saw.wrong = append(saw.wrong, name+": "+http.StatusText(got[0]))
		}
	}
	dir, _ := w.local(t)
	if out, err := w.git(t, dir, token, "push", w.url("acme", "payments"), "HEAD:refs/heads/from-a-run"); err == nil {
		t.Errorf("the credential pushed: %s", out)
	}
}

// nothingHolds checks, after the Flight, that each credential the Station used reads nothing and is in no text and no file kept.
func (w *cloneWorld) nothingHolds(t *testing.T, tokens []string, texts map[string]string, logs string) {
	t.Helper()
	for _, token := range tokens {
		if w.fetches(t, "acme", "payments", "git-upload-pack", token) == 200 {
			t.Error("a credential of a finished item reads the repository")
		}
		for name, text := range texts {
			if strings.Contains(text, token) {
				t.Errorf("%s holds the credential", name)
			}
		}
		if treeHolds(t, logs, token) {
			t.Error("the step's log holds the credential")
		}
	}
}

const oneStep = "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build:\n    run: cat hello.txt\n"

// A private repository this server hosts has a pipeline registered with a token, with no pool named (there is one) and no credential:
// registering it starts nothing. A Flight started with the token plans and its step clones with the credential of the item, on a Station
// with no secret store. While the step runs the credential reads that one repository and nothing else and pushes nowhere; after the
// Flight it reads nothing. Nothing the step is given holds it, and no log does. A token reads the Flight to its end.
func TestAFlightOfAPrivateHostedRepositoryPlansAndClonesWithTheItemsCredential(t *testing.T) {
	w := newCloneWorld(t)
	repo := w.hosted(t, "payments", oneStep)
	w.repository(t, "other", gitmodule.Private)
	cl, _ := w.station(t, "")
	if made := w.register(t, repo); made["pool_id"] == nil {
		t.Fatalf("the pipeline registered with no pool named has none: %v", made)
	}
	if status, got := w.callAs(t, w.owner.Text, "GET", paymentsFlights, "", ""); status != 200 || countOf(t, got) != 0 {
		t.Fatalf("registering a pipeline started a Flight: %d %v", status, got)
	}
	if status := w.fetches(t, "acme", "payments", "git-upload-pack", ""); status != 401 {
		t.Errorf("an anonymous read of the private repository answered %d", status)
	}
	g := &stationGit{}
	var saw duringAStep
	logs, stationLog := w.runStation(t, cl, g, func(s agent.Step) { w.probe(t, g, s, &saw) })
	id := w.start(t)
	got := w.ended(t, w.viewer.Text, id)
	if got["status"] != "succeeded" {
		t.Fatalf("the Flight: %v\nthe Station: %s", got, stationLog.String())
	}
	if len(saw.wrong) != 0 {
		t.Errorf("while the step ran: %v", saw.wrong)
	}
	if status, steps := w.callAs(t, w.viewer.Text, "GET", "/v1/organizations/acme/flights/"+id+"/steps", "", ""); status != 200 || countOf(t, steps) != 1 {
		t.Errorf("the steps read with a token: %d %v", status, steps)
	}
	tokens := g.tokens()
	if len(tokens) != 2 {
		t.Fatalf("the Station used %d credentials, want one for the plan and one for the step", len(tokens))
	}
	w.nothingHolds(t, tokens, map[string]string{"the step": saw.env, "the Station's log": stationLog.String(), "the server's log": w.logs.String()}, logs)
	if _, err := os.Stat(saw.workspace); !os.IsNotExist(err) {
		t.Errorf("the workspace is still there: %v", err)
	}
}

func apiStatus(t *testing.T, w *gitTokenWorld, token, path string) int {
	t.Helper()
	status, _ := w.callAs(t, token, "GET", path, "", "")
	return status
}

// withStore gives the Stations of the world a store with the value of one secret, and grants it to the pipeline.
func (w *cloneWorld) withStore(t *testing.T, pipeline string) {
	t.Helper()
	dir := t.TempDir()
	stores, ceiling := filepath.Join(dir, "stores.json"), filepath.Join(dir, "ceiling.json")
	for path, text := range map[string]string{
		stores:  `{"stores":[{"name":"local","kind":"inline","values":{"db":"test-only-not-a-secret-value"}}]}`,
		ceiling: `{"rules":[{"stores":["local"],"keys":["db"],"uses":["env"]}]}`,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	readers, err := secrets.LoadStores(stores, secrets.StoreOptions{Clock: gitDoorClock{}})
	if err != nil {
		t.Fatal(err)
	}
	limits, err := secrets.LoadCeiling(ceiling)
	if err != nil {
		t.Fatal(err)
	}
	w.secrets = secrets.NewLayer(readers, limits)
	w.session.stepUp(t, w.r)
	grant := map[string]any{"store": "local", "key": "db", "use": "secret", "target": map[string]string{"kind": "pipeline", "id": pipeline}}
	_, all := w.callAs(t, w.owner.Text, "GET", "/v1/organizations/acme/pipelines", "", "")
	items, ok := all["items"].([]any)
	if !ok {
		t.Fatalf("the pipelines: %v", all)
	}
	for _, x := range items {
		if p := obj(x); p["id"] == pipeline {
			grant["repository_url"], grant["definition_path"] = p["repository_url"], p["definition_path"]
		}
	}
	if status, body := w.r.browse(w.session.cookies, "POST", "/v1/organizations/acme/secret-grants", grant, "Idempotency-Key", "grant-the-secret-1"); status != 201 {
		t.Fatalf("grant the secret: %d %s", status, body)
	}
}

// storageOf is the directory of a repository in the Git server's storage.
func (w *cloneWorld) storageOf(t *testing.T, repository string) (dir string) {
	t.Helper()
	if err := filepath.WalkDir(w.root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && strings.HasPrefix(d.Name(), repository) {
			dir = path
			return fs.SkipAll
		}
		return err
	}); err != nil || dir == "" {
		t.Fatalf("the repository %s is not in the storage: %v", repository, err)
	}
	return dir
}

// The Git server is gone for a moment, as it is while it restarts, just when the Station reads a step of a repeat that gets a secret. The step
// has one attempt and must not lose it: the Station asks again until the server can say what the step gets, and the repeat succeeds.
func TestAStepOfARepeatOutlastsAGitServerThatIsGoneForAMoment(t *testing.T) {
	w := newCloneWorld(t)
	repo := w.hosted(t, "payments", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n  deploy: {run: make deploy, needs: build, secrets: {TOKEN: {store: local, key: db}}}\n")
	cl, _ := w.station(t, "")
	w.withStore(t, textOf(t, w.register(t, repo), "id"))
	storage := w.storageOf(t, repo)
	var away atomic.Bool // what the first step of the repeat does to the Git server
	_, stationLog := w.runStation(t, cl, &stationGit{}, func(agent.Step) {
		if away.CompareAndSwap(true, false) {
			if err := os.Rename(storage, storage+"-away"); err != nil {
				t.Error(err)
			}
		}
	})
	first := w.start(t)
	if got := w.ended(t, w.owner.Text, first); got["status"] != "succeeded" {
		t.Fatalf("the first Flight: %v", got)
	}
	away.Store(true)
	status, again := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/flights/"+first+"/rerun", "{}", "run-again-1")
	if status != 201 {
		t.Fatalf("run it again: %d %v", status, again)
	}
	eventually(t, "the read of the step to be sent again", func() bool { return strings.Contains(stationLog.String(), "the work of the item to be read") })
	if err := os.Rename(storage+"-away", storage); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t, w.owner.Text, textOf(t, again, "id")); got["status"] != "succeeded" || got["secrets_withheld"] != nil {
		t.Errorf("the repeat: %v", got)
	}
}

// newTwoFlightsWorld is a world with one Flight that ended and one whose step runs until the test ends, and the requests that repeat the first and
// cancel the second.
func newTwoFlightsWorld(t *testing.T) (w *cloneWorld, open string, changes map[string]heldChange) {
	t.Helper()
	w = newCloneWorld(t)
	repo := w.hosted(t, "payments", oneStep)
	cl, _ := w.station(t, "")
	w.register(t, repo)
	var holding atomic.Bool
	release := make(chan struct{})
	w.runStation(t, cl, &stationGit{}, func(agent.Step) {
		if holding.Load() {
			<-release
		}
	})
	t.Cleanup(func() { close(release) }) // before the Station is stopped
	first := w.start(t)
	if got := w.ended(t, w.owner.Text, first); got["status"] != "succeeded" {
		t.Fatalf("the first Flight: %v", got)
	}
	holding.Store(true)
	status, started := w.callAs(t, w.owner.Text, "POST", paymentsFlights, "", "start-payments-2")
	if status != 201 {
		t.Fatalf("start the second Flight: %d %v", status, started)
	}
	open = textOf(t, started, "id")
	return w, open, map[string]heldChange{
		"cancel": {flightsOfAcme + open + "/cancel", `{"reason":"not wanted any more"}`},
		"repeat": {flightsOfAcme + first + "/rerun", `{"failed":false}`},
	}
}

const flightsOfAcme = "/v1/organizations/acme/flights/"

// heldChange is a request that changes a Flight: where it goes and its body.
type heldChange struct{ path, body string }

// wantTwoFlights fails the test when the open Flight was canceled or a caller started another.
func (w *cloneWorld) wantTwoFlights(t *testing.T, open string) {
	t.Helper()
	if _, got := w.callAs(t, w.owner.Text, "GET", flightsOfAcme+open, "", ""); fmt.Sprint(got["cancel_requested"]) != "false" {
		t.Errorf("the open Flight was canceled: %v", got)
	}
	// The push that put the pipeline's file into the repository was made before the pipeline was; when it is delivered after it, it starts a
	// Flight of its own, which none of the callers asked for.
	_, got := w.callAs(t, w.owner.Text, "GET", paymentsFlights, "", "")
	items, listed := got["items"].([]any)
	asked := 0
	for _, item := range items {
		if f, ok := item.(map[string]any); ok && f["trigger"] != "push" {
			asked++
		}
	}
	if !listed || asked != 2 {
		t.Errorf("a repeat was started: %v", got)
	}
}

// A cancel and a repeat are held to what their caller may do when they are carried out, not when they were let in: a body that is held back until
// the caller's token was revoked, their role lowered or their membership ended cancels nothing and starts nothing.
func TestACancelAndARepeatAreHeldToWhatTheirCallerMayDoAtTheirEnd(t *testing.T) {
	w, open, changes := newTwoFlightsWorld(t)
	owner := w.session.cookies
	for name, change := range changes {
		revoked := w.mint(t, w.acme, access.RoleOwner)
		removed, lowered := w.colleague(t, "Sam "+name), w.colleague(t, "Kim "+name)
		for _, c := range []struct {
			name string
			as   func(req *http.Request)
			end  func()
			want int
		}{
			{"the token is revoked", withToken(revoked.Text), func() { w.revoke(t, revoked.ID) }, http.StatusNotFound},
			{"the member is removed", removed.o.signs, func() {
				if status, body := w.r.browse(owner, "DELETE", removed.address, nil); status != http.StatusNoContent {
					t.Errorf("remove the member: %d %s", status, body)
				}
			}, http.StatusUnauthorized}, // their session ended with them
			{"the role is lowered", lowered.o.signs, func() {
				if status, body := w.r.browse(owner, "PUT", lowered.address+"/role", map[string]string{"role": "viewer"}); status >= 300 {
					t.Errorf("lower the role: %d %s", status, body)
				}
			}, http.StatusNotFound},
		} {
			if status, body := w.sendHeldBack(t, c.as, http.MethodPost, change.path, change.body, c.end); status != c.want {
				t.Errorf("%s, %s: %d %v, want %d", name, c.name, status, body, c.want)
			}
		}
	}
	w.wantTwoFlights(t, open)
	// The same bodies, held back by a caller who may still do it, are carried out.
	for name, change := range changes {
		if status, body := w.sendHeldBack(t, withToken(w.owner.Text), http.MethodPost, change.path, change.body, func() {}); status >= 300 {
			t.Errorf("%s by one who may: %d %v", name, status, body)
		}
	}
}

// A cancel and a repeat ask what their caller may do once more in the transaction that carries them out, and hold the answer: one that comes while
// the caller's role is being lowered waits for the end of that, and then does nothing.
func TestACancelAndARepeatBesideTheLoweringOfARoleWaitForIt(t *testing.T) {
	w, open, changes := newTwoFlightsWorld(t)
	watch := testlib.Watch(t, w.dbURL)
	for name, change := range changes {
		lowered := w.colleague(t, "Kim "+name)
		type reply struct {
			status int
			body   []byte
		}
		got := make(chan reply, 1)
		send := func() {
			status, body := w.r.browse(lowered.o.cookies, http.MethodPost, change.path, json.RawMessage(change.body), "Idempotency-Key", "late-"+name+"-1")
			got <- reply{status, body}
		}
		waited := false
		if err := wall.InOrg(actortest.User(t.Context(), uuid.New(), uuid.New()), w.acme, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			if _, err := w.svc.ChangeRole(ctx, tx, w.acme, lowered.member, access.RoleViewer); err != nil {
				return err
			}
			go send()
			for !waited && len(got) == 0 {
				waited = watch.LockWaiting(ctx)
				runtime.Gosched()
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if r := <-got; !waited || r.status != http.StatusNotFound {
			t.Errorf("%s: waited %v, %d %s", name, waited, r.status, r.body)
		}
	}
	w.wantTwoFlights(t, open)
}

// A Station that does not hold an item is given no credential for it: another Station of the same pool is told of a conflict.
func TestAnotherStationIsGivenNoCredentialForAHeldItem(t *testing.T) {
	w := newCloneWorld(t)
	repo := w.hosted(t, "payments", oneStep)
	holder, pool := w.station(t, "")
	other, _ := w.station(t, pool)
	w.register(t, repo)
	w.start(t)
	items, err := holder.Claim(t.Context(), 1, 5)
	if err != nil || len(items) != 1 {
		t.Fatalf("claim: %v %v", items, err)
	}
	path := "/flight-work/" + items[0].Item.String() + "/plan"
	fence := jsonOf(t, map[string]int64{"fence": items[0].Fence})
	held, err := holder.Module(t.Context(), http.MethodPut, path, fence)
	var plan struct {
		CloneToken string `json:"clone_token"`
	}
	decodeInto(t, held, &plan)
	if err != nil || plan.CloneToken == "" || w.fetches(t, "acme", "payments", "git-upload-pack", plan.CloneToken) != 200 {
		t.Fatalf("the holder's plan work: %v %s", err, held)
	}
	if raw, rerr := other.Module(t.Context(), http.MethodPut, path, fence); rerr == nil {
		t.Errorf("another Station read the item: %s", raw)
	}
}

// The repository is private and on a Git server at an address that is not this server's own, so the pipeline is linked to no hosted repository,
// and the Station has no credential and reads it as nobody: the Git server refuses, and the Flight, the server's log and the Station's log each say why.
func TestAFlightTheStationCannotReadTheRepositoryOfSaysWhy(t *testing.T) {
	w := newCloneWorld(t)
	w.hosted(t, "payments", oneStep)
	cl, _ := w.station(t, "")
	var target atomic.Pointer[string]
	target.Store(&w.addr)
	elsewhere, _ := tlsRelay(t, &target) // the certificate is the one the Station trusts
	body := `{"name":"payments","repository_url":"` + elsewhere + `/acme/payments.git"}`
	if status, got := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, "register-payments-1"); status != 201 {
		t.Fatalf("register: %d %v", status, got)
	}
	g := &stationGit{}
	_, stationLog := w.runStation(t, cl, g, func(agent.Step) { t.Error("a step ran") })
	got := w.ended(t, w.owner.Text, w.start(t))
	problems, ok := got["problems"].([]any)
	if !ok || got["status"] != "failed" || len(problems) != 1 || !strings.Contains(fmt.Sprint(problems[0]), "could not read the repository: the Git server refused the credential") {
		t.Errorf("the Flight: %v", got)
	}
	if !strings.Contains(w.logs.String(), "could not read the repository of a Flight") || !strings.Contains(w.logs.String(), "credential_refused") {
		t.Error("the server's log does not say why")
	}
	if strings.Count(stationLog.String(), "could not read the repository") != 1 {
		t.Errorf("the Station's log: %s", stationLog.String())
	}
}

// call makes a request with a token and returns the status and the detail of the answer.
func (w *cloneWorld) call(t *testing.T, token, method, path, body, key string) (int, string) {
	t.Helper()
	status, got := w.callAs(t, token, method, path, body, key)
	return status, fmt.Sprint(got["detail"])
}

// A pipeline made with no pool is refused, naming the field, where there is no pool to choose and where there are several.
func TestAPipelineMustNameItsPoolUnlessThereIsOne(t *testing.T) {
	w := newCloneWorld(t)
	body := `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git"}`
	refused := func(key string) {
		t.Helper()
		if status, detail := w.call(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, key); status != 400 && status != 422 || !strings.Contains(detail, "pool_id") {
			t.Errorf("a pipeline with no pool named: %d %s", status, detail)
		}
	}
	refused("register-payments-1")
	for _, name := range []string{"one", "two"} {
		if status, detail := w.call(t, w.owner.Text, "POST", "/v1/organizations/acme/station-pools", `{"name":"`+name+`"}`, "make-pool-"+name); status != 201 {
			t.Fatalf("the pool %s: %d %s", name, status, detail)
		}
	}
	refused("register-payments-2")
}

// Who may do what with a token: a token without pipelines.run is told there is nothing there, as a person without it is; a good token
// on a route only a signed-in person calls is told that, a bad one is not; and a start with no Idempotency-Key is told of the key.
func TestATokenIsRefusedWithTheReason(t *testing.T) {
	w := newCloneWorld(t)
	if status, detail := w.call(t, w.owner.Text, "POST", "/v1/organizations/acme/station-pools", `{"name":"one"}`, "make-pool-one"); status != 201 {
		t.Fatalf("the pool: %d %s", status, detail)
	}
	body := `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git"}`
	if status, detail := w.call(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, "register-payments-1"); status != 201 {
		t.Fatalf("register: %d %s", status, detail)
	}
	// Inside an Organization a caller who lacks the permission is told the thing is not there, never forbidden.
	if status, detail := w.call(t, w.viewer.Text, "POST", paymentsFlights, "", "start-payments-1"); status != 404 {
		t.Errorf("a viewer's token starting a Flight: %d %s", status, detail)
	}
	if status, _ := w.call(t, w.viewer.Text, "GET", paymentsFlights, "", ""); status != 200 {
		t.Errorf("a viewer's token listing Flights: %d", status)
	}
	if status, detail := w.call(t, w.stranger.Text, "GET", paymentsFlights, "", ""); status == 200 {
		t.Errorf("the token of another Organization: %d %s", status, detail)
	}
	if status, got := w.callAs(t, w.owner.Text, "POST", paymentsFlights, "", ""); status != 400 || !strings.Contains(string(jsonOf(t, got)), "Idempotency-Key") {
		t.Errorf("a start with no key: %d %v", status, got)
	}
	purge := "/v1/organizations/acme/pipelines/trash/" + uuid.NewString() + "/purge"
	if status, detail := w.call(t, w.owner.Text, "POST", purge, "{}", ""); status != 403 || !strings.Contains(detail, "signed-in person") {
		t.Errorf("a good token on a route of a person: %d %s", status, detail)
	}
	// The last character is changed to one it is not: a token that already ends in it would be the good one.
	bad := otherLast(w.owner.Text)
	if status, detail := w.call(t, bad, "POST", purge, "{}", ""); status != 401 {
		t.Errorf("a bad token on a route of a person: %d %s", status, detail)
	}
}
