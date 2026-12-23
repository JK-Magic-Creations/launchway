package gitimport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
)

// refsAtOnce is the most refs one push names before anything says it must be fewer.
const refsAtOnce = 100

// tooLargeError is a ref that cannot be written in pushes of a size that is taken.
type tooLargeError struct {
	ref string
	err error
}

func (e *tooLargeError) Error() string { return e.ref + " is too large for one push: " + e.err.Error() }
func (e *tooLargeError) Unwrap() error { return e.err }

// refusedForSize says a push was refused for how much it sends: by the server's limit, or by a proxy's on the way.
func refusedForSize(err error) bool {
	if err == nil {
		return false
	}
	said := err.Error()
	return slices.ContainsFunc([]string{"HTTP 413", "error: 413", "a single push may be", "names more refs than"}, func(sign string) bool {
		return strings.Contains(said, sign)
	})
}

// push writes the refs: the default branch first and then the others in groups, each in as many parts as the limits on the way
// ask for. What is written stays written, so a run that stopped goes on from there. No ref is forced.
func (i *importer) push(ctx context.Context, address, head string, there, carried map[string]string) error {
	var failed []error
	rest := maps.Clone(carried)
	maps.DeleteFunc(rest, func(name, id string) bool { return there[name] == id })
	var written []string // tips of the branches written here, whose history a later part does not send again
	if ref := "refs/heads/" + head; head != "" && rest[ref] != "" {
		err := i.pushBranch(ctx, address, ref, rest[ref], there[ref])
		var large *tooLargeError
		if errors.As(err, &large) {
			return err
		}
		if err != nil {
			failed = append(failed, err)
		} else {
			written = append(written, rest[ref])
		}
		delete(rest, ref)
	}
	names := slices.Sorted(maps.Keys(rest))
	size := refsAtOnce
	for len(names) > 0 {
		n := min(size, len(names))
		err := i.send(ctx, address, names[:n]...)
		switch {
		case refusedForSize(err) && n > 1:
			size = n / 2
			continue
		case refusedForSize(err) && strings.HasPrefix(names[0], "refs/heads/"):
			if err = i.pushBranch(ctx, address, names[0], rest[names[0]], there[names[0]], written...); err != nil {
				failed = append(failed, err)
			}
		case refusedForSize(err):
			failed = append(failed, &tooLargeError{names[0], err})
		case err != nil:
			failed = append(failed, err)
		}
		names = names[n:]
	}
	return errors.Join(failed...)
}

// send is one push; a name is a ref, or <commit>:<ref>.
func (i *importer) send(ctx context.Context, address string, refs ...string) error {
	args := []string{"-C", i.mirror, "push", "--quiet", "--", address}
	for _, ref := range refs {
		if !strings.Contains(ref, ":") {
			ref += ":" + ref
		}
		args = append(args, ref)
	}
	_, err := i.git(ctx, i.signedIn(address), args...)
	return err
}

// pushBranch writes a branch, whole when that is taken and otherwise its older commits first, in parts half as large each time one
// is refused for its size. from is where the branch is there now, or nothing.
func (i *importer) pushBranch(ctx context.Context, address, ref, tip, from string, known ...string) error {
	err := i.send(ctx, address, ref)
	if !refusedForSize(err) {
		return err
	}
	args := []string{"-C", i.mirror, "rev-list", "--first-parent", "--reverse", tip}
	for _, id := range append(known, from) {
		if id != "" {
			args = append(args, "^"+id)
		}
	}
	out, lerr := i.git(ctx, i.env, args...)
	if lerr != nil {
		return errors.Join(err, lerr)
	}
	commits := strings.Fields(out)
	if len(commits) == 0 {
		return &tooLargeError{ref, err}
	}
	size := len(commits) / 2
	for done := 0; done < len(commits); {
		n := min(max(size, 1), len(commits)-done)
		part := commits[done+n-1] + ":" + ref
		err = i.send(ctx, address, part)
		switch {
		case refusedForSize(err) && n > 1:
			size = n / 2
			continue
		case refusedForSize(err):
			return &tooLargeError{ref, err}
		case err != nil:
			return err
		}
		done += n
		i.s.Log().Info("written in part", slog.String("ref", ref), slog.Int("commits", done), slog.Int("of", len(commits)))
	}
	// The parts follow the first parents, which end at the tip.
	return nil
}

// tooLarge says which limit was met and the way round it.
func (i *importer) tooLarge(repo repository, e *tooLargeError) int {
	way := "over SSH"
	if repo.CloneSSH != "" {
		way = "to the SSH address " + repo.CloneSSH
	}
	return i.incomplete(fmt.Sprintf("One commit of %s with what it brings is more than one push may be: a proxy in front of the server may take 100 MB "+
		"a push, the server 2 GiB unless its administrator set another limit. Clone the source with git clone --mirror and push that branch %s, "+
		"which passes no such proxy, then run this command again", e.ref, way), e)
}

// sshHint says what to do about a source that ssh could not sign in to without asking.
func sshHint(source string, err error) string {
	ssh := strings.HasPrefix(source, "ssh://") || !strings.Contains(source, "://") && strings.Contains(source, ":")
	said := err.Error()
	if !ssh || !slices.ContainsFunc([]string{"Host key verification failed", "Permission denied", "Could not read from remote repository"}, func(sign string) bool {
		return strings.Contains(said, sign)
	}) {
		return ""
	}
	return ". ssh is run without a terminal and cannot ask you anything: connect to the host once with ssh to accept its key, and load your key into your ssh agent (ssh-add)"
}
