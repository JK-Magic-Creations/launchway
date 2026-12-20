package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	// ErrMirrorRefs is a list of ref prefixes a mirror cannot copy: none, too many, or one that is not inside the branches, the tags or
	// the notes (refs/heads/, refs/tags/, refs/notes/ or narrower) and ending with a slash.
	ErrMirrorRefs = errors.New("git: a mirror copies ref prefixes inside refs/heads/, refs/tags/ or refs/notes/, each ending with a slash")
	// ErrSourceEmpty is a read of the source that gave no ref under the prefixes: nothing is pushed, because a source with nothing to
	// copy would otherwise leave the target with nothing, or with whatever it has, as a copy of nothing.
	ErrSourceEmpty = errors.New("git: the source has no ref under the prefixes, so nothing is pushed")
	// ErrWouldDeleteAll is a push that would take away every ref the target has under a prefix, which the mirror did not allow.
	ErrWouldDeleteAll = errors.New("git: the push would take away every ref the target has under a prefix")
	// ErrTargetMoved is a push that was refused because a ref of the target is no longer what the copy found when it listed them: it was
	// moved by someone else in between, and nothing of the push was applied.
	ErrTargetMoved = errors.New("git: the target moved since its refs were listed, so nothing was pushed")
)

// MirrorOptions say what a copy does besides adding and moving refs.
type MirrorOptions struct {
	// Prefixes are the ref prefixes copied, such as refs/heads/.
	Prefixes []string
	// Prune takes away the refs of the target under the prefixes that the source does not have. Without it a push only adds and moves.
	Prune bool
	// AllowDeleteAll lets a pruning push take away every ref the target has under a prefix. Without it that push is refused
	// (ErrWouldDeleteAll) before anything is pushed.
	AllowDeleteAll bool
}

// Mirror copies the refs under the prefixes from the source repository to the target repository, forcing what moved. It reads the
// source into a temporary bare repository of its own, which is removed when Mirror returns, and pushes from there. A source with no
// ref under the prefixes pushes nothing (ErrSourceEmpty). With Prune the refs of the target that the source lacks are taken away, but
// not when that would be every ref the target has under a prefix, unless AllowDeleteAll. Each of the two addresses has its own
// credential (Source.Auth), checked and sent as a read is, to its own address only; the push is made with the target's settings, so the
// source's credential is never near the target. Only https addresses are served.
func (c *Client) Mirror(ctx context.Context, from, to Source, o MirrorOptions) (err error) {
	specs, err := mirrorRefspecs(o.Prefixes)
	if err != nil {
		return err
	}
	src, err := c.session(ctx, from)
	if err != nil {
		return err
	}
	dst, err := c.session(ctx, to)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(c.cfg.Scratch, mirrorScratch)
	if err != nil {
		return fmt.Errorf("git: making the temporary repository: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	if _, err = src.git(ctx, c.home, localTimeout, "init", "--quiet", "--bare", dir); err != nil {
		return err
	}
	if _, err = src.git(ctx, dir, localTimeout, "remote", "add", "--", "origin", src.url); err != nil {
		return err
	}
	fetch := append([]string{"fetch", "--quiet", "--no-tags", "--force", "origin"}, specs...)
	if _, err = src.git(ctx, dir, networkTimeout, fetch...); err != nil {
		return err
	}
	names, err := localRefNames(ctx, src, dir, o.Prefixes)
	if err != nil {
		return err
	}
	have := countUnder(o.Prefixes, names)
	if total(have) == 0 {
		return ErrSourceEmpty
	}
	// The target is asked for its refs once, and the push is forced only against what it answered: a ref that has moved since (another
	// push, a Station that was slower than the one that replaced it) is not overwritten blindly, and the push fails.
	theirs, err := remoteRefs(ctx, dst, dir, o.Prefixes)
	if err != nil {
		return err
	}
	return pushMirror(ctx, dst, dir, o, mirrorState{specs: specs, names: names, have: have, theirs: theirs})
}

// mirrorState is what a copy knows when it comes to push: the refspecs, the refs of the source and how many there are under each prefix,
// and the refs of the target as it was asked.
type mirrorState struct {
	specs, names []string
	have         map[string]int
	theirs       map[string]string
}

// pushMirror makes the push of a copy: refused when it would take away every ref the target has under a prefix (unless allowed), forced
// only against the refs the target was listed with, and not made at all when the context (the lease on the item) is over.
func pushMirror(ctx context.Context, dst *session, dir string, o MirrorOptions, m mirrorState) error {
	if o.Prune && !o.AllowDeleteAll {
		if err := checkNoneAreAllTaken(o.Prefixes, m.have, m.theirs); err != nil {
			return err
		}
	}
	if len(m.theirs)+len(m.names) > maxMirrorRefs {
		return fmt.Errorf("%w: more than %d refs", ErrMirrorRefs, maxMirrorRefs)
	}
	if err := ctx.Err(); err != nil {
		return err // the lease on the item is gone, or the Station is stopping: nothing is pushed
	}
	push := append([]string{"push", "--quiet", "--atomic"}, leases(m.names, m.theirs)...)
	if o.Prune {
		push = append(push, "--prune")
	}
	// The refspecs of the push do not start with "+": Git skips the lease check of a forced refspec, and the lease is what forces here.
	pushSpecs := make([]string, len(m.specs))
	for i, sp := range m.specs {
		pushSpecs[i] = strings.TrimPrefix(sp, "+")
	}
	_, err := dst.git(ctx, dir, networkTimeout, append(append(push, "--", dst.url), pushSpecs...)...)
	var ce *CommandError
	if errors.As(err, &ce) && strings.Contains(ce.said+ce.Output, "stale info") {
		return fmt.Errorf("%w: %w", ErrTargetMoved, err)
	}
	return err
}

// maxMirrorRefs is the most refs (the source's and the target's together) one copy leases, as each takes an argument of the push.
const maxMirrorRefs = 8000

// leases is the --force-with-lease of each ref the push may change: the id the target had when it was asked, or none for a ref it did not
// have. A ref that the target has and the source lacks is leased too, for a push that prunes.
func leases(local []string, theirs map[string]string) []string {
	seen := make(map[string]bool, len(local)+len(theirs))
	var out []string
	for _, name := range local {
		seen[name] = true
		out = append(out, "--force-with-lease="+name+":"+theirs[name])
	}
	for name, id := range theirs {
		if !seen[name] {
			out = append(out, "--force-with-lease="+name+":"+id)
		}
	}
	slices.Sort(out)
	return out
}

// mirrorScratch is the prefix of the names of the temporary directories of a copy; SweepMirrorScratch removes what a stopped Station
// left of them.
const mirrorScratch = "mirror-"

// SweepMirrorScratch removes the temporary directories a copy that was cut short (the Station was stopped or killed) left in the
// scratch directory. It is called once, at start, before any copy runs.
func (c *Client) SweepMirrorScratch() error {
	entries, err := os.ReadDir(c.cfg.Scratch)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var errs []error
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), mirrorScratch) {
			errs = append(errs, os.RemoveAll(filepath.Join(c.cfg.Scratch, e.Name())))
		}
	}
	return errors.Join(errs...)
}

// localRefNames are the refs the scratch repository holds under the prefixes.
func localRefNames(ctx context.Context, s *session, dir string, prefixes []string) ([]string, error) {
	args := []string{"for-each-ref", "--format=%(refname)"}
	for _, p := range prefixes {
		args = append(args, strings.TrimSuffix(p, "/"))
	}
	out, err := s.git(ctx, dir, localTimeout, args...)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

// remoteRefs asks the target for its refs under the prefixes: their names and ids.
func remoteRefs(ctx context.Context, dst *session, dir string, prefixes []string) (map[string]string, error) {
	args := []string{"ls-remote", "--refs", "--", dst.url}
	for _, p := range prefixes {
		args = append(args, p+"*")
	}
	out, err := dst.git(ctx, dir, networkTimeout, args...)
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for _, line := range bytes.Split(out, []byte("\n")) {
		if id, name, ok := strings.Cut(string(line), "\t"); ok {
			refs[strings.TrimSpace(name)] = strings.TrimSpace(id)
		}
	}
	return refs, nil
}

// checkNoneAreAllTaken refuses a push that would take away every ref the target has under a prefix: a prefix under which the target has
// some and the source has none is the refusal.
func checkNoneAreAllTaken(prefixes []string, have map[string]int, theirs map[string]string) error {
	names := make([]string, 0, len(theirs))
	for name := range theirs {
		names = append(names, name)
	}
	for p, n := range countUnder(prefixes, names) {
		if n > 0 && have[p] == 0 {
			return fmt.Errorf("%w: %s", ErrWouldDeleteAll, p)
		}
	}
	return nil
}

// countUnder counts the names under each prefix.
func countUnder(prefixes, names []string) map[string]int {
	out := make(map[string]int, len(prefixes))
	for _, p := range prefixes {
		out[p] = 0
		for _, n := range names {
			if strings.HasPrefix(n, p) {
				out[p]++
			}
		}
	}
	return out
}

func total(counts map[string]int) int {
	n := 0
	for _, c := range counts {
		n += c
	}
	return n
}

// mirrorRefspecs is a forced refspec for each prefix: refs/heads/ is +refs/heads/*:refs/heads/*.
func mirrorRefspecs(prefixes []string) ([]string, error) {
	if len(prefixes) == 0 || len(prefixes) > 16 {
		return nil, ErrMirrorRefs
	}
	out := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		if !inMirrorNamespace(p) || !strings.HasSuffix(p, "/") || strings.ContainsAny(p, " *?[\\:^~") || strings.Contains(p, "..") {
			return nil, fmt.Errorf("%w: %q", ErrMirrorRefs, p)
		}
		out = append(out, "+"+p+"*:"+p+"*")
	}
	return out, nil
}

func inMirrorNamespace(p string) bool {
	for _, ns := range []string{"refs/heads/", "refs/tags/", "refs/notes/"} {
		if strings.HasPrefix(p, ns) {
			return true
		}
	}
	return false
}
