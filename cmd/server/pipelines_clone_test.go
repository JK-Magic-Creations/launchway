package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
)

// cloneWorld is the real server with its Git transport behind a TLS front, as a Station reaches it: the public address of the server's
// Git is the front's, and the Station's Git trusts its certificate.
type cloneWorld struct {
	*gitTokenWorld
	front, caFile string
}

func newCloneWorld(t *testing.T) *cloneWorld {
	t.Helper()
	var target atomic.Pointer[url.URL]
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to := target.Load()
		(&httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) { p.SetURL(to) }}).ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	w := &cloneWorld{gitTokenWorld: newGitTokenWorldWith(t, front.URL), front: front.URL, caFile: filepath.Join(t.TempDir(), "ca.pem")}
	target.Store(&url.URL{Scheme: "http", Host: w.addr})
	if err := os.WriteFile(w.caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: front.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	// The operator places what a step stores; without a placement the server takes no log, and the Station waits to send it.
	ctx := actortest.User(t.Context(), uuid.New(), uuid.New())
	for _, kind := range []string{pipelines.BlobLog, pipelines.BlobArtifact} {
		if _, err := w.p.blob.SetPlacement(ctx, w.acme, blob.Placement{Kind: kind, Store: storeID}); err != nil {
			t.Fatal(err)
		}
	}
	return w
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
	return got["id"].(string)
}

// station joins a new pool of acme with a code the Owner issues in the browser, and returns the Station's client.
func (w *cloneWorld) station(t *testing.T, pool string) (*client.Client, string) {
	t.Helper()
	w.session.stepUp(t, w.r)
	if pool == "" {
		status, made := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/station-pools", `{"name":"builders"}`, "make-the-pool-1")
		if status != 201 {
			t.Fatalf("the pool: %d %v", status, made)
		}
		pool = made["id"].(string)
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
	cl, err := client.New(client.Config{Server: w.base, Organization: "acme", Clock: clk, Key: key, OrganizationID: joined.OrganizationID, Station: joined.Station, KeyVersion: joined.KeyVersion})
	if err != nil {
		t.Fatal(err)
	}
	return cl, pool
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
	res, err := proc.Stream(ctx, proc.StreamCommand{Program: c.Program, Args: c.Args, Env: c.Env, Dir: c.Dir, Stdout: c.Stdout, Timeout: c.Timeout, MaxTimeout: c.Timeout})
	if c.Stderr != nil {
		_, _ = c.Stderr.Write(res.Stderr)
	}
	return err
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

// runStation runs a Station with no secret store, as the default install does, until the test ends.
func (w *cloneWorld) runStation(t *testing.T, cl *client.Client, g *stationGit, during func(agent.Step)) (logs string, stationLog *lockedBuffer) {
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
	a, err := agent.New(agent.Config{Server: &programServer{Client: cl}, Client: cl, Clock: gitDoorClock{}, Slots: 1, Grace: 5 * time.Second, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.plan", &flight.PlanHandler{Git: gc, Log: log})
	steps := flight.NewStepHandler(&watchingExecutor{during: during}, gc, nil, filepath.Join(dir, "work"), logs)
	steps.Log = log
	a.Register("pipelines.step", steps)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return logs, stationLog
}

// ended waits for the Flight to end and returns it.
func (w *cloneWorld) ended(t *testing.T, token, id string) map[string]any {
	t.Helper()
	var got map[string]any
	eventually(t, "the Flight to end", func() bool {
		status, body := w.callAs(t, token, "GET", "/v1/organizations/acme/flights/"+id, "", "")
		got = body
		if status != 200 {
			t.Fatalf("read the Flight with a token: %d %v", status, body)
		}
		if body["status"] == "succeeded" || body["status"] == "failed" {
			return true
		}
		<-time.After(200 * time.Millisecond) // the token has a rate of its own, which a tight loop would use up
		return false
	})
	return got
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
	_, _ = io.Copy(io.Discard, res.Body)
	if err = res.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode
}

func treeHolds(t *testing.T, dir, text string) bool {
	t.Helper()
	found := false
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, rerr := os.ReadFile(path)
		found = found || strings.Contains(string(raw), text)
		return rerr
	}); err != nil {
		t.Fatal(err)
	}
	return found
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
	body := `{"name":"payments","repository_url":"` + w.front + `/acme/payments.git","repository_id":"` + repo + `"}`
	status, made := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, "register-payments-1")
	if status != 201 || made["pool_id"] == nil {
		t.Fatalf("register the pipeline with no pool named: %d %v", status, made)
	}
	flights := "/v1/organizations/acme/pipelines/payments/flights"
	if status, got := w.callAs(t, w.owner.Text, "GET", flights, "", ""); status != 200 || len(got["items"].([]any)) != 0 {
		t.Fatalf("registering a pipeline started a Flight: %d %v", status, got)
	}
	if status := w.fetches(t, "acme", "payments", "git-upload-pack", ""); status != 401 {
		t.Errorf("an anonymous read of the private repository answered %d", status)
	}

	g := &stationGit{}
	var workspace, env string
	var whileRunning []string
	logs, stationLog := w.runStation(t, cl, g, func(s agent.Step) {
		env = strings.Join(append(append([]string{}, s.Env...), append(s.Notes, append(s.Commands, s.Secrets...)...)...), "\n")
		tokens := g.tokens()
		token := tokens[len(tokens)-1]
		if raw, err := os.ReadFile(filepath.Join(s.Workspace, "hello.txt")); err != nil || string(raw) != "hello from the commit\n" {
			t.Errorf("the workspace of the step: %q %v", raw, err)
		}
		if treeHolds(t, s.Workspace, token) {
			t.Error("the workspace holds the credential")
		}
		workspace = s.Workspace
		for name, got := range map[string][2]int{
			"its repository":            {w.fetches(t, "acme", "payments", "git-upload-pack", token), 200},
			"another repository":        {w.fetches(t, "acme", "other", "git-upload-pack", token), 404},
			"another Organization":      {w.fetches(t, "beta", "payments", "git-upload-pack", token), 404},
			"a push to its repository":  {w.fetches(t, "acme", "payments", "git-receive-pack", token), 403},
			"the API with a credential": {apiStatus(t, w.gitTokenWorld, token, "/v1/organizations/acme/pipelines"), 401},
		} {
			if got[0] != got[1] {
				whileRunning = append(whileRunning, name+": "+http.StatusText(got[0]))
			}
		}
		dir, _ := w.local(t)
		if out, err := w.git(t, dir, token, "push", w.url("acme", "payments"), "HEAD:refs/heads/from-a-run"); err == nil {
			t.Errorf("the credential pushed: %s", out)
		}
	})
	status, started := w.callAs(t, w.owner.Text, "POST", flights, "", "start-payments-1")
	if status != 201 {
		t.Fatalf("start a Flight with a token: %d %v", status, started)
	}
	id := started["id"].(string)
	got := w.ended(t, w.viewer.Text, id)
	if got["status"] != "succeeded" {
		t.Fatalf("the Flight: %v\nthe Station: %s", got, stationLog.String())
	}
	if len(whileRunning) != 0 {
		t.Errorf("while the step ran: %v", whileRunning)
	}
	if status, steps := w.callAs(t, w.viewer.Text, "GET", "/v1/organizations/acme/flights/"+id+"/steps", "", ""); status != 200 || len(steps["items"].([]any)) != 1 {
		t.Errorf("the steps read with a token: %d %v", status, steps)
	}
	tokens := g.tokens()
	if len(tokens) != 2 {
		t.Fatalf("the Station used %d credentials, want one for the plan and one for the step", len(tokens))
	}
	for _, token := range tokens {
		if status := w.fetches(t, "acme", "payments", "git-upload-pack", token); status == 200 {
			t.Error("a credential of a finished item reads the repository")
		}
		for name, text := range map[string]string{"the step": env, "the Station's log": stationLog.String(), "the server's log": w.logs.String()} {
			if strings.Contains(text, token) {
				t.Errorf("%s holds the credential", name)
			}
		}
		if treeHolds(t, logs, token) {
			t.Error("the step's log holds the credential")
		}
	}
	if _, err := os.Stat(workspace); !os.IsNotExist(err) {
		t.Errorf("the workspace is still there: %v", err)
	}
}

func apiStatus(t *testing.T, w *gitTokenWorld, token, path string) int {
	t.Helper()
	status, _ := w.callAs(t, token, "GET", path, "", "")
	return status
}

// A Station that does not hold an item is given no credential for it: another Station of the same pool is told of a conflict.
func TestAnotherStationIsGivenNoCredentialForAHeldItem(t *testing.T) {
	w := newCloneWorld(t)
	repo := w.hosted(t, "payments", oneStep)
	holder, pool := w.station(t, "")
	other, _ := w.station(t, pool)
	body := `{"name":"payments","repository_url":"` + w.front + `/acme/payments.git","repository_id":"` + repo + `"}`
	if status, got := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, "register-payments-1"); status != 201 {
		t.Fatalf("register: %d %v", status, got)
	}
	if status, got := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines/payments/flights", "", "start-payments-1"); status != 201 {
		t.Fatalf("start: %d %v", status, got)
	}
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

// The repository is private and the pipeline is linked to no hosted repository, so the Station has no credential and reads it as nobody:
// the Git server refuses, and the Flight, the server's log and the Station's log each say why.
func TestAFlightTheStationCannotReadTheRepositoryOfSaysWhy(t *testing.T) {
	w := newCloneWorld(t)
	w.hosted(t, "payments", oneStep)
	cl, _ := w.station(t, "")
	body := `{"name":"payments","repository_url":"` + w.front + `/acme/payments.git"}`
	if status, got := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, "register-payments-1"); status != 201 {
		t.Fatalf("register: %d %v", status, got)
	}
	g := &stationGit{}
	_, stationLog := w.runStation(t, cl, g, func(agent.Step) { t.Error("a step ran") })
	status, started := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/pipelines/payments/flights", "", "start-payments-1")
	if status != 201 {
		t.Fatalf("start: %d %v", status, started)
	}
	got := w.ended(t, w.owner.Text, started["id"].(string))
	problems, _ := got["problems"].([]any)
	if got["status"] != "failed" || len(problems) != 1 || !strings.Contains(problems[0].(map[string]any)["message"].(string), "could not read the repository: the Git server refused the credential") {
		t.Errorf("the Flight: %v", got)
	}
	if !strings.Contains(w.logs.String(), "could not read the repository of a Flight") || !strings.Contains(w.logs.String(), "credential_refused") {
		t.Error("the server's log does not say why")
	}
	if strings.Count(stationLog.String(), "could not read the repository") != 1 {
		t.Errorf("the Station's log: %s", stationLog.String())
	}
}

// Who may do what with a token: a token without pipelines.run is told there is nothing there, as a person without it is; a good token on a route only a signed-in person
// calls is told that, a bad one is not; a start with no Idempotency-Key is told of the key; and with two pools, a pipeline must name one.
func TestATokenIsRefusedWithTheReason(t *testing.T) {
	w := newCloneWorld(t)
	body := `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git"}`
	call := func(token, method, path, body, key string) (int, string) {
		status, got := w.callAs(t, token, method, path, body, key)
		detail, _ := got["detail"].(string)
		return status, detail
	}
	if status, detail := call(w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, "register-payments-1"); status != 400 && status != 422 || !strings.Contains(detail, "pool_id") {
		t.Errorf("a pipeline with no pool to choose: %d %s", status, detail)
	}
	for _, name := range []string{"one", "two"} {
		if status, detail := call(w.owner.Text, "POST", "/v1/organizations/acme/station-pools", `{"name":"`+name+`"}`, "make-pool-"+name); status != 201 {
			t.Fatalf("the pool %s: %d %s", name, status, detail)
		}
	}
	if status, detail := call(w.owner.Text, "POST", "/v1/organizations/acme/pipelines", body, "register-payments-2"); status != 400 && status != 422 || !strings.Contains(detail, "pool_id") {
		t.Errorf("a pipeline with no pool named of two: %d %s", status, detail)
	}
	status, pool := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/station-pools", `{"name":"three"}`, "make-pool-three")
	if status != 201 {
		t.Fatalf("the pool: %d %v", status, pool)
	}
	named := `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git","pool_id":"` + pool["id"].(string) + `"}`
	if status, detail := call(w.owner.Text, "POST", "/v1/organizations/acme/pipelines", named, "register-payments-3"); status != 201 {
		t.Fatalf("register: %d %s", status, detail)
	}
	flights := "/v1/organizations/acme/pipelines/payments/flights"
	// Inside an Organization a caller who lacks the permission is told the thing is not there, never forbidden.
	if status, detail := call(w.viewer.Text, "POST", flights, "", "start-payments-1"); status != 404 {
		t.Errorf("a viewer's token starting a Flight: %d %s", status, detail)
	}
	if status, _ := call(w.viewer.Text, "GET", flights, "", ""); status != 200 {
		t.Errorf("a viewer's token listing Flights: %d", status)
	}
	if status, detail := call(w.stranger.Text, "GET", flights, "", ""); status == 200 {
		t.Errorf("the token of another Organization: %d %s", status, detail)
	}
	status, started := w.callAs(t, w.owner.Text, "POST", flights, "", "")
	if status != 400 || !strings.Contains(string(jsonOf(t, started)), "Idempotency-Key") {
		t.Errorf("a start with no key: %d %v", status, started)
	}
	purge := "/v1/organizations/acme/pipelines/trash/" + uuid.NewString() + "/purge"
	if status, detail := call(w.owner.Text, "POST", purge, "{}", ""); status != 403 || !strings.Contains(detail, "signed-in person") {
		t.Errorf("a good token on a route of a person: %d %s", status, detail)
	}
	if status, detail := call(w.owner.Text[:len(w.owner.Text)-1]+"0", "POST", purge, "{}", ""); status != 401 {
		t.Errorf("a bad token on a route of a person: %d %s", status, detail)
	}
}
