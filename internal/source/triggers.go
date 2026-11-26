package source

// Run inputs, schedules and webhooks on the source side: binding a
// pipeline to a run's values before it is expanded and created, firing the
// default branch's schedules, starting runs from webhook triggers, and
// polling at once when a Git host says something changed.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/redact"
)

// SecretSource says where the server reads a secret: an environment
// variable or a file (such as a mounted Kubernetes Secret). It is read
// each time it is needed, so a rotated file takes effect at once. The value
// itself is never in the configuration or the database.
type SecretSource struct {
	Env  string
	File string
}

// Read returns the secret, without surrounding white space.
func (s SecretSource) Read() ([]byte, error) {
	var v string
	switch {
	case s.Env != "":
		v = os.Getenv(s.Env)
	case s.File != "":
		b, err := os.ReadFile(s.File)
		if err != nil {
			return nil, err
		}
		v = string(b)
	default:
		return nil, errors.New("no secret is configured")
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, errors.New("the secret is empty")
	}
	return []byte(v), nil
}

// GitHook is how a project's Git host proves its webhook calls: the host's
// kind (github, gitea, forgejo or gitlab) and the secret.
type GitHook struct {
	Kind   string
	Secret SecretSource
}

// TriggerAuth is what callers of one webhook trigger must prove: a bearer
// token, or an HMAC signature of the body.
type TriggerAuth struct {
	Token SecretSource
	HMAC  SecretSource
}

// UsesHMAC reports whether callers sign their requests.
func (a *TriggerAuth) UsesHMAC() bool { return a.HMAC.Env != "" || a.HMAC.File != "" }

// triggerState is what the manager keeps for schedules and webhooks.
type triggerState struct {
	mu        sync.Mutex
	loopLimit int
	schedules map[string]*projectSchedules // by project
	wake      map[string]chan struct{}     // by project: poll at once
}

// projectSchedules are a project's schedules as last read from its default
// branch.
type projectSchedules struct {
	sha       string
	list      []pipelineSchedule
	problem   string
	readAt    time.Time
	triggers  []pipelineWebhook
	hasInputs bool
}

// pipelineSchedule is a schedule of one pipeline of the repository.
type pipelineSchedule struct {
	File string // the pipeline's key; empty for the default one
	S    *pipeline.Schedule
}

// key names the schedule in the database's record of its firings: the
// schedule's own key for the default pipeline, as it always was, and for
// another pipeline that key after the pipeline's, so that two pipelines with
// the same schedule do not share firings.
func (s pipelineSchedule) key() string {
	if s.File == "" {
		return s.S.Key()
	}
	return s.File + ":" + s.S.Key()
}

// pipelineWebhook is a webhook trigger of one pipeline of the repository.
type pipelineWebhook struct {
	File, Path string
	W          *pipeline.WebhookTrigger
}

func (m *Manager) ts() *triggerState {
	m.trigOnce.Do(func() {
		m.trig = &triggerState{schedules: map[string]*projectSchedules{}, wake: map[string]chan struct{}{}}
		for _, name := range m.c().order {
			m.trig.wake[name] = make(chan struct{}, 1)
		}
	})
	return m.trig
}

// SetLoopLimit sets the most combinations one loop may have; 0 is the
// default.
func (m *Manager) SetLoopLimit(n int) {
	t := m.ts()
	t.mu.Lock()
	t.loopLimit = n
	t.mu.Unlock()
}

func (m *Manager) bindOptions() pipeline.BindOptions {
	t := m.ts()
	t.mu.Lock()
	defer t.mu.Unlock()
	return pipeline.BindOptions{MaxLoopMembers: t.loopLimit}
}

// prepare makes a run's graph from a parsed pipeline: it checks the given
// input values and completes them with defaults, binds the pipeline to
// them and expands its templates. Problems with the values are
// pipeline.InputErrors; with the pipeline, pipeline.Problems.
func (m *Manager) prepare(ctx context.Context, project string, pl *pipeline.Pipeline, given, overrides map[string]string) (*pipeline.Pipeline, []engine.LibrarySource, map[string]string, *varRecord, error) {
	vars, env, err := m.bindVariables(ctx, project, pl, given)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	vals, used, err := pipeline.ResolveInputsWith(pl, given, vars)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	b, err := pipeline.Bind(pl, vals, m.bindOptions())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	x, libs, used2, err := m.expandVars(ctx, b, overrides, 0, vars)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if len(vals) == 0 {
		vals = nil
	}
	return x, libs, vals, &varRecord{env: env, used: mergeUsed(used, used2)}, nil
}

// preview binds a pipeline for showing it: with the defaults, loops whose
// values are not known standing aside.
func (m *Manager) preview(pl *pipeline.Pipeline) (*pipeline.Pipeline, error) {
	return pipeline.Preview(pl, m.bindOptions())
}

// StartRequest is a run started by a person.
type StartRequest struct {
	Project string
	Ref     string // a branch or tag; empty is the default branch
	Actor   string
	// Libraries overrides the versions of libraries, as for StartRun.
	Libraries map[string]string
	// Inputs are the values given for the pipeline's inputs, as text (see
	// pipeline.Input.Canon); those not given take their defaults.
	Inputs map[string]string
	// SHA, if set, pins the run to that commit instead of the ref's tip (a
	// replay of an event runs what the event was about). ReplayOf names the
	// event being replayed, which the new event points back to.
	SHA, ReplayOf string
	// Pipeline is the key of the pipeline file to run, the name in
	// .launchway/pipelines/<key>.yaml; empty is the default pipeline.
	Pipeline string
}

// StartRunWith starts a run by hand, with input values.
func (m *Manager) StartRunWith(ctx context.Context, rq StartRequest) (*engine.RunSummary, error) {
	p := m.c().projects[rq.Project]
	if p == nil {
		return nil, fmt.Errorf("%w: project %s", engine.ErrNotFound, rq.Project)
	}
	if err := CheckOverrides(rq.Libraries); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.resolve(ctx, rq.Ref, false)
	if rq.SHA != "" {
		r, err = p.pinned(ctx, rq.Ref, rq.SHA, r, err)
	}
	if err != nil {
		return nil, err
	}
	pl, err := m.pipelineOf(ctx, p, r, rq.Pipeline)
	if err != nil {
		return nil, err
	}
	pl, libs, vals, rec, err := m.prepare(WithRepository(ctx, rq.Project, r.SHA), rq.Project, pl, rq.Inputs, rq.Libraries)
	if err != nil {
		return nil, startProblem(r, err)
	}
	t := trigger(r, pipeline.EventManual, rq.Actor)
	t.Inputs = vals
	nr := engine.NewRun{Project: rq.Project, Pipeline: pl, Trigger: t, PipelineFile: rq.Pipeline, Source: engine.Source{Kind: "git", URL: p.URL, Libraries: libs}}
	nr.ReplayOf = rq.ReplayOf
	return m.createRun(ctx, nr, rec)
}

// pinned makes a ref at an exact commit: the resolved ref with its commit
// replaced, or, when the ref is gone (a deleted branch, a pull request's
// ref that is not listed), one made from its name. The commit must be in the
// mirror.
func (p *project) pinned(ctx context.Context, ref, sha string, r Ref, resolveErr error) (Ref, error) {
	if _, err := gitOut(ctx, p.dir, "cat-file", "-e", sha+"^{commit}"); err != nil {
		return Ref{}, fmt.Errorf("%w: the commit %s is no longer in the project's mirror, so the event cannot be replayed exactly", engine.ErrConflict, short(sha))
	}
	if resolveErr != nil {
		if !errors.Is(resolveErr, engine.ErrNotFound) {
			return Ref{}, resolveErr
		}
		switch {
		case strings.HasPrefix(ref, "refs/pull/"):
			n := strings.TrimSuffix(strings.TrimPrefix(ref, "refs/pull/"), "/head")
			r = Ref{Name: n, Kind: kindPull, full: ref}
		case strings.HasPrefix(ref, "refs/tags/"):
			r = Ref{Name: strings.TrimPrefix(ref, "refs/tags/"), Kind: "tag"}
		default:
			r = Ref{Name: strings.TrimPrefix(ref, "refs/heads/"), Kind: "branch"}
		}
	}
	r.SHA = sha
	if subj, err := gitOut(ctx, p.dir, "log", "-1", "--format=%s", sha); err == nil {
		r.Subject = strings.TrimSpace(subj)
	}
	return r, nil
}

// startProblem passes on problems a caller can fix, and words others.
func startProblem(r Ref, err error) error {
	var problems pipeline.Problems
	var inputs pipeline.InputErrors
	switch {
	case errors.As(err, &problems), errors.As(err, &inputs), errors.Is(err, engine.ErrInvalid), errors.Is(err, engine.ErrNotFound):
		return err
	case errors.Is(err, ErrNoPipeline):
		return fmt.Errorf("%w: %s at %s has no .launchway/pipeline.yaml", engine.ErrNotFound, r.Name, short(r.SHA))
	}
	return fmt.Errorf("%w: %s at %s: %v", engine.ErrConflict, r.Name, short(r.SHA), err)
}

// InputsInfo is what a form for starting a run needs: the pipeline's
// inputs at a ref, or its problems.
type InputsInfo struct {
	Ref      string            `json:"ref"`
	SHA      string            `json:"sha"`
	Inputs   []*pipeline.Input `json:"inputs"`
	Problems pipeline.Problems `json:"problems,omitempty"`
	// Libraries are the libraries the pipeline uses, which may be
	// overridden.
	Libraries []string `json:"libraries"`
}

// InputsAt reads the inputs of the default pipeline at a branch or tag.
func (m *Manager) InputsAt(ctx context.Context, name, ref string) (*InputsInfo, error) {
	return m.InputsOf(ctx, name, ref, "")
}

// InputsOf reads the inputs of the pipeline of one key (empty is the default
// pipeline) at a branch or tag.
func (m *Manager) InputsOf(ctx context.Context, name, ref, key string) (*InputsInfo, error) {
	p := m.c().projects[name]
	if p == nil {
		return nil, fmt.Errorf("%w: project %s", engine.ErrNotFound, name)
	}
	if err := checkPipelineKey(key); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.resolve(ctx, ref, false)
	if err != nil {
		return nil, err
	}
	info := &InputsInfo{Ref: r.Name, SHA: r.SHA, Inputs: []*pipeline.Input{}, Libraries: []string{}}
	list, err := m.pipelinesAt(ctx, p, r.SHA)
	if err != nil {
		return nil, err
	}
	c := pipelineNamed(list, key)
	if c == nil && key != "" {
		return nil, missingPipeline(r, key)
	}
	var pl *pipeline.Pipeline
	if c != nil {
		pl, err = c.Pipeline, c.Err
	} else {
		err = ErrNoPipeline
	}
	var problems pipeline.Problems
	switch {
	case errors.As(err, &problems):
		info.Problems = problems
		return info, nil
	case errors.Is(err, ErrNoPipeline):
		info.Problems = pipeline.Problems{{Message: "there is no .launchway/pipeline.yaml at this commit"}}
		return info, nil
	case err != nil:
		return nil, err
	}
	if pl.Inputs != nil {
		info.Inputs = pl.Inputs
	}
	for _, l := range pl.Libraries {
		info.Libraries = append(info.Libraries, l.Name)
	}
	return info, nil
}

// ---- polling at once ----

func (m *Manager) wakeChan(name string) <-chan struct{} {
	t := m.ts()
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.wake[name]
}

// PollNow asks for a project to be polled at once, as when its Git host
// says something changed. Requests while one is pending are one request.
// It reports false for a project the server does not have.
func (m *Manager) PollNow(name string) bool {
	t := m.ts()
	t.mu.Lock()
	ch := t.wake[name]
	t.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case ch <- struct{}{}:
	default:
	}
	return true
}

// Hook returns how a project's Git host proves its webhook calls; nil if
// the project takes none (or does not exist).
func (m *Manager) Hook(name string) *GitHook {
	if p := m.c().projects[name]; p != nil {
		return p.Hook
	}
	return nil
}

// TriggerAuth returns what callers of a project's webhook trigger must
// prove; nil if the server's configuration has nothing for it, in which
// case the trigger cannot be called.
func (m *Manager) TriggerAuth(project, trigger string) *TriggerAuth {
	if p := m.c().projects[project]; p != nil {
		return p.Triggers[trigger]
	}
	return nil
}

// ---- schedules ----

// scheduleTick is how often schedules are looked at.
var scheduleTick = 10 * time.Second

// refreshSchedules reads the schedules and webhook triggers of the
// pipeline at the tip of the default branch. The caller holds p.mu.
func (m *Manager) refreshSchedules(ctx context.Context, p *project, refs []Ref) {
	ps := &projectSchedules{readAt: time.Now()}
	found := false
	for _, r := range refs {
		if r.Kind != "branch" || r.Name != p.DefaultBranch {
			continue
		}
		found = true
		ps.sha = r.SHA
		m.readSchedules(ctx, p, ps, r.SHA)
	}
	if !found {
		ps.problem = "the default branch, " + p.DefaultBranch + ", does not exist"
	}
	t := m.ts()
	t.mu.Lock()
	if old := t.schedules[p.Name]; old != nil && ps.problem != "" && old.problem == "" && old.sha == ps.sha {
		// A passing failure to read: keep what was read.
		ps = old
	}
	t.schedules[p.Name] = ps
	t.mu.Unlock()
}

// readSchedules reads the schedules and webhook triggers of every pipeline of
// the commit into ps. A pipeline with problems is named in ps.problem and the
// others are read. A webhook name two pipelines declare is read from neither,
// and ps.problem names both files.
func (m *Manager) readSchedules(ctx context.Context, p *project, ps *projectSchedules, sha string) {
	list, err := m.pipelinesAt(ctx, p, sha)
	if err != nil {
		ps.problem = "the pipelines on the default branch cannot be read, so their schedules and webhooks are not read:\n" + redact.URLs(err.Error())
		return
	}
	var problems []string
	byName := map[string][]pipelineWebhook{}
	for _, c := range list {
		switch {
		case errors.Is(c.Err, ErrNoPipeline):
		case c.Over:
			problems = append(problems, c.Err.Error())
		case c.Err != nil:
			what := "the pipeline on the default branch has problems, so its schedules and webhooks are not read:\n"
			if len(list) > 1 {
				what = c.Path + " on the default branch has problems, so its schedules and webhooks are not read:\n"
			}
			problems = append(problems, what+redact.URLs(c.Err.Error()))
		default:
			for _, s := range c.Pipeline.On.Schedule {
				ps.list = append(ps.list, pipelineSchedule{File: c.Key, S: s})
			}
			for _, w := range c.Pipeline.On.Webhook {
				byName[w.Name] = append(byName[w.Name], pipelineWebhook{File: c.Key, Path: c.Path, W: w})
			}
			ps.hasInputs = ps.hasInputs || len(c.Pipeline.Inputs) > 0
		}
	}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		if ws := byName[name]; len(ws) == 1 {
			ps.triggers = append(ps.triggers, ws[0])
		} else {
			problems = append(problems, duplicateWebhook(name, ws).Error())
		}
	}
	ps.problem = strings.Join(problems, "\n")
}

// duplicateWebhook is the refusal for a webhook name that several pipelines
// of one repository declare: a call could not tell which pipeline it is for.
func duplicateWebhook(name string, ws []pipelineWebhook) error {
	paths := make([]string, len(ws))
	for i, w := range ws {
		paths[i] = w.Path
	}
	sort.Strings(paths)
	return fmt.Errorf("%w: the webhook %s is declared by both %s: a webhook name must be unique across a repository's pipelines, so it is not called until one of them renames it",
		engine.ErrConflict, name, strings.Join(paths, " and "))
}

func (m *Manager) schedulesOf(name string) *projectSchedules {
	t := m.ts()
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.schedules[name]
}

// runSchedules looks at every project's schedules every scheduleTick until
// ctx ends, and fires those that are due.
func (m *Manager) runSchedules(ctx context.Context) {
	if !m.eng.Triggers() {
		return
	}
	tick := time.NewTicker(scheduleTick)
	defer tick.Stop()
	for {
		cat := m.c()
		for _, name := range cat.order {
			if ctx.Err() != nil {
				return
			}
			m.fireDue(ctx, cat.projects[name], time.Now())
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// fireDue fires a project's schedules that are due at now.
//
// The rule: a schedule fires for a time T if T is after the moment any
// server first saw the schedule (so adding or changing one never fires for
// the past) and after the last time it fired for. If several such times
// have passed, because no server was running then, it fires once, for the
// latest of them, and the earlier ones are skipped. Each firing is claimed
// in the database, so exactly one server acts on it. While a project's
// schedules are turned off in the server's configuration, its firings are
// claimed as skipped, so turning them on again does not catch up.
func (m *Manager) fireDue(ctx context.Context, p *project, now time.Time) {
	ps := m.schedulesOf(p.Name)
	if ps == nil {
		return
	}
	for _, sch := range ps.list {
		s, key := sch.S, sch.key()
		first, last, err := m.eng.ScheduleSeen(p.Name, key, now.UnixMilli())
		if err != nil {
			m.log.Warn("reading a schedule's state", "project", p.Name, "err", err)
			return
		}
		from := time.UnixMilli(max(first, last))
		due := s.Latest(from, now)
		if due.IsZero() {
			continue
		}
		f := engine.Firing{Key: key, At: due.UnixMilli()}
		if p.SchedulesOff {
			if _, err := m.eng.RecordFire(p.Name, f, "skipped", "schedules are turned off for this project in the server's configuration"); err != nil {
				m.log.Warn("recording a skipped firing", "project", p.Name, "err", err)
			}
			continue
		}
		if err := m.fire(ctx, p, sch, f, due); err != nil {
			if _, rerr := m.eng.RecordFire(p.Name, f, "error", redact.URLs(err.Error())); rerr != nil {
				m.log.Warn("recording a failed firing", "project", p.Name, "err", rerr)
			}
		}
	}
}

// fire starts the run of one firing. ErrAlreadyClaimed is not an error:
// another server started it.
func (m *Manager) fire(ctx context.Context, p *project, sch pipelineSchedule, f engine.Firing, due time.Time) error {
	s := sch.S
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.resolve(ctx, s.Ref, false)
	if err != nil {
		return err
	}
	pl, err := m.pipelineOf(ctx, p, r, sch.File)
	if err != nil {
		return err
	}
	pl, libs, vals, rec, err := m.prepare(WithRepository(ctx, p.Name, r.SHA), p.Name, pl, s.Inputs, nil)
	if err != nil {
		return startProblem(r, err)
	}
	t := trigger(r, pipeline.EventSchedule, "schedule")
	t.Inputs, t.Schedule, t.ScheduledFor = vals, describeSchedule(s), f.At
	run, err := m.createRun(ctx, engine.NewRun{Project: p.Name, Pipeline: pl, Trigger: t, Fire: &f, PipelineFile: sch.File,
		Source: engine.Source{Kind: "git", URL: p.URL, Libraries: libs}}, rec)
	switch {
	case errors.Is(err, engine.ErrAlreadyClaimed):
		return nil
	case err != nil:
		return err
	}
	m.log.Info("a schedule started a run", "project", p.Name, "pipeline", sch.File, "schedule", t.Schedule, "for", due.UTC().Format(time.RFC3339), "run", run.Number)
	return nil
}

func describeSchedule(s *pipeline.Schedule) string {
	tz := s.Timezone
	if tz == "" {
		tz = "UTC"
	}
	return s.Cron + " (" + tz + ")"
}

// ScheduleView is one schedule as the UI shows it.
type ScheduleView struct {
	Key string `json:"key"`
	// Pipeline is the key of the pipeline that has the schedule; empty for the default one.
	Pipeline string            `json:"pipeline,omitempty"`
	Cron     string            `json:"cron"`
	Timezone string            `json:"timezone"`
	Ref      string            `json:"ref"`
	Inputs   map[string]string `json:"inputs,omitempty"`
	Next     int64             `json:"next"` // Unix ms; 0 if never
	// Last is the latest firing recorded; nil if none yet.
	Last *engine.ScheduleFire `json:"last,omitempty"`
}

// SchedulesView is a project's schedules and their recent firings.
type SchedulesView struct {
	Enabled bool   `json:"enabled"`
	Branch  string `json:"branch"`        // the default branch, which they are read from
	SHA     string `json:"sha,omitempty"` // its commit when they were read
	Problem string `json:"problem,omitempty"`
	// ReadAt is when this server last read them (Unix ms); 0 if it has
	// not yet.
	ReadAt    int64                 `json:"read_at"`
	Schedules []ScheduleView        `json:"schedules"`
	Fires     []engine.ScheduleFire `json:"fires"`
	// Webhooks are the names of the webhook triggers the default branch
	// declares, with whether the server's configuration lets them be
	// called.
	Webhooks []WebhookView `json:"webhooks"`
	// GitHook says whether the project takes its Git host's webhooks, and
	// of which kind.
	GitHook string `json:"git_hook,omitempty"`
}

// WebhookView is a webhook trigger as the UI shows it.
type WebhookView struct {
	Name string `json:"name"`
	// Pipeline is the key of the pipeline that declares it; empty for the default one.
	Pipeline   string            `json:"pipeline,omitempty"`
	Ref        string            `json:"ref"`
	Inputs     map[string]string `json:"inputs,omitempty"`
	Configured bool              `json:"configured"`
	Auth       string            `json:"auth,omitempty"` // token or hmac
}

// Schedules lists a project's schedules, as read from its default branch,
// with when each fires next and the recent firings.
func (m *Manager) Schedules(name string) (*SchedulesView, error) {
	p := m.c().projects[name]
	if p == nil {
		return nil, fmt.Errorf("%w: project %s", engine.ErrNotFound, name)
	}
	v := &SchedulesView{Enabled: !p.SchedulesOff, Branch: p.DefaultBranch, Schedules: []ScheduleView{}, Webhooks: []WebhookView{}}
	if p.Hook != nil {
		v.GitHook = p.Hook.Kind
	}
	fires, err := m.eng.ScheduleFires(name)
	if err != nil {
		return nil, err
	}
	v.Fires = fires
	ps := m.schedulesOf(name)
	if ps == nil {
		return v, nil
	}
	v.SHA, v.Problem, v.ReadAt = ps.sha, ps.problem, ps.readAt.UnixMilli()
	now := time.Now()
	for _, x := range ps.list {
		s := x.S
		sv := ScheduleView{Key: x.key(), Pipeline: x.File, Cron: s.Cron, Timezone: s.Timezone, Ref: s.Ref, Inputs: s.Inputs}
		if sv.Timezone == "" {
			sv.Timezone = "UTC"
		}
		if sv.Ref == "" {
			sv.Ref = p.DefaultBranch
		}
		if n := s.Next(now); !n.IsZero() && v.Enabled {
			sv.Next = n.UnixMilli()
		}
		for i := range fires {
			if fires[i].Key == sv.Key {
				f := fires[i]
				sv.Last = &f
				break
			}
		}
		v.Schedules = append(v.Schedules, sv)
	}
	for _, x := range ps.triggers {
		w := x.W
		wv := WebhookView{Name: w.Name, Pipeline: x.File, Ref: w.Ref, Inputs: w.Inputs}
		if wv.Ref == "" {
			wv.Ref = p.DefaultBranch
		}
		if a := p.Triggers[w.Name]; a != nil {
			wv.Configured, wv.Auth = true, "token"
			if a.UsesHMAC() {
				wv.Auth = "hmac"
			}
		}
		v.Webhooks = append(v.Webhooks, wv)
	}
	sort.SliceStable(v.Webhooks, func(i, j int) bool { return v.Webhooks[i].Name < v.Webhooks[j].Name })
	return v, nil
}

// ---- webhook triggers ----

// WebhookRequest is a call to a webhook trigger, already authenticated.
type WebhookRequest struct {
	Project, Name string
	Body          []byte
	// Key is the caller's idempotency key, if it sent one, and BodyHash a
	// hash of the body, to tell a repeat from a different call that reuses
	// the key.
	Key, BodyHash string
}

// ErrKeyReused means an idempotency key came again with a different body.
var ErrKeyReused = errors.New("the idempotency key was used before with a different body")

// StartWebhook starts the run a webhook trigger asks for. The trigger is
// read from the pipeline at the tip of the default branch; the pipeline at
// its ref is what runs. With an idempotency key that was used before (by
// any server), it returns the run the first call started, and repeat true.
func (m *Manager) StartWebhook(ctx context.Context, rq WebhookRequest) (run *engine.RunSummary, repeat bool, err error) {
	p := m.c().projects[rq.Project]
	if p == nil {
		return nil, false, fmt.Errorf("%w: project %s", engine.ErrNotFound, rq.Project)
	}
	if rq.Key != "" {
		if run, err := m.repeated(rq); run != nil || err != nil {
			return run, run != nil, err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	def, err := p.resolve(ctx, "", true)
	if err != nil {
		return nil, false, err
	}
	dlist, err := m.pipelinesAt(ctx, p, def.SHA)
	if err != nil {
		return nil, false, fmt.Errorf("%w: the pipelines on the default branch, which declare the webhooks, cannot be read: %v", engine.ErrConflict, err)
	}
	// The webhook is declared by one pipeline; the pipeline of that key runs.
	var from []pipelineWebhook
	for _, c := range dlist {
		if c.Err != nil {
			continue
		}
		if w := c.Pipeline.On.WebhookNamed(rq.Name); w != nil {
			from = append(from, pipelineWebhook{File: c.Key, Path: c.Path, W: w})
		}
	}
	if len(from) > 1 {
		return nil, false, duplicateWebhook(rq.Name, from)
	}
	if len(from) == 0 {
		// A broken file might have been the one that declares it: say so, rather than that there is none.
		for _, c := range dlist {
			if c.Err != nil {
				return nil, false, fmt.Errorf("%w: the pipeline on the default branch, which declares the webhooks, cannot be read (%s): %v", engine.ErrConflict, nonEmptyPath(c), c.Err)
			}
		}
		return nil, false, fmt.Errorf("%w: the pipeline on the default branch has no webhook called %s", engine.ErrNotFound, rq.Name)
	}
	w, key := from[0].W, from[0].File
	given, err := w.Values(rq.Body)
	if err != nil {
		var ie pipeline.InputErrors
		if errors.As(err, &ie) {
			return nil, false, err
		}
		return nil, false, fmt.Errorf("%w: %v", engine.ErrInvalid, err)
	}
	r := def
	if w.Ref != "" {
		if r, err = p.resolve(ctx, w.Ref, false); err != nil {
			return nil, false, err
		}
	}
	pl := pipelineNamed(dlist, key).Pipeline
	if r.SHA != def.SHA {
		if pl, err = m.pipelineOf(ctx, p, r, key); err != nil {
			return nil, false, err
		}
	}
	pl, libs, vals, rec, err := m.prepare(WithRepository(ctx, rq.Project, r.SHA), rq.Project, pl, given, nil)
	if err != nil {
		return nil, false, startProblem(r, err)
	}
	t := trigger(r, pipeline.EventWebhook, "webhook:"+rq.Name)
	t.Inputs, t.Webhook = vals, rq.Name
	nr := engine.NewRun{Project: rq.Project, Pipeline: pl, Trigger: t, PipelineFile: key, Source: engine.Source{Kind: "git", URL: p.URL, Libraries: libs}}
	if rq.Key != "" {
		nr.Delivery = &engine.Delivery{Hook: rq.Name, Key: rq.Key, BodyHash: rq.BodyHash}
	}
	run, err = m.createRun(ctx, nr, rec)
	if errors.Is(err, engine.ErrAlreadyClaimed) {
		// Another call with the key got there first, a moment ago.
		run, err = m.repeated(rq)
		if run == nil && err == nil {
			err = fmt.Errorf("%w: the idempotency key is being used by another call", engine.ErrConflict)
		}
		return run, run != nil, err
	}
	return run, false, err
}

// repeated returns the run an idempotency key started, if it was used.
func (m *Manager) repeated(rq WebhookRequest) (*engine.RunSummary, error) {
	runID, hash, err := m.eng.DeliveryRun(rq.Project, rq.Name, rq.Key)
	if errors.Is(err, engine.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if hash != rq.BodyHash {
		return nil, fmt.Errorf("%w: %w", engine.ErrConflict, ErrKeyReused)
	}
	return m.eng.Summary(runID)
}

// nonEmptyPath names a pipeline's file for a message.
func nonEmptyPath(c commitPipeline) string {
	if c.Path != "" {
		return c.Path
	}
	return c.label()
}
