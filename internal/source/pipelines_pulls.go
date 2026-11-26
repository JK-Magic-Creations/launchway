package source

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/redact"
)

// pullGate says whether the default branch's pipeline of one key asks for pull
// requests, and if not, why in words.
type pullGate struct {
	on     bool
	why    string
	filter *pipeline.PullRequestTrigger // its into, which says which target branches may run
}

// pullGates reads, for each pipeline at the tip of the project's default
// branch, whether it asks for pull requests. A pipeline the default branch does
// not have has no gate: its key is not in the map, and gateOf says why.
type pullGates struct {
	base  string // why no pipeline has a gate, if so
	named map[string]pullGate
	where string // "the default branch, main,"
}

func (g pullGates) gateOf(key string) pullGate {
	if g.base != "" {
		return pullGate{why: g.base}
	}
	if x, ok := g.named[key]; ok {
		return x
	}
	if key == "" {
		return pullGate{why: g.where + " has no pipeline"}
	}
	return pullGate{why: g.where + " has no pipeline " + key}
}

// pullRequestsOn reads the gates of the project's default branch: the
// pipelines there, which have been reviewed, decide whether a pull request may
// run a pipeline of the same key. It also keeps their on.pull_request.into,
// which says which target branches the project's pull requests may have.
func (m *Manager) pullRequestsOn(ctx context.Context, p *project, refs []Ref) pullGates {
	g := pullGates{where: "the default branch, " + p.DefaultBranch + ",", named: map[string]pullGate{}}
	for _, r := range refs {
		if r.Kind != "branch" || r.Name != p.DefaultBranch {
			continue
		}
		list, err := m.pipelinesAt(ctx, p, r.SHA)
		if err != nil {
			g.base = g.where + " has problems"
			return g
		}
		for _, c := range list {
			switch {
			case errors.Is(c.Err, ErrNoPipeline):
				g.base = g.where + " has no pipeline"
			case c.Err != nil:
				g.named[c.Key] = pullGate{why: "the pipeline on " + strings.TrimSuffix(g.where, ",") + ", has problems"}
			case !c.Pipeline.On.MatchPullRequest():
				g.named[c.Key] = pullGate{why: "the pipeline on " + strings.TrimSuffix(g.where, ",") + ", does not ask for them"}
			default:
				g.named[c.Key] = pullGate{on: true, filter: c.Pipeline.On.PullRequest}
			}
		}
		return g
	}
	g.base = "the default branch, " + p.DefaultBranch + ", does not exist"
	return g
}

// pullRequestsWait records that a pull request waits for something, which does
// not claim the change: the next poll looks at the head again.
func (m *Manager) pullRequestsWait(p *project, r Ref, why string) error {
	return m.eng.RecordDecision(p.Name, Decision{Ref: r.FullRef(), SHA: r.SHA, Outcome: "waiting", Detail: why})
}

// pollPullRequests starts runs for pull requests that were opened or whose
// head moved, as Git hosts publish them: refs/pull/<n>/head.
//
// The rule:
//
//   - The first time a server that knows pull requests looks at a project
//     (the project is new, or it was watched by an older version), every
//     pull request's head is recorded and nothing runs. Git hosts keep
//     these refs after a pull request is closed or merged, so otherwise
//     every old pull request would run at once.
//   - After that, a pull request whose head is new or has moved runs each
//     pipeline that asks for pull requests (on: { pull_request: {} }) in the
//     pipeline at the tip of the project's default branch with the same key,
//     and in the pipeline at the pull request's head, which is what runs. The
//     default branch decides because it has been reviewed: a pull request
//     cannot turn pull-request runs on for itself.
//   - The heads of pull requests that do not run are still recorded, so
//     turning pull requests on later does not run the old ones either.
//
// Like pushes, each change is acted on by one server, through the
// database, once for each pipeline.
func (m *Manager) pollPullRequests(ctx context.Context, p *project, refs, pulls []Ref, seen map[string]string, seenAt int64) error {
	if _, ok := seen[engine.PullRequestsSeeded]; !ok {
		all := make(map[string]string, len(pulls)+1)
		for _, r := range pulls {
			all[r.FullRef()] = r.SHA
		}
		all[engine.PullRequestsSeeded] = ""
		return m.eng.SeedRefs(p.Name, all, seenAt)
	}
	var gates *pullGates
	for _, r := range pulls {
		old, known := seen[r.FullRef()]
		if known && old == r.SHA {
			continue
		}
		if gates == nil {
			g := m.pullRequestsOn(ctx, p, refs)
			gates = &g
		}
		if err := m.pullRequest(ctx, p, refs, r, engine.RefChange{Ref: r.FullRef(), Old: old, New: r.SHA, SeenAt: seenAt}, *gates); err != nil {
			return err
		}
	}
	return nil
}

// pullRequest acts on one pull request head: it judges the head's pipelines,
// one by one, and does what each calls for.
func (m *Manager) pullRequest(ctx context.Context, p *project, refs []Ref, r Ref, change engine.RefChange, gates pullGates) error {
	n, _ := strconv.Atoi(r.Name)
	// A host that keeps the project's code says who opened the pull request and
	// whether it is from a fork; without its answer a pull request does not run.
	meta, fromHost, merr := m.pullMeta(ctx, p.Name, n, r.SHA)
	if merr != nil {
		return m.pullRequestsWait(p, r, fmt.Sprintf("waiting: pull request #%d is not run until the host says whether it is from a fork (%s)", n, clipLine(redact.URLs(merr.Error()))))
	}
	// One restriction for both ways a pull request can be known to come from a fork: a hosted repository's
	// fork gate and an outside host's own flag. Either way the run takes the default branch's pipelines.
	fork, pipelineAt, restr := m.pullFork(ctx, p, refs, r, n, fromHost && meta.Fork)
	list, err := m.pipelinesAt(ctx, p, pipelineAt)
	if err != nil {
		list = []commitPipeline{{Path: PipelinePaths[0], Err: err}}
	}
	multi := len(list) > 1 || list[0].Key != ""
	var acts []pipelineAct
	for _, c := range list {
		a, wait := m.pullAct(ctx, p, r, c, multi, pullCase{n: n, meta: meta, fromHost: fromHost, fork: fork, restr: restr, gate: gates.gateOf(c.Key)})
		if wait != "" {
			// Not claimed: the next poll looks at this head again, and it runs once the wait is over.
			return m.pullRequestsWait(p, r, wait)
		}
		if a != nil {
			acts = append(acts, *a)
		}
	}
	if len(acts) == 0 {
		// Nobody asked for pull requests: just record the head.
		_, err := m.eng.MoveRef(p.Name, change)
		return err
	}
	return m.runActs(ctx, p, change, settleActs(change.Ref, r.SHA, acts, multi), "pull request")
}

// pullCase is what is known of a pull request when one of its pipelines is judged.
type pullCase struct {
	n        int
	meta     PullRequestInfo
	fromHost bool
	fork     ForkVerdict
	restr    *engine.RestrictedEvent
	gate     pullGate
}

// pullAct judges one pipeline against a pull request. It returns nothing for a
// pipeline nobody asked to run, and a reason to wait if the pull request cannot
// be judged yet.
func (m *Manager) pullAct(ctx context.Context, p *project, r Ref, c commitPipeline, multi bool, pc pullCase) (*pipelineAct, string) {
	a := pipelineAct{key: c.Key}
	d := Decision{Ref: r.FullRef(), SHA: r.SHA}
	pl, err := c.Pipeline, c.Err
	asks := err == nil && pl.On.MatchPullRequest()
	note := ""
	if c.Key == "" {
		note = p.note(c.From)
	}
	if !pc.gate.on {
		if !asks {
			return nil, ""
		}
		a.d = Decision{Ref: d.Ref, SHA: d.SHA, Outcome: "ignored", Detail: said(multi, c, "the pull request's pipeline asks for pull requests, but "+pc.gate.why+
			"; pull requests run once the default branch's pipeline has on: { pull_request: {} }")}
		return &a, ""
	}
	var libs []engine.LibrarySource
	var vals map[string]string
	if asks {
		pl, libs, vals, a.rec, err = m.prepare(WithRepository(ctx, p.Name, r.SHA), p.Name, pl, nil, nil)
	}
	switch {
	case errors.Is(err, ErrNoPipeline):
		d.Outcome, d.Detail = "ignored", "no .launchway/pipeline.yaml at the pull request's head"
	case err != nil:
		what := "the pipeline file at the pull request's head has problems"
		if c.From == fromServer {
			what = fmt.Sprintf("the pipeline configured on the server (%s@%s, template %s) has problems",
				p.Pipeline.Library, p.Pipeline.Version, p.Pipeline.Template)
		}
		d.Outcome, d.Detail = "error", said(multi, c, what+":\n"+redact.URLs(err.Error()))
	case !asks:
		d.Outcome, d.Detail = "ignored", strings.TrimSpace(said(multi, c, "the pipeline at the pull request's head does not ask for pull requests")+" "+note)
	case pc.fork.Wait != "":
		return nil, pc.fork.Wait
	default:
		return m.pullRun(ctx, p, r, c, multi, pc, a, pl, libs, vals, note)
	}
	a.d = d
	return &a, ""
}

// pullRun judges a pipeline that asks for this pull request and may run: the
// target branch it names, and the files it changes.
func (m *Manager) pullRun(ctx context.Context, p *project, r Ref, c commitPipeline, multi bool, pc pullCase, a pipelineAct, pl *pipeline.Pipeline,
	libs []engine.LibrarySource, vals map[string]string, note string) (*pipelineAct, string) {
	d := Decision{Ref: r.FullRef(), SHA: r.SHA}
	// The default branch's pipeline says whether to filter by the branch the
	// pull request targets; only the project's forge can say which that is,
	// and without it nothing runs.
	into := m.pullRequestInto(ctx, p, pc.n, r.SHA, pc.gate.filter)
	if into.Wait != "" {
		return nil, into.Wait
	}
	if into.Reject != "" {
		a.d = Decision{Ref: d.Ref, SHA: d.SHA, Outcome: "ignored", Detail: said(multi, c, into.Reject)}
		return &a, ""
	}
	cs := p.pullChange(ctx, into.Target, r.SHA)
	if why := pathRule(pl.On.PullRequestPaths(), cs); why != "" {
		a.d = Decision{Ref: d.Ref, SHA: d.SHA, Outcome: PathRule, Detail: pipeline.PathSkipPrefix + why}
		return &a, ""
	}
	t := trigger(r, pipeline.EventPullRequest, r.Author)
	t.Changed = cs
	t.PullRequest = pc.n
	t.Fork = pc.fork.Fork
	if pc.fromHost {
		t.PullRequestTitle, t.PullRequestAuthor, t.PullRequestURL = pc.meta.Title, pc.meta.Author, pc.meta.URL
		t.PullRequestDraft = pc.meta.Draft
	}
	t.PullRequestInto = into.Target
	t.Inputs = vals
	a.nr = &engine.NewRun{Project: p.Name, Pipeline: pl, Trigger: t, PipelineFile: c.Key,
		Source: engine.Source{Kind: "git", URL: p.URL, Libraries: libs}, Note: strings.TrimSpace(noteOf(multi, c) + pullNote(note, into)),
		PullRequestSecrets: p.PullRequestSecrets, Restricted: pc.restr}
	return &a, ""
}
