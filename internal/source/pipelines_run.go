package source

// The pipelines a commit runs. A repository has a default pipeline and may have
// more in .launchway/pipelines/ (see pipelines.go). Everything that starts runs
// asks for all of them at once: one listing of the commit, and a parse of each
// file that the cache has not parsed already.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// commitPipeline is one pipeline of a commit, parsed, or the problem that keeps
// it from being one.
type commitPipeline struct {
	// Key names the pipeline: empty for the default one.
	Key string
	// Path is the file's path in the repository.
	Path string
	// Pipeline is the parse, unexpanded; nil when Err is set. It is a copy
	// that the caller may change.
	Pipeline *pipeline.Pipeline
	// From says whether it is the repository's file or the project's
	// configured pipeline, which only the default can be.
	From pipelineSource
	// Err is why the file is not a usable pipeline: pipeline.Problems for a
	// file that does not parse, ErrNoPipeline for a repository with nothing.
	// It belongs to this pipeline alone.
	Err error
	// Over marks the one entry that stands for all the files past the limit
	// of maxPipelines: its Err names how many, and none of them runs.
	Over bool
}

// overKey is the key of the entry that stands for the files past the limit. No
// file can have it: it is not a pipeline key.
const overKey = "~over"

// label names the pipeline in words, for a repository that has several.
func (c commitPipeline) label() string {
	if c.Over {
		return "the pipeline files past the limit"
	}
	if c.Key == "" {
		return "the default pipeline"
	}
	return "the pipeline " + c.Key
}

// pipelinesAt returns every pipeline at a commit: the default first, if the
// commit has one. A repository with no pipeline file at all has the default
// only, as the project's configured pipeline or with ErrNoPipeline, as ever. A
// repository that has only extra pipelines has no default one. Only a failure
// of Git, or of reading the listing, is an error; a broken file is listed with
// its own Err. Without schema 70 the extra pipelines are left out, because a
// push could not be claimed for each of them.
//
// Like parsedAt, it needs the project's lock.
func (m *Manager) pipelinesAt(ctx context.Context, p *project, sha string) ([]commitPipeline, error) {
	files, err := p.pipelineFilesAt(ctx, sha)
	if err != nil {
		return nil, err
	}
	if !m.eng.PipelinePushes() {
		// The default, if there is one, is first.
		files = files[:min(len(files), 1)]
		if len(files) == 1 && files[0].Key != "" {
			files = nil
		}
	}
	if len(files) == 0 {
		pl, from, err := p.parsedAt(ctx, sha)
		return []commitPipeline{{Path: PipelinePaths[0], Pipeline: pl, From: from, Err: err}}, nil
	}
	out := make([]commitPipeline, 0, len(files))
	var over []string
	for _, f := range files {
		if f.over {
			over = append(over, f.Path)
			continue
		}
		c := commitPipeline{Key: f.Key, Path: f.Path, From: fromFile}
		switch {
		case f.Problem != "" && !f.tooBig:
			c.Err = errors.New(f.Problem)
		default:
			c.Pipeline, c.Err = p.parseFile(ctx, f)
		}
		out = append(out, c)
	}
	if len(over) > 0 {
		// One problem for all of them: a repository with a thousand files must not make a thousand decisions.
		out = append(out, commitPipeline{Key: overKey, Path: overKey, Over: true, Err: fmt.Errorf("%d pipeline files are past the limit of %d and are not used, among them %q", len(over), maxPipelines, over[0])})
	}
	return out, nil
}

// parseFile parses a pipeline file by its content: the cache's answer if it has
// one, else the file's text is read and parsed.
func (p *project) parseFile(ctx context.Context, f pipelineFile) (*pipeline.Pipeline, error) {
	if pl, err, ok := p.parses.lookup(f.Blob); ok {
		return pl, err
	}
	text, err := p.readBlob(ctx, f.Blob)
	if err != nil {
		return nil, err
	}
	return p.parses.parse(f.Blob, text)
}

// pipelineNamed finds the pipeline with a key in a commit's pipelines, or nil.
func pipelineNamed(list []commitPipeline, key string) *commitPipeline {
	for i := range list {
		if list[i].Key == key {
			return &list[i]
		}
	}
	return nil
}

// missingPipeline is the error for a key the commit has no pipeline for.
// The key is one checkPipelineKey passed, so it is short and plain.
func missingPipeline(r Ref, key string) error {
	return fmt.Errorf("%w: %s at %s has no pipeline %q (it would be .launchway/pipelines/%s.yaml)", engine.ErrNotFound, r.Name, short(r.SHA), key, key)
}

// pipelineOf returns the parsed pipeline of one key at a ref's commit, or the
// error a person starting it should be told: a problem with the file, or that
// the commit has no such pipeline.
func (m *Manager) pipelineOf(ctx context.Context, p *project, r Ref, key string) (*pipeline.Pipeline, error) {
	if err := checkPipelineKey(key); err != nil {
		return nil, err
	}
	list, err := m.pipelinesAt(ctx, p, r.SHA)
	if err != nil {
		return nil, startProblem(r, err)
	}
	c := pipelineNamed(list, key)
	switch {
	case c == nil && key == "":
		return nil, startProblem(r, ErrNoPipeline)
	case c == nil:
		return nil, missingPipeline(r, key)
	case c.Err != nil:
		return nil, startProblem(r, c.Err)
	}
	return c.Pipeline, nil
}
