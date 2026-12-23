package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// An import puts a whole repository on this server from outside: a pack of its objects and the list of its refs, written by the
// server itself and not by a push, so that the branches, tags, pull request heads and notes of a move arrive in one step with their
// checks, and so that each repository ends with proof: the refs on disk are exactly the refs that were given, and Git's own check of the
// objects passes. A repository is imported once, into a repository that has no ref; a second call with the same refs is the same
// import seen again (a retry after a crash) and only checks.

var (
	// ErrImportInput is an import that asks for what the server will not do: a ref outside the namespaces an import may write, a
	// name or an object id that is not valid, the same ref twice, too many refs.
	ErrImportInput = errors.New("role: the import is not valid")
	// ErrImportNotEmpty is an import into a repository that has refs which are not the ones the import brings.
	ErrImportNotEmpty = errors.New("role: the repository already has refs")
	// ErrImportPack is a pack that Git refused: damaged, cut short, or holding an object that is not valid.
	ErrImportPack = errors.New("role: the pack was refused")
	// ErrImportTooLarge is a pack longer than the import's bound.
	ErrImportTooLarge = errors.New("role: the pack is longer than the import allows")
	// ErrImportMissing is a ref whose object is not in the repository, or is of a kind a ref of its namespace may not point at.
	ErrImportMissing = errors.New("role: a ref points at an object that is not there or is of the wrong kind")
	// ErrImportMismatch is the refs on disk after the write differing from the refs given. The refs the import wrote are taken away.
	ErrImportMismatch = errors.New("role: the refs on disk are not the refs given")
	// ErrImportBusy is an import into a repository that something else holds (a push, a fetch, another import), or a request for a
	// repository an import holds. Nothing was changed; the caller tries again.
	ErrImportBusy = errors.New("role: the repository is in use or being imported")
	// ErrImportFsck is a repository that Git's check of its objects does not pass. The refs the import wrote are taken away.
	ErrImportFsck = errors.New("role: the repository does not pass Git's check")
)

// The bounds of an import.
const (
	// MaxImportRefs is the most refs one import brings.
	MaxImportRefs = 1 << 20
	// DefaultImportPack is the longest pack an import takes when it names no bound.
	DefaultImportPack int64 = 8 << 30
	// importTimeout is the longest one import may take.
	importTimeout = 2 * time.Hour
	// importOutput is the most output the import keeps of one command: the list of the refs of a repository with a million refs.
	importOutput = 128 << 20
)

// importNamespaces are the namespaces a repository is moved with. None of them is the server's own (ServerRefs).
func importNamespaces() []string {
	return []string{"refs/heads/", "refs/tags/", "refs/pull/", "refs/imported/", "refs/notes/"}
}

// ImportRef is one ref of the repository and the object it points at, in the lower-case hex of the repository's hash.
type ImportRef struct{ Name, ID string }

// ImportInput is a repository to bring in.
type ImportInput struct {
	// Refs are every ref of the repository, each once.
	Refs []ImportRef
	// Head names the branch HEAD points at, one of Refs under refs/heads/; empty leaves the default branch the repository was made with.
	Head string
	// Pack is a pack of every object the refs reach, as Git writes it (the pack-objects format), or nil when the repository has no
	// objects or already holds them.
	Pack io.Reader
	// MaxPack bounds the pack in bytes; zero is DefaultImportPack.
	MaxPack int64
}

// ImportReport is what an import proved.
type ImportReport struct {
	// Refs is how many refs the repository has, and Compared how many of them were found equal to the ref given: every one, or the
	// import failed.
	Refs, Compared int
	// PackBytes is how many bytes of pack were read.
	PackBytes int64
	// Resumed says the repository already held exactly these refs, so nothing was written and the proof was made again.
	Resumed bool
}

// Import brings a repository in. The steps: the input is checked before anything is touched; a pack is indexed by Git with its strict
// check, so an object that is not valid refuses the whole pack; every ref's object is looked for and its kind checked (a branch and
// a pull request head are commits); the refs are written in one transaction; the refs on disk are read back and compared with the
// refs given; Git's check of the whole repository is run. If a step after the refs were written fails, the refs are taken away again
// in one transaction, so a repository that failed is left with no ref, as it was, and the import can be tried again. Everything the
// import writes is flushed before it returns.
func (s *Storage) Import(ctx context.Context, org, repo uuid.UUID, in ImportInput) (ImportReport, error) {
	var rep ImportReport
	if err := checkImportInput(in); err != nil {
		return rep, err
	}
	l, err := s.acquire(org, repo)
	if err != nil {
		return rep, err
	}
	defer l.release()
	if err = l.beginImport(); err != nil {
		return rep, err
	}
	if err = l.verify(); err != nil {
		return rep, err
	}
	for _, r := range in.Refs {
		if !validObjectID(r.ID, l.state.format.object) {
			return rep, fmt.Errorf("%w: %q is not an object id of this repository", ErrImportInput, r.ID)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	w := importWork{s: s, ctx: ctx, path: l.path}
	return w.run(in)
}

// checkImportInput checks what needs no repository: the count, the names, the namespaces, the duplicates, the head.
func checkImportInput(in ImportInput) error {
	if len(in.Refs) > MaxImportRefs {
		return fmt.Errorf("%w: %d refs, at most %d", ErrImportInput, len(in.Refs), MaxImportRefs)
	}
	seen := make(map[string]bool, len(in.Refs))
	for _, r := range in.Refs {
		if !validRefName(r.Name) || !hasAnyPrefix(r.Name, importNamespaces()) {
			return fmt.Errorf("%w: %q is not a ref an import may write", ErrImportInput, r.Name)
		}
		if seen[r.Name] {
			return fmt.Errorf("%w: %q is given twice", ErrImportInput, r.Name)
		}
		seen[r.Name] = true
	}
	if in.Head != "" && (!strings.HasPrefix(in.Head, "refs/heads/") || !seen[in.Head]) {
		return fmt.Errorf("%w: the head %q is not one of the branches imported", ErrImportInput, in.Head)
	}
	return nil
}

func hasAnyPrefix(name string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// importWork is one import in progress.
type importWork struct {
	s    *Storage
	ctx  context.Context
	path string
}

func (w importWork) run(in ImportInput) (ImportReport, error) {
	var rep ImportReport
	want := make(map[string]string, len(in.Refs))
	for _, r := range in.Refs {
		want[r.Name] = r.ID
	}
	if err := w.checkHead(in, want); err != nil {
		return rep, err
	}
	have, err := w.refs()
	if err != nil {
		return rep, err
	}
	rep.Resumed = len(have) > 0
	if rep.Resumed && !sameRefs(have, want) {
		return rep, ErrImportNotEmpty
	}
	if !rep.Resumed {
		if rep.PackBytes, err = w.write(in); err != nil {
			return rep, err
		}
	}
	if rep.Compared, err = w.prove(want); err != nil {
		if !rep.Resumed {
			err = errors.Join(err, w.takeAway(want))
		}
		return rep, err
	}
	rep.Refs = len(want)
	if in.Head != "" {
		if err = w.run1(nil, nil, nil, "symbolic-ref", "HEAD", in.Head); err != nil {
			return rep, fmt.Errorf("role: point HEAD at %s: %w", in.Head, err)
		}
		got, herr := w.head()
		if herr != nil {
			return rep, herr
		}
		if got != in.Head {
			return rep, fmt.Errorf("%w: HEAD is %q after it was set to %q", ErrImportMismatch, got, in.Head)
		}
	}
	return rep, nil
}

// head reads the branch HEAD points at.
func (w importWork) head() (string, error) {
	var out bytes.Buffer
	if err := w.run1(nil, &boundedBuffer{buf: &out, max: 4096}, nil, "symbolic-ref", "HEAD"); err != nil {
		return "", fmt.Errorf("role: read HEAD: %w", err)
	}
	return strings.TrimSpace(out.String()), nil
}

// checkHead refuses, before anything is written, an import that would leave HEAD on a branch that does not exist: when no head is
// given, the branch HEAD already names must be one of the branches imported (or there must be no branch imported at all).
func (w importWork) checkHead(in ImportInput, want map[string]string) error {
	if in.Head != "" {
		return nil
	}
	branches := false
	for name := range want {
		if strings.HasPrefix(name, "refs/heads/") {
			branches = true
			break
		}
	}
	if !branches {
		return nil
	}
	cur, err := w.head()
	if err != nil {
		return err
	}
	if _, ok := want[cur]; !ok {
		return fmt.Errorf("%w: no head is given and HEAD names %q, which is not one of the branches imported", ErrImportInput, cur)
	}
	return nil
}

// write indexes the pack, checks the objects the refs name, and writes the refs.
func (w importWork) write(in ImportInput) (int64, error) {
	var n int64
	if in.Pack != nil {
		limit := in.MaxPack
		if limit <= 0 {
			limit = DefaultImportPack
		}
		read := limit
		if read < math.MaxInt64 {
			read++ // one byte past the bound, to know the pack is longer than it
		}
		before := w.packFiles()
		counted := &countingReader{r: io.LimitReader(in.Pack, read)}
		var stderr bytes.Buffer
		err := w.run1(counted, nil, &stderr, "index-pack", "--stdin", "--strict")
		n = counted.n
		switch {
		case n > limit:
			return n, errors.Join(ErrImportTooLarge, w.removeNewPackFiles(before))
		case err != nil:
			return n, errors.Join(fmt.Errorf("%w: %w: %s", ErrImportPack, err, firstLine(stderr.String())), w.removeNewPackFiles(before))
		}
		if err = w.checkObjects(in.Refs); err != nil {
			return n, errors.Join(err, w.removeNewPackFiles(before))
		}
	} else if err := w.checkObjects(in.Refs); err != nil {
		return n, err
	}
	return n, w.transaction("create", in.Refs)
}

// packFiles lists the files of the repository's pack directory.
func (w importWork) packFiles() map[string]bool {
	out := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(w.path, "objects", "pack"))
	if err != nil {
		return out
	}
	for _, e := range entries {
		out[e.Name()] = true
	}
	return out
}

// removeNewPackFiles removes what this attempt left in the pack directory: its pack and index, and any tmp_pack_* file of a pack that
// was cut short. The repository is the import's alone (beginImport), so a file that was not there before is the attempt's.
func (w importWork) removeNewPackFiles(before map[string]bool) error {
	dir := filepath.Join(w.path, "objects", "pack")
	var errs []error
	for name := range w.packFiles() {
		if !before[name] {
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// checkObjects looks for the object of every ref and checks its kind.
func (w importWork) checkObjects(refs []ImportRef) error {
	var ids strings.Builder
	for _, r := range refs {
		ids.WriteString(r.ID)
		ids.WriteByte('\n')
	}
	var out bytes.Buffer
	if err := w.run1(strings.NewReader(ids.String()), &boundedBuffer{buf: &out, max: importOutput}, nil, "cat-file", "--batch-check"); err != nil {
		return fmt.Errorf("role: look for the objects: %w", err)
	}
	kinds := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			kinds[f[0]] = f[1]
		}
	}
	for _, r := range refs {
		kind, ok := kinds[r.ID]
		switch {
		case !ok || kind == "missing":
			return fmt.Errorf("%w: %s points at %s, which is not in the repository", ErrImportMissing, r.Name, r.ID)
		case kind != "commit" && (strings.HasPrefix(r.Name, "refs/heads/") || strings.HasPrefix(r.Name, "refs/pull/") || strings.HasPrefix(r.Name, "refs/notes/")):
			return fmt.Errorf("%w: %s points at a %s, and a ref there points at a commit", ErrImportMissing, r.Name, kind)
		}
	}
	return nil
}

// transaction writes or removes refs in one Git transaction: all of them or none. op is "create" (the ref must not exist) or "delete".
func (w importWork) transaction(op string, refs []ImportRef) error {
	var in strings.Builder
	in.WriteString("start\n")
	for _, r := range refs {
		in.WriteString(op + " " + r.Name + " " + r.ID + "\n")
	}
	in.WriteString("prepare\ncommit\n")
	var stderr bytes.Buffer
	if err := w.run1(strings.NewReader(in.String()), nil, &stderr, "update-ref", "--stdin"); err != nil {
		return fmt.Errorf("role: %s the refs: %w: %s", op, err, firstLine(stderr.String()))
	}
	return nil
}

// prove reads the refs back, compares them with the refs given and runs Git's check of the repository. It returns how many refs were
// found equal.
func (w importWork) prove(want map[string]string) (int, error) {
	have, err := w.refs()
	if err != nil {
		return 0, err
	}
	if !sameRefs(have, want) {
		return 0, ErrImportMismatch
	}
	var stderr bytes.Buffer
	if err = w.run1(nil, nil, &stderr, "fsck", "--full", "--strict", "--no-dangling", "--no-progress"); err != nil {
		return 0, fmt.Errorf("%w: %w: %s", ErrImportFsck, err, firstLine(stderr.String()))
	}
	return len(have), nil
}

// takeAway removes the refs the import wrote, and only those, in one transaction: a ref is deleted only under the id the import gave
// it, so a ref that someone else wrote or changed is neither listed nor deleted, and one that changes between the read and the
// transaction fails the transaction instead of being lost.
func (w importWork) takeAway(want map[string]string) error {
	have, err := w.refs()
	if err != nil {
		return err
	}
	var refs []ImportRef
	for name, id := range want {
		if have[name] == id {
			refs = append(refs, ImportRef{Name: name, ID: id})
		}
	}
	if len(refs) == 0 {
		return nil
	}
	return w.transaction("delete", refs)
}

// refs lists the refs of the repository.
func (w importWork) refs() (map[string]string, error) {
	var out bytes.Buffer
	if err := w.run1(nil, &boundedBuffer{buf: &out, max: importOutput}, nil, "for-each-ref", "--format=%(refname) %(objectname)"); err != nil {
		return nil, fmt.Errorf("role: list the refs: %w", err)
	}
	have := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if name, id, ok := strings.Cut(line, " "); ok {
			have[name] = id
		}
	}
	return have, nil
}

// run1 runs one Git command in the repository, with the files it writes flushed. What it writes to its error output is kept, up to a
// bound, in stderr when one is given.
func (w importWork) run1(stdin io.Reader, stdout io.Writer, stderr *bytes.Buffer, args ...string) error {
	cmd := gitCommand{repo: w.path, gitDir: w.path, args: args, fsyncAll: true}
	if stderr == nil {
		stderr = &bytes.Buffer{}
	}
	return w.s.git.runner.Run(w.ctx, w.s.git.process(cmd, stdin, stdout, &limitedBuffer{buf: stderr, max: 64 << 10}))
}

func sameRefs(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for name, id := range a {
		if b[name] != id {
			return false
		}
	}
	return true
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// countingReader counts what is read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// boundedBuffer keeps what is written to it up to a bound and fails after, so a command that writes without end cannot grow the
// server's memory and a list cut short is never read as the whole.
type boundedBuffer struct {
	buf *bytes.Buffer
	max int
}

var errBoundedOutput = errors.New("role: a command wrote more than the import keeps")

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		return 0, errBoundedOutput
	}
	return b.buf.Write(p)
}
