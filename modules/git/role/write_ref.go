package role

import (
	"context"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// prepareRef puts together the move of a branch or a tag: where it is, where it is to go and, for an annotated tag or a new name of
// objects already held, the pack Git is given with it (which is empty, or the tag object).
func (w *writer) prepareRef(ctx context.Context) (gitview.Prepared, error) {
	r := w.w.Ref
	format, err := w.run(ctx, "", "rev-parse", "--show-object-format")
	if err != nil {
		return gitview.Prepared{}, err
	}
	zero := strings.Repeat("0", objectFormat(strings.TrimSpace(string(format))).hexLen())
	at, err := w.refAt(ctx, r.Name)
	if err != nil {
		return gitview.Prepared{}, err
	}
	short := strings.TrimPrefix(strings.TrimPrefix(r.Name, headBranch), tagRefs)
	out := gitview.Prepared{Ref: r.Name, Old: at}
	switch {
	case r.Delete:
		if at == "" {
			return gitview.Prepared{}, gitview.Missing("there is no %q", short)
		}
		out.Commit = zero
		return out, nil
	case at != "":
		return w.thereAlready(ctx, short, at)
	}
	out.Old = zero
	if err = w.target(ctx, &out); err != nil {
		return gitview.Prepared{}, err
	}
	in := ""
	if r.Message != "" {
		if out.Commit, err = w.tagObject(ctx, short, out.Commit, r.Message); err != nil {
			return gitview.Prepared{}, err
		}
		in = out.Commit + "\n^" + out.Commit + "^{}\n"
	}
	out.Pack, out.Held, err = w.packOf(ctx, in)
	return out, err
}

// target sets where the new ref points: where the branch that is renamed is, or the commit asked for.
func (w *writer) target(ctx context.Context, out *gitview.Prepared) (err error) {
	r := w.w.Ref
	if r.Gone == "" {
		out.Commit, err = w.commit(ctx, r.From)
		return err
	}
	if out.Commit, err = w.refAt(ctx, r.Gone); err != nil {
		return err
	}
	if out.Commit == "" {
		return gitview.Missing("there is no branch %q", strings.TrimPrefix(r.Gone, headBranch))
	}
	out.Drop, out.DropAt = r.Gone, out.Commit
	return nil
}

// thereAlready is the answer for a ref to be made that is there: the same request again when it is where it was asked to be, and a
// conflict otherwise. A rename to a name that is there is never answered as made.
func (w *writer) thereAlready(ctx context.Context, short, at string) (gitview.Prepared, error) {
	r := w.w.Ref
	same := false
	switch {
	case r.Gone != "":
		// A rename whose old name is not there was made before, or never could be: either way there is nothing to answer for it.
		was, err := w.refAt(ctx, r.Gone)
		if err != nil {
			return gitview.Prepared{}, err
		}
		if was == "" {
			return gitview.Prepared{}, gitview.Missing("there is no branch %q", strings.TrimPrefix(r.Gone, headBranch))
		}
	case r.Message == "":
		want, err := w.commit(ctx, r.From)
		same = err == nil && want == at
	}
	if same {
		return gitview.Prepared{Ref: r.Name, Old: at, Commit: at, Repeated: true}, nil
	}
	return gitview.Prepared{}, &gitview.Conflict{Branch: short, Tip: at, Detail: fmt.Sprintf("%s is there already. Nothing was written", short)}
}

// refAt is the object a ref is at, or empty when there is no such ref.
func (w *writer) refAt(ctx context.Context, full string) (string, error) {
	raw, err := w.run(ctx, "", "for-each-ref", "--format=%(objectname) %(refname)", "--", full)
	if err != nil {
		return "", err
	}
	return tipIn(string(raw), full), nil
}

// tagObject writes an annotated tag of a commit, by the caller, and returns its id.
func (w *writer) tagObject(ctx context.Context, name, commit, message string) (string, error) {
	when := w.w.When.UTC()
	body := fmt.Sprintf("object %s\ntype commit\ntag %s\ntagger %s <%s> %d +0000\n\n%s\n",
		commit, name, w.w.By.Name, w.w.By.Address, when.Unix(), strings.TrimRight(message, "\n"))
	return w.git(ctx, body, "mktag")
}
