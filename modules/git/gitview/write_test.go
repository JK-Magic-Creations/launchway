package gitview_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

var (
	commitID = strings.Repeat("a", 40)
	blobID   = strings.Repeat("b", 40)
)

func text(s string) *string { return &s }

// write is a commit that is in order, for a test to take one thing out of order.
func write(changes ...gitview.Change) gitview.Write {
	return gitview.Write{Branch: "main", Base: commitID, Message: "Add a retry budget", Changes: changes}
}

// same says whether two writes ask for one commit, each text the very one that was given.
func same(a, b gitview.Write) bool {
	return a.Branch == b.Branch && a.NewBranch == b.NewBranch && a.Base == b.Base && a.Message == b.Message && slices.EqualFunc(a.Changes, b.Changes, func(x, y gitview.Change) bool {
		return x.Action == y.Action && x.Path == y.Path && x.From == y.From && x.Text == y.Text && bytes.Equal(x.Binary, y.Binary) && x.Blob == y.Blob
	})
}

// refused checks that a write is refused as invalid, with the sentence its caller is shown.
func refused(t *testing.T, name string, w gitview.Write, want string) {
	t.Helper()
	_, err := w.Check()
	var r *gitview.Refusal
	if !errors.Is(err, gitview.ErrInvalid) || !errors.As(err, &r) || r.Detail != want {
		t.Errorf("%s: %v, want %q", name, err, want)
	}
}

func TestACommitOfEachKindOfChangeIsTakenAsItWasGiven(t *testing.T) {
	changes := []gitview.Change{
		{Action: gitview.ActionAdd, Path: "docs/new.md", Text: text("")},
		{Action: gitview.ActionUpdate, Path: "a.go", Text: text("package a\n"), Blob: blobID},
		{Action: gitview.ActionDelete, Path: "old.go"},
		{Action: gitview.ActionRename, From: "x.go", Path: "y.go"},
		{Action: gitview.ActionRename, From: "p.go", Path: "q.go", Text: text("package q\n"), Blob: strings.Repeat("c", 64)},
	}
	for name, change := range map[string]func(*gitview.Write){
		"on the branch":              func(*gitview.Write) {},
		"on a new branch":            func(w *gitview.Write) { w.NewBranch = "retry/budget" },
		"on a base of sixty-four":    func(w *gitview.Write) { w.Base = strings.Repeat("0", 64) },
		"with a message of one word": func(w *gitview.Write) { w.Message = "Fix" },
	} {
		w := write(changes...)
		change(&w)
		if got, err := w.Check(); err != nil || !same(got, w) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// The first commit of a repository has no base, and so has one that names the version of each file it read.
func TestACommitWithNoBaseNamesTheVersionOfEveryFileItRead(t *testing.T) {
	w := write(
		gitview.Change{Action: gitview.ActionAdd, Path: "README.md", Text: text("# Payments\n")},
		gitview.Change{Action: gitview.ActionUpdate, Path: "a.go", Text: text("a"), Blob: blobID},
		gitview.Change{Action: gitview.ActionDelete, Path: "b.go", Blob: blobID},
		gitview.Change{Action: gitview.ActionRename, From: "c.go", Path: "d.go", Blob: blobID},
	)
	w.Base = ""
	if _, err := w.Check(); err != nil {
		t.Errorf("each version is named: %v", err)
	}
	for file, c := range map[string]gitview.Change{
		"a.go": {Action: gitview.ActionUpdate, Path: "a.go", Text: text("a")},
		"b.go": {Action: gitview.ActionDelete, Path: "b.go"},
		"c.go": {Action: gitview.ActionRename, From: "c.go", Path: "d.go"}, // the version is of the file that was read, not of its new name
	} {
		w = write(c)
		w.Base = ""
		refused(t, c.Action, w, fmt.Sprintf("name the commit you read, or the version of %q you read", file))
	}
}

func TestACommitThatIsNotOneIsRefusedInWords(t *testing.T) {
	ok := gitview.Change{Action: gitview.ActionDelete, Path: "a.go"}
	many := make([]gitview.Change, gitview.MaxChanges+1)
	for i := range many {
		many[i] = gitview.Change{Action: gitview.ActionDelete, Path: fmt.Sprintf("f%d", i)}
	}
	if _, err := write(many[1:]...).Check(); err != nil {
		t.Errorf("as many files as a commit may change: %v", err)
	}
	for name, c := range map[string]struct {
		change func(*gitview.Write)
		want   string
	}{
		"no branch":                  {func(w *gitview.Write) { w.Branch = "" }, "a commit needs its branch"},
		"a branch that is an option": {func(w *gitview.Write) { w.Branch = "a..b" }, `"a..b" is not a branch name`},
		"a new branch that is none":  {func(w *gitview.Write) { w.NewBranch = "a b" }, `"a b" is not a branch name`},
		"the same branch twice":      {func(w *gitview.Write) { w.NewBranch = "main" }, "the new branch has the name of the branch it is made from"},
		"a short base":               {func(w *gitview.Write) { w.Base = "abc123" }, "the base is the whole id of a commit"},
		"a branch as the base":       {func(w *gitview.Write) { w.Base = "main" }, "the base is the whole id of a commit"},
		"no message":                 {func(w *gitview.Write) { w.Message = "" }, "a commit needs a message"},
		"a message of spaces":        {func(w *gitview.Write) { w.Message = " \n\t" }, "a commit needs a message"},
		"no change":                  {func(w *gitview.Write) { w.Changes = nil }, "a commit changes 1 to 100 files"},
		"one change too many":        {func(w *gitview.Write) { w.Changes = many }, "a commit changes 1 to 100 files"},
	} {
		w := write(ok)
		c.change(&w)
		refused(t, name, w, c.want)
	}
}

func TestAChangeThatIsNotOneIsRefusedInWords(t *testing.T) {
	long := strings.Repeat("a", gitview.MaxWritePath)
	if _, err := write(gitview.Change{Action: gitview.ActionDelete, Path: long}).Check(); err != nil {
		t.Errorf("the longest path: %v", err)
	}
	for name, c := range map[string]struct {
		change gitview.Change
		want   string
	}{
		"an action that is none":       {gitview.Change{Action: "chmod", Path: "a"}, `"chmod" is not add, update, delete or rename`},
		"no action":                    {gitview.Change{Path: "a"}, `"" is not add, update, delete or rename`},
		"an add with no text":          {gitview.Change{Action: gitview.ActionAdd, Path: "a"}, `"a" needs its text`},
		"an update with no text":       {gitview.Change{Action: gitview.ActionUpdate, Path: "a"}, `"a" needs its text`},
		"a delete with text":           {gitview.Change{Action: gitview.ActionDelete, Path: "a", Text: text("")}, `"a" is deleted, so it has no text`},
		"an update from another file":  {gitview.Change{Action: gitview.ActionUpdate, Path: "a", From: "b", Text: text("")}, `only a rename says what a file was called: "a"`},
		"a rename to itself":           {gitview.Change{Action: gitview.ActionRename, Path: "a", From: "a"}, `"a" is renamed to itself`},
		"a rename from nothing":        {gitview.Change{Action: gitview.ActionRename, Path: "a"}, `"" is not the plain path of a file: no slash at the start or the end`},
		"an add of a version":          {gitview.Change{Action: gitview.ActionAdd, Path: "a", Text: text(""), Blob: blobID}, `"a" is added, so there is no version of it that was read`},
		"a version cut short":          {gitview.Change{Action: gitview.ActionDelete, Path: "a", Blob: "bbbb"}, `the version of "a" is the whole id of a blob`},
		"a rename's version cut short": {gitview.Change{Action: gitview.ActionRename, Path: "a", From: "b", Blob: "bbbb"}, `the version of "b" is the whole id of a blob`},
		"a slash at the start":         {gitview.Change{Action: gitview.ActionDelete, Path: "/a"}, `"/a" is not the plain path of a file: no slash at the start or the end`},
		"a slash at the end":           {gitview.Change{Action: gitview.ActionDelete, Path: "a/"}, `"a/" is not the plain path of a file: no slash at the start or the end`},
		"the root":                     {gitview.Change{Action: gitview.ActionDelete, Path: "/"}, `"/" is not the plain path of a file: no slash at the start or the end`},
		"a path that leads out":        {gitview.Change{Action: gitview.ActionDelete, Path: "../a"}, `"../a" is not a path inside a repository: no empty, . or .. parts`},
		"Git's own directory":          {gitview.Change{Action: gitview.ActionAdd, Path: ".Git/hooks/x", Text: text("")}, "a path may not contain a .git part"},
		"a rename out of Git's own":    {gitview.Change{Action: gitview.ActionRename, Path: "a", From: ".git/config"}, "a path may not contain a .git part"},
		"a path that is too long":      {gitview.Change{Action: gitview.ActionDelete, Path: long + "a"}, "a path is longer than 1024 bytes"},
		"bytes that are no text":       {gitview.Change{Action: gitview.ActionAdd, Path: "a", Text: text("\xff\xfe")}, `"a" is not text; use a Git client for it`},
		"a zero byte":                  {gitview.Change{Action: gitview.ActionUpdate, Path: "a", Text: text("a\x00b")}, `"a" is not text; use a Git client for it`},
	} {
		refused(t, name, write(c.change), c.want)
	}
}

// No path is written twice in one commit: which of the two holds would be a guess. The old name of a renamed file counts too.
func TestNoTwoChangesOfACommitNameOnePath(t *testing.T) {
	add := func(p string) gitview.Change {
		return gitview.Change{Action: gitview.ActionAdd, Path: p, Text: text("")}
	}
	move := func(from, to string) gitview.Change {
		return gitview.Change{Action: gitview.ActionRename, From: from, Path: to}
	}
	for name, c := range map[string]struct {
		changes []gitview.Change
		path    string
	}{
		"twice":                 {[]gitview.Change{add("a"), add("a")}, "a"},
		"a rename onto an add":  {[]gitview.Change{add("b"), move("a", "b")}, "b"},
		"an add where one was":  {[]gitview.Change{move("a", "b"), add("a")}, "a"},
		"two files to one name": {[]gitview.Change{move("a", "c"), move("b", "c")}, "c"},
		"a chain of renames":    {[]gitview.Change{move("a", "b"), move("b", "c")}, "b"},
	} {
		refused(t, name, write(c.changes...), fmt.Sprintf("%q is named by two changes", c.path))
	}
	if _, err := write(add("a"), add("A"), move("b", "c")).Check(); err != nil {
		t.Errorf("different paths: %v", err)
	}
}

func TestTheTextOfACommitIsBoundedForAFileAndForAll(t *testing.T) {
	full := text(strings.Repeat("x", gitview.MaxFileText))
	files := make([]gitview.Change, gitview.MaxWriteText/gitview.MaxFileText)
	for i := range files {
		files[i] = gitview.Change{Action: gitview.ActionAdd, Path: fmt.Sprintf("f%d", i), Text: full}
	}
	if _, err := write(files...).Check(); err != nil {
		t.Errorf("as much as a commit takes: %v", err)
	}
	one := gitview.Change{Action: gitview.ActionAdd, Path: "more", Text: text("x")}
	refused(t, "a byte more in all", write(append(files, one)...), "the files of one commit come to more than 5 MiB; use a Git client for more")
	one.Text = text(*full + "x")
	refused(t, "a byte more in a file", write(one), `"more" is larger than 1 MiB; use a Git client for it`)
}

// A conflict is told from every other error, and says which files changed and that nothing was written.
func TestAConflictSaysWhatChanged(t *testing.T) {
	one := []gitview.MovedFile{{Path: "a.go", Blob: blobID}}
	two := append(one, gitview.MovedFile{Path: "gone.go"})
	for want, files := range map[string][]gitview.MovedFile{
		`"a.go" changed on main since you read it. Nothing was written`:                 one,
		"2 files of this commit changed on main since you read it. Nothing was written": two,
	} {
		err := fmt.Errorf("make the commit: %w", gitview.Moved("main", commitID, files))
		var c *gitview.Conflict
		if !errors.Is(err, gitview.ErrConflict) || errors.Is(err, gitview.ErrInvalid) || !errors.As(err, &c) {
			t.Fatalf("%v is no conflict", err)
		}
		if c.Detail != want || c.Branch != "main" || c.Tip != commitID || !slices.Equal(c.Files, files) {
			t.Errorf("the conflict: %+v, %v; want %q", c, err, want)
		}
	}
}

// What is missing by name is not found as well; what is not missing is not.
func TestAMissingRepositoryAndAMissingPathAreNotFound(t *testing.T) {
	for want, err := range map[string]error{"there is no such repository": gitview.NoRepository(), `there is no "a.go" at that ref`: gitview.NoPath("a.go")} {
		var r *gitview.Refusal
		if !errors.Is(err, gitview.ErrNotFound) || !errors.As(err, &r) || r.Detail != want {
			t.Errorf("%v, want %q", err, want)
		}
	}
	if errors.Is(gitview.NoPath("a"), gitview.ErrNoRepository) || errors.Is(gitview.NoRepository(), gitview.ErrNoPath) || errors.Is(gitview.Invalid("x"), gitview.ErrNotFound) {
		t.Error("one refusal is taken for another")
	}
}
