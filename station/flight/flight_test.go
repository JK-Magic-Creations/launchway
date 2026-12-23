package flight

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

const (
	fakeValue  = "test-only-not-a-secret"
	goodDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	commitID   = "0123456789abcdef0123456789abcdef01234567"
)

// call is one request the handler made to a module route.
type callRecord struct {
	method, tail string
	body         string
}

// fakeModule answers the module's routes with fixed work and records every request.
type fakeModule struct {
	mu      sync.Mutex
	calls   []callRecord
	plan    string
	step    string
	share   string           // the answer to the list of a part
	failure map[string]error // the route part that fails, by its last segment
	// sequence is the answers of a route part, one for each request in turn (nil is an answer that works); after it the part works.
	sequence map[string][]error
	// files are the outputs of other steps the module keeps, by id, and partFails how many reads of one are not answered first.
	files     map[string][]byte
	partFails int
}

func (f *fakeModule) Module(_ context.Context, method, tail string, body []byte) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, callRecord{method, tail, string(body)})
	part := tail[strings.LastIndex(tail, "/")+1:]
	if err := f.failure[part]; err != nil {
		return nil, err
	}
	if seq := f.sequence[part]; len(seq) > 0 {
		f.sequence[part] = seq[1:]
		if seq[0] != nil {
			return nil, seq[0]
		}
	}
	switch part {
	case "plan":
		return []byte(f.plan), nil
	case "step":
		return []byte(f.step), nil
	case "split":
		return []byte(f.share), nil
	}
	return []byte(`{"replayed":false}`), nil
}

// ModulePart gives a part of the files the test keeps under the last segment of the path.
func (f *fakeModule) ModulePart(_ context.Context, tail string, fence, first, length int64) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, callRecord{http.MethodGet, tail, fmt.Sprintf("fence %d, %d from %d", fence, length, first)})
	if f.partFails > 0 {
		f.partFails--
		return nil, errors.New("the server did not answer")
	}
	data, ok := f.files[tail[strings.LastIndex(tail, "/")+1:]]
	if !ok {
		return nil, &client.Error{Status: http.StatusNotFound, Code: "not_found"}
	}
	return data[first:min(first+length, int64(len(data)))], nil
}

func (f *fakeModule) parts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, c.tail[strings.LastIndex(c.tail, "/")+1:])
	}
	return out
}

func (f *fakeModule) last(t *testing.T) callRecord {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatal("no call was made")
	}
	return f.calls[len(f.calls)-1]
}

func (f *fakeModule) allBodies() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	for _, c := range f.calls {
		b.WriteString(c.tail + " " + c.body + "\n")
	}
	return b.String()
}

func callerOfModule(m *fakeModule) CallerOf { return func(agent.Work) Caller { return m } }

// fakeGit answers FetchFileRef and Clone from fields, and records what it was asked.
type fakeGit struct {
	committed time.Time
	mu        sync.Mutex
	file      string
	ref       git.FileRef
	fetchEr   error
	cloneEr   error
	cloning   func(ctx context.Context) error // when set, what a clone does before it is made
	sources   []git.Source
	clones    []string
	co        []git.Checkout
}

func (g *fakeGit) FetchFileRef(_ context.Context, src git.Source, _ string, w io.Writer) (git.FileRef, error) {
	g.mu.Lock()
	g.sources = append(g.sources, src)
	g.mu.Unlock()
	if g.fetchEr != nil {
		return git.FileRef{}, g.fetchEr
	}
	if _, err := io.WriteString(w, g.file); err != nil {
		return git.FileRef{}, err
	}
	return g.ref, nil
}

func (g *fakeGit) Clone(ctx context.Context, src git.Source, dir string, co git.Checkout) (string, error) {
	g.mu.Lock()
	g.sources = append(g.sources, src)
	g.clones = append(g.clones, dir)
	g.co = append(g.co, co)
	if co.CommittedAt != nil {
		*co.CommittedAt = g.committed
	}
	g.mu.Unlock()
	if g.cloning != nil {
		if err := g.cloning(ctx); err != nil {
			return "", err
		}
	}
	if g.cloneEr != nil {
		return "", g.cloneEr
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return commitID, os.WriteFile(filepath.Join(dir, "README"), []byte("hello\n"), 0o600)
}

func work(t *testing.T, fence int64) agent.Work {
	t.Helper()
	return agent.Work{Item: uuid.New(), Subject: uuid.New(), Fence: fence}
}

const planJSON = `{"repository_url":"https://git.example.invalid/acme/payments.git","credential":{"store":"vault","key":"git/robot"},"ref":"main","definition_path":".launchway/pipeline.yml"}`

func TestAReadDefinitionIsReportedWithItsCommitAndTheKindOfItsRef(t *testing.T) {
	m := &fakeModule{plan: planJSON}
	g := &fakeGit{file: "steps:\n  a:\n    image: x\n    run: y\n", ref: git.FileRef{Commit: commitID, Kind: git.RefTag}}
	res, err := (&PlanHandler{Git: g, Caller: callerOfModule(m)}).Handle(t.Context(), work(t, 7))
	if err != nil || !res.Reported {
		t.Fatalf("%+v, %v", res, err)
	}
	if got := m.parts(); len(got) != 2 || got[0] != "plan" || got[1] != "plan-result" {
		t.Fatalf("the calls were %v", got)
	}
	var sent planResult
	if err = json.Unmarshal([]byte(m.last(t).body), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Fence != 7 || sent.Outcome != "succeeded" || sent.Code != "read" || sent.Commit != commitID || sent.RefKind != "tag" || sent.Definition != g.file {
		t.Fatalf("the report was %+v", sent)
	}
}

// The credential is a reference, sent to the repository's own address only, for the repository the work names.
func TestThePlanReadsWithTheCredentialAsAReferenceForItsOwnRepositoryOnly(t *testing.T) {
	m := &fakeModule{plan: planJSON}
	g := &fakeGit{ref: git.FileRef{Commit: commitID, Kind: git.RefBranch}}
	if _, err := (&PlanHandler{Git: g, Caller: callerOfModule(m)}).Handle(t.Context(), work(t, 1)); err != nil {
		t.Fatal(err)
	}
	a := g.sources[0].Auth
	if a.Credential != "vault:git/robot" || len(a.Hosts) != 1 || a.Hosts[0] != "git.example.invalid/acme/payments.git" || a.Repository != "acme/payments" {
		t.Fatalf("the auth was %+v", a)
	}
	if g.sources[0].URL != "https://git.example.invalid/acme/payments.git" || g.sources[0].Ref != "main" {
		t.Fatalf("the source was %+v", g.sources[0])
	}
}

func TestAFileThatCannotBeReadIsAResultWithItsCodeAndNoText(t *testing.T) {
	for want, cause := range map[string]error{
		"no_ref":             git.ErrNoRef,
		"no_file":            git.ErrNoFile,
		"file_too_large":     git.ErrTooLarge,
		"credential_refused": secrets.ErrNotAllowed,
		"git_failed":         errors.New("exit status 128: fatal: " + fakeValue),
	} {
		m := &fakeModule{plan: planJSON}
		g := &fakeGit{fetchEr: cause}
		res, err := (&PlanHandler{Git: g, Caller: callerOfModule(m)}).Handle(t.Context(), work(t, 1))
		if err != nil || !res.Reported {
			t.Fatalf("%s: %+v, %v", want, res, err)
		}
		var sent planResult
		if err = json.Unmarshal([]byte(m.last(t).body), &sent); err != nil {
			t.Fatal(err)
		}
		if sent.Outcome != "failed" || sent.Code != want || sent.Commit != "" || sent.Definition != "" {
			t.Errorf("%s: the report was %+v", want, sent)
		}
		if strings.Contains(m.allBodies(), fakeValue) {
			t.Errorf("%s: text of the failure was sent to the server", want)
		}
	}
}

func TestAPlanWhoseServerRefusesTheFenceIsAnErrorNotAResult(t *testing.T) {
	m := &fakeModule{plan: planJSON, failure: map[string]error{"plan-result": &client.Error{Status: http.StatusConflict}}}
	if _, err := (&PlanHandler{Git: &fakeGit{ref: git.FileRef{Commit: commitID, Kind: git.RefBranch}}, Caller: callerOfModule(m)}).Handle(t.Context(), work(t, 1)); err == nil {
		t.Fatal("a report the server refuses is an error")
	}
	m = &fakeModule{failure: map[string]error{"plan": &client.Error{Status: http.StatusConflict}}}
	g := &fakeGit{}
	if _, err := (&PlanHandler{Git: g, Caller: callerOfModule(m)}).Handle(t.Context(), work(t, 1)); err == nil || len(g.sources) != 0 {
		t.Fatalf("the work the server will not give reads nothing: %v", err)
	}
}

func TestAPlanReadThatTheLeaseEndedInIsNotReported(t *testing.T) {
	m := &fakeModule{plan: planJSON}
	ctx, cancel := context.WithCancel(t.Context())
	g := &fakeGit{fetchEr: errors.New("canceled")}
	cancel()
	if _, err := (&PlanHandler{Git: g, Caller: callerOfModule(m)}).Handle(ctx, work(t, 1)); err == nil {
		t.Fatal("an ended context is an error")
	}
	if got := m.parts(); len(got) != 1 {
		t.Fatalf("calls after the context ended: %v", got)
	}
}

// fakeExec is an executor that pulls to a fixed digest and runs a step by calling run.
type fakeExec struct {
	mu     sync.Mutex
	pulls  int
	steps  []agent.Step
	run    func(w io.Writer, s agent.Step) (agent.Outcome, error)
	digest string
}

func (e *fakeExec) Pull(context.Context, string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.pulls++
	return e.digest, nil
}

func (e *fakeExec) Run(_ context.Context, stdout, _ io.Writer, s agent.Step) (agent.Outcome, error) {
	e.mu.Lock()
	e.steps = append(e.steps, s)
	e.mu.Unlock()
	return e.run(stdout, s)
}
func (*fakeExec) Cancel(string)                                  {}
func (*fakeExec) Cleanup(context.Context, agent.Step) error      { return nil }
func (*fakeExec) ForceCleanup(context.Context, agent.Step) error { return nil }
func (*fakeExec) EndLeft(context.Context, string) error          { return nil }

func stepJSON(t *testing.T, mutate func(*stepWork)) string {
	t.Helper()
	w := stepWork{
		Flight: uuid.NewString(), Step: "build", Attempt: 1, RepositoryURL: "https://git.example.invalid/acme/payments.git", Commit: commitID,
		Checkout: checkoutWork{Enabled: true, Depth: 1, Submodules: "off"}, Run: "echo hi", TimeoutSeconds: 60,
		Credential: &credentialRef{Store: "vault", Key: "git/robot"},
	}
	w.Image.Ref = "registry.example.invalid/base/go:1.27"
	if mutate != nil {
		mutate(&w)
	}
	b, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type rig struct {
	t    *testing.T
	m    *fakeModule
	g    *fakeGit
	e    *fakeExec
	h    *StepHandler
	dirs struct{ ws, logs string }
}

func newRig(t *testing.T, mutate func(*stepWork), run func(io.Writer, agent.Step) (agent.Outcome, error)) *rig {
	t.Helper()
	r := &rig{t: t, m: &fakeModule{step: stepJSON(t, mutate)}, g: &fakeGit{}, e: &fakeExec{digest: goodDigest, run: run}}
	if run == nil {
		r.e.run = func(io.Writer, agent.Step) (agent.Outcome, error) { return agent.Outcome{}, nil }
	}
	r.dirs.ws, r.dirs.logs = t.TempDir(), filepath.Join(t.TempDir(), "logs") // which a new Station does not have yet
	r.h = NewStepHandler(r.e, r.g, callerOfModule(r.m), r.dirs.ws, r.dirs.logs)
	return r
}

func (r *rig) layer() *secrets.Layer {
	r.t.Helper()
	return r.layerFor(secrets.Rule{Stores: []string{"inline"}, Keys: []string{"*"}, Uses: []secrets.Use{secrets.UseEnv}})
}

func (r *rig) layerFor(rule secrets.Rule) *secrets.Layer {
	r.t.Helper()
	ceiling, err := secrets.NewCeiling([]secrets.Rule{rule})
	if err != nil {
		r.t.Fatal(err)
	}
	return secrets.NewLayer(map[string]secrets.Reader{"inline": secrets.InlineReader{Values: map[string]string{"deploy": fakeValue}}}, ceiling)
}

func (r *rig) handle(w agent.Work) (agent.Result, stepResult, error) {
	r.t.Helper()
	res, err := r.h.Handle(r.t.Context(), w)
	var sent stepResult
	if err == nil {
		if jerr := json.Unmarshal([]byte(r.m.last(r.t).body), &sent); jerr != nil {
			r.t.Fatal(jerr)
		}
	}
	return res, sent, err
}

func TestAStepIsClonedAtTheCommitRunAndReportedWithItsDigest(t *testing.T) {
	r := newRig(t, nil, nil)
	w := work(t, 5)
	res, sent, err := r.handle(w)
	if err != nil || !res.Reported {
		t.Fatalf("%+v, %v", res, err)
	}
	if got := r.m.parts(); len(got) != 2 || got[0] != "step" || got[1] != "step-result" {
		t.Fatalf("the calls were %v", got)
	}
	if sent.Fence != 5 || sent.Outcome != "succeeded" || sent.Code != "ok" || sent.ImageDigest != goodDigest {
		t.Fatalf("the report was %+v", sent)
	}
	checkRun(t, r, w)
}

func TestAStepThatExitsNonZeroIsAScriptExitWithItsStatus(t *testing.T) {
	r := newRig(t, nil, func(io.Writer, agent.Step) (agent.Outcome, error) { return agent.Outcome{Exit: 3}, nil })
	_, sent, err := r.handle(work(t, 1))
	if err != nil || sent.Outcome != "failed" || sent.Code != "script_exit" || sent.ExitCode == nil || *sent.ExitCode != 3 || sent.ImageDigest != goodDigest {
		t.Fatalf("%+v, %v", sent, err)
	}
}

// What a step that was stopped ended with goes to the server beside why it was stopped; one that never ran has no exit status.
func TestATimedOutOrKilledStepHasItsOwnCode(t *testing.T) {
	for name, c := range map[string]struct {
		o    agent.Outcome
		code string
		exit *int
	}{
		"timeout":                      {agent.Outcome{Exit: 137, TimedOut: true}, "timeout", new(137)},
		"timeout, ended with 0 after":  {agent.Outcome{TimedOut: true}, "timeout", new(0)},
		"timeout before it ran":        {agent.Outcome{Exit: agent.NoExit, TimedOut: true}, "timeout", nil},
		"canceled, ended with 0 after": {agent.Outcome{Canceled: true}, "canceled", new(0)},
		"canceled before it ran":       {agent.Outcome{Exit: agent.NoExit, Canceled: true}, "canceled", nil},
		"oom":                          {agent.Outcome{Exit: 137, OOM: true}, "other", nil},
	} {
		r := newRig(t, nil, func(io.Writer, agent.Step) (agent.Outcome, error) { return c.o, nil })
		_, sent, err := r.handle(work(t, 1))
		if err != nil || sent.Outcome != "failed" || sent.Code != c.code || !reflect.DeepEqual(sent.ExitCode, c.exit) {
			t.Errorf("%s: %+v, %v", name, sent, err)
		}
	}
}

// The value is resolved on the Station, put in the step's environment and in the masker, and is in no request to the server and no log.
func TestASecretValueNeverLeavesTheStation(t *testing.T) {
	r := newRig(t, func(w *stepWork) {
		w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "push"
		w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: []string{"refs/heads/main"}}}
	}, func(out io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(out, "the key is "+fakeValue+"\n")
		return agent.Outcome{}, err
	})
	w := work(t, 1)
	w.Secrets = r.layer()
	res, sent, err := r.handle(w)
	if err != nil || sent.Outcome != "succeeded" || !res.Reported {
		t.Fatalf("%+v, %+v, %v", res, sent, err)
	}
	if got := r.e.steps[0].Env; len(got) != 1 || got[0] != "DEPLOY_KEY="+fakeValue {
		t.Fatalf("the environment of the step was %v", got)
	}
	if strings.Contains(r.m.allBodies(), fakeValue) {
		t.Fatalf("the value reached the server: %s", r.m.allBodies())
	}
	log, err := os.ReadFile(filepath.Join(r.dirs.logs, w.Item.String()+".log"))
	if err != nil || strings.Contains(string(log), fakeValue) || !strings.Contains(string(log), "the key is ***") {
		t.Fatalf("the log was %q, %v", log, err)
	}
}

func TestAMissingSecretFailsTheStepBeforeAnythingIsCloned(t *testing.T) {
	for name, w := range map[string]func(*rig) agent.Work{
		"a store that has no such key": func(r *rig) agent.Work { x := work(t, 1); x.Secrets = r.layer(); return x },
		"a Station with no stores":     func(*rig) agent.Work { return work(t, 1) },
	} {
		key := "absent"
		r := newRig(t, func(s *stepWork) { s.Secrets = []secretWork{{Name: "K", Store: "inline", Key: key}} }, nil)
		_, sent, err := r.handle(w(r))
		if err != nil || sent.Outcome != "failed" || sent.Code != "secret_unavailable" {
			t.Errorf("%s: %+v, %v", name, sent, err)
		}
		if len(r.g.sources) != 0 || r.e.pulls != 0 || len(r.e.steps) != 0 {
			t.Errorf("%s: something started: clones %d pulls %d", name, len(r.g.sources), r.e.pulls)
		}
	}
}

func TestACloneThatFailsIsCouldNotRunAndTheImageIsNeverPulled(t *testing.T) {
	r := newRig(t, nil, nil)
	r.g.cloneEr = errors.New("fatal: " + fakeValue)
	_, sent, err := r.handle(work(t, 1))
	if err != nil || sent.Outcome != "failed" || sent.Code != "could_not_run" || r.e.pulls != 0 {
		t.Fatalf("%+v, %v, pulls %d", sent, err, r.e.pulls)
	}
	if strings.Contains(r.m.allBodies(), fakeValue) {
		t.Fatal("text of the failure reached the server")
	}
}

func TestAStepThatAsksForNoCheckoutGetsAnEmptyWorkspace(t *testing.T) {
	r := newRig(t, func(w *stepWork) { w.Checkout.Enabled = false }, nil)
	_, sent, err := r.handle(work(t, 1))
	if err != nil || sent.Outcome != "succeeded" || len(r.g.sources) != 0 {
		t.Fatalf("%+v, %v, clones %d", sent, err, len(r.g.sources))
	}
}

func TestTheCheckoutOptionsReachTheClone(t *testing.T) {
	r := newRig(t, func(w *stepWork) {
		w.Checkout = checkoutWork{Enabled: true, Depth: 0, Sparse: []string{"cmd"}, Submodules: "recursive", LargeFiles: true}
	}, nil)
	if _, _, err := r.handle(work(t, 1)); err != nil {
		t.Fatal(err)
	}
	co := r.g.co[0]
	if co.History != git.HistoryFull || len(co.Sparse) != 1 || co.Sparse[0] != "cmd" || !co.Submodules || !co.LargeFiles {
		t.Fatalf("the checkout was %+v", co)
	}
}

func TestAStepThatIsNotRunnableIsCouldNotRun(t *testing.T) {
	for name, mutate := range map[string]func(*stepWork){
		"no commands":               func(w *stepWork) { w.Run = " " },
		"no image":                  func(w *stepWork) { w.Image.Ref = "" },
		"a variable name that lies": func(w *stepWork) { w.Env = []envWork{{Name: "A=B;rm", Value: "x"}} },
		"a credential with a field": func(w *stepWork) { w.Credential = &credentialRef{Store: "v", Key: "k", Field: "f"} },
	} {
		r := newRig(t, mutate, nil)
		_, sent, err := r.handle(work(t, 1))
		if err != nil || sent.Outcome != "failed" || sent.Code != "could_not_run" || r.e.pulls != 0 {
			t.Errorf("%s: %+v, %v", name, sent, err)
		}
	}
}

func TestASuccessWithNoDigestIsNotReportedAsOne(t *testing.T) {
	r := newRig(t, nil, nil)
	r.e.digest = "not-a-digest"
	_, sent, err := r.handle(work(t, 1))
	if err != nil || sent.Outcome != "failed" || sent.Code != "other" || sent.ImageDigest != "" {
		t.Fatalf("%+v, %v", sent, err)
	}
}

// A step whose commands had begun and whose end nobody saw is not said to be one that could not run, which would be repeated by itself.
func TestAStepWhoseEndIsUnknownIsNotSaidNotToHaveRun(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		code string
	}{
		"it had begun": {fmt.Errorf("%w: the runtime is gone", agent.ErrBegun), "other"},
		"it had not":   {errors.New("no such image"), "could_not_run"},
	} {
		r := newRig(t, nil, func(io.Writer, agent.Step) (agent.Outcome, error) { return agent.Outcome{}, c.err })
		_, sent, err := r.handle(work(t, 1))
		if err != nil || sent.Outcome != "failed" || sent.Code != c.code || sent.ExitCode != nil {
			t.Errorf("%s: %+v, %v", name, sent, err)
		}
	}
}

// A step that was lost while it ran, or by the time it ended, is not reported, and its log is not ended either: the server does that. One that
// is still held is, after the agent heard that nothing of it runs any more.
func TestAStepThatWasLostIsNotReported(t *testing.T) {
	lost := make(chan struct{})
	for name, c := range map[string]struct {
		during, ended bool
		parts         int
	}{"while it ran": {true, true, 1}, "when it ended": {false, false, 1}, "never": {false, true, 2}} {
		w := work(t, 1)
		held := make(chan struct{})
		w.Lost = held
		if c.during {
			w.Lost = lost
		}
		asked := false
		w.Ended = func() bool { asked = true; return c.ended }
		r := newRig(t, nil, func(io.Writer, agent.Step) (agent.Outcome, error) {
			if c.during {
				close(lost)
			}
			return agent.Outcome{}, nil
		})
		objs := newFakeObjects()
		r.withObjects(objs)
		res, err := r.h.Handle(t.Context(), w)
		if ended := len(objs.callsOf("commit")) != 0; ended != (c.parts == 2) {
			t.Errorf("%s: its log was ended: %v", name, ended)
		}
		if got := r.m.parts(); err != nil || res.Started == res.Reported || len(got) != c.parts || asked == c.during {
			t.Errorf("%s: %+v, %v after the calls %v; asked %v", name, res, err, got, asked)
		}
	}
}

func TestAStepThatTheLeaseEndedInIsNotReported(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	r := newRig(t, nil, func(io.Writer, agent.Step) (agent.Outcome, error) {
		cancel()
		return agent.Outcome{}, ctx.Err()
	})
	res, err := r.h.Handle(ctx, work(t, 1))
	if err == nil {
		t.Fatal("an ended context is an error")
	}
	if !res.Started {
		t.Fatal("a step that was read is Started: the agent must not hand it back")
	}
	if got := r.m.parts(); len(got) != 1 {
		t.Fatalf("a result was reported after the lease ended: %v", got)
	}
}

func TestAResultTheServerRefusesIsAnError(t *testing.T) {
	r := newRig(t, nil, nil)
	r.m.failure = map[string]error{"step-result": &client.Error{Status: http.StatusConflict}}
	if _, err := r.h.Handle(t.Context(), work(t, 1)); err == nil {
		t.Fatal("a fence the server refuses is an error")
	}
}

// checkRun holds what a step's run left behind: the clone at the commit, the step the executor was given, and no workspace.
func checkRun(t *testing.T, r *rig, w agent.Work) {
	t.Helper()
	if len(r.g.sources) != 1 || r.g.sources[0].Ref != commitID || r.g.sources[0].Auth.Credential != "vault:git/robot" {
		t.Fatalf("the clone was %+v", r.g.sources)
	}
	if len(r.e.steps) != 1 || r.e.steps[0].Commands[0] != "echo hi" || r.e.steps[0].Timeout != time.Minute || !strings.Contains(r.e.steps[0].Image, goodDigest) {
		t.Fatalf("the step was %+v", r.e.steps)
	}
	if _, serr := os.Stat(filepath.Join(r.dirs.ws, w.Item.String())); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("the workspace stays after the result: %v", serr)
	}
}

// retries is the Retry of a test: it counts the calls made through it and makes each once.
type retries struct{ calls []string }

func (r *retries) retry(ctx context.Context, what string, call func(context.Context) error) error {
	r.calls = append(r.calls, what)
	return call(ctx)
}

func TestTheReadAndTheResultOfAStepAndOfAPlanGoThroughTheAgentsRetry(t *testing.T) {
	r := newRig(t, nil, nil)
	var seen retries
	w := work(t, 1)
	w.Retry = seen.retry
	if _, err := r.h.Handle(t.Context(), w); err != nil || len(seen.calls) != 2 || !strings.Contains(seen.calls[1], "step-result") {
		t.Fatalf("the step: %v, %v", seen.calls, err)
	}
	seen = retries{}
	w.Retry = seen.retry
	m := &fakeModule{plan: planJSON}
	if _, err := (&PlanHandler{Git: &fakeGit{}, Caller: callerOfModule(m)}).Handle(t.Context(), w); err != nil || len(seen.calls) != 2 || !strings.Contains(seen.calls[1], "plan-result") {
		t.Fatalf("the plan: %v, %v", seen.calls, err)
	}
}

func TestAStepResultTheServerAnswersFinallyEndsInNoGenericFinish(t *testing.T) {
	for _, status := range []int{http.StatusConflict, http.StatusNotFound, http.StatusUnauthorized} {
		r := newRig(t, nil, nil)
		r.m.failure = map[string]error{"step-result": &client.Error{Status: status}}
		res, err := r.h.Handle(t.Context(), work(t, 1))
		if err == nil || !res.Reported {
			t.Errorf("%d: %+v, %v: want an error and a result the agent leaves alone", status, res, err)
		}
	}
}

func TestAStepResultThatCouldNotBeSentBeforeTheLeaseEndedIsLeftToTheLease(t *testing.T) {
	r := newRig(t, nil, nil)
	ctx, cancel := context.WithCancel(t.Context())
	w := work(t, 1)
	w.Retry = func(context.Context, string, func(context.Context) error) error { cancel(); return ctx.Err() }
	res, err := r.h.Handle(ctx, w)
	if err == nil || !res.Started || res.Reported {
		t.Fatalf("%+v, %v: want the item left to its lease", res, err)
	}
}

// untilTaken is a Retry that makes a call until it works or its context ends, and runs between at each failure.
func untilTaken(between func(n int)) func(context.Context, string, func(context.Context) error) error {
	return func(ctx context.Context, _ string, call func(context.Context) error) error {
		for n := 1; ; n++ {
			err := call(ctx)
			if err == nil || ctx.Err() != nil {
				return err
			}
			between(n)
		}
	}
}

// A server that cannot serve the read of a step or a plan now has begun nothing: the read is sent again. Any other failure ends it at once, one
// without an answer too, because the step may have begun.
func TestAReadTheServerCannotServeNowIsSentAgain(t *testing.T) {
	busy, refused, lost := &client.Error{Status: http.StatusServiceUnavailable}, &client.Error{Status: http.StatusConflict}, errors.New("connection reset")
	for name, c := range map[string]struct {
		answers []error
		reads   int
		want    agent.Result
	}{
		"served at last":     {[]error{busy, busy}, 3, agent.Result{Outcome: "succeeded", Code: "ok", Reported: true}},
		"refused after that": {[]error{busy, refused}, 2, agent.Result{Reported: true}},
		"lost after that":    {[]error{busy, lost}, 2, agent.Result{Release: true}},
		"lost":               {[]error{lost}, 1, agent.Result{Release: true}},
	} {
		r := newRig(t, nil, nil)
		r.m.sequence = map[string][]error{"step": c.answers}
		w := work(t, 1)
		w.Retry = untilTaken(func(int) {})
		res, err := r.h.Handle(t.Context(), w)
		res.Digest = ""
		reads := len(slices.DeleteFunc(r.m.parts(), func(part string) bool { return part != "step" }))
		if res != c.want || reads != c.reads || (err == nil) != (c.want.Outcome != "") {
			t.Errorf("%s: %+v, %v after %d reads, want %+v after %d", name, res, err, reads, c.want, c.reads)
		}
	}
	m := &fakeModule{plan: planJSON, sequence: map[string][]error{"plan": {busy}}}
	w := work(t, 1)
	w.Retry = untilTaken(func(int) {})
	if res, err := (&PlanHandler{Git: &fakeGit{}, Caller: callerOfModule(m)}).Handle(t.Context(), w); err != nil || !res.Reported {
		t.Errorf("the plan: %+v, %v", res, err)
	}
}

// A server that never serves the read, or a Station that stops while it waits, hands the item back.
func TestAReadTheServerNeverServesHandsTheItemBack(t *testing.T) {
	r := newRig(t, nil, nil)
	r.m.failure = map[string]error{"step": &client.Error{Status: http.StatusServiceUnavailable}}
	w := work(t, 1)
	stopping := make(chan struct{})
	w.Stopping = stopping
	w.Retry = untilTaken(func(n int) {
		if n == 3 {
			close(stopping)
		}
	})
	if res, err := r.h.Handle(t.Context(), w); err == nil || res != (agent.Result{Release: true}) || len(r.m.parts()) != 4 {
		t.Errorf("a Station that stops: %+v, %v after %d reads", res, err, len(r.m.parts()))
	}
	w.Stopping = nil
	w.Retry = func(ctx context.Context, _ string, call func(context.Context) error) error {
		until, bounded := ctx.Deadline()
		if left := time.Until(until); !bounded || left > readLimit || left < readLimit-time.Minute {
			t.Errorf("the read may be sent again for %v, want %v", left, readLimit)
		}
		return errors.Join(call(ctx), context.DeadlineExceeded)
	}
	if res, err := r.h.Handle(t.Context(), w); err == nil || res != (agent.Result{Release: true}) {
		t.Errorf("a server that never serves it: %+v, %v", res, err)
	}
}

func TestAFailedReadOfTheStepIsHandedBackOnlyWhenTheServerMayNotHaveHeardIt(t *testing.T) {
	r := newRig(t, nil, nil)
	r.m.failure = map[string]error{"step": errors.New("connection reset")}
	if res, err := r.h.Handle(t.Context(), work(t, 1)); err == nil || !res.Release || res.Started || res.Reported {
		t.Errorf("a read that did not reach the server: %+v, %v", res, err)
	}
	r.m.failure = map[string]error{"step": &client.Error{Status: http.StatusConflict}}
	if res, err := r.h.Handle(t.Context(), work(t, 1)); err == nil || res.Release || !res.Reported {
		t.Errorf("a read the server refused: %+v, %v", res, err)
	}
}

func TestACeilingRuleByBranchAndEventMatchesTheRunTheServerNamed(t *testing.T) {
	rule := secrets.Rule{Stores: []string{"inline"}, Keys: []string{"*"}, Uses: []secrets.Use{secrets.UseEnv},
		Repositories: []string{"acme/payments"}, Branches: []string{"main"}, Events: []string{secrets.EventPush}}
	for name, c := range map[string]struct {
		mutate func(*stepWork)
		code   string
	}{
		"a push to main":        {func(w *stepWork) { w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "push" }, "ok"},
		"another branch":        {func(w *stepWork) { w.Ref, w.RefKind, w.Event = "refs/heads/dev", "branch", "push" }, "secret_unavailable"},
		"a tag of that name":    {func(w *stepWork) { w.Ref, w.RefKind, w.Event = "refs/tags/main", "tag", "push" }, "secret_unavailable"},
		"another event":         {func(w *stepWork) { w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "manual" }, "secret_unavailable"},
		"nothing said of a run": {func(*stepWork) {}, "secret_unavailable"},
	} {
		r := newRig(t, func(w *stepWork) {
			w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: []string{"refs/heads/*", "refs/tags/*"}}}
			c.mutate(w)
		}, nil)
		w := work(t, 1)
		w.Secrets = r.layerFor(rule)
		_, sent, err := r.handle(w)
		if err != nil || sent.Code != c.code {
			t.Errorf("%s: %+v, %v; want %s", name, sent, err, c.code)
		}
	}
}

// A secret is resolved only when the step's full ref matches one of the secret's refs, the whole string, a star standing inside one name
// and never across a slash; a step with no ref, or at a commit, resolves none; a secret with no refs resolves at none. The step fails
// as secret_unavailable before anything is cloned or pulled.
func TestASecretIsResolvedOnlyAtARefItsRefsName(t *testing.T) {
	for name, c := range map[string]struct {
		ref, kind string
		refs      []string
		code      string
	}{
		"the exact ref":                 {"refs/heads/main", "branch", []string{"refs/heads/main"}, "ok"},
		"a pattern":                     {"refs/heads/release-1", "branch", []string{"refs/heads/release-*"}, "ok"},
		"a tag pattern":                 {"refs/tags/v1", "tag", []string{"refs/tags/v*"}, "ok"},
		"one of several":                {"refs/heads/main", "branch", []string{"refs/heads/dev", "refs/heads/main"}, "ok"},
		"another ref":                   {"refs/heads/dev", "branch", []string{"refs/heads/main"}, "secret_unavailable"},
		"a star does not cross a slash": {"refs/heads/release/1", "branch", []string{"refs/heads/*"}, "secret_unavailable"},
		"a tag of the branch's name":    {"refs/tags/main", "tag", []string{"refs/heads/main"}, "secret_unavailable"},
		"no ref":                        {"", "", []string{"refs/heads/*"}, "secret_unavailable"},
		"a commit":                      {"refs/heads/main", "commit", []string{"refs/heads/main"}, "secret_unavailable"},
		"no kind":                       {"refs/heads/main", "", []string{"refs/heads/main"}, "secret_unavailable"},
		"a secret with no refs":         {"refs/heads/main", "branch", nil, "secret_unavailable"},
		"a short name is not a ref":     {"main", "branch", []string{"refs/heads/main"}, "secret_unavailable"},
	} {
		r := newRig(t, func(w *stepWork) {
			w.Ref, w.RefKind, w.Event = c.ref, c.kind, "push"
			w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: c.refs}}
		}, nil)
		w := work(t, 1)
		w.Secrets = r.layer()
		_, sent, err := r.handle(w)
		if err != nil || sent.Code != c.code {
			t.Errorf("%s: %+v, %v; want %s", name, sent, err, c.code)
		}
		if c.code != "ok" && (len(r.g.sources) != 0 || r.e.pulls != 0) {
			t.Errorf("%s: something started: clones %d pulls %d", name, len(r.g.sources), r.e.pulls)
		}
	}
}

// What the server withheld, and what to grant, is written at the head of the step's log: names and the hint, no value, on lines the
// server cannot shape, and the clone runs with none of the credential the server withheld.
func TestWhatTheServerWithheldIsShownInTheStepsLog(t *testing.T) {
	r := newRig(t, func(w *stepWork) {
		w.Credential = nil
		w.SecretsWithheld, w.CredentialWithheld = "no_grant", "no_grant"
		w.Withheld = []withheldWork{{Name: "TOKEN", Store: "vault", Key: "apps/pay/robot"}}
		w.GrantHint = "make a grant of vault/apps/pay/robot for the pipeline:\nPOST /secret-grants"
	}, nil)
	w := work(t, 1)
	if _, sent, err := r.handle(w); err != nil || sent.Outcome != "succeeded" {
		t.Fatalf("%+v, %v", sent, err)
	}
	log, err := os.ReadFile(filepath.Join(r.dirs.logs, w.Item.String()+".log"))
	text := string(log)
	for _, want := range []string{"secrets withheld by the server (no_grant): 1", "TOKEN from vault/apps/pay/robot", "to grant: make a grant of vault/apps/pay/robot for the pipeline: POST /secret-grants", "clone credential withheld by the server (no_grant)"} {
		if err != nil || !strings.Contains(text, want) {
			t.Errorf("the log has no %q: %q, %v", want, text, err)
		}
	}
	if strings.Contains(text, "\nPOST") {
		t.Errorf("the hint shaped the log: %q", text)
	}
}

// A read of the step that the stop or a lost lease cut short may have been heard and begun the step, which the server will not take back:
// the item is left to its lease and nothing is handed back. A read that failed with the context alive is handed back as before.
func TestAReadCutShortByTheStopIsLeftToTheLeaseAndNotHandedBack(t *testing.T) {
	r := newRig(t, nil, nil)
	ctx, cancel := context.WithCancel(t.Context())
	r.m.failure = map[string]error{"step": errors.New("context canceled")}
	cancel()
	if res, err := r.h.Handle(ctx, work(t, 1)); err == nil || res.Release || !res.Started || res.Reported {
		t.Errorf("a read cut short: %+v, %v", res, err)
	}
	pr := &PlanHandler{Git: r.g, Caller: callerOfModule(r.m)}
	r.m.failure = map[string]error{"plan": errors.New("context canceled")}
	if res, err := pr.Handle(ctx, work(t, 1)); err == nil || res.Release || !res.Started {
		t.Errorf("a plan read cut short: %+v, %v", res, err)
	}
}

// A note is cut at its bound on a whole character, never inside one, and holds no control character.
func TestANoteIsCutOnAWholeCharacter(t *testing.T) {
	for _, r := range []string{"é", "日", "😀"} {
		got := oneLine(strings.Repeat(r, 1000))
		if len(got) > noteBound || !utf8.ValidString(got) || len(got) < noteBound-4 {
			t.Errorf("%q cut to %d bytes, valid %v", r, len(got), utf8.ValidString(got))
		}
	}
}

func TestTheStationsLogSaysWhyAStepCouldNotRun(t *testing.T) {
	r := newRig(t, func(w *stepWork) {
		w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "push"
		w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: []string{"refs/heads/main"}}}
	}, func(io.Writer, agent.Step) (agent.Outcome, error) {
		return agent.Outcome{}, errors.New("the pod is above the LimitRange of the namespace, asked with " + fakeValue)
	})
	var station bytes.Buffer
	r.h.Log = slog.New(slog.NewTextHandler(&station, nil))
	w := work(t, 2)
	w.Secrets = r.layer()
	_, sent, err := r.handle(w)
	if err != nil || sent.Outcome != "failed" || sent.Code != "could_not_run" {
		t.Fatalf("%+v, %v", sent, err)
	}
	if said := station.String(); !strings.Contains(said, "a step could not run") || !strings.Contains(said, "above the LimitRange") || strings.Contains(said, fakeValue) {
		t.Errorf("the Station's log says %q", said)
	}
}

// A step with a checkout reads when its commit was made, and what the file writes itself stays. One without has no such time.
func TestAStepReadsWhenItsCommitWasMade(t *testing.T) {
	for name, tc := range map[string]struct {
		checkout bool
		env      []envWork
		want     []string
	}{
		"with a checkout":           {true, nil, []string{"LAUNCHWAY_COMMIT_TIME=2026-11-20T12:46:16Z", "SOURCE_DATE_EPOCH=1795178776"}},
		"the file has its own time": {true, []envWork{{Name: "SOURCE_DATE_EPOCH", Value: "0"}}, []string{"SOURCE_DATE_EPOCH=0", "LAUNCHWAY_COMMIT_TIME=2026-11-20T12:46:16Z"}},
		"without one":               {false, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, func(w *stepWork) {
				w.Checkout.Enabled, w.Env = tc.checkout, tc.env
			}, nil)
			r.g.committed = time.Date(2026, 11, 20, 12, 46, 16, 0, time.UTC)
			if _, report, err := r.handle(work(t, 1)); err != nil || report.Outcome != "succeeded" || !slices.Equal(r.e.steps[0].Env, tc.want) {
				t.Errorf("%+v, %v; the step reads %v, want %v", report, err, r.e.steps[0].Env, tc.want)
			}
		})
	}
}
