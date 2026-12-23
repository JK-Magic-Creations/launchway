package gitview

import (
	"bytes"
	"errors"
	"fmt"
	"io"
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
	// MaxUpload is the most of a file given as bytes, and of all of them in one commit: what one request of bytes carries.
	MaxUpload = 16 << 20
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
	// Binary is the whole new content of a file that is not text, given in place of Text. It does not cross to a peer as it is: the
	// bytes of a file go after the message, as Stream.
	Binary []byte `json:",omitempty"`
	// Stream is Binary for content that is read where it is used, so that it is never held whole.
	Stream *Stream `json:",omitempty"`
	// Blob is the id of the version of the file the caller read (of From, for a rename), or empty when the caller names a commit instead.
	Blob string
}

// Stream is the content of a file: its size, and a reader of it, which is asked for once.
type Stream struct {
	Size int64
	Open func() io.Reader `json:"-"`
}

// Writes says whether the change gives its file new content.
func (c Change) Writes() bool { return c.Text != nil || c.Binary != nil || c.Stream != nil }

// Content is what the change writes to its file and how long that is, or false when it writes nothing new. A Stream is read once.
func (c Change) Content() (io.Reader, int64, bool) {
	switch {
	case c.Text != nil:
		return strings.NewReader(*c.Text), int64(len(*c.Text)), true
	case c.Binary != nil:
		return bytes.NewReader(c.Binary), int64(len(c.Binary)), true
	case c.Stream != nil && c.Stream.Open != nil:
		return c.Stream.Open(), c.Stream.Size, true
	}
	return nil, 0, false
}

// twice says the content is given in more than one way.
func (c Change) twice() bool {
	return c.Text != nil && (c.Binary != nil || c.Stream != nil) || c.Binary != nil && c.Stream != nil
}

// bytesOf is how long the content given as bytes is.
func (c Change) bytesOf() int64 {
	if c.Stream != nil {
		return c.Stream.Size
	}
	return int64(len(c.Binary))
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
	// Ref, when set, asks for a branch or a tag to be made, moved away or removed instead of a commit of files: no other field but By
	// and When is read.
	Ref *RefWrite
}

// MaxTagMessage is the longest message of an annotated tag.
const MaxTagMessage = 65536

// RefWrite asks for one branch or tag to be made or removed. Name is its full name. From is the branch, tag or commit a new one
// starts at. Message makes a tag annotated. Delete removes Name. Gone, on a branch that is renamed, is the full name of the branch
// that goes when Name is made at where it was, in one step; From is not read then.
type RefWrite struct {
	Name, From, Message, Gone string
	Delete                    bool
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
	// Held names a pack that stayed with the repository, too large to be sent here and back: PublishWrite reads it there.
	Held string `json:",omitempty"`
	// Abandon asks PublishWrite to let a held pack go and do nothing else: the write is not going to be made.
	Abandon bool `json:",omitempty"`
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

// maxKeptName is the most bytes of names a move of a ref may have.
const maxKeptName = 255

// Check refuses a write that is not one, before Git sees any of it, and returns it with its paths in their plain form.
func (w Write) Check() (Write, error) {
	if w.Ref != nil {
		return w, w.Ref.check()
	}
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

func (r RefWrite) check() error {
	short, tag, err := shortRef(r.Name)
	if err != nil {
		return err
	}
	// What is kept of a move until it is recorded holds 255 bytes of names: a branch by its short name, a tag by its full one.
	kept := len(short)
	if tag {
		kept = len(r.Name)
	}
	if r.Gone != "" {
		kept += 1 + len(strings.TrimPrefix(r.Gone, "refs/heads/"))
	}
	if kept > maxKeptName {
		return Invalid("the name is too long: at most %d bytes, and for a rename the two names together", maxKeptName)
	}
	if r.Gone != "" {
		return r.checkRename(short, tag)
	}
	switch {
	case r.Delete && (r.From != "" || r.Message != ""):
		return Invalid("a deletion names only what is removed")
	case r.Delete:
		return nil
	case r.From == "":
		return Invalid("say what %q starts at", short)
	case r.Message != "" && !tag:
		return Invalid("only a tag has a message")
	case len(r.Message) > MaxTagMessage || strings.Contains(r.Message, "\x00"):
		return Invalid("the message of a tag is text of at most %d bytes", MaxTagMessage)
	}
	return CheckRev(r.From)
}

func (r RefWrite) checkRename(short string, tag bool) error {
	was, wasTag, err := shortRef(r.Gone)
	switch {
	case err != nil, tag, wasTag, was == short:
	case !r.Delete && r.From == "" && r.Message == "":
		return nil
	}
	return Invalid("a branch is renamed to another name of a branch")
}

// shortRef is the short name of a full branch or tag name, and whether it is a tag's. A name that begins with refs/ again is refused:
// it would read as a full name where the short one is shown.
func shortRef(full string) (short string, tag bool, err error) {
	short, ok := strings.CutPrefix(full, "refs/heads/")
	if !ok {
		short, tag = strings.CutPrefix(full, "refs/tags/")
		ok = tag
	}
	if !ok || strings.HasPrefix(short, "refs/") || CheckRev(full) != nil {
		return "", false, Invalid("%q is not a branch or tag name", strings.TrimPrefix(strings.TrimPrefix(full, "refs/heads/"), "refs/tags/"))
	}
	return short, tag, nil
}

// checkChanges checks each change, that no two name one path, and the size of them all.
func (w Write) checkChanges() (Write, error) {
	changes := make([]Change, 0, len(w.Changes))
	seen, total, binary := map[string]bool{}, 0, int64(0)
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
		binary += c.bytesOf()
		changes = append(changes, c)
	}
	if total > MaxWriteText {
		return w, Invalid("the files of one commit come to more than %d MiB; use a Git client for more", MaxWriteText>>20)
	}
	if binary > MaxUpload {
		return w, Invalid("the files of one commit come to more than %d MiB; use a Git client for more", MaxUpload>>20)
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
	writes := c.Writes()
	needsText := c.Action == ActionAdd || c.Action == ActionUpdate
	switch {
	case !needsText && c.Action != ActionDelete && c.Action != ActionRename:
		return Invalid("%q is not add, update, delete or rename", c.Action)
	case c.twice():
		return Invalid("give %q its text or its content, not both", c.Path)
	case needsText && !writes:
		return Invalid("%q needs its text", c.Path)
	case c.Action == ActionDelete && writes:
		return Invalid("%q is deleted, so it has no text", c.Path)
	case c.Action != ActionRename && c.From != "":
		return Invalid("only a rename says what a file was called: %q", c.Path)
	}
	return nil
}

func (c Change) checkText() error {
	switch {
	case c.bytesOf() > MaxUpload || c.bytesOf() < 0:
		return Invalid("%q is larger than %d MiB; push it with a Git client", c.Path, MaxUpload>>20)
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

// ArchiveQuery asks for the files of a ref as one archive.
type ArchiveQuery struct {
	Rev string `json:"rev"`
	// Format is zip or tar.gz.
	Format string `json:"format"`
	// Folder is the folder every path of the archive is under: a plain name.
	Folder string `json:"folder"`
}

// Check says whether the query names a format and a folder the server makes.
func (q ArchiveQuery) Check() error {
	switch {
	case q.Format != "zip" && q.Format != "tar.gz":
		return Invalid("a snapshot is a zip or a tar.gz")
	case q.Folder == "" || strings.Trim(q.Folder, ".") == "" || strings.ContainsAny(q.Folder, "/\\\x00\n\r"):
		return Invalid("that is not the name of a folder")
	}
	return nil
}
