package source

// What the run form of a pipeline needs from a repository: the pipeline at a
// ref, and the Sortie that runs one of its lookup steps to make an option list.

import (
	"context"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// FormPipeline reads the pipeline of one key (empty is the default) at a branch
// or tag, as a form needs it: parsed, with its inputs, not bound to values.
func (m *Manager) FormPipeline(ctx context.Context, name, ref, key string) (*pipeline.Pipeline, error) {
	p := m.c().projects[name]
	if p == nil {
		return nil, fmt.Errorf("%w: project %s", engine.ErrNotFound, name)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.resolve(ctx, ref, false)
	if err != nil {
		return nil, err
	}
	return m.pipelineOf(ctx, p, r, key)
}

// StartLookup starts the Sortie that runs a lookup step: a Sortie of its own,
// of that one step, with the answers so far as its inputs. The step runs on a
// Station like any other, with its timeout; the form reads its outputs when it
// ends. The inputs it is given are not checked as a Sortie's are: a form asks
// before everything is answered.
func (m *Manager) StartLookup(ctx context.Context, project, ref, key, step, actor string, answers map[string]string) (string, error) {
	p := m.c().projects[project]
	if p == nil {
		return "", fmt.Errorf("%w: project %s", engine.ErrNotFound, project)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.resolve(ctx, ref, false)
	if err != nil {
		return "", err
	}
	pl, err := m.pipelineOf(ctx, p, r, key)
	if err != nil {
		return "", err
	}
	lp, err := pipeline.LookupRun(pl, step)
	if err != nil {
		return "", fmt.Errorf("%w: %v", engine.ErrNotFound, err)
	}
	vals := pipeline.LookupAnswers(pl, lp.Steps[0], answers)
	lp.Inputs = pipeline.OptionalInputs(pl)
	for _, in := range lp.Inputs {
		if _, ok := vals[in.Name]; !ok {
			in.Default = nil // only what the step reads is given; the rest is empty
		}
	}
	x, libs, vals2, rec, err := m.prepare(WithRepository(ctx, project, r.SHA), project, lp, vals, nil)
	if err != nil {
		return "", startProblem(r, err)
	}
	t := trigger(r, pipeline.EventLookup, actor)
	t.Inputs = vals2
	nr := engine.NewRun{Project: project, Pipeline: x, Trigger: t, PipelineFile: key, Source: engine.Source{Kind: "git", URL: p.URL, Libraries: libs}}
	run, err := m.createRun(ctx, nr, rec)
	if err != nil {
		return "", err
	}
	return run.ID, nil
}
