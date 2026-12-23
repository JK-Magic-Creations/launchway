package gitview

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Method is how a pull request lands on its target branch.
type Method string

// The methods. A merge makes one commit with two parents, a squash one commit with the target as its only parent, and a rebase makes the
// commits of the source again on the target, or moves the target to the source when nothing else reached it.
const (
	MergeCommit Method = "merge"
	Squash      Method = "squash"
	Rebase      Method = "rebase"
)

// Methods is the set in a fixed order.
func Methods() []Method { return []Method{MergeCommit, Squash, Rebase} }

// MaxRebased is the most commits a rebase makes again: each is a merge of its own, and all of them are made in one request.
const MaxRebased = 100

// ServerRefs is the namespace of the refs that are the server's own: no push writes or deletes one.
const ServerRefs = "refs/launchway/"

// Merge is what a merge is asked to make: the branch Source, at Head and nowhere else, onto wherever the branch Target is.
type Merge struct {
	// Source and Target are short names of branches. Head is the commit that was looked at, and what is merged.
	Source, Target, Head string
	Method               Method
	// Message is the whole message of the one commit of a merge or a squash. A rebase keeps the messages there are.
	Message string
	// CreditAuthors adds the authors of the commits to the message of a squash, each once, as Git reads co-authors.
	CreditAuthors bool
	By            Person
	When          time.Time
	// DeleteSource removes the source branch in the same move, if it is still at Head: both happen or none does.
	DeleteSource bool
	// Try only finds out whether the merge can be made: the answer holds the commit it would make, and no pack to publish.
	Try bool
	// Keep is the full name of a ref under ServerRefs that holds the merge in place of the target, which stays where it is; empty for a merge
	// that lands.
	Keep string
}

// Check refuses a merge that names what cannot be merged.
func (m Merge) Check() error {
	for _, name := range []string{m.Source, m.Target} {
		if name == "" || CheckRev("refs/heads/"+name) != nil {
			return Invalid("%q is not a branch name", name)
		}
	}
	switch {
	case m.Source == m.Target:
		return Invalid("a branch is not merged into itself")
	case CheckCommitID(m.Head) != nil:
		return Invalid("the head of a merge is the whole id of a commit")
	case !slices.Contains(Methods(), m.Method):
		return Invalid("a merge is made by merge, squash or rebase, not %q", m.Method)
	case m.Keep != "" && !m.keepable():
		return Invalid("a merge that is kept beside the branches is one commit, under a ref of the server's own")
	case m.Method != Rebase && !m.Try && strings.TrimSpace(m.Message) == "":
		return Invalid("a commit needs a message")
	}
	return nil
}

// keepable says whether the merge can be kept under the ref Keep, beside the branches.
func (m Merge) keepable() bool {
	return strings.HasPrefix(m.Keep, ServerRefs) && CheckRev(m.Keep) == nil && !m.DeleteSource && !m.Try && m.Method == MergeCommit
}

// Why a merge cannot be made.
const (
	// SourceMoved and SourceGone: the source branch is not at the commit that was looked at, or not there.
	SourceMoved = "source_moved"
	SourceGone  = "source_gone"
	TargetGone  = "target_gone"
	// TargetMoved: a push reached the target while the merge was made. Nothing was written, and the merge can be made again.
	TargetMoved = "target_moved"
	// Conflicts: both branches changed the same thing.
	Conflicts = "conflicts"
	// NothingToMerge: the target holds everything of the source already.
	NothingToMerge = "nothing_to_merge"
	Unrelated      = "unrelated"
	// NotRebased: the source holds a merge commit, or more commits than a rebase makes again.
	NotRebased = "not_rebased"
)

// ErrNoMerge is a merge that cannot be made as things are. It is always a *NoMerge.
var ErrNoMerge = errors.New("gitview: the merge cannot be made")

// NoMerge says why a merge cannot be made. Nothing was written.
type NoMerge struct {
	Why string
	// Files are the paths in conflict, for Conflicts, at most MaxConflictFiles of them; More says there are others.
	Files []string
	More  bool
	// Detail is the sentence to show.
	Detail string
}

// MaxConflictFiles is the most files in conflict that an answer names.
const MaxConflictFiles = 200

func (e *NoMerge) Error() string { return ErrNoMerge.Error() + ": " + e.Detail }

// Unwrap lets a caller ask for ErrNoMerge.
func (*NoMerge) Unwrap() error { return ErrNoMerge }

// Unmergeable is a *NoMerge with its reason and a sentence.
func Unmergeable(why, format string, args ...any) *NoMerge {
	return &NoMerge{Why: why, Detail: fmt.Sprintf(format, args...)}
}
