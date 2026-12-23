package role

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// The modes of the entries of a tree.
const (
	modeFile = "100644"
	modeExec = "100755"
	modeLink = "120000"
	modeDir  = "40000"
)

// maxTreeBytes is the most the directories of one commit's files may come to, as Git keeps them: the names of a few hundred thousand files.
const maxTreeBytes = 32 << 20

// treeEntry is what a directory holds under a name.
type treeEntry struct{ mode, id string }

// regular says the entry is a file. An old commit may hold one with a mode Git no longer writes (100664).
func (e treeEntry) regular() bool { return strings.HasPrefix(e.mode, "100") }

// kept is the mode a changed file is given: a program stays one, and any other file is a plain one.
func (e treeEntry) kept() string {
	if e.mode == modeExec {
		return modeExec
	}
	return modeFile
}

// treeView is the directories of a commit that lead to a set of paths, and every name in them. A directory that is not in the commit is
// not in the view.
type treeView map[string]map[string]treeEntry

// at is the entry of a path, if it is there.
func (v treeView) at(p string) (treeEntry, bool) {
	e, ok := v[dirOf(p)][path.Base(p)]
	return e, ok
}

// dirOf is the directory of a path, and the empty string for the root.
func dirOf(p string) string {
	if d := path.Dir(p); d != "." {
		return d
	}
	return ""
}

// parentsOf are the directories that lead to a path, from the root down.
func parentsOf(p string) []string {
	out := []string{""}
	for i, c := range p {
		if c == '/' {
			out = append(out, p[:i])
		}
	}
	return out
}

// view reads the directories of a commit that lead to the paths, in one Git process. An empty commit has none.
func (r reader) view(ctx context.Context, commit string, paths []string) (treeView, error) {
	v := treeView{}
	if commit == "" {
		return v, nil
	}
	var dirs []string
	asked := map[string]bool{}
	for _, p := range paths {
		for _, d := range parentsOf(p) {
			if !asked[d] {
				asked[d] = true
				dirs = append(dirs, d)
			}
		}
	}
	var in strings.Builder
	for _, d := range dirs {
		in.WriteString(commit + ":" + d + "\n")
	}
	raw, cut, err := r.runCut(ctx, maxTreeBytes, in.String(), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	if cut {
		return nil, gitview.Invalid("the directories of these files hold too many names for a commit made here; use a Git client")
	}
	for _, d := range dirs {
		entries, rest, perr := nextTree(raw, len(commit)/2)
		if perr != nil {
			return nil, perr
		}
		if entries != nil {
			v[d] = entries
		}
		raw = rest
	}
	return v, nil
}

// nextTree reads one answer of `git cat-file --batch`: the entries of a directory, or nil for a name that is not a directory of the commit.
func nextTree(raw []byte, idLen int) (map[string]treeEntry, []byte, error) {
	line, rest, ok := bytes.Cut(raw, []byte("\n"))
	if !ok {
		return nil, nil, errRecord
	}
	if bytes.HasSuffix(line, []byte(" missing")) {
		return nil, rest, nil
	}
	f := strings.Fields(string(line))
	if len(f) != 3 {
		return nil, nil, errRecord
	}
	size, err := strconv.Atoi(f[2])
	if err != nil || size < 0 || size >= len(rest) {
		return nil, nil, errRecord
	}
	body, rest := rest[:size], rest[size+1:]
	if f[1] != "tree" {
		return nil, rest, nil
	}
	entries, err := parseRawTree(body, idLen)
	return entries, rest, err
}

// parseRawTree reads a tree as Git keeps it: "<mode> <name>", a NUL and the bytes of the id, for each entry.
func parseRawTree(body []byte, idLen int) (map[string]treeEntry, error) {
	out := map[string]treeEntry{}
	for len(body) > 0 {
		head, rest, ok := bytes.Cut(body, []byte{0})
		mode, name, named := strings.Cut(string(head), " ")
		if !ok || !named || len(rest) < idLen {
			return nil, errRecord
		}
		out[name] = treeEntry{mode: mode, id: fmt.Sprintf("%x", rest[:idLen])}
		body = rest[idLen:]
	}
	return out, nil
}

// edit is what a commit does to the view of its parent: the entries it takes away and then the ones it puts there, each checked against
// what the directories hold once everything is taken away.
type edit struct {
	view   treeView
	folded map[string]map[string]string
	// index is the commit's changes in the form `git update-index -z --index-info` reads.
	index strings.Builder
	// want is what the index holds for each path once they are made, and nothing for a path that is taken away.
	want map[string]treeEntry
	zero string
}

// apply checks the changes against the parent's directories and writes them for the index. ids are the blobs of the changes' texts.
func (e *edit) apply(changes []gitview.Change, ids []string) error {
	put := make([]treeEntry, len(changes))
	for i, c := range changes {
		from := c.Path
		if c.Action == gitview.ActionRename {
			from = c.From
		}
		old, there := e.view.at(from)
		if err := checkSource(c, from, old, there); err != nil {
			return err
		}
		put[i] = treeEntry{mode: modeFile, id: ids[i]}
		if c.Action == gitview.ActionAdd {
			continue
		}
		put[i].mode = old.kept()
		if _, ok := c.Content(); !ok {
			put[i].id = old.id
		}
		if c.Action != gitview.ActionUpdate {
			delete(e.view[dirOf(from)], path.Base(from))
			fmt.Fprintf(&e.index, "0 %s\t%s\x00", e.zero, from)
		}
	}
	for i, c := range changes {
		if c.Action == gitview.ActionDelete {
			continue
		}
		if c.Action != gitview.ActionUpdate {
			if err := e.place(c.Path, put[i]); err != nil {
				return err
			}
		}
		e.want[c.Path] = put[i]
		fmt.Fprintf(&e.index, "%s %s\t%s\x00", put[i].mode, put[i].id, c.Path)
	}
	return nil
}

// checkSource says whether the parent holds what a change starts from.
func checkSource(c gitview.Change, from string, old treeEntry, there bool) error {
	if c.Action == gitview.ActionAdd {
		return nil // what is in the way of a new file is judged once everything is taken away
	}
	switch {
	case !there:
		return gitview.Invalid("there is no file %q in the commit", from)
	case old.mode == modeDir:
		return gitview.Invalid("%q is a directory; name its files", from)
	case old.regular(), old.mode == modeLink && c.Action == gitview.ActionDelete:
		return nil
	case old.mode == modeLink:
		return gitview.Invalid("%q is a symbolic link; use a Git client to change it", from)
	}
	return gitview.Invalid("%q is not a file but a commit of another repository; use a Git client to change it", from)
}

// place puts a new file in the view: every part of its path before the last is a directory or is not there yet, nothing has its name, and
// no part differs only in case from a name beside it, which many systems cannot check out.
func (e *edit) place(p string, entry treeEntry) error {
	dirs := append(parentsOf(p)[1:], p)
	for _, d := range dirs {
		parent, name := dirOf(d), path.Base(d)
		old, there := e.view.at(d)
		switch {
		case there && d == p:
			return gitview.Invalid("there is already a %q", p)
		case there && old.mode == modeDir:
			continue
		case there && old.mode == modeLink:
			return gitview.Invalid("%q is a symbolic link, so nothing can be written under it", d)
		case there:
			return gitview.Invalid("%q is not a directory, so nothing can be written under it", d)
		}
		if other, clash := e.names(parent)[strings.ToLower(name)]; clash {
			return gitview.Invalid("%q and %q differ only in case, which many systems cannot check out", d, path.Join(parent, other))
		}
		made := treeEntry{mode: modeDir}
		if d == p {
			made = entry
		}
		if e.view[parent] == nil {
			e.view[parent] = map[string]treeEntry{}
		}
		e.view[parent][name] = made
		e.names(parent)[strings.ToLower(name)] = name
	}
	return nil
}

// names are the names of a directory by their lower-case form. It is asked first once everything is taken away.
func (e *edit) names(dir string) map[string]string {
	if m := e.folded[dir]; m != nil {
		return m
	}
	m := make(map[string]string, len(e.view[dir]))
	for name := range e.view[dir] {
		m[strings.ToLower(name)] = name
	}
	e.folded[dir] = m
	return m
}
