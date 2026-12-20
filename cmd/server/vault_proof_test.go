package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// The proof of the hand-out of a secret, joined end to end: a real server with its Git module, a pipeline linked to a hosted repository,
// a grant made through the API (which asks for a passkey of the last five minutes of the server's clock), a Flight, and a real Station
// (agent, plan and step handlers, Git client, store layer and ceiling) whose only fake is the executor, which records what the step was
// given and prints it. What is proved: the step is given the value only when the server hands it out and the Station's ceiling allows it,
// the log shows the mask and not the value, and the value is in no table of the server's database.

// proofSecret is the planted value. It has the shape of no credential a pipeline file refuses; it is only ever in the Station's store.
const proofSecret = "planted-proof-value-7f3c91ab-d2e4"

const (
	proofAddress = publicGitURL + "/acme/payments.git"
	proofDef     = "defaults: {image: 'docker.io/library/alpine:3.25'}\nsteps:\n  deploy:\n    run: 'echo deploying'\n    secrets:\n      DB_PASSWORD: {store: local, key: db}\n"
)

// proofOrigin makes the local repository the Station reads in place of the pipeline's address, with the branches main and feature.
func proofOrigin(t *testing.T) string {
	t.Helper()
	program := testlib.NeedTool(t, "git")
	dir := filepath.Join(t.TempDir(), "origin")
	if err := os.MkdirAll(filepath.Join(dir, ".launchway"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".launchway", "pipeline.yaml"), []byte(proofDef), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "pipeline"}, {"branch", "feature"}} {
		cmd := exec.CommandContext(t.Context(), program, append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	return dir
}

// proofRunner runs the real git program with the pipeline's address read from the local repository.
type proofRunner struct{ path string }

func (l proofRunner) Run(ctx context.Context, c git.Command) error {
	args := make([]string, len(c.Args))
	for i, a := range c.Args {
		args[i] = strings.ReplaceAll(a, proofAddress, l.path)
	}
	res, err := proc.Stream(ctx, proc.StreamCommand{Program: c.Program, Args: args, Env: c.Env, Dir: c.Dir, Stdout: c.Stdout, Timeout: c.Timeout, MaxTimeout: c.Timeout})
	if c.Stderr != nil {
		_, _ = c.Stderr.Write(res.Stderr)
	}
	return err
}

// proofExec is an executor that records what each step was given and prints the value of DB_PASSWORD, as a careless step would.
type proofExec struct {
	mu    sync.Mutex
	steps []agent.Step
}

func (e *proofExec) Pull(context.Context, string) (string, error) {
	return "sha256:" + strings.Repeat("ab", 32), nil
}

func (e *proofExec) Run(_ context.Context, stdout, _ io.Writer, s agent.Step) (agent.Outcome, error) {
	e.mu.Lock()
	e.steps = append(e.steps, s)
	e.mu.Unlock()
	for _, kv := range s.Env {
		if v, ok := strings.CutPrefix(kv, "DB_PASSWORD="); ok {
			_, err := io.WriteString(stdout, "the password is "+v+"\n")
			return agent.Outcome{}, err
		}
	}
	_, err := io.WriteString(stdout, "no password was given\n")
	return agent.Outcome{}, err
}
func (*proofExec) Cancel(string)                                  {}
func (*proofExec) Cleanup(context.Context, agent.Step) error      { return nil }
func (*proofExec) ForceCleanup(context.Context, agent.Step) error { return nil }

// startVaultProof is startFlights with the Git module's transport on, so a repository can be hosted and a pipeline linked to it, and with
// the permissions to grant a secret and to name the refs it may be used on.
func startVaultProof(t *testing.T) flightsWorld {
	t.Helper()
	s := newSetup(t)
	s.args = append(s.args, "-git-listen", freeAddress(t), "-git-root", privateRoot(t), "-git-binary", testlib.NeedTool(t, "git"), "-git-public-url", publicGitURL)
	w := &stationWorld{t: t, setup: s, clk: clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))}
	w.scopes = organizations(t, s, w.clk, "acme", "globex")
	asked := new([]string)
	wire := wiring{
		clock:     w.clk,
		gitRunner: versionRunner{},
		hooksOf: func(ids *access.Service) (api.Authenticator, api.Authorizer) {
			roles := holds{asked: asked, byCaller: map[string][]string{
				alice: {"stations.manage", "stations.read", "pipelines.read", "pipelines.create", "pipelines.admin", "pipelines.purge", "pipelines.run",
					"secrets.grant", "git.read", "git.create", "vault.read", "vault.admin"},
				developer: {"pipelines.read", "pipelines.create", "pipelines.run", "vault.read"},
				viewer:    {"pipelines.read"},
			}}
			return peopleAndStations{ids}, stationsOrRoles{ids: ids, roles: roles}
		},
		composed: func(p *parts) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.queues = append(w.queues, p.stations.queue)
			w.waiting = append(w.waiting, p.stations.waiters)
		},
	}
	return flightsWorld{stationWorld: w, r: startOn(t, s, wire), asked: asked}
}

// proofCase says what one run of the proof does differently.
type proofCase struct {
	grant      bool     // a grant to the pipeline is made
	grantKey   string   // the key it grants (db when empty)
	revoke     bool     // and taken away before the Flight starts
	ref        string   // the ref the Flight starts at
	secretRefs []string // the refs the pipeline's secrets may also be used on
	ceiling    string   // the ceiling file of the Station
}

const allowEnvCeiling = `{"rules":[{"stores":["local"],"keys":["db"],"uses":["env"]}]}`

// proofRun is what one run left behind.
type proofRun struct {
	flight   string   // the status of the Flight
	steps    string   // the answer of the steps route
	log      string   // every log of the Station
	given    []string // the environments of the steps the executor ran
	ran      int      // how many steps the executor ran
	entries  func(topic string) []string
	database func(needle string) []string // the tables, and the columns, of the server's database that hold the needle
	f        flightsWorld
}

// runProof runs the whole path for the case and waits for the Flight to end.
func runProof(t *testing.T, c proofCase) proofRun {
	t.Helper()
	f := startVaultProof(t)
	pool, code := f.pool(f.r, "acme", "builders", 1)
	st := joinProgram(t, f.stationWorld, f.r, "acme", code)

	status, text, _ := f.r.call("POST", "/v1/organizations/acme/git/repositories", alice, `{"name":"payments"}`, "Idempotency-Key", "make-repo-1")
	var repo struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(text), &repo); status != 201 || err != nil {
		t.Fatalf("host the repository: %d %s %v", status, text, err)
	}
	body := fmt.Sprintf(`{"name":"payments","repository_url":%q,"repository_id":%q,"pool_id":%q}`, proofAddress, repo.ID, pool)
	var made struct {
		ID string `json:"id"`
	}
	status, text, _ = f.r.call("POST", pipelinesPath, alice, body, "Idempotency-Key", "make-payments-key")
	if err := json.Unmarshal([]byte(text), &made); status != 201 || err != nil {
		t.Fatalf("make the pipeline: %d %s %v", status, text, err)
	}
	if len(c.secretRefs) > 0 {
		refs, _ := json.Marshal(map[string][]string{"refs": c.secretRefs})
		if status, text, _ = f.r.call("PUT", pipelinesPath+"/payments/secret-refs", alice, string(refs)); status != 200 {
			t.Fatalf("name the refs: %d %s", status, text)
		}
	}
	if c.grant {
		grant := fmt.Sprintf(`{"store":"local","key":%q,"use":"secret","target":{"kind":"pipeline","id":%q}}`, cmpOr(c.grantKey, "db"), made.ID)
		var g struct {
			ID string `json:"id"`
		}
		status, text, _ = f.r.call("POST", "/v1/organizations/acme/secret-grants", alice, grant, "Idempotency-Key", "grant-proof-1")
		if err := json.Unmarshal([]byte(text), &g); status != 201 || err != nil {
			t.Fatalf("grant the secret: %d %s %v", status, text, err)
		}
		if c.revoke {
			if status, text, _ = f.r.call("DELETE", "/v1/organizations/acme/secret-grants/"+g.ID, alice, ""); status != 204 {
				t.Fatalf("revoke the grant: %d %s", status, text)
			}
		}
	}

	dir := t.TempDir()
	gitProgram := testlib.NeedTool(t, "git")
	gc, err := git.New(t.Context(), git.Config{Runner: proofRunner{path: proofOrigin(t)}, Program: gitProgram, Scratch: filepath.Join(dir, "git"), AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(dir, "logs")
	if err = os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	stores, ceiling := filepath.Join(dir, "stores.json"), filepath.Join(dir, "ceiling.json")
	for path, content := range map[string]string{
		stores:  `{"stores":[{"name":"local","kind":"inline","values":{"db":"` + proofSecret + `"}}]}`,
		ceiling: cmpOr(c.ceiling, allowEnvCeiling),
	} {
		if err = os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	readers, err := secrets.LoadStores(stores, secrets.StoreOptions{Clock: f.clk})
	if err != nil {
		t.Fatal(err)
	}
	limits, err := secrets.LoadCeiling(ceiling)
	if err != nil {
		t.Fatal(err)
	}
	ex := &proofExec{}
	a, err := agent.New(agent.Config{Server: &programServer{Client: st.cl}, Client: st.cl, Secrets: secrets.NewLayer(readers, limits), Clock: f.clk, Slots: 1,
		Grace: 5 * time.Second, Log: slog.New(slog.NewTextHandler(testLog{t}, nil))})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.plan", &flight.PlanHandler{Git: gc})
	a.Register("pipelines.step", flight.NewStepHandler(ex, gc, nil, filepath.Join(dir, "work"), logs))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	startBody := `{}`
	if c.ref != "" {
		startBody = fmt.Sprintf(`{"ref":%q}`, c.ref)
	}
	status, text = f.start(developer, "start-proof-1", startBody)
	if status != 201 {
		t.Fatalf("start: %d %s", status, text)
	}
	id := f.decode(text).ID
	out := proofRun{f: f}
	for range 80 {
		_, body, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+id, viewer, "")
		flat := strings.ReplaceAll(body, " ", "")
		if strings.Contains(flat, `"status":"succeeded"`) || strings.Contains(flat, `"status":"failed"`) {
			out.flight = "succeeded"
			if strings.Contains(flat, `"status":"failed"`) {
				out.flight = "failed"
			}
			break
		}
		if err = wait.For(t.Context(), "the Flight to end", 250*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if out.flight == "" {
		t.Fatal("the Flight did not end")
	}
	_, out.steps, _ = f.r.call("GET", "/v1/organizations/acme/flights/"+id+"/steps", viewer, "")
	files, _ := filepath.Glob(filepath.Join(logs, "*.log"))
	for _, name := range files {
		raw, rerr := os.ReadFile(name)
		if rerr != nil {
			t.Fatal(rerr)
		}
		out.log += string(raw)
	}
	ex.mu.Lock()
	out.ran = len(ex.steps)
	for _, s := range ex.steps {
		out.given = append(out.given, strings.Join(s.Env, "\n"))
	}
	ex.mu.Unlock()
	out.entries, out.database = databaseOf(t, f.setup.url)
	return out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// databaseOf gives two reads of the server's database as the administrator, who is not held back by the wall: the facts of the entries of
// a topic, and every column of every table that holds a needle, as text.
func databaseOf(t *testing.T, appURL string) (entries func(string) []string, search func(string) []string) {
	t.Helper()
	u, err := url.Parse(appURL)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := url.Parse(testlib.NeedPostgres(t))
	if err != nil {
		t.Fatal(err)
	}
	admin.Path = u.Path
	conn, err := pgx.Connect(t.Context(), admin.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.WithoutCancel(t.Context())) })
	entries = func(topic string) []string {
		rows, qerr := conn.Query(t.Context(), `SELECT facts::text FROM kernel.record_entries WHERE topic = $1 ORDER BY happened_at, id`, topic)
		if qerr != nil {
			t.Fatal(qerr)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	search = func(needle string) []string {
		rows, qerr := conn.Query(t.Context(), `SELECT table_schema || '.' || table_name FROM information_schema.tables
			WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema') ORDER BY 1`)
		if qerr != nil {
			t.Fatal(qerr)
		}
		var tables []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			tables = append(tables, s)
		}
		rows.Close()
		var hits []string
		for _, tbl := range tables {
			schema, name, _ := strings.Cut(tbl, ".")
			var n int
			q := `SELECT count(*) FROM ` + pgx.Identifier{schema, name}.Sanitize() + ` x WHERE x::text LIKE $1`
			if err := conn.QueryRow(t.Context(), q, "%"+needle+"%").Scan(&n); err != nil {
				t.Fatalf("search %s: %v", tbl, err)
			}
			if n > 0 {
				hits = append(hits, tbl)
			}
		}
		return hits
	}
	return entries, search
}

// A secret the server hands out and the Station's ceiling allows reaches the step, and only there: the log shows the mask, the Flight
// succeeds, and no table of the server's database holds the value. The search is shown to see: a name the server does hold is found.
func TestAGrantedSecretReachesTheStepAndNothingOfTheServerHoldsIt(t *testing.T) {
	r := runProof(t, proofCase{grant: true, ref: "main"})
	if r.flight != "succeeded" || r.ran != 1 || len(r.given) != 1 {
		t.Fatalf("the Flight %s, the executor ran %d steps; steps %s; log %q", r.flight, r.ran, r.steps, r.log)
	}
	if !strings.Contains(r.given[0], "DB_PASSWORD="+proofSecret) {
		t.Errorf("the step was not given the value: %q", r.given[0])
	}
	if strings.Contains(r.log, proofSecret) || !strings.Contains(r.log, "the password is ***") {
		t.Errorf("the log is not masked: %q", r.log)
	}
	if strings.Contains(r.steps, proofSecret) {
		t.Errorf("the value is in the steps the server shows: %s", r.steps)
	}
	if hits := r.database("payments"); len(hits) == 0 {
		t.Error("the search of the database finds nothing it surely holds, so it would find nothing of the value")
	}
	if hits := r.database(proofSecret); len(hits) != 0 {
		t.Errorf("the value is in the server's database: %v", hits)
	}
	if got := r.entries("pipelines.secret_granted"); len(got) != 1 || strings.Contains(got[0], proofSecret) {
		t.Errorf("the grant is not on the trail once, without the value: %v", got)
	}
	if got := r.entries("pipelines.secret_withheld"); len(got) != 0 {
		t.Errorf("the trail says a secret was withheld from a step that was given it: %v", got)
	}
}

// A step that is not handed the secret does not have it, and the server says why: no grant, a grant that was taken away, and a ref
// that is not the repository's default branch, which a grant does not lift.
func TestAStepThatIsNotHandedTheSecretDoesNotHaveIt(t *testing.T) {
	for name, tc := range map[string]struct {
		c      proofCase
		reason string
		grants int
	}{
		"no grant":                             {proofCase{ref: "main"}, "no_grant", 0},
		"a grant that was revoked":             {proofCase{grant: true, revoke: true, ref: "main"}, "no_grant", 1},
		"a grant of another key":               {proofCase{grant: true, grantKey: "other", ref: "main"}, "no_grant", 1},
		"a ref that is not the default branch": {proofCase{grant: true, ref: "feature"}, "ref_not_allowed", 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := runProof(t, tc.c)
			if r.flight != "succeeded" || r.ran != 1 {
				t.Fatalf("the Flight %s, the executor ran %d steps; steps %s; log %q", r.flight, r.ran, r.steps, r.log)
			}
			if strings.Contains(r.given[0], "DB_PASSWORD") || strings.Contains(r.given[0], proofSecret) {
				t.Errorf("the step was given the secret: %q", r.given[0])
			}
			if !strings.Contains(r.log, "no password was given") || strings.Contains(r.log, proofSecret) {
				t.Errorf("the log is %q", r.log)
			}
			if !strings.Contains(r.log, "secrets withheld by the server ("+tc.reason+")") {
				t.Errorf("the log does not say why: %q", r.log)
			}
			got := r.entries("pipelines.secret_withheld")
			if len(got) != 1 || !strings.Contains(got[0], tc.reason) || strings.Contains(got[0], proofSecret) {
				t.Errorf("the trail of what was withheld: %v", got)
			}
			if n := len(r.entries("pipelines.secret_granted")); n != tc.grants {
				t.Errorf("%d grants on the trail, want %d", n, tc.grants)
			}
			if tc.c.revoke && len(r.entries("pipelines.secret_revoked")) != 1 {
				t.Error("the revoke is not on the trail")
			}
			if hits := r.database(proofSecret); len(hits) != 0 {
				t.Errorf("the value is in the server's database: %v", hits)
			}
		})
	}
}

// The refs a pipeline's secrets may be used on can be widened by an administrator (with a passkey), and then the same grant reaches a
// step at the other branch.
func TestNamingARefLetsAGrantReachThatBranch(t *testing.T) {
	r := runProof(t, proofCase{grant: true, ref: "feature", secretRefs: []string{"refs/heads/feature"}})
	if r.flight != "succeeded" || r.ran != 1 || !strings.Contains(r.given[0], "DB_PASSWORD="+proofSecret) {
		t.Fatalf("the Flight %s, ran %d, given %q; steps %s", r.flight, r.ran, r.given, r.steps)
	}
	if strings.Contains(r.log, proofSecret) {
		t.Errorf("the log is not masked: %q", r.log)
	}
}

// A ceiling that does not allow the key refuses the read on the Station, though the server handed the secret out: the step is never run,
// it fails as secret_unavailable, and nothing says whether the secret exists.
func TestACeilingThatDoesNotAllowTheKeyStopsTheStepOnTheStation(t *testing.T) {
	r := runProof(t, proofCase{grant: true, ref: "main", ceiling: `{"rules":[{"stores":["local"],"keys":["other"],"uses":["env"]}]}`})
	if r.flight != "failed" || r.ran != 0 {
		t.Fatalf("the Flight %s, the executor ran %d steps; steps %s", r.flight, r.ran, r.steps)
	}
	if !strings.Contains(r.steps, "secret_unavailable") {
		t.Errorf("the step does not fail as secret_unavailable: %s", r.steps)
	}
	if strings.Contains(r.steps, proofSecret) || strings.Contains(r.log, proofSecret) {
		t.Error("the value was shown")
	}
	if hits := r.database(proofSecret); len(hits) != 0 {
		t.Errorf("the value is in the server's database: %v", hits)
	}
}
