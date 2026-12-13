package export

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// Timeout is the deadline of one git command: generous, explicit, the longest kernel/proc allows. A git command of the
// judge reads or writes a local repository and takes seconds.
const Timeout = proc.MaxTimeout

// The ways a history cannot be trusted, and the other failures of the judge's Git operations.
var (
	ErrBaseRef     = errors.New("the base must be refs/heads/main or refs/remotes/<remote>/main")
	ErrNoBase      = errors.New("the base does not resolve: fetch the target branch first")
	ErrNoHead      = errors.New("HEAD does not resolve")
	ErrShallow     = errors.New("this checkout is shallow; fetch the full history")
	ErrReplace     = errors.New("replace refs exist; they can rewrite history, so the judge refuses them")
	ErrGrafts      = errors.New("a grafts file exists; it can rewrite history, so the judge refuses it")
	ErrUncommitted = errors.New("uncommitted changes: the judge judges the committed HEAD, so commit first")
	ErrNotAncestor = errors.New("the tip of the base is not an ancestor of HEAD: rebase on it first")
	ErrNoMergeBase = errors.New("no merge base with the base")
	ErrExists      = errors.New("the directory for an export exists already")
)

func baseRefPattern() *regexp.Regexp {
	return regexp.MustCompile(`^(refs/heads/main|refs/remotes/[^/]+(/[^/]+)*/main)$`)
}

// Git runs git with a neutral configuration: no system or global configuration file, no attributes, hooks, file system
// monitor or replace objects, only local protocols, and no prompt.
type Git struct {
	// Home is the HOME of every git command: a directory of the judge's own.
	Home string
	// Program is the git program, by its absolute path; "git" when empty.
	Program string
}

func (g Git) env(extra ...string) []string {
	return append([]string{
		"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + g.Home, "LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ATTR_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_ALLOW_PROTOCOL=file", "GIT_PROTOCOL_FROM_USER=0", "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/false",
		"SSH_ASKPASS_REQUIRE=never",
	}, extra...)
}

func neutral() []string {
	return []string{"-c", "core.attributesFile=/dev/null", "-c", "core.autocrlf=false", "-c", "core.eol=lf",
		"-c", "core.safecrlf=false", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}
}

// GitError is a git command that failed.
type GitError struct {
	Args   []string
	Stderr string
	Err    error
}

// Error names the command and what it printed.
func (e *GitError) Error() string {
	return "git " + strings.Join(e.Args, " ") + ": " + e.Err.Error() + ": " + strings.TrimSpace(e.Stderr)
}

// Unwrap is the cause.
func (e *GitError) Unwrap() error { return e.Err }

// run runs git in dir with the extra environment and returns what it printed on its standard output. exited says the
// command ran and exited with a non-zero status (as opposed to a failure to run it).
func (g Git) run(ctx context.Context, dir string, env []string, args ...string) (out []byte, exited bool, err error) {
	program := g.Program
	if program == "" {
		program = "git"
	}
	res, err := proc.Run(ctx, proc.Command{Program: program, Args: append(neutral(), args...), Env: g.env(env...), Dir: dir, Timeout: Timeout})
	if err != nil {
		return res.Stdout, res.ExitCode > 0, &GitError{Args: args, Stderr: string(res.Stderr), Err: err}
	}
	return res.Stdout, false, nil
}

func (g Git) line(ctx context.Context, dir string, args ...string) (string, error) {
	out, _, err := g.run(ctx, dir, nil, args...)
	return strings.TrimSpace(string(out)), err
}

// Source is the repository the checkout came from. Only Check, Open and the probe read it.
type Source struct {
	Git Git
	Dir string
}

// Check resolves the base and the head and refuses a history the judge cannot trust. In probe mode (the decision of
// the local end-to-end gate) uncommitted changes are allowed and the base is the merge base with HEAD.
func (s Source) Check(ctx context.Context, baseRef string, probe bool) (base, head string, err error) {
	if !baseRefPattern().MatchString(baseRef) {
		return "", "", fmt.Errorf("%w, not %s", ErrBaseRef, baseRef)
	}
	if err = s.trusted(ctx); err != nil {
		return "", "", err
	}
	if base, err = s.Git.line(ctx, s.Dir, "rev-parse", "--verify", "--quiet", baseRef+"^{commit}"); err != nil {
		return "", "", fmt.Errorf("%w (%s)", ErrNoBase, baseRef)
	}
	if head, err = s.Git.line(ctx, s.Dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		return "", "", ErrNoHead
	}
	if probe {
		if base, err = s.Git.line(ctx, s.Dir, "merge-base", base, head); err != nil {
			return "", "", errors.Join(ErrNoMergeBase, err)
		}
		return base, head, nil
	}
	dirty, err := s.Git.line(ctx, s.Dir, "status", "--porcelain", "--untracked-files=no")
	if err != nil || dirty != "" {
		return "", "", errors.Join(ErrUncommitted, err)
	}
	if _, _, err = s.Git.run(ctx, s.Dir, nil, "merge-base", "--is-ancestor", base, head); err != nil {
		return "", "", ErrNotAncestor
	}
	return base, head, nil
}

// trusted refuses a shallow history, replace refs and grafts.
func (s Source) trusted(ctx context.Context) error {
	if shallow, err := s.Git.line(ctx, s.Dir, "rev-parse", "--is-shallow-repository"); err != nil || shallow != "false" {
		return errors.Join(ErrShallow, err)
	}
	if refs, err := s.Git.line(ctx, s.Dir, "for-each-ref", "refs/replace"); err != nil || refs != "" {
		return errors.Join(ErrReplace, err)
	}
	return s.noGrafts(ctx)
}

func (s Source) noGrafts(ctx context.Context) error {
	for _, which := range []string{"--absolute-git-dir", "--git-common-dir"} {
		dir, err := s.Git.line(ctx, s.Dir, "rev-parse", which)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(s.Dir, dir)
		}
		if _, err := os.Lstat(filepath.Join(dir, "info", "grafts")); err == nil {
			return ErrGrafts
		}
	}
	return nil
}

func (s Source) gitDir(ctx context.Context) (string, error) {
	return s.Git.line(ctx, s.Dir, "rev-parse", "--absolute-git-dir")
}

// Tree lists every file of a revision of the source repository (the probe's working tree).
func (s Source) Tree(ctx context.Context, rev string) ([]Entry, error) {
	out, _, err := s.Git.run(ctx, s.Dir, nil, "ls-tree", "-r", "-z", "--full-tree", rev)
	if err != nil {
		return nil, err
	}
	return parseTree(out)
}

// Show returns the content of a file of a revision of the source repository, and whether the file is there.
func (s Source) Show(ctx context.Context, rev, path string) ([]byte, bool, error) {
	if _, exited, err := s.Git.run(ctx, s.Dir, nil, "cat-file", "-e", rev+":"+path); err != nil {
		if exited {
			return nil, false, nil
		}
		return nil, false, err
	}
	out, _, err := s.Git.run(ctx, s.Dir, nil, "cat-file", "blob", rev+":"+path)
	return out, err == nil, err
}

// WorkingTree writes the working tree (HEAD and every change on disk, untracked files included) as a tree object, using
// a temporary index of the judge's, and returns its name.
func (s Source) WorkingTree(ctx context.Context, head, index string) (string, error) {
	env := []string{"GIT_INDEX_FILE=" + index}
	for _, args := range [][]string{{"read-tree", head}, {"add", "-A"}} {
		if _, _, err := s.Git.run(ctx, s.Dir, env, args...); err != nil {
			return "", err
		}
	}
	out, _, err := s.Git.run(ctx, s.Dir, env, "write-tree")
	return strings.TrimSpace(string(out)), err
}

// parseTree reads `ls-tree -r -z` output: "mode type object TAB path" records ended by NUL.
func parseTree(out []byte) ([]Entry, error) {
	var entries []Entry
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, path, ok := bytes.Cut(rec, []byte{'\t'})
		fields := strings.Fields(string(meta))
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("an ls-tree record the judge cannot read: %q", rec)
		}
		entries = append(entries, Entry{Mode: fields[0], Type: fields[1], Object: fields[2], Path: string(path)})
	}
	return entries, nil
}
