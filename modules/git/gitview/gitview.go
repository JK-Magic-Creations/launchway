// Package gitview is what the Git module's read operations hand out, and the checks of what they are given: the types of the answers (a
// ref with its tip, a commit, a tree, a blob, a comparison, a blame), the errors, and the validation of a ref, a path and a commit id
// before any of them reaches Git. The role (the part that runs Git) returns these types and the module (the part that answers the API)
// shows them, so the two share no more than this package.
package gitview

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// The errors of the read operations.
var (
	// ErrInvalid is input the read refuses before Git sees it: a ref, a path, a commit id or a range that is not one.
	ErrInvalid = errors.New("gitview: the request is not valid")
	// ErrNotFound is a repository, a ref, a commit or a path that is not there. A repository the caller may not read is not there.
	ErrNotFound = errors.New("gitview: not found")
	// ErrNoRepository is a repository that is not on the server: it is being purged, or the Git storage lags the records. It is an ErrNotFound
	// for a reader that only asks whether something is there, and something a reader that works on a pull request tells from a commit that
	// is gone: only a missing commit says a revision can never be read, a missing repository says nothing of it.
	ErrNoRepository = errors.New("gitview: there is no such repository")
	// ErrNoPath is a path that is not in the commit that was read, which was there. It is an ErrNotFound for a reader that only asks whether
	// something is there; a reader that must know that the file is not there (and not that the commit is gone) tests for it.
	ErrNoPath = errors.New("gitview: there is no such path")
	// ErrBusy is a read that found the server serving as many reads as it will, or the caller with as many as one caller may.
	ErrBusy = errors.New("gitview: the server is busy with other reads; try again in a moment")
	// ErrTooLarge is a read that cannot be answered inside its bounds (a history too deep to page into, a file too large to blame).
	ErrTooLarge = errors.New("gitview: the answer is larger than a read may give")
	// ErrTooSlow is a read that took longer than one read of Git may: the role ended it. It is also an ErrTooLarge, as it always was, for the
	// reader that only knows the read could not be answered inside its bounds.
	ErrTooSlow = errors.New("gitview: the read took longer than a read may")
	// ErrCommandFailed is a read whose Git command ended with an error that is not a missing commit or ref: the same read fails the same way
	// again, so a reader that works on a revision counts it against the revision.
	ErrCommandFailed = errors.New("gitview: a Git command of the read failed")
	// ErrNotReady is a server whose Git storage is not there yet.
	ErrNotReady = errors.New("gitview: the Git storage is not ready")
	// ErrUnreachable is a server that keeps no repositories and could not ask the one that does. It is an ErrNotReady: the same
	// request works once that server answers.
	ErrUnreachable = errors.New("gitview: the Git server cannot be reached")
)

// NoRepository is ErrNoRepository with the sentence to show.
func NoRepository() error {
	return &Refusal{Reason: ErrNoRepository, Detail: "there is no such repository"}
}

// NoPath is ErrNoPath with the sentence to show.
func NoPath(p string) error {
	return &Refusal{Reason: ErrNoPath, Detail: fmt.Sprintf("there is no %q at that ref", p)}
}

// Refusal is an error with the sentence to show.
type Refusal struct {
	Reason error
	Detail string
}

func (r *Refusal) Error() string { return r.Reason.Error() + ": " + r.Detail }
func (r *Refusal) Unwrap() error { return r.Reason }

// Is says a refusal of a missing repository or path is a refusal of something not found as well.
func (r *Refusal) Is(target error) bool {
	return target == ErrNotFound && (r.Reason == ErrNoRepository || r.Reason == ErrNoPath)
}

// Invalid is ErrInvalid with the sentence to show.
func Invalid(format string, a ...any) error {
	return &Refusal{Reason: ErrInvalid, Detail: fmt.Sprintf(format, a...)}
}

// Missing is ErrNotFound with the sentence to show.
func Missing(format string, a ...any) error {
	return &Refusal{Reason: ErrNotFound, Detail: fmt.Sprintf(format, a...)}
}

// Caller says who reads and for which repository, for the limits that keep one caller from taking every slot.
type Caller struct {
	// Key names the caller (the principal) for the per-caller share of the slots.
	Key string
	// Organization and Repository are the repository to read.
	Organization, Repository uuid.UUID
	// Unattended says nobody waits for the answer: a commit made so leaves one of the places for commits to the people who do.
	Unattended bool
}

// CommitSummary is a commit as a list shows it.
type CommitSummary struct {
	ID         string    `json:"id"`
	Subject    string    `json:"subject"`
	Author     string    `json:"author"`
	AuthoredAt time.Time `json:"authored_at"`
}

// Ref is a branch or a tag with the commit it ends at.
type Ref struct {
	Name string `json:"name"`
	// Kind is "branch" or "tag".
	Kind      string        `json:"kind"`
	IsDefault bool          `json:"is_default"`
	Tip       CommitSummary `json:"tip"`
	// Annotated says a tag has a message of its own, which TagMessage holds.
	Annotated  bool   `json:"annotated"`
	TagMessage string `json:"tag_message,omitempty"`
	// Ahead and Behind are the commits the branch has that the base lacks, and the reverse; -1 when they were not counted (the time of
	// the list ran out). When CountsBounded is true they are at least these: past the bound the count stopped.
	Ahead         int  `json:"ahead"`
	Behind        int  `json:"behind"`
	CountsBounded bool `json:"counts_bounded"`
}

// CoveredRefs is what a pattern of refs covers of a repository.
type CoveredRefs struct {
	// Branches and Tags are how many it covers, and AllBranches how many there are.
	Branches, AllBranches, Tags int
	// First are the first of them by name, each a full ref and the commit it ends at.
	First []RefAt
}

// RefAt is a full ref and the commit it ends at.
type RefAt struct{ Ref, Commit string }

// Cover counts the refs for which covers answers true, and names the first of them, at most limit.
func Cover(refs []RefAt, covers func(ref string) bool, limit int) CoveredRefs {
	var out CoveredRefs
	for _, r := range refs {
		branch := strings.HasPrefix(r.Ref, "refs/heads/")
		if branch {
			out.AllBranches++
		}
		if !covers(r.Ref) {
			continue
		}
		if branch {
			out.Branches++
		} else {
			out.Tags++
		}
		if len(out.First) < limit {
			out.First = append(out.First, r)
		}
	}
	return out
}

// RefQuery asks for a page of refs.
type RefQuery struct {
	// Kind is "branch" or "tag".
	Kind string
	// Contains keeps the refs whose name holds the text, in any case.
	Contains string
	// After is the name of the last ref of the previous page.
	After string
	Limit int
	// Base is the branch ahead and behind are counted against (branches only); empty is the repository's default branch.
	Base string
	// Default is the name of the repository's default branch, which the answer marks.
	Default string
}

// RefPage is a page of refs, by name.
type RefPage struct {
	Items []Ref
	// More says another page follows the last item.
	More bool
}

// CommitEntry is a commit of a log.
type CommitEntry struct {
	CommitSummary
	Committer   string    `json:"committer"`
	CommittedAt time.Time `json:"committed_at"`
	Parents     []string  `json:"parents"`
}

// CommitQuery asks for a page of the log of a ref.
type CommitQuery struct {
	// Rev is a branch, a tag or a commit id; on a later page it is the commit id of the first page's tip.
	Rev string
	// Path keeps the commits that changed it.
	Path string
	// Skip is how many commits of the log the page starts after.
	Skip, Limit int
}

// CommitPage is a page of a log. Tip is the commit the log was read from, which the next page is read from too.
type CommitPage struct {
	Tip   string
	Items []CommitEntry
	// More says another page follows the last item; TooDeep that the log is deeper than a page may skip into, so it ends here.
	More, TooDeep bool
}

// FileChange is a file a commit or a comparison changed.
type FileChange struct {
	Path string `json:"path"`
	// OldPath is where a renamed or copied file was.
	OldPath string `json:"old_path,omitempty"`
	// Status is A (added), M (modified), D (deleted), R (renamed), C (copied) or T (the type changed).
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary"`
	// ChangeID is the same for the same change to the same file: a hash of its two versions, their modes and its old path.
	ChangeID string `json:"-"`
}

// Signature is what a commit says of its signature, without checking it: the server holds no keys to check one with.
type Signature struct {
	Present bool `json:"present"`
	// Kind is "openpgp", "ssh" or "x509" when Present.
	Kind string `json:"kind,omitempty"`
}

// Commit is one commit with its whole message and the files it changed.
type Commit struct {
	CommitEntry
	Message        string       `json:"message"`
	Signature      Signature    `json:"signature"`
	Files          []FileChange `json:"files"`
	FilesTruncated bool         `json:"files_truncated"`
	Additions      int          `json:"additions"`
	Deletions      int          `json:"deletions"`
	// Patch is the change to the one file asked for, against the first parent, or against nothing for a first commit.
	Patch *Patch `json:"patch,omitempty"`
}

// TreeEntry is an entry of a directory.
type TreeEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Kind is "file", "dir", "symlink" or "submodule".
	Kind string `json:"kind"`
	Mode string `json:"mode"`
	ID   string `json:"id"`
	// Size is the size of a file in bytes; zero for the rest.
	Size int64 `json:"size"`
	// Last is the newest commit that changed the entry; nil when not asked for or beyond the search bound.
	Last *CommitSummary `json:"last_commit,omitempty"`
}

// TreeQuery asks for the entries of a directory at a ref.
type TreeQuery struct {
	Rev, Path string
	// WithLast asks for the last commit of each entry.
	WithLast bool
}

// Tree is a directory at a commit.
type Tree struct {
	Commit  string      `json:"commit"`
	Path    string      `json:"path"`
	ID      string      `json:"id"`
	Entries []TreeEntry `json:"entries"`
	// Truncated says the directory has more entries than a read lists; LastBounded that the last commit of some entries was not found
	// within the search bound (they changed further back).
	Truncated   bool `json:"truncated"`
	LastBounded bool `json:"last_bounded"`
}

// Blob is a file at a commit.
type Blob struct {
	Commit string `json:"commit"`
	Path   string `json:"path"`
	ID     string `json:"id"`
	Mode   string `json:"mode"`
	// Kind is "file", "symlink" or "submodule".
	Kind string `json:"kind"`
	Size int64  `json:"size"`
	// Binary says the file is not text. Truncated says the content stops at the bound (the first part of a text file) or is absent (a
	// binary file over the bound). Encoding is "utf8" or "base64".
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Encoding  string `json:"encoding,omitempty"`
	Content   string `json:"content,omitempty"`
}

// Patch is the change to one file, as a patch.
type Patch struct {
	Path      string `json:"path"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Text      string `json:"text,omitempty"`
}

// CompareQuery asks to compare two refs. Path, when set, asks for the patch of that file.
type CompareQuery struct {
	Base, Head, Path string
}

// Compare is the difference between two refs: from the commit they have in common to the head.
type Compare struct {
	Base      string `json:"base"`
	Head      string `json:"head"`
	MergeBase string `json:"merge_base,omitempty"`
	// Ahead is how many commits the head has that the base lacks, and Behind the reverse; when CountsBounded they are at least these.
	Ahead         int           `json:"ahead"`
	Behind        int           `json:"behind"`
	CountsBounded bool          `json:"counts_bounded"`
	Commits       []CommitEntry `json:"commits"`
	CommitsCut    bool          `json:"commits_truncated"`
	Files         []FileChange  `json:"files"`
	FilesCut      bool          `json:"files_truncated"`
	Additions     int           `json:"additions"`
	Deletions     int           `json:"deletions"`
	Patch         *Patch        `json:"patch,omitempty"`
}

// BlameQuery asks for the lines From to To (1-based, inclusive) of a file.
type BlameQuery struct {
	Rev, Path string
	From, To  int
}

// BlameLine is a line and the commit that last changed it.
type BlameLine struct {
	N      int    `json:"n"`
	Commit string `json:"commit"`
	Text   string `json:"text"`
	Origin int    `json:"origin"`
}

// BlameCommit is a commit the lines of a blame point at.
type BlameCommit struct {
	ID       string    `json:"id"`
	Author   string    `json:"author"`
	At       time.Time `json:"at"`
	Subject  string    `json:"subject"`
	Previous string    `json:"previous,omitempty"`
	Path     string    `json:"path"`
}

// Blame is the answer for a range of lines.
type Blame struct {
	Commit  string        `json:"commit"`
	Path    string        `json:"path"`
	Total   int           `json:"total"`
	From    int           `json:"from"`
	To      int           `json:"to"`
	Lines   []BlameLine   `json:"lines"`
	Commits []BlameCommit `json:"commits"`
}

// MaxPathBytes is the longest path a read takes.
const MaxPathBytes = 4096

// CleanPath checks a path inside a repository and returns it in its plain form: slashes only, no empty, "." or ".." part, no control
// character, no ".git" part. The empty path is the root.
func CleanPath(p string) (string, error) {
	if p == "" || p == "/" {
		return "", nil
	}
	if len(p) > MaxPathBytes || !utf8.ValidString(p) || strings.ContainsAny(p, "\\\x00") {
		return "", Invalid("that is not a path inside a repository")
	}
	p = strings.TrimSuffix(strings.TrimPrefix(p, "/"), "/")
	for _, part := range strings.Split(p, "/") {
		switch {
		case part == "" || part == "." || part == "..":
			return "", Invalid("%q is not a path inside a repository: no empty, . or .. parts", p)
		case strings.EqualFold(part, ".git"):
			return "", Invalid("a path may not contain a .git part")
		}
		for _, r := range part {
			if r < 0x20 || r == 0x7f {
				return "", Invalid("a path may not contain control characters")
			}
		}
	}
	return path.Clean(p), nil
}

// maxRevName is the most bytes of the name of a branch or a tag, without the refs/heads/ or refs/tags/ it may be given with.
const maxRevName = 200

// CheckRev refuses a ref, a commit id or a name that Git could take for an option, a range, a revision expression or a pathspec: it is
// a name of a branch or a tag, or a commit id, and nothing more. Every branch name the module allows (git.ValidBranch) passes as
// refs/heads/<name>. An @ or a brace alone is part of a name; @{ begins an expression, which Git allows in no name, and a bare @ is
// another word for HEAD.
func CheckRev(rev string) error {
	name := strings.TrimPrefix(rev, "refs/heads/")
	if name == rev {
		name = strings.TrimPrefix(rev, "refs/tags/")
	}
	if name == "" || len(name) > maxRevName || rev == "@" || strings.HasPrefix(rev, "-") || strings.HasSuffix(rev, ".") || strings.HasSuffix(rev, ".lock") ||
		strings.ContainsFunc(rev, notInRev) || strings.Contains(rev, "@{") || strings.Contains(rev, "..") || strings.Contains(rev, "//") || strings.HasPrefix(rev, "/") {
		return Invalid("%q is not a branch, a tag or a commit", rev)
	}
	return nil
}

// notInRev says whether a character may be in no ref name: a space, a control character, or one that Git reads as part of an expression.
func notInRev(r rune) bool { return r < 0x20 || r == 0x7f || strings.ContainsRune(" ~^:?*[\\", r) }

// CheckCommitID says whether s is a full commit id: 40 or 64 lower-case hexadecimal digits.
func CheckCommitID(s string) error {
	if len(s) != 40 && len(s) != 64 {
		return Invalid("%q is not a commit id", s)
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return Invalid("%q is not a commit id", s)
		}
	}
	return nil
}

// The reasons a run of maintenance did not pack a repository: the server is packing another one, or has no room for it.
var (
	ErrMaintainLater  = errors.New("gitview: another repository is being packed; this one is looked at again later")
	ErrMaintainNoRoom = errors.New("gitview: there is not twice the repository's size free on the disk, so it is not packed")
)
