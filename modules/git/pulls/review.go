package pulls

import (
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Verdict is what a review says about a change.
type Verdict string

// The verdicts. A comment says neither yes nor no, and leaves what its reviewer said before as it is.
const (
	Approve        Verdict = "approve"
	RequestChanges Verdict = "request_changes"
	Comment        Verdict = "comment"
)

// Verdicts is the set in a fixed order.
func Verdicts() []Verdict { return []Verdict{Approve, RequestChanges, Comment} }

// The bounds of what a reviewer types, in bytes, and of how much one review carries.
const (
	MaxComment        = 64 * 1024
	MaxReviewComments = 100
)

// kindPerson is the actor kind of a person, the one kind whose review decides (GIT-30).
const kindPerson = "person"

// CheckReview refuses a review that says nothing or that its reviewer may not give: a review that only comments and one that asks for changes
// need words or comments, so their reader learns what to do, and whoever is no person, an agent first of all, only comments.
func CheckReview(v Verdict, body string, comments int, reviewerKind string) error {
	if !slices.Contains(Verdicts(), v) {
		return invalid("a review approves (approve), asks for changes (request_changes) or comments (comment), not %q", v)
	}
	if v != Comment && reviewerKind != kindPerson {
		return conflict("only a person approves a pull request or asks for changes; an agent or a service comments on it")
	}
	if len(body) > MaxComment {
		return tooLong(body)
	}
	if comments > MaxReviewComments {
		return invalid("a review carries at most %d comments", MaxReviewComments)
	}
	if v != Approve && strings.TrimSpace(body) == "" && comments == 0 {
		return invalid("say what the review is about, or comment on the change")
	}
	return nil
}

// CheckComment refuses a comment with no words or too many.
func CheckComment(body string) error {
	if strings.TrimSpace(body) == "" {
		return invalid("a comment needs words")
	}
	if len(body) > MaxComment {
		return tooLong(body)
	}
	return nil
}

func tooLong(body string) error {
	return invalid("the text is %d KiB, more than the %d KiB allowed", len(body)/1024, MaxComment/1024)
}

// Party is who did something: the kind of the actor and its id.
type Party struct {
	Kind string
	ID   uuid.UUID
}

// Given is a review as it counts: who gave it, what it says, the commit that was reviewed, and whether it was dismissed. Seq orders them.
type Given struct {
	ID        uuid.UUID
	By        Party
	Verdict   Verdict
	Head      string
	Dismissed bool
	Seq       int64
}

// Change is what the reviews of a pull request are about: its head commit now, who opened it, for whom an agent opened it, and who pushed
// the head last. Brought are the reviewers who ever brought that head, last or not.
type Change struct {
	Head       string
	Author     Party
	OnBehalfOf *uuid.UUID
	Pusher     Party
	Brought    []uuid.UUID
}

// MaxRequired is the most approvals a rule may ask for.
const MaxRequired = 10

// ReviewRule is what a repository asks of an approval.
type ReviewRule struct {
	// Required is how many approvals that count a merge needs, 0 for none.
	Required int
	// FreshOnly: an approval counts only for the commit it was given for, so it falls with the next push.
	FreshOnly bool
	// NotByAuthor: the one who opened the pull request does not approve it, nor the person for whom an agent opened it.
	NotByAuthor bool
	// NotByPusher: the one who pushed the head does not approve it.
	NotByPusher bool
}

// The names a rule keeps what it asks under.
const (
	askFresh     = "fresh_only"
	askNotAuthor = "not_by_author"
	askNotPusher = "not_by_pusher"
)

// Asks lists what the rule asks of an approval, by name; an empty list for nothing.
func (r ReviewRule) Asks() []string {
	out := []string{}
	for _, a := range []struct {
		name string
		on   bool
	}{{askFresh, r.FreshOnly}, {askNotAuthor, r.NotByAuthor}, {askNotPusher, r.NotByPusher}} {
		if a.on {
			out = append(out, a.name)
		}
	}
	return out
}

// RuleOf is the rule that asks what is listed. A name it does not know, which a later server wrote, is something it cannot hold an approval
// to: it then asks everything it knows, for a rule that is not understood is never one that asks less.
func RuleOf(asks []string) ReviewRule {
	for _, a := range asks {
		if a != askFresh && a != askNotAuthor && a != askNotPusher {
			return ReviewRule{FreshOnly: true, NotByAuthor: true, NotByPusher: true}
		}
	}
	return ReviewRule{FreshOnly: slices.Contains(asks, askFresh), NotByAuthor: slices.Contains(asks, askNotAuthor), NotByPusher: slices.Contains(asks, askNotPusher)}
}

// With is the strictest of two rules: what either asks, both do.
func (r ReviewRule) With(o ReviewRule) ReviewRule {
	return ReviewRule{Required: max(r.Required, o.Required), FreshOnly: r.FreshOnly || o.FreshOnly, NotByAuthor: r.NotByAuthor || o.NotByAuthor, NotByPusher: r.NotByPusher || o.NotByPusher}
}

// Why an approval does not count.
const (
	StaleApproval  = "stale"
	AuthorApproval = "author"
	PusherApproval = "pusher"
)

// Standing is what a reviewer says now. ForHead says the review is of the very commit the pull request is at: whatever rests on an approval
// besides the merge, such as a secret or a deployment, takes only those. NotCounted is empty for an approval that counts.
type Standing struct {
	Given
	ForHead    bool
	NotCounted string
}

// Stand is what the reviewers of a change say now, one answer each, in the order they gave it: the last review of each that decides and was
// not dismissed. A request for changes stands until its reviewer decides again or it is dismissed, whatever is pushed.
func Stand(given []Given, c Change, r ReviewRule) []Standing {
	last := map[Party]Given{}
	for _, g := range given {
		if g.Verdict == Comment || g.Dismissed {
			continue
		}
		if had, ok := last[g.By]; !ok || had.Seq < g.Seq {
			last[g.By] = g
		}
	}
	out := make([]Standing, 0, len(last))
	for _, g := range last {
		s := Standing{Given: g, ForHead: g.Head == c.Head}
		if g.Verdict == Approve {
			s.NotCounted = r.discounts(g, c)
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Standing) int { return int(a.Seq - b.Seq) })
	return out
}

func (r ReviewRule) discounts(g Given, c Change) string {
	switch {
	case r.NotByAuthor && (g.By == c.Author || c.OnBehalfOf != nil && g.By.ID == *c.OnBehalfOf):
		return AuthorApproval
	case r.NotByPusher && g.By == c.Pusher:
		return PusherApproval
	case r.FreshOnly && g.Head != c.Head:
		return StaleApproval
	}
	return ""
}
