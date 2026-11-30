package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/runner"
)

// The wall, stage S5: a runner enrolled in one Organization is known to that Organization only, and leases that
// Organization's work only. Two Organizations enrol a runner each; a third has none; the default Organization has a
// step waiting and a runner of its own.

// runnerHTTP is a client that reaches the test server whatever name it is asked for, as a runner does through DNS: the
// name in the address is the Host the server routes by and the assertion is made for.
func (e *wallEnv) runnerHTTP(_ string) *http.Client {
	addr := strings.TrimPrefix(e.srv.URL, "http://")
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, n, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, addr)
	}}}
}

func (e *wallEnv) runnerURL(host string) string { return "http://" + host + "." + wallDomain }

func (e *wallEnv) joinTokenOf(t *testing.T, base string) (id, secret string) {
	t.Helper()
	var out struct {
		Token     string `json:"token"`
		JoinToken struct {
			ID string `json:"id"`
		} `json:"join_token"`
	}
	if err := json.Unmarshal([]byte(e.mustAs(t, base, "POST", "/api/v1/runner-join-tokens", `{"pool":"default","max_uses":5}`)), &out); err != nil || out.Token == "" {
		t.Fatalf("a join token in %s: %v", base, err)
	}
	return out.JoinToken.ID, out.Token
}

func TestARunnerOfOneOrganizationNeverLeasesAnothersWork(t *testing.T) {
	e := newWallEnv(t)
	dir := t.TempDir()
	// The default Organization has a step waiting.
	p, err := pipeline.Parse([]byte("pipeline: p\nsteps:\n  a: {image: none, run: echo hi}\n"))
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(dir, "work")
	_ = os.MkdirAll(work, 0o755)
	run, err := e.eng.CreateRun(e.eng.LiveScope(), engine.NewRun{Project: "web", Pipeline: p, Trigger: engine.Trigger{Event: "manual"}, Source: engine.Source{Kind: "dir", Path: work}})
	if err != nil {
		t.Fatal(err)
	}

	// Each Organization makes a join token and a runner enrols with it, at its own address.
	tokens, clients := map[string]string{}, map[string]*runner.Client{}
	for _, base := range []string{"acme", "bravo"} {
		_, secret := e.joinTokenOf(t, base)
		tokens[base] = secret
		hc := e.runnerHTTP(base)
		id, err := runner.Join(t.Context(), hc, e.runnerURL(base), secret, filepath.Join(dir, base), base, runner.JoinFacts{Name: base, OS: "linux", Arch: "amd64", Version: "t", Executor: "host"})
		if err != nil {
			t.Fatalf("enrolling in %s: %v", base, err)
		}
		c := runner.NewClient(e.runnerURL(base), "")
		c.HTTP = hc
		c.Auth = &runner.IdentityAuth{ID: id, HTTP: hc, Log: quiet()}
		clients[base] = c
	}
	rows := func(base string) int {
		var n int
		if err := e.eng.Database().QueryRow(t.Context(), `SELECT count(*) FROM runner_identities WHERE base_id = ?`, string(e.scope[base].ID())).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if rows("acme") != 1 || rows("bravo") != 1 || rows("empty") != 0 {
		t.Fatalf("identities per Organization: acme %d bravo %d empty %d", rows("acme"), rows("bravo"), rows("empty"))
	}

	// Neither enrolled runner is given the default Organization's step, however long it waits.
	for base, c := range clients {
		job, err := c.Lease(t.Context(), engine.RunnerInfo{ID: "whatever", Name: base}, time.Second)
		if err != nil || job != nil {
			t.Errorf("the runner of %s was given work: %+v %v", base, job, err)
		}
	}
	// The step is still waiting, and the default Organization's own runner takes it.
	shared := runner.NewClient("http://live.test", "r")
	// The default Organization has an address of its own, outside the wildcard domain.
	if _, err := e.eng.StoreEnv().DB.Exec(`UPDATE bases SET host = ? WHERE id = ?`, "live.test", string(e.eng.LiveScope().ID())); err != nil {
		t.Fatal(err)
	}
	shared.HTTP = e.runnerHTTP("")
	job, err := shared.Lease(t.Context(), engine.RunnerInfo{ID: "default-runner", Name: "default-runner"}, 5*time.Second)
	if err != nil || job == nil || job.RunID != run.ID {
		t.Fatalf("the default Organization's runner: %+v %v; want a step of %s", job, err, run.ID)
	}

	// The token of A's runner is nothing at B's address, at the default address, or forged: one answer.
	tokenOf := func(base string) string {
		g, err := e.eng.RunnerAuthorityOf(e.scope[base]).RunnerIdentities()
		if err != nil || len(g) != 1 {
			t.Fatalf("the identities of %s: %v %v", base, g, err)
		}
		return g[0].ID
	}
	idA, idB := tokenOf("acme"), tokenOf("bravo")
	if idA == idB {
		t.Fatal("two Organizations' runners share an id")
	}
	if _, err := e.eng.RunnerAuthorityOf(e.scope["bravo"]).RunnerIdentity(idA); err == nil {
		t.Error("B read A's runner identity")
	}
	// A join token of A at B's address is as unknown as one that never was.
	var answers []string
	for _, host := range []string{"bravo", "empty"} {
		_, err := runner.Join(t.Context(), e.runnerHTTP(host), e.runnerURL(host), tokens["acme"], filepath.Join(dir, "x"+host), host, runner.JoinFacts{Name: "x", OS: "linux", Arch: "amd64", Version: "t", Executor: "host"})
		if err == nil {
			t.Errorf("A's join token enrolled a runner at %s", host)
			continue
		}
		answers = append(answers, err.Error())
	}
	_, forged := runner.Join(t.Context(), e.runnerHTTP("bravo"), e.runnerURL("bravo"), "lwj_"+strings.Repeat("e", 40), filepath.Join(dir, "xf"), "f", runner.JoinFacts{Name: "x", OS: "linux", Arch: "amd64", Version: "t", Executor: "host"})
	for _, a := range answers {
		if forged == nil || a != forged.Error() {
			t.Errorf("a join token of another Organization answers %q, a forged one %q", a, forged)
		}
	}
	if rows("bravo") != 1 || rows("empty") != 0 {
		t.Errorf("a join token of A made a runner elsewhere: bravo %d empty %d", rows("bravo"), rows("empty"))
	}
	// A's runner, asking at B's address with its own identity, is refused (its key is not known there).
	crossHTTP := e.runnerHTTP("bravo")
	cross := runner.NewClient(e.runnerURL("bravo"), "")
	cross.HTTP = crossHTTP
	cross.Auth = &runner.IdentityAuth{ID: clients["acme"].Auth.ID, HTTP: crossHTTP, Log: quiet()}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if job, err := cross.Lease(ctx, engine.RunnerInfo{ID: "x"}, 0); err == nil && job != nil {
		t.Errorf("A's runner leased at B's address: %+v", job)
	} else if err == nil {
		t.Error("A's runner was accepted at B's address")
	}
	// The shared runner token is the installation's: it is no credential at another Organization's address.
	sharedAt := runner.NewClient(e.runnerURL("acme"), "r")
	sharedAt.HTTP = e.runnerHTTP("acme")
	if job, err := sharedAt.Lease(ctx, engine.RunnerInfo{ID: "x"}, 0); err == nil {
		t.Errorf("the shared runner token was accepted at A's address: %+v", job)
	}
	// The join tokens of A are not listed to B and cannot be revoked by it.
	var listB []struct{ ID string }
	_ = json.Unmarshal([]byte(e.mustAs(t, "bravo", "GET", "/api/v1/runner-join-tokens", "")), &listB)
	idTokA, _ := e.joinTokenOf(t, "acme")
	code, body := e.as(t, "bravo", "POST", "/api/v1/runner-join-tokens/"+idTokA+"/revoke", "")
	codeNone, bodyNone := e.as(t, "bravo", "POST", "/api/v1/runner-join-tokens/join_nothing/revoke", "")
	if code != codeNone || strings.ReplaceAll(body, idTokA, "ID") != strings.ReplaceAll(bodyNone, "join_nothing", "ID") || code == 200 {
		t.Errorf("revoking A's join token from B: %d %s; one that is nowhere: %d %s", code, body, codeNone, bodyNone)
	}
	for _, x := range listB {
		if x.ID == idTokA {
			t.Error("A's join token is listed to B")
		}
	}
	// B revoking A's runner, by id: also the answer of a runner that is nowhere.
	code, body = e.as(t, "bravo", "POST", "/api/v1/runners/"+idA+"/revoke", `{"reason":"x"}`)
	codeNone, bodyNone = e.as(t, "bravo", "POST", "/api/v1/runners/rnr_nowhere/revoke", `{"reason":"x"}`)
	if code != codeNone || strings.ReplaceAll(body, idA, "ID") != strings.ReplaceAll(bodyNone, "rnr_nowhere", "ID") || code == 200 {
		t.Errorf("revoking A's runner from B: %d %s; one that is nowhere: %d %s", code, body, codeNone, bodyNone)
	}
	if rev, err := e.eng.RunnerAuthorityOf(e.scope["acme"]).RunnerIdentity(idA); err != nil || rev.RevokedAt != 0 {
		t.Errorf("A's runner after B's attempt: %+v %v", rev, err)
	}
}
