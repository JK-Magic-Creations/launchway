package pulls

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// State is where a pull request is in its life. A draft is not a state: it is a mark on an open pull request (the table of
// review.md keeps both columns), and only an open one can be a draft.
type State string

// The states of a pull request.
const (
	Open   State = "open"
	Queued State = "queued"
	Merged State = "merged"
	Closed State = "closed"
)

// States is the set in a fixed order.
func States() []State { return []State{Open, Queued, Merged, Closed} }

// Valid says the state is one of the four.
func (s State) Valid() bool {
	for _, k := range States() {
		if s == k {
			return true
		}
	}
	return false
}

// MergeState is the server's judgment of whether the branches can be merged.
type MergeState string

// The merge states. Checking means a judgment is being made (or the last one was made for another head or base); it is never a
// refusal.
const (
	MergeUnknown   MergeState = "unknown"
	MergeChecking  MergeState = "checking"
	MergeClean     MergeState = "clean"
	MergeConflicts MergeState = "conflicts"
)

// Mergeability is the judgment, with what it was made for.
type Mergeability struct {
	State MergeState
	// Files are the conflicted files when State is conflicts.
	Files []string
	// Behind is how many commits the base has that the head lacks; 0 means the pull request is up to date.
	Behind int
	// Ahead is how many commits the head has that the base lacks.
	Ahead     int
	CheckedAt time.Time
	// Reason says, for State unknown, why no judgment could be made.
	Reason string
}

// PullRequest is a pull request, without the part of its storage that is only a row.
type PullRequest struct {
	ID           string
	Repository   string
	Number       int
	Title        string
	Body         string
	Author       string
	AgentOf      string
	SourceRepo   string
	SourceBranch string
	TargetBranch string
	State        State
	Draft        bool
	Labels       []string
	Assignees    []string
	Reviewers    []string
	// ReviewerGroups are groups asked to review: a review by any member of one answers the request.
	ReviewerGroups []string
	HeadSHA        string
	BaseSHA        string
	MergeBase      string
	Mergeability   Mergeability
	MergeCommit    string
	MergeMethod    string
	MergedBy       string
	// Reverts is the number of the pull request this one reverts (0: none).
	Reverts int
	// AutoMerge is the method a pull request will be merged with once its gate holds ("" when off).
	AutoMerge     string
	LinkedFlights []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	MergedAt      time.Time
	ClosedAt      time.Time
	ClosedBy      string
	// Revisions is how many times the head or base moved, the first being the opening (GIT-28).
	Revisions int
}

// Revision is the head and base at one update of a pull request. A force push adds one and never erases one (GIT-28).
type Revision struct {
	Seq     int
	HeadSHA string
	BaseSHA string
	// Forced says the new head did not contain the old one: a force push or a rebase.
	Forced    bool
	Actor     string
	CreatedAt time.Time
}

// The errors of the pull request rules.
var (
	ErrNotFound = errors.New("no such pull request")
	ErrInvalid  = errors.New("invalid pull request")
	ErrConflict = errors.New("pull request conflict")
)

// Refused is an error of the rules: its kind (ErrInvalid, ErrConflict) and the plain words that say what is wrong, which are what the
// API shows. The kind is what a caller tests with errors.Is; the words are read with Words.
type Refused struct {
	Kind  error
	Words string
}

func (r *Refused) Error() string { return r.Kind.Error() + ": " + r.Words }

// Unwrap gives the kind.
func (r *Refused) Unwrap() error { return r.Kind }

// Words are the plain words of a refusal of the rules, or "" for an error that is not one.
func Words(err error) string {
	if r := (*Refused)(nil); errors.As(err, &r) {
		return r.Words
	}
	return ""
}

// Invalid is a refusal of kind ErrInvalid in plain words, for the module's own checks.
func Invalid(format string, a ...any) error { return invalid(format, a...) }

func invalid(format string, a ...any) error {
	return &Refused{Kind: ErrInvalid, Words: fmt.Sprintf(format, a...)}
}

func conflict(format string, a ...any) error {
	return &Refused{Kind: ErrConflict, Words: fmt.Sprintf(format, a...)}
}

// Refuse is an error that stops a change with a reason a person can act on.
func Refuse(format string, a ...any) error { return conflict(format, a...) }

// New is what opening a pull request needs.
type New struct {
	Title        string
	Body         string
	SourceBranch string
	TargetBranch string
	// SourceRepo is the fork the source branch lives in (empty: this repository).
	SourceRepo     string
	Draft          bool
	Labels         []string
	Assignees      []string
	Reviewers      []string
	ReviewerGroups []string
	Reverts        int
}

// The bounds of what a person types.
const (
	MaxTitle = 256
	MaxBody  = 256 * 1024
	maxNames = 50
	maxName  = 64
)

// Validate checks what a person typed and cleans it: the title trimmed, the labels, assignees and reviewers without blanks or
// repeats.
func (n *New) Validate() error {
	n.Title = strings.TrimSpace(n.Title)
	switch {
	case n.Title == "":
		return invalid("a pull request needs a title")
	case !validText(n.Title):
		return invalid("the title cannot hold a control character, such as a line break, or text that is not valid UTF-8")
	case len(n.Title) > MaxTitle:
		return invalid("the title is %d characters, more than the %d allowed", len(n.Title), MaxTitle)
	case len(n.Body) > MaxBody:
		return invalid("the description is %d KiB, more than the %d KiB allowed", len(n.Body)/1024, MaxBody/1024)
	case n.SourceBranch == "" || n.TargetBranch == "":
		return invalid("name the branch with the changes and the branch they go to")
	case n.SourceRepo == "" && n.SourceBranch == n.TargetBranch:
		return invalid("the branch %s is both the source and the target; choose two different branches", n.SourceBranch)
	}
	var err error
	if n.Labels, err = CleanNames(n.Labels, "label"); err != nil {
		return err
	}
	if n.Assignees, err = CleanNames(n.Assignees, "assignee"); err != nil {
		return err
	}
	if n.Reviewers, err = CleanNames(n.Reviewers, "reviewer"); err != nil {
		return err
	}
	n.ReviewerGroups, err = CleanNames(n.ReviewerGroups, "reviewer group")
	return err
}

// CleanNames trims names, drops blanks and repeats, and refuses a name that is too long or holds a control character.
func CleanNames(in []string, what string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		switch {
		case s == "":
			continue
		case len(s) > maxName || strings.ContainsAny(s, "\x00\n\r"):
			return nil, invalid("%q is not a valid %s", s, what)
		case seen[s]:
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) > maxNames {
		return nil, invalid("at most %d %ss", maxNames, what)
	}
	return out, nil
}

// Filter narrows a list.
type Filter struct {
	// State is open, queued, merged, closed or "" (all).
	State                      string
	Author, Assignee, Reviewer string
	Label                      string
	Source, Target             string
	// Query matches the title.
	Query         string
	Limit, Offset int
}

// IsWIP says a title marks the work as in progress: it begins with WIP or Draft (any case) and a colon, or the same in
// brackets.
func IsWIP(title string) bool {
	t := strings.ToLower(strings.TrimSpace(title))
	for _, p := range []string{"wip:", "[wip]", "wip -", "draft:", "[draft]", "(wip)"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// validText says a one-line text is valid UTF-8 with no control character (a NUL, a line break, a tab or an escape in a title breaks the
// places that show or store it).
func validText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
