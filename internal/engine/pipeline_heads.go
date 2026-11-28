package engine

import "github.com/jk-magic-creations/launchway/internal/store"

// PipelineKey names a pipeline: a Repository and the key of its pipeline file ("" is the default one).
type PipelineKey = store.PipelineKey

// PipelineHead is one pipeline with its newest Flight; Run is nil for a pipeline that has never run.
type PipelineHead struct {
	PipelineKey
	Run *RunSummary `json:"run"`
}

// PipelineHeads reads a page of pipelines in the order of (Repository, file) after the cursor, each with its newest
// run (steps included). projects and pairs say which pipelines count (see store.PipelineHeads).
func (e *Engine) PipelineHeads(projects []string, pairs []PipelineKey, after *PipelineKey, limit int) ([]PipelineHead, error) {
	heads, err := store.PipelineHeads(e.db, projects, pairs, after, limit)
	if err != nil {
		return nil, err
	}
	runs := make([]*RunSummary, 0, len(heads))
	out := make([]PipelineHead, 0, len(heads))
	for _, h := range heads {
		r, err := e.runSummary(h.Run)
		if err != nil {
			return nil, err
		}
		runs = append(runs, r)
		out = append(out, PipelineHead{PipelineKey: h.PipelineKey, Run: r})
	}
	if err := e.attachBriefs(runs); err != nil {
		return nil, err
	}
	return out, nil
}
