//go:build runtime

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	stepcontainer "github.com/jk-magic-creations/launchway-kernel/station/container"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// The proof of the hand-out of a secret, joined end to end: a real server with its Git module, a pipeline linked to a hosted repository
// that holds the pipeline's file, a grant made in the Owner's browser with a fresh passkey, a Flight, and a real Station (agent, plan and
// step handlers, Git client, store layer and ceiling) that clones over HTTPS with the credential of the item it holds. Its only fake is the
// executor, which records what the step was given and prints it. What is proved: the step is given the value only when the server hands it
// out and the Station's ceiling allows it, the log the server keeps shows the mask and not the value, and the value is in no table of the
// server's database.

// proofSecret is the planted value. It has the shape of no credential a pipeline file refuses; it is only ever in the Station's store.
const proofSecret = "planted-proof-value-7f3c91ab-d2e4"

const proofDef = "defaults: {image: 'docker.io/library/alpine:3.25'}\nsteps:\n  deploy:\n    run: 'echo deploying'\n    secrets:\n      DB_PASSWORD: {store: local, key: db}\n"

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
func (*proofExec) EndLeft(context.Context, string) error          { return nil }

// startVaultProof is startFlights with the Git module on and the permissions to read and write the entries of the vault and to grant a
// secret. Its Git server runs no Git, so nothing is pushed to it: what reads a repository uses a cloneWorld.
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
		hooksOf: func(ids *access.Service) (api.Authenticator, api.UnitAuthorizer) {
			roles := holds{asked: asked, byCaller: map[string][]string{
				alice: {"stations.manage", "stations.read", "pipelines.read", "pipelines.create", "pipelines.admin", "pipelines.credentials", "pipelines.purge", "pipelines.run",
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
	log      string   // the log of the step, as the server gives it; empty when there is none
	given    []string // the environments of the steps the executor ran
	ran      int      // how many steps the executor ran
	entries  func(topic string) []string
	database func(needle string) []string // the tables, and the columns, of the server's database that hold the needle
}

// runProof runs the whole path for the case and waits for the Flight to end.
func runProof(t *testing.T, c proofCase) proofRun {
	t.Helper()
	w := newCloneWorld(t)
	repo := w.hosted(t, "payments", proofDef)
	clone := t.TempDir()
	w.must(t, clone, w.owner.Text, "clone", "-q", w.url("acme", "payments"), ".")
	w.must(t, clone, w.owner.Text, "push", "-q", w.url("acme", "payments"), "HEAD:refs/heads/feature")
	cl, _ := w.station(t, "")
	made := w.register(t, repo)
	if len(c.secretRefs) > 0 {
		w.secretRefs(t, "payments", c.secretRefs...)
	}
	if c.grant {
		w.grantProof(t, made, cmpOr(c.grantKey, "db"), c.revoke)
	}
	w.secrets = proofStore(t, cmpOr(c.ceiling, allowEnvCeiling))
	ex := &proofExec{}
	logs, stationLog := w.runStationWith(t, cl, &stationGit{}, ex)

	status, started := w.callAs(t, w.owner.Text, "POST", paymentsFlights, fmt.Sprintf(`{"ref":%q}`, c.ref), "start-proof-1")
	if status != 201 {
		t.Fatalf("start: %d %v", status, started)
	}
	id := textOf(t, started, "id")
	out := proofRun{flight: fmt.Sprint(w.ended(t, w.viewer.Text, id)["status"])}
	status, steps := w.callAs(t, w.viewer.Text, "GET", flightsOfAcme+id+"/steps", "", "")
	raw, err := json.Marshal(steps)
	if status != 200 || err != nil {
		t.Fatalf("the steps: %d %v %v", status, steps, err)
	}
	out.steps, out.log = string(raw), w.stepLog(t, id, "deploy")
	// The Station removes the file of a log the server took, and what it sent of it is what the server holds: the same bytes, by their digest.
	if strings.Contains(out.log, proofSecret) || strings.Contains(stationLog.String(), proofSecret) || treeHolds(t, logs, proofSecret) {
		t.Error("the value is in what the Station sent or keeps of the step, or in its own log")
	}
	ex.mu.Lock()
	out.ran = len(ex.steps)
	for _, s := range ex.steps {
		out.given = append(out.given, strings.Join(s.Env, "\n"))
	}
	ex.mu.Unlock()
	out.entries, out.database = databaseOf(t, w.dbURL, map[string]tenancy.Scope{"acme": w.acme, "beta": w.beta})
	return out
}

// A granted secret reaches the container of a real step, which prints it, and the log the server keeps shows the mask in its place.
func TestRealContainerIsGivenAGrantedSecret(t *testing.T) {
	w := newCloneWorld(t)
	repo := w.hosted(t, "payments", strings.ReplaceAll(proofDef, "echo deploying", `echo "token=$DB_PASSWORD."`))
	cl, _ := w.station(t, "")
	w.grantProof(t, w.register(t, repo), "db", false)
	w.secrets = proofStore(t, allowEnvCeiling)
	rt, sock := realRuntime(t)
	containers, err := stepcontainer.New(stepcontainer.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	ex := &heardExecutor{Executor: containers}
	_, stationLog := w.runStationWith(t, cl, &stationGit{}, ex)
	id := w.start(t)
	if status := w.ended(t, w.owner.Text, id)["status"]; status != "succeeded" {
		t.Errorf("the Flight is %v", status)
	}
	if !ex.hears("token=" + proofSecret + ".") {
		t.Errorf("the container was not given the secret: it wrote %q", ex.heard())
	}
	log := w.stepLog(t, id, "deploy")
	if strings.Contains(log, proofSecret) || strings.Contains(stationLog.String(), proofSecret) || !strings.Contains(log, "token=") || strings.Contains(log, "token=.") {
		t.Errorf("the log does not show the mask in place of the secret: %q", log)
	}
}

// grantProof grants the key of the Station's store to the pipeline in the Owner's browser, and takes the grant away again when asked.
func (w *cloneWorld) grantProof(t *testing.T, pipeline map[string]any, key string, revoke bool) {
	t.Helper()
	w.session.stepUp(t, w.r)
	const at = "/v1/organizations/acme/secret-grants"
	status, body := w.r.browse(w.session.cookies, "POST", at, map[string]any{"store": "local", "key": key, "use": "secret", "target": map[string]any{"kind": "pipeline", "id": pipeline["id"]},
		"repository_url": pipeline["repository_url"], "definition_path": pipeline["definition_path"]}, "Idempotency-Key", "grant-proof-1")
	var g struct {
		ID string `json:"id"`
	}
	decodeInto(t, body, &g)
	if status != 201 {
		t.Fatalf("grant the secret: %d %s", status, body)
	}
	if revoke {
		if status, body = w.r.browse(w.session.cookies, "DELETE", at+"/"+g.ID, nil); status != 204 {
			t.Fatalf("revoke the grant: %d %s", status, body)
		}
	}
}

// proofStore is the Station's store with the planted value, behind the ceiling given.
func proofStore(t *testing.T, ceiling string) *secrets.Layer {
	t.Helper()
	dir := t.TempDir()
	stores, limits := filepath.Join(dir, "stores.json"), filepath.Join(dir, "ceiling.json")
	for path, content := range map[string]string{
		stores: `{"stores":[{"name":"local","kind":"inline","values":{"db":"` + proofSecret + `"}}]}`,
		limits: ceiling,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	readers, err := secrets.LoadStores(stores, secrets.StoreOptions{Clock: gitDoorClock{}})
	if err != nil {
		t.Fatal(err)
	}
	allowed, err := secrets.LoadCeiling(limits)
	if err != nil {
		t.Fatal(err)
	}
	return secrets.NewLayer(readers, allowed)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// databaseOf gives two reads of the server's database as its owner, bound to each Organization in turn: the facts of the entries of a
// topic, and the tables that hold a needle in any column of any row.
func databaseOf(t *testing.T, appURL string, scopes map[string]tenancy.Scope) (entries func(string) []string, search func(string) []string) {
	t.Helper()
	var orgs []uuid.UUID
	for _, scope := range scopes {
		orgs = append(orgs, scope.Organization().ID())
	}
	entries = func(topic string) []string { return ledgerfix.FactsOf(t, appURL, orgs, topic) }
	search = func(needle string) []string { return ledgerfix.TablesHolding(t, appURL, orgs, needle) }
	return entries, search
}

// A secret the server hands out and the Station's ceiling allows reaches the step, and only there: the log shows the mask, the Flight
// succeeds, and no table of the server's database holds the value. The search is shown to see: a name the server does hold is found.
func TestRealVaultAGrantedSecretReachesTheStepAndNothingOfTheServerHoldsIt(t *testing.T) {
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
func TestRealVaultAStepThatIsNotHandedTheSecretDoesNotHaveIt(t *testing.T) {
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
func TestRealVaultNamingARefLetsAGrantReachThatBranch(t *testing.T) {
	r := runProof(t, proofCase{grant: true, ref: "feature", secretRefs: []string{"refs/heads/feature"}})
	if r.flight != "succeeded" || r.ran != 1 || !strings.Contains(r.given[0], "DB_PASSWORD="+proofSecret) {
		t.Fatalf("the Flight %s, ran %d, given %q; steps %s", r.flight, r.ran, r.given, r.steps)
	}
	if strings.Contains(r.log, proofSecret) || !strings.Contains(r.log, "the password is ***") {
		t.Errorf("the log is not masked: %q", r.log)
	}
}

// A ceiling that does not allow the key refuses the read on the Station, though the server handed the secret out: the step is never run,
// it fails as secret_unavailable, and nothing says whether the secret exists.
func TestRealVaultACeilingThatDoesNotAllowTheKeyStopsTheStepOnTheStation(t *testing.T) {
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
