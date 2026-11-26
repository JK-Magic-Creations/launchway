package source

// Starting runs for pushes and pull requests when a repository has several
// pipelines. A change to a ref is read once (one listing of the commit, cached
// parses) and judged once for each pipeline. Each pipeline's outcome is its own
// decision and, if it matches, its own run; a broken pipeline does not stop the
// others.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/redact"
)

// pipelineAct is what is to be done for one pipeline of a change to a ref:
// start a run (nr), or record a decision.
type pipelineAct struct {
	key string
	d   Decision
	nr  *engine.NewRun
	rec *varRecord
}

// said puts a pipeline's name before what is said of it, in a repository that
// has several pipelines.
func said(multi bool, c commitPipeline, text string) string {
	if !multi {
		return text
	}
	return c.label() + ": " + text
}

// settleActs leaves, of the decisions that only say a pipeline was left alone,
// one decision for the whole change when nothing else is to be done: fifty
// pipelines that do not match a push must not push fifty lines into the
// project's decisions. Other decisions and runs are all kept.
func settleActs(ref, sha string, acts []pipelineAct, multi bool) []pipelineAct {
	if !multi {
		return acts
	}
	var kept []pipelineAct
	var ignored []string
	for _, a := range acts {
		if a.nr == nil && a.d.Outcome == "ignored" {
			ignored = append(ignored, a.d.Detail)
			continue
		}
		kept = append(kept, a)
	}
	if len(kept) == 0 && len(ignored) > 0 {
		kept = append(kept, pipelineAct{d: Decision{Ref: ref, SHA: sha, Outcome: "ignored", Detail: strings.Join(ignored, "\n")}})
	}
	return kept
}

// runActs does what was decided, in order, claiming the change once for each
// act: the last claim moves the ref, those before it claim their pipeline of
// this commit alone. A claim another server or an earlier try made is skipped,
// so a poll tried again starts nothing twice. what says in the log what started
// the runs.
func (m *Manager) runActs(ctx context.Context, p *project, change engine.RefChange, acts []pipelineAct, what string) error {
	for i, a := range acts {
		c := change
		c.Spread, c.Pipeline, c.More = len(acts) > 1, a.key, i < len(acts)-1
		d := a.d
		if a.nr != nil {
			a.nr.Push = &c
			run, err := m.createRun(ctx, *a.nr, a.rec)
			switch {
			case errors.Is(err, engine.ErrAlreadyClaimed):
				continue // another server handled it
			case err != nil:
				d.Outcome, d.Detail = "error", said(c.Spread, commitPipeline{Key: a.key}, err.Error())
			default:
				m.log.Info(what+" started a run", "project", p.Name, "ref", change.Ref, "pipeline", a.key, "run", run.Number)
				m.noteForge(ctx, p, change, "started", fmt.Sprintf("run %d", run.Number))
				continue
			}
		}
		if _, err := m.eng.RecordPush(p.Name, c, d); err != nil {
			return err
		}
		m.noteForge(ctx, p, change, d.Outcome, d.Detail)
	}
	return nil
}

// pollPushes starts runs for the branches and tags that moved.
func (m *Manager) pollPushes(ctx context.Context, p *project, refs []Ref, seen map[string]string, seenAt int64) error {
	for _, r := range refs {
		old, known := seen[r.FullRef()]
		if known && old == r.SHA {
			continue
		}
		change := engine.RefChange{Ref: r.FullRef(), Old: old, New: r.SHA, SeenAt: seenAt}
		list, err := m.pipelinesAt(ctx, p, r.SHA)
		if err != nil {
			list = []commitPipeline{{Path: PipelinePaths[0], Err: err}}
		}
		multi := len(list) > 1 || list[0].Key != ""
		acts := make([]pipelineAct, 0, len(list))
		for _, c := range list {
			acts = append(acts, m.pushAct(ctx, p, r, old, c, multi))
		}
		if err := m.runActs(ctx, p, change, settleActs(change.Ref, r.SHA, acts, multi), "push"); err != nil {
			return err
		}
	}
	return nil
}

// pushAct judges one pipeline against a push. The trigger is read before
// templates are expanded, so that a push the pipeline ignores fetches no
// library.
func (m *Manager) pushAct(ctx context.Context, p *project, r Ref, old string, c commitPipeline, multi bool) pipelineAct {
	a := pipelineAct{key: c.Key}
	d := Decision{Ref: r.FullRef(), SHA: r.SHA}
	pl, err := c.Pipeline, c.Err
	var libs []engine.LibrarySource
	var vals map[string]string
	if err == nil && pl.On.MatchPush(branchOf(r), tagOf(r)) {
		pl, libs, vals, a.rec, err = m.prepare(WithRepository(ctx, p.Name, r.SHA), p.Name, pl, nil, nil)
	}
	cs, pathSkip := p.pushPathRule(ctx, pl, err, r, old)
	note := ""
	if c.Key == "" {
		note = p.note(c.From)
	}
	switch {
	case errors.Is(err, ErrNoPipeline):
		d.Outcome, d.Detail = "ignored", "no .launchway/pipeline.yaml at this commit"
	case err != nil:
		what := "the pipeline file has problems"
		if c.From == fromServer {
			what = "the pipeline configured on the server (" + p.Pipeline.what() + ") has problems"
		}
		d.Outcome, d.Detail = "error", said(multi, c, what+":\n"+redact.URLs(err.Error()))
	case !pl.On.MatchPush(branchOf(r), tagOf(r)):
		d.Outcome, d.Detail = "ignored", strings.TrimSpace(sayMulti(multi, c, "the pipeline's push trigger does not match "+r.FullRef(), "its push trigger does not match "+r.FullRef())+" "+note)
	case pathSkip != "":
		d.Outcome, d.Detail = PathRule, pipeline.PathSkipPrefix+pathSkip
	case skipMarker(r.Subject) != "":
		d.Outcome, d.Detail = "ignored", said(multi, c, "the commit message says "+skipMarker(r.Subject)+": no run for this commit (start one by hand if you want it)")
	default:
		t := trigger(r, "push", r.Author)
		t.Inputs, t.Changed = vals, cs
		a.nr = &engine.NewRun{Project: p.Name, Pipeline: pl, Trigger: t, PipelineFile: c.Key,
			Source: engine.Source{Kind: "git", URL: p.URL, Libraries: libs}, Note: strings.TrimSpace(noteOf(multi, c) + note)}
	}
	a.d = d
	return a
}

// noteOf names the pipeline in a run's note, for a repository with several.
func noteOf(multi bool, c commitPipeline) string {
	if !multi {
		return ""
	}
	return c.label() + ". "
}

// sayMulti is one's text for a repository with a single pipeline, and the
// other's, after the pipeline's name, for one with several.
func sayMulti(multi bool, c commitPipeline, single, several string) string {
	if !multi {
		return single
	}
	return said(true, c, several)
}
