package source

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/redact"
)

// maxPipelines is the most pipeline files one commit may hold, the default
// one included.
const maxPipelines = 50

// pipelinesDir is the folder that holds a repository's extra pipelines.
const pipelinesDir = ".launchway/pipelines/"

var blobRe = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// pipelineFile is one pipeline file at a commit.
type pipelineFile struct {
	// Key names the pipeline: empty for the default one, else the file's
	// name without its extension.
	Key string
	// Path is the file's path in the repository.
	Path string
	// Blob is Git's ID of the file's bytes. Two files with the same Blob
	// hold the same text, so a parse of one serves the other.
	Blob string
}

// pipelineFilesAt lists every pipeline file at a commit with one Git call:
// the default pipeline (.launchway/pipeline.yaml, else .yml) first, then the
// files directly in .launchway/pipelines/ by key. It returns an empty list
// when there are none. A file that cannot be a pipeline of its own (a bad
// key, two files for one key, a nested folder, a link, a submodule) is an
// error naming it, as is a commit with more than maxPipelines of them.
//
// Like fileAt, it does not take the mirror's lock; the caller holds it.
func (p *project) pipelineFilesAt(ctx context.Context, sha string) ([]pipelineFile, error) {
	if !pipeline.IsCommitID(sha) {
		return nil, fmt.Errorf("%q is not a commit", sha)
	}
	out, err := gitOut(ctx, p.dir, "ls-tree", "-r", "-z", "--full-tree", sha, "--", PipelinePaths[0], PipelinePaths[1], strings.TrimSuffix(pipelinesDir, "/"))
	if err != nil {
		return nil, errors.New(redact.URLs(err.Error()))
	}
	var def *pipelineFile
	var extra []pipelineFile
	seen := map[string]string{}
	for _, entry := range strings.Split(out, "\x00") {
		if entry == "" {
			continue
		}
		meta, file, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("git listed an entry that could not be read: %q", clip(entry))
		}
		mode, kind, blob := fields[0], fields[1], fields[2]
		f := pipelineFile{Path: file, Blob: blob}
		switch {
		case file == PipelinePaths[0] || file == PipelinePaths[1]:
			if err := regularFile(f, mode, kind); err != nil {
				// The .yml file only counts when there is no .yaml file.
				if file == PipelinePaths[1] {
					continue
				}
				return nil, err
			}
			if file == PipelinePaths[0] || def == nil {
				def = &f
			}
		case strings.HasPrefix(file, pipelinesDir):
			rest := strings.TrimPrefix(file, pipelinesDir)
			ext := path.Ext(rest)
			if ext != ".yaml" && ext != ".yml" {
				continue
			}
			if strings.Contains(rest, "/") {
				return nil, fmt.Errorf("%s is in a folder: pipelines go directly in %s", file, pipelinesDir)
			}
			f.Key = strings.TrimSuffix(rest, ext)
			if !nameRe.MatchString(f.Key) {
				return nil, fmt.Errorf("%s: %q is not a pipeline key; use lower-case letters, digits and hyphens", file, f.Key)
			}
			if err := regularFile(f, mode, kind); err != nil {
				return nil, err
			}
			if other, dup := seen[f.Key]; dup {
				return nil, fmt.Errorf("%s and %s are both the pipeline %q; keep one", other, file, f.Key)
			}
			seen[f.Key] = file
			extra = append(extra, f)
		}
	}
	sort.Slice(extra, func(i, j int) bool { return extra[i].Key < extra[j].Key })
	files := extra
	if def != nil {
		files = append([]pipelineFile{*def}, extra...)
	}
	if len(files) > maxPipelines {
		return nil, fmt.Errorf("there are %d pipeline files; at most %d", len(files), maxPipelines)
	}
	return files, nil
}

// regularFile checks that a tree entry is an ordinary file. Links are never
// followed and submodules hold no text, so neither can be a pipeline.
func regularFile(f pipelineFile, mode, kind string) error {
	if kind == "blob" && (mode == "100644" || mode == "100755") {
		return nil
	}
	what := "not a regular file"
	switch mode {
	case "120000":
		what = "a symbolic link"
	case "160000":
		what = "a submodule"
	case "040000":
		what = "a folder"
	}
	return fmt.Errorf("%s is %s: a pipeline must be a regular file", f.Path, what)
}

// readBlob returns the bytes of a file by Git's ID for them.
func (p *project) readBlob(ctx context.Context, blob string) (string, error) {
	if !blobRe.MatchString(blob) {
		return "", fmt.Errorf("%q is not a Git object ID", clip(blob))
	}
	data, err := gitOut(ctx, p.dir, "cat-file", "blob", blob)
	if err != nil {
		return "", errors.New(redact.URLs(err.Error()))
	}
	return data, nil
}

// defaultFileAt finds the default pipeline file at a commit and reads it. With
// none it returns ErrNoPipeline and the first of PipelinePaths. Only the
// default counts here: files in .launchway/pipelines/ are not yet read.
func (p *project) defaultFileAt(ctx context.Context, sha string) (pipelineFile, string, error) {
	files, err := p.pipelineFilesAt(ctx, sha)
	if err != nil {
		return pipelineFile{}, "", err
	}
	if len(files) == 0 || files[0].Key != "" {
		return pipelineFile{Path: PipelinePaths[0]}, "", ErrNoPipeline
	}
	text, err := p.readBlob(ctx, files[0].Blob)
	return files[0], text, err
}
