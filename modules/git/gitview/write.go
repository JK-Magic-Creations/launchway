package gitview

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// The bounds of one commit of files. They are part of the contract of the operation, so they are not settings.
const (
	// MaxChanges is the most files one commit changes.
	MaxChanges = 100
	// MaxFileText is the most text of one file, in bytes, and MaxWriteText the most of all the files of one commit.
	MaxFileText  = 1 << 20
	MaxWriteText = 5 << 20
	// MaxWritePath is the longest path a commit writes: what Git and the file systems people check out on take without trouble.
	MaxWritePath = 1024
)

// The actions of a change.
const (
	ActionAdd    = "add"
	ActionUpdate = "update"
	ActionDelete = "delete"
	ActionRename = "rename"
)

// Change is what a commit does to one file.
type Change struct {
	Action string
	// Path is the file, and for a rename the name it is given. From is the name a renamed file has now.
	Path, From string
	// Text is the whole new text of the file. It is needed to add and to update, and nil for a rename that keeps the text.
	Text *string
	// Blob is the id of the version of the file the caller read (of From, for a rename), or empty when the caller names a commit instead.
	Blob string
}

// source is the path the change reads: the one that must be there, or for an add must not be.
func (c Change) source() string {
	if c.Action == ActionRename {
		return c.From
	}
	return c.Path
}

// Person is the author and the committer of a commit.
type Person struct{ Name, Address string }

// Write asks for a commit of files.
type Write struct {
	// Branch is the branch the caller read, and NewBranch the branch to make from it, or empty to commit to Branch. Both are short names.
	Branch, NewBranch string
	// Base is the commit the caller read, or empty when every change names the version of its file, or the repository has no commit.
	Base    string
	Changes []Change
	// Message is the whole message of the commit.
	Message string
	By      Person
	When    time.Time
}

// Prepared is a commit that was made and is in no repository yet: its objects are held in memory, and Ref moves only when it is published.
type Prepared struct {
	// Ref is the full name of the branch, Old what it must be at (all zeros when the commit makes the branch) and Commit what it moves to.
	Ref, Old, Commit string
	// Parent is the commit it follows, or empty for the first commit of a repository.
	Parent string
	// BaseMoved says the branch had moved since the caller read it, with none of the files of the commit changed.
	BaseMoved bool
	// Repeated says the branch already holds this commit, made by an earlier call for the same thing: there is nothing to publish.
	Repeated bool
	// Pack is the objects.
	Pack []byte
	// Drop is a branch to remove in the same move, by its full name, and DropAt the commit it must be at; empty for none.
	Drop, DropAt string
	// Kept says Ref is one of the server's own and no branch: nobody pushed it, no rule of the repository is about it, and what it changed is told
	// against Parent.
	Kept bool
}

// ErrConflict is a commit that was not made because the branch, or a file of the commit, is not what the caller read.
var ErrConflict = errors.New("gitview: the branch or a file changed since it was read")

// MovedFile is a file that is not what the caller read.
type MovedFile struct {
	Path string `json:"path"`
	// Blob is the version of the file now, or empty when there is no such file now.
	Blob string `json:"blob,omitempty"`
}

// Conflict is an ErrConflict that says what changed.
type Conflict struct {
	Branch string
	// Tip is where the branch is now, or empty when there is no such branch.
	Tip   string
	Files []MovedFile
	// Detail is the sentence to show.
	Detail string
}

func (c *Conflict) Error() string { return ErrConflict.Error() + ": " + c.Detail }
func (*Conflict) Unwrap() error   { return ErrConflict }

// Check refuses a write that is not one, before Git sees any of it, and returns it with its paths in their plain form.
func (w Write) Check() (Write, error) {
	for _, name := range []string{w.Branch, w.NewBranch} {
		if name == "" {
			continue
		}
		if err := CheckRev("refs/heads/" + name); err != nil {
			return w, Invalid("%q is not a branch name", name)
		}
	}
	switch {
	case w.Branch == "":
		return w, Invalid("a commit needs its branch")
	case w.NewBranch == w.Branch:
		return w, Invalid("the new branch has the name of the branch it is made from")
	case w.Base != "" && CheckCommitID(w.Base) != nil:
		return w, Invalid("the base is the whole id of a commit")
	case strings.TrimSpace(w.Message) == "":
		return w, Invalid("a commit needs a message")
	case len(w.Changes) == 0 || len(w.Changes) > MaxChanges:
		return w, Invalid("a commit changes 1 to %d files", MaxChanges)
	}
	return w.checkChanges()
}

// checkChanges checks each change, that no two name one path, and the size of them all.
func (w Write) checkChanges() (Write, error) {
	changes := make([]Change, 0, len(w.Changes))
	seen, total := map[string]bool{}, 0
	for _, given := range w.Changes {
		c, err := given.check(w.Base != "")
		if err != nil {
			return w, err
		}
		for _, p := range c.paths() {
			if seen[p] {
				return w, Invalid("%q is named by two changes", p)
			}
			seen[p] = true
		}
		if c.Text != nil {
			total += len(*c.Text)
		}
		changes = append(changes, c)
	}
	if total > MaxWriteText {
		return w, Invalid("the files of one commit come to more than %d MiB; use a Git client for more", MaxWriteText>>20)
	}
	w.Changes = changes
	return w, nil
}

// paths are the paths a change touches.
func (c Change) paths() []string {
	if c.Action == ActionRename {
		return []string{c.From, c.Path}
	}
	return []string{c.Path}
}

func (c Change) check(hasBase bool) (Change, error) {
	var err error
	if c.Path, err = writePath(c.Path); err != nil {
		return c, err
	}
	if err = c.checkAction(); err != nil {
		return c, err
	}
	if c.Action == ActionRename {
		if c.From, err = writePath(c.From); err != nil {
			return c, err
		}
		if c.From == c.Path {
			return c, Invalid("%q is renamed to itself", c.Path)
		}
	}
	switch {
	case c.Blob != "" && CheckCommitID(c.Blob) != nil:
		return c, Invalid("the version of %q is the whole id of a blob", c.source())
	case c.Blob != "" && c.Action == ActionAdd:
		return c, Invalid("%q is added, so there is no version of it that was read", c.Path)
	case c.Blob == "" && !hasBase && c.Action != ActionAdd:
		return c, Invalid("name the commit you read, or the version of %q you read", c.source())
	}
	return c, c.checkText()
}

func (c Change) checkAction() error {
	needsText := c.Action == ActionAdd || c.Action == ActionUpdate
	switch {
	case !needsText && c.Action != ActionDelete && c.Action != ActionRename:
		return Invalid("%q is not add, update, delete or rename", c.Action)
	case needsText && c.Text == nil:
		return Invalid("%q needs its text", c.Path)
	case c.Action == ActionDelete && c.Text != nil:
		return Invalid("%q is deleted, so it has no text", c.Path)
	case c.Action != ActionRename && c.From != "":
		return Invalid("only a rename says what a file was called: %q", c.Path)
	}
	return nil
}

func (c Change) checkText() error {
	switch {
	case c.Text == nil:
		return nil
	case len(*c.Text) > MaxFileText:
		return Invalid("%q is larger than %d MiB; use a Git client for it", c.Path, MaxFileText>>20)
	case !utf8.ValidString(*c.Text) || strings.Contains(*c.Text, "\x00"):
		return Invalid("%q is not text; use a Git client for it", c.Path)
	}
	return nil
}

// writePath is CleanPath for a path that is written, which is stricter: it is given in its plain form, names a file, and is one Git
// itself lets into a commit on any system. Git makes the last check of the name when the tree is made, with the protections of every
// system on.
func writePath(p string) (string, error) {
	clean, err := CleanPath(p)
	if err != nil {
		return "", err
	}
	if clean == "" || clean != p {
		return "", Invalid("%q is not the plain path of a file: no slash at the start or the end", p)
	}
	if len(p) > MaxWritePath {
		return "", Invalid("a path is longer than %d bytes", MaxWritePath)
	}
	return clean, nil
}

// Moved is a Conflict about files.
func Moved(branch, tip string, files []MovedFile) *Conflict {
	what := fmt.Sprintf("%d files of this commit changed", len(files))
	if len(files) == 1 {
		what = fmt.Sprintf("%q changed", files[0].Path)
	}
	return &Conflict{Branch: branch, Tip: tip, Files: files, Detail: what + " on " + branch + " since you read it. Nothing was written"}
}

// Published is what is known of a commit once the branch moved to it: the paths it changed, as far as the server read them.
type Published struct {
	Changed      []string
	ChangedKnown bool
}

// ErrUnknown is a commit that Git was given and said nothing of: the branch may have moved to it or not.
var ErrUnknown = errors.New("gitview: Git ended before it said whether the branch moved")
