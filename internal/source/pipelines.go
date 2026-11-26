package source

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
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
	// Problem says why the file cannot be used as a pipeline, or is empty.
	// A problem belongs to its file alone: the other files are still good.
	Problem string
	// tooBig says the file is larger than pipeline.MaxFileBytes (also a
	// Problem). The default file is read nevertheless, so that its parse
	// reports the size as it always has.
	tooBig bool
	// over says the file is past the limit of maxPipelines files (also a
	// Problem). The files past the limit are one problem together.
	over bool
}

// listGit runs the Git call that lists the pipeline files; tests count it.
var listGit = gitOut

// pipelineFilesAt lists every pipeline file at a commit with one Git call:
// the default pipeline (.launchway/pipeline.yaml, else .yml) first, then the
// files directly in .launchway/pipelines/ by key. It returns an empty list
// when there are none. Only a failure of Git fails the call. A file that
// cannot be a pipeline (a bad key, two files for one key, a nested folder, a
// link, a submodule, too large, or past the limit of maxPipelines files) is
// listed with its Problem, so that one bad file does not hide the others.
//
// Like fileAt, it does not take the mirror's lock; the caller holds it.
func (p *project) pipelineFilesAt(ctx context.Context, sha string) ([]pipelineFile, error) {
	if !pipeline.IsCommitID(sha) {
		return nil, fmt.Errorf("%q is not a commit", sha)
	}
	out, err := listGit(ctx, p.dir, "ls-tree", "-r", "-l", "-z", "--full-tree", sha, "--", PipelinePaths[0], PipelinePaths[1], strings.TrimSuffix(pipelinesDir, "/"))
	if err != nil {
		return nil, err
	}
	var yaml, yml *pipelineFile
	var extra []pipelineFile
	byKey := map[string][]int{}
	for _, entry := range strings.Split(out, "\x00") {
		if entry == "" {
			continue
		}
		meta, file, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 4 {
			return nil, fmt.Errorf("git listed an entry that could not be read: %q", clip(entry))
		}
		f := pipelineFile{Path: file, Blob: fields[2]}
		f.Problem, f.tooBig = entryProblem(file, fields[0], fields[1], fields[3])
		switch {
		case file == PipelinePaths[0]:
			yaml = &f
		case file == PipelinePaths[1]:
			yml = &f
		case strings.HasPrefix(file, pipelinesDir):
			rest := strings.TrimPrefix(file, pipelinesDir)
			ext := path.Ext(rest)
			if ext != ".yaml" && ext != ".yml" {
				continue
			}
			f.Key = strings.TrimSuffix(rest, ext)
			switch {
			case strings.Contains(rest, "/"):
				f.Problem = fmt.Sprintf("%q is in a folder: pipelines go directly in %s", file, pipelinesDir)
			case !nameRe.MatchString(f.Key):
				f.Problem = fmt.Sprintf("%q: %q is not a pipeline key; use lower-case letters, digits and hyphens", file, f.Key)
				if f.Key == "" {
					f.Key = rest
				}
			default:
				byKey[f.Key] = append(byKey[f.Key], len(extra))
			}
			extra = append(extra, f)
		}
	}
	for key, at := range byKey {
		if len(at) > 1 {
			for _, i := range at {
				extra[i].Problem = fmt.Sprintf("%q and %q are both the pipeline %q; keep one", extra[at[0]].Path, extra[at[1]].Path, key)
			}
		}
	}
	sort.Slice(extra, func(i, j int) bool {
		if extra[i].Key != extra[j].Key {
			return extra[i].Key < extra[j].Key
		}
		return extra[i].Path < extra[j].Path
	})
	// The .yml file is the default only when there is no .yaml file.
	var files []pipelineFile
	switch {
	case yaml != nil:
		files = append(files, *yaml)
	case yml != nil:
		files = append(files, *yml)
	}
	files = append(files, extra...)
	for i := maxPipelines; i < len(files); i++ {
		files[i].Problem = fmt.Sprintf("%q is past the limit of %d pipeline files", files[i].Path, maxPipelines)
		files[i].over = true
	}
	return files, nil
}

// entryProblem says why a tree entry cannot be a pipeline file, or returns
// "". Links are never followed and submodules hold no text. The second result
// says the file is too large.
func entryProblem(file, mode, kind, size string) (string, bool) {
	if kind != "blob" || (mode != "100644" && mode != "100755") {
		what := "not a regular file"
		switch mode {
		case "120000":
			what = "a symbolic link"
		case "160000":
			what = "a submodule"
		}
		return fmt.Sprintf("%q is %s: a pipeline must be a regular file", file, what), false
	}
	if n, err := strconv.Atoi(size); err == nil && n > pipeline.MaxFileBytes {
		return fmt.Sprintf("%q is larger than %d KiB", file, pipeline.MaxFileBytes>>10), true
	}
	return "", false
}

// readBlob returns the bytes of a file by Git's ID for them.
func (p *project) readBlob(ctx context.Context, blob string) (string, error) {
	if !blobRe.MatchString(blob) {
		return "", fmt.Errorf("%q is not a Git object ID", clip(blob))
	}
	data, err := gitOut(ctx, p.dir, "cat-file", "blob", blob)
	if err != nil {
		return "", err
	}
	return data, nil
}

// defaultFileAt finds the default pipeline file at a commit and reads it. With
// none it returns ErrNoPipeline and the first of PipelinePaths. Only the
// default counts here: files in .launchway/pipelines/ are not yet read, and
// their problems are not its concern. A default that is a link or a
// submodule is an error.
func (p *project) defaultFileAt(ctx context.Context, sha string) (pipelineFile, string, error) {
	files, err := p.pipelineFilesAt(ctx, sha)
	if err != nil {
		return pipelineFile{}, "", err
	}
	if len(files) == 0 || (files[0].Path != PipelinePaths[0] && files[0].Path != PipelinePaths[1]) {
		return pipelineFile{Path: PipelinePaths[0]}, "", ErrNoPipeline
	}
	if f := files[0]; f.Problem != "" && !f.tooBig {
		return f, "", errors.New(f.Problem)
	}
	text, err := p.readBlob(ctx, files[0].Blob)
	return files[0], text, err
}
