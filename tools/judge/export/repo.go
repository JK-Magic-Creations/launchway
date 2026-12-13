package export

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Repo is the judge's own bare repository, made in its state directory before any run.
type Repo struct {
	git  Git
	dir  string
	work string
}

// Open makes the judge's repository in state (judge.git) and copies the base and the head of the source into it, as
// refs/heads/main and refs/heads/change. Its attributes file resets every attribute: the change's .gitattributes is
// data, never honoured.
func Open(ctx context.Context, src Source, state, base, head string) (*Repo, error) {
	from, err := src.gitDir(ctx)
	if err != nil {
		return nil, err
	}
	r := &Repo{git: src.Git, dir: filepath.Join(state, "judge.git"), work: filepath.Join(state, "export")}
	if _, _, err := r.git.run(ctx, state, nil, "init", "-q", "--bare", r.dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(r.dir, "info"), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(r.dir, "info", "attributes"), []byte("* diff -filter -ident -text -eol -working-tree-encoding\n"), 0o600); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(r.work, 0o700); err != nil {
		return nil, err
	}
	if _, _, err := r.do(ctx, nil, "fetch", "-q", "--no-tags", from, head+":refs/heads/change", base+":refs/heads/main"); err != nil {
		return nil, fmt.Errorf("the history could not be copied into the judge's own repository: %w", err)
	}
	return r, nil
}

func (r *Repo) do(ctx context.Context, env []string, args ...string) ([]byte, bool, error) {
	return r.git.run(ctx, r.work, env, append([]string{"--git-dir=" + r.dir}, args...)...)
}

// Objects is the object directory of the judge's repository, which an export with history names as its alternate.
func (r *Repo) Objects() string { return filepath.Join(r.dir, "objects") }

// Tree lists every file of a revision.
func (r *Repo) Tree(ctx context.Context, rev string) ([]Entry, error) {
	out, _, err := r.do(ctx, nil, "ls-tree", "-r", "-z", "--full-tree", rev)
	if err != nil {
		return nil, err
	}
	return parseTree(out)
}

// Show returns the content of a file of a revision, and whether the file is there.
func (r *Repo) Show(ctx context.Context, rev, path string) ([]byte, bool, error) {
	if _, exited, err := r.do(ctx, nil, "cat-file", "-e", rev+":"+path); err != nil {
		if exited {
			return nil, false, nil
		}
		return nil, false, err
	}
	out, _, err := r.do(ctx, nil, "cat-file", "blob", rev+":"+path)
	return out, err == nil, err
}

// Blob is the content of a file object, as an Entry names it.
func (r *Repo) Blob(ctx context.Context, object string) ([]byte, error) {
	out, _, err := r.do(ctx, nil, "cat-file", "blob", object)
	return out, err
}

// Object is the name of the object at path in a revision (a tree for a directory), and whether there is one.
func (r *Repo) Object(ctx context.Context, rev, path string) (string, bool, error) {
	out, exited, err := r.do(ctx, nil, "rev-parse", "--verify", "--quiet", rev+":"+path)
	if exited {
		return "", false, nil
	}
	return strings.TrimSpace(string(out)), err == nil, err
}

// Roots are the commits with no parent that rev descends from, sorted: what identifies the repository's history.
func (r *Repo) Roots(ctx context.Context, rev string) ([]string, error) {
	out, _, err := r.do(ctx, nil, "rev-list", "--max-parents=0", rev)
	if err != nil {
		return nil, err
	}
	roots := strings.Fields(string(out))
	slices.Sort(roots)
	return roots, nil
}

// Diff is the full diff of the paths between two revisions: renames found, every byte as text, no external program, no
// conversion.
func (r *Repo) Diff(ctx context.Context, base, head string, paths []string) ([]byte, error) {
	args := []string{"-c", "diff.noprefix=false", "-c", "diff.mnemonicPrefix=false", "-c", "core.quotePath=false",
		"diff", "-M", "--raw", "--patch", "--text", "--no-textconv", "--no-ext-diff", "--full-index", "--no-color",
		"--ignore-submodules=none", base, head, "--"}
	for _, p := range paths {
		args = append(args, ":(literal)"+p)
	}
	out, _, err := r.git.run(ctx, r.work, nil, append([]string{"--git-dir=" + r.dir}, args...)...)
	return out, err
}

// History makes an export a repository too, for the gates that read history: refs/heads/change is Head (and HEAD),
// refs/heads/main is Base, and the objects are read through Objects, the path at which the judge's object directory is
// mounted where the export is used.
type History struct {
	Base, Head string
	Objects    string
}

// Export writes the entries into dir, which must not exist: through an index of the judge's, with checkout-index, so
// no attribute, filter or conversion applies. With h, dir/.git is a repository made of plain files.
func (r *Repo) Export(ctx context.Context, dir string, entries []Entry, h *History) error {
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrExists, dir)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	index, err := os.CreateTemp(r.work, "index.")
	if err != nil {
		return err
	}
	name := index.Name()
	if err := errors.Join(index.Close(), os.Remove(name)); err != nil {
		return err
	}
	if err := r.checkout(ctx, dir, name, entries); err != nil {
		return errors.Join(err, removeIfThere(name))
	}
	if err := removeIfThere(name); err != nil {
		return err
	}
	if h == nil {
		return nil
	}
	return writeHistory(filepath.Join(dir, ".git"), *h)
}

// fill adds the entries to the index, a batch of them in each command (kernel/proc gives a command no input, so the
// entries are arguments).
// checkout writes the entries into dir through the index file index.
func (r *Repo) checkout(ctx context.Context, dir, index string, entries []Entry) error {
	env := []string{"GIT_INDEX_FILE=" + index}
	if err := r.fill(ctx, env, entries); err != nil || len(entries) == 0 {
		return err
	}
	_, _, err := r.do(ctx, env, "--work-tree="+dir, "checkout-index", "-a", "-f", "-q")
	return err
}

// removeIfThere removes a file that may not exist.
func removeIfThere(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (r *Repo) fill(ctx context.Context, env []string, entries []Entry) error {
	const batch = 300
	for len(entries) > 0 {
		n := min(batch, len(entries))
		args := []string{"update-index", "--add"}
		for _, e := range entries[:n] {
			args = append(args, "--cacheinfo", e.Mode+","+e.Object+","+e.Path)
		}
		if _, _, err := r.do(ctx, env, args...); err != nil {
			return err
		}
		entries = entries[n:]
	}
	return nil
}

func writeHistory(git string, h History) error {
	files := map[string]string{
		"HEAD":                    "ref: refs/heads/change\n",
		"config":                  "[core]\n\trepositoryformatversion = 0\n\tbare = false\n",
		"refs/heads/change":       h.Head + "\n",
		"refs/heads/main":         h.Base + "\n",
		"objects/info/alternates": h.Objects + "\n",
	}
	for name, body := range files {
		p := filepath.Join(git, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			return err
		}
	}
	return os.MkdirAll(filepath.Join(git, "refs", "tags"), 0o750)
}
