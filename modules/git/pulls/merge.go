package pulls

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Code names one reason why a pull request cannot be merged now.
type Code string

// The codes. Those of the change itself come first, then those of its reviewers, then those of the branch it goes to.
const (
	BlockDraft     Code = "draft"
	BlockWIP       Code = "wip"
	BlockConflicts Code = "conflicts"
	// BlockMethod is a rebase of what cannot be rebased; another method may do.
	BlockMethod     Code = "method"
	BlockNothing    Code = "nothing_to_merge"
	BlockUnrelated  Code = "unrelated"
	BlockSourceGone Code = "source_gone"
	BlockTargetGone Code = "target_gone"
	// BlockMoved is a source branch that is at another commit than the pull request says yet.
	BlockMoved Code = "source_moved"
	// BlockChecking is Git too busy to say whether it can be merged.
	BlockChecking         Code = "checking"
	BlockChangesRequested Code = "changes_requested"
	BlockApprovals        Code = "approvals"
	// BlockPermission is a branch only maintainers and Owners move, and none of them approved this commit.
	BlockPermission Code = "permission"
	BlockBranchRule Code = "branch_rule"
	// BlockCheckFailed, BlockCheckPending and BlockCheckMissing are required checks that failed or were stopped, that go on, and that did not
	// report on the commit.
	BlockCheckFailed  Code = "check_failed"
	BlockCheckPending Code = "check_pending"
	BlockCheckMissing Code = "check_missing"
	// BlockArchived is a repository that takes no change.
	BlockArchived Code = "archived"
)

// Blocker is one reason, in words, and whose turn it is.
type Blocker struct {
	Code Code
	Text string
}

// Whose says who can take the reason away: the author, the reviewers, or the machine, for which one only waits.
func (b Blocker) Whose() string {
	switch b.Code {
	case BlockChangesRequested, BlockApprovals, BlockPermission:
		return "reviewers"
	case BlockChecking, BlockMoved, BlockCheckPending, BlockCheckMissing:
		return "machine"
	}
	return "author"
}

// The states of a pull request before the merge, as a page shows them. One that is merged or closed is told by its State.
const (
	ReadyToMerge = "ready"
	WaitingFor   = "waiting"
	BlockedNow   = "blocked"
	StillLooking = "checking"
)

// Readiness sums the reasons up: ready with none, checking while Git has not said, waiting when only reviewers are waited for.
func Readiness(blockers []Blocker) string {
	is := func(whose string) func(Blocker) bool { return func(b Blocker) bool { return b.Whose() == whose } }
	switch {
	case len(blockers) == 0:
		return ReadyToMerge
	case slices.ContainsFunc(blockers, is("author")):
		return BlockedNow
	case slices.ContainsFunc(blockers, is("machine")):
		return StillLooking
	}
	return WaitingFor
}

// IsWIP says a title marks the work as in progress.
func IsWIP(title string) bool {
	low := strings.ToLower(strings.TrimSpace(title))
	return low == "wip" || slices.ContainsFunc([]string{"wip:", "[wip]", "wip -", "draft:", "[draft]", "(wip)"}, func(p string) bool { return strings.HasPrefix(low, p) })
}

// Tally is what a merge is held to besides the branch: the mark and the title of the pull request, and what its reviewers say.
type Tally struct {
	Draft            bool
	Title            string
	Approvals        int
	ChangesRequested int
	Rule             ReviewRule
}

// Blockers are the reasons of a tally, in a fixed order. A request for changes blocks whatever the rules ask: it stands until its reviewer
// decides again or it is dismissed.
func (t Tally) Blockers() []Blocker {
	var out []Blocker
	if t.Draft {
		out = append(out, Blocker{BlockDraft, "it is a draft; mark it ready for review first"})
	} else if IsWIP(t.Title) {
		out = append(out, Blocker{BlockWIP, "its title says it is work in progress; take WIP or Draft off the title when it is ready"})
	}
	if t.ChangesRequested > 0 {
		who := "a reviewer asks"
		if t.ChangesRequested > 1 {
			who = fmt.Sprintf("%d reviewers ask", t.ChangesRequested)
		}
		out = append(out, Blocker{BlockChangesRequested, who + " for changes; it can be merged once they approve or the request is dismissed"})
	}
	if t.Approvals < t.Rule.Required {
		out = append(out, Blocker{BlockApprovals, fmt.Sprintf("it needs %s that count%s, and has %d", plural(t.Rule.Required, "approval"), verbS(t.Rule.Required), t.Approvals)})
	}
	return out
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func verbS(n int) string {
	if n == 1 {
		return "s"
	}
	return ""
}

// Independent are the people whose approval stands for the very commit of a change, that neither wrote it nor ever pushed it: whom a decision may
// rest on that the one who merges may not take alone. A commit that was pushed, replaced and pushed again by another is still that of the first.
func Independent(given []Given, c Change) []uuid.UUID {
	var out []uuid.UUID
	for _, s := range Stand(given, c, ReviewRule{FreshOnly: true, NotByAuthor: true, NotByPusher: true}) {
		if s.Verdict == Approve && s.NotCounted == "" && s.By.Kind == kindPerson && !slices.Contains(c.Brought, s.By.ID) {
			out = append(out, s.By.ID)
		}
	}
	return out
}

// Landed is what the message of a merge is made from.
type Landed struct {
	Number              int
	Title, Body, Source string
}

// The bounds of a message made from a pull request, in bytes: what is longer is cut.
const (
	maxDerivedTitle = 256
	maxDerivedBody  = 64 * 1024
)

// MergeMessage is the title and the body of the commit of a merge, when the one who merges types none.
func (l Landed) MergeMessage() (title, body string) {
	return cut(fmt.Sprintf("Merge pull request #%d from %s", l.Number, l.Source), maxDerivedTitle), l.Title
}

// SquashMessage is the title and the body of the commit of a squash, when the one who merges types none.
func (l Landed) SquashMessage() (title, body string) {
	tail := fmt.Sprintf(" (#%d)", l.Number)
	return cut(l.Title, maxDerivedTitle-len(tail)) + tail, cut(strings.ReplaceAll(l.Body, "\x00", ""), maxDerivedBody)
}

// cut keeps the first n bytes of a text, and no half of a character.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
