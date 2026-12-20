//go:build runtime

package main

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	stepcontainer "github.com/jk-magic-creations/launchway-kernel/station/container"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// The tests here run a pipeline on a real server with a real Station and a real container runtime, and are built with the tag runtime
// (see station/container/runtime_test.go for how to start the runtime). They fail when no runtime answers.

// testLog writes what the Station logs to the test's log.
type testLog struct{ t *testing.T }

func (l testLog) Write(p []byte) (int, error) {
	l.t.Helper()
	l.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// pipelineAddress is the address the pipeline of these tests names; the Station's Git runner reads it from a local repository, since the
// test has no host of that name.
const pipelineAddress = "https://git.example.com/acme/payments.git"

// localOrigin is a git.Runner that runs the real git program with the pipeline's address read from a local repository.
type localOrigin struct{ path string }

func (l localOrigin) Run(ctx context.Context, c git.Command) error {
	args := make([]string, len(c.Args))
	for i, a := range c.Args {
		args[i] = strings.ReplaceAll(a, pipelineAddress, l.path)
	}
	res, err := proc.Stream(ctx, proc.StreamCommand{Program: c.Program, Args: args, Env: c.Env, Dir: c.Dir, Stdout: c.Stdout, Timeout: c.Timeout, MaxTimeout: c.Timeout})
	if c.Stderr != nil {
		_, _ = c.Stderr.Write(res.Stderr)
	}
	return err
}

// makeOrigin makes a repository with the pipeline in it and returns its path.
func makeOrigin(t *testing.T, program, definition string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "origin")
	if err := os.MkdirAll(filepath.Join(dir, ".launchway"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{".launchway/pipeline.yaml": definition, "hello.txt": "hello from the commit\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "pipeline"}} {
		cmd := exec.CommandContext(t.Context(), program, append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	return dir
}

const flightDefinition = `defaults: {image: 'docker.io/library/alpine:3.25'}
steps:
  one:
    run: 'echo "one start $(date +%s)"; cat hello.txt; sleep 3; echo "one end $(date +%s)"'
  two:
    run: 'echo "two start $(date +%s)"; sleep 3; echo "two end $(date +%s)"'
  three:
    needs: [one, two]
    run: 'echo "three start $(date +%s)"; echo "token=$DB_PASSWORD"'
    secrets:
      DB_PASSWORD: { store: local, key: db }
`

const flightSecret = "test-only-not-a-secret-value"

// stampsOf finds "<name> start N" and "<name> end N" in the logs of the steps and returns the two numbers of each step.
func stampsOf(t *testing.T, logs string) (map[string][2]int, string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(logs, "*.log"))
	if err != nil || len(files) != 3 {
		t.Fatalf("the logs are %v, %v; want three", files, err)
	}
	all := ""
	out := map[string][2]int{}
	pattern := regexp.MustCompile(`(one|two|three) (start|end) (\d+)`)
	for _, f := range files {
		raw, rerr := os.ReadFile(f)
		if rerr != nil {
			t.Fatal(rerr)
		}
		all += string(raw)
		for _, m := range pattern.FindAllStringSubmatch(string(raw), -1) {
			n, _ := strconv.Atoi(m[3])
			v := out[m[1]]
			if m[2] == "start" {
				v[0] = n
			} else {
				v[1] = n
			}
			out[m[1]] = v
		}
	}
	return out, all
}

// A Flight of three steps runs on the real server with a real Station: the plan is read from the commit, two steps run at once in
// containers, the third starts when both have ended, its secret is read on the Station and masked in the log, and the server records the
// Flight as succeeded with each step's exit status and image digest.
func TestAStationRunsAPipelineOfThreeStepsParallelThenSerialOnTheRealServer(t *testing.T) {
	f := startFlights(t)
	pool, code := f.pool(f.r, "acme", "builders", 1)
	st := joinProgram(t, f.stationWorld, f.r, "acme", code)
	f.makePipeline(pool)

	gitProgram, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	origin := makeOrigin(t, gitProgram, flightDefinition)
	dir := t.TempDir()
	gc, err := git.New(t.Context(), git.Config{Runner: localOrigin{path: origin}, Program: gitProgram, Scratch: filepath.Join(dir, "git"), AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	rt, sock := realRuntime(t)
	ex, err := stepcontainer.New(stepcontainer.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(dir, "logs")
	if err = os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	stores, ceiling := filepath.Join(dir, "stores.json"), filepath.Join(dir, "ceiling.json")
	for path, text := range map[string]string{
		stores:  `{"stores":[{"name":"local","kind":"inline","values":{"db":"` + flightSecret + `"}}]}`,
		ceiling: `{"rules":[{"stores":["local"],"keys":["db"],"uses":["env"]}]}`,
	} {
		if err = os.WriteFile(path, []byte(text), 0o600); err != nil {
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
	layer := secrets.NewLayer(readers, limits)

	a, err := agent.New(agent.Config{Server: &programServer{Client: st.cl}, Client: st.cl, Secrets: layer, Clock: f.clk, Slots: 2, Grace: 5 * time.Second, Log: slog.New(slog.NewTextHandler(testLog{t}, nil))})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.plan", &flight.PlanHandler{Git: gc})
	a.Register("pipelines.step", flight.NewStepHandler(ex, gc, nil, filepath.Join(dir, "work"), logs))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()

	status, text := f.start(developer, "start-e2e-1", ``)
	if status != 201 {
		t.Fatalf("start: %d %s", status, text)
	}
	id := f.decode(text).ID
	defer func() {
		if t.Failed() {
			_, now, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+id, viewer, "")
			_, parts, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+id+"/steps", viewer, "")
			t.Logf("the Flight: %s\nthe steps: %s", now, parts)
		}
	}()
	// The server limits how fast a caller reads, by a clock that stands still here, so the Flight is read when the work has ended and a
	// few times at a real pace after it.
	eventually(t, "the last step to write its log", func() bool {
		files, _ := filepath.Glob(filepath.Join(logs, "*.log"))
		for _, name := range files {
			if raw, rerr := os.ReadFile(name); rerr == nil && strings.Contains(string(raw), "token=") {
				return true
			}
		}
		return false
	})
	for range 20 {
		_, body, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+id, viewer, "")
		if strings.Contains(body, `"status":"succeeded"`) || strings.Contains(body, `"status":"failed"`) {
			break
		}
		if err = wait.For(t.Context(), "the Flight to be recorded", 250*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	_, body, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+id, viewer, "")
	if !strings.Contains(strings.ReplaceAll(body, " ", ""), `"status":"succeeded"`) {
		t.Fatalf("the Flight: %s", body)
	}
	_, steps, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+id+"/steps", viewer, "")
	flat := strings.ReplaceAll(steps, " ", "")
	if strings.Count(flat, `"status":"succeeded"`) != 3 || strings.Count(flat, "sha256:") < 3 {
		t.Errorf("the steps: %s", steps)
	}
	cancel()
	if err = <-done; err != nil {
		t.Fatalf("the program ended with %v", err)
	}

	stamps, all := stampsOf(t, logs)
	one, two, three := stamps["one"], stamps["two"], stamps["three"]
	if !(one[0] < two[1] && two[0] < one[1]) {
		t.Errorf("steps one %v and two %v did not run at once", one, two)
	}
	if three[0] < one[1] || three[0] < two[1] {
		t.Errorf("step three %v started before one %v and two %v ended", three, one, two)
	}
	if !strings.Contains(all, "hello from the commit") {
		t.Errorf("a step did not see the checkout: %q", all)
	}
	if strings.Contains(all, flightSecret) || !strings.Contains(all, "token=") {
		t.Errorf("the secret reached a log, or the step did not run: %q", all)
	}
	f.r.stop()
	<-f.r.done
}
