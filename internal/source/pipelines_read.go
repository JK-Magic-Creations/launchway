package source

import (
	"context"
	"errors"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// checkPipelineKey refuses a pipeline key that could not name a file: empty
// is the default pipeline and always fine.
func checkPipelineKey(key string) error {
	if key != "" && !nameRe.MatchString(key) {
		return fmt.Errorf("%w: %q is not a pipeline key; use lower-case letters, digits and hyphens (up to 63)", engine.ErrInvalid, clip(key))
	}
	return nil
}

// keyedPath is where the pipeline of a key is kept.
func keyedPath(key string) string { return pipelinesDir + key + ".yaml" }

// fileOf finds one pipeline file at a commit and reads it: key "" is the
// default file. With no such file it returns ErrNoPipeline and the path the
// file would have. A file with a problem (other than being large, which its
// parse reports) is an error.
func (p *project) fileOf(ctx context.Context, sha, key string) (string, string, error) {
	if key == "" {
		f, text, err := p.defaultFileAt(ctx, sha)
		return f.Path, text, err
	}
	files, err := p.pipelineFilesAt(ctx, sha)
	if err != nil {
		return "", "", err
	}
	for _, f := range files {
		if f.Key != key || f.Path == PipelinePaths[0] || f.Path == PipelinePaths[1] {
			continue
		}
		if f.Problem != "" && !f.tooBig {
			return f.Path, "", errors.New(f.Problem)
		}
		text, err := p.readBlob(ctx, f.Blob)
		return f.Path, text, err
	}
	return keyedPath(key), "", ErrNoPipeline
}

// ReadPipeline returns a pipeline file at a commit, for showing in the UI:
// the file named by key, which is a run's pipeline_file ("" is the default).
func (m *Manager) ReadPipeline(ctx context.Context, name, sha, key string) (string, error) {
	p := m.c().projects[name]
	if p == nil {
		return "", fmt.Errorf("%w: project %s", engine.ErrNotFound, name)
	}
	if err := checkPipelineKey(key); err != nil {
		return "", err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, text, err := p.fileOf(ctx, sha, key)
	return text, err
}

// PipelineInfo is one pipeline file of a repository, in brief.
type PipelineInfo struct {
	Key  string `json:"key"` // empty for the default pipeline
	Path string `json:"path"`
	// Name is the pipeline's own name: field, empty when the file has a
	// problem.
	Name string `json:"name"`
	// Triggers lists the kinds of event that start it: push, pull_request,
	// schedule, webhook.
	Triggers []string `json:"triggers"`
	// Problem says why the file cannot be used, or is empty.
	Problem string `json:"problem,omitempty"`
}

// ListPipelines lists every pipeline file at the tip of a branch or tag (the
// default branch if ref is empty), the default pipeline first. A file that
// cannot be used is listed with its Problem.
func (m *Manager) ListPipelines(ctx context.Context, name, ref string) ([]PipelineInfo, error) {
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
	return p.pipelineInfos(ctx, r.SHA)
}

// pipelineInfos is ListPipelines at a commit.
func (p *project) pipelineInfos(ctx context.Context, sha string) ([]PipelineInfo, error) {
	files, err := p.pipelineFilesAt(ctx, sha)
	if err != nil {
		return nil, err
	}
	out := make([]PipelineInfo, 0, len(files))
	for _, f := range files {
		info := PipelineInfo{Key: f.Key, Path: f.Path, Triggers: []string{}, Problem: f.Problem}
		if f.Problem == "" {
			text, err := p.readBlob(ctx, f.Blob)
			if err == nil {
				var pl *pipeline.Pipeline
				if pl, err = p.parses.parse(f.Blob, text); err == nil {
					info.Name, info.Triggers = pl.Name, triggerKinds(pl.On)
				}
			}
			if err != nil {
				info.Problem = fmt.Sprintf("%q: %s", f.Path, err)
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// triggerKinds names the kinds of event a pipeline starts on.
func triggerKinds(t pipeline.Triggers) []string {
	k := []string{}
	if t.Push != nil {
		k = append(k, "push")
	}
	if t.PullRequest != nil {
		k = append(k, "pull_request")
	}
	if len(t.Schedule) > 0 {
		k = append(k, "schedule")
	}
	if len(t.Webhook) > 0 {
		k = append(k, "webhook")
	}
	return k
}
