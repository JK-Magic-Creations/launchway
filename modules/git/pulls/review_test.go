package pulls

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAReviewSaysSomethingItsReviewerMaySay(t *testing.T) {
	for _, c := range []struct {
		name     string
		v        Verdict
		body     string
		comments int
		kind     string
		want     error
	}{
		{"an approval needs no words", Approve, "", 0, "person", nil},
		{"a word nobody knows", "maybe", "x", 0, "person", ErrInvalid},
		{"a comment with nothing in it", Comment, " \n", 0, "person", ErrInvalid},
		{"changes asked for without saying which", RequestChanges, "", 0, "person", ErrInvalid},
		{"changes asked for by a comment on a line", RequestChanges, "", 1, "person", nil},
		{"an agent comments", Comment, "look here", 0, "agent", nil},
		{"an agent approves", Approve, "fine", 0, "agent", ErrConflict},
		{"an agent asks for changes", RequestChanges, "no", 0, "agent", ErrConflict},
		{"a service approves", Approve, "fine", 0, "service", ErrConflict},
		{"too long", Comment, strings.Repeat("x", MaxComment+1), 0, "person", ErrInvalid},
		{"too many comments", Comment, "", MaxReviewComments + 1, "person", ErrInvalid},
	} {
		if err := CheckReview(c.v, c.body, c.comments, c.kind); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if CheckComment("why?") != nil || !errors.Is(CheckComment("\n"), ErrInvalid) || !errors.Is(CheckComment(strings.Repeat("x", MaxComment+1)), ErrInvalid) {
		t.Error("the words of a comment")
	}
}

func TestWhatTheReviewersSayNow(t *testing.T) {
	ada, grace, linus := Party{"person", uuid.New()}, Party{"person", uuid.New()}, Party{"person", uuid.New()}
	seq := int64(0)
	by := func(p Party, v Verdict, head string) Given {
		seq++
		return Given{ID: uuid.New(), By: p, Verdict: v, Head: head, Seq: seq}
	}
	gone := func(g Given) Given { g.Dismissed = true; return g }
	all := ReviewRule{FreshOnly: true, NotByAuthor: true, NotByPusher: true}
	now := Change{Head: "new", Author: ada, Pusher: linus}
	for _, c := range []struct {
		name   string
		given  []Given
		change Change
		rule   ReviewRule
		want   string
	}{
		{"an approval of the head", []Given{by(grace, Approve, "new")}, now, all, "approve head"},
		{"one of the commit before falls", []Given{by(grace, Approve, "old")}, now, all, "approve stale"},
		{"and stays where the rule lets it, not for the head", []Given{by(grace, Approve, "old")}, now, ReviewRule{}, "approve"},
		{"changes asked for stay whatever is pushed", []Given{by(grace, RequestChanges, "old")}, now, all, "request_changes"},
		{"the last word counts", []Given{by(grace, RequestChanges, "old"), by(grace, Approve, "new")}, now, all, "approve head"},
		{"a comment takes nothing back", []Given{by(grace, Approve, "new"), by(grace, Comment, "new")}, now, all, "approve head"},
		{"a dismissed one is not there", []Given{gone(by(grace, RequestChanges, "new"))}, now, all, ""},
		{"the one before a dismissed one stands again", []Given{by(grace, Approve, "new"), gone(by(grace, RequestChanges, "new"))}, now, all, "approve head"},
		{"the author", []Given{by(ada, Approve, "new")}, now, all, "approve head author"},
		{"the author where the rule lets them", []Given{by(ada, Approve, "new")}, now, ReviewRule{FreshOnly: true}, "approve head"},
		{"the pusher", []Given{by(linus, Approve, "new")}, now, all, "approve head pusher"},
		{"the person an agent opened it for", []Given{by(grace, Approve, "new")}, Change{Head: "new", Author: Party{"agent", uuid.New()}, OnBehalfOf: &grace.ID}, all, "approve head author"},
	} {
		var words []string
		for _, s := range Stand(c.given, c.change, c.rule) {
			words = append(words, string(s.Verdict))
			if s.ForHead {
				words = append(words, "head")
			}
			if s.NotCounted != "" {
				words = append(words, s.NotCounted)
			}
		}
		if got := strings.Join(words, " "); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Whoever ever brought the commit is not independent of it, last or not; the rule of the latest pusher is another matter.
func TestWhoEverBroughtACommitIsNotIndependentOfIt(t *testing.T) {
	first, last, other := Party{"person", uuid.New()}, Party{"person", uuid.New()}, Party{"person", uuid.New()}
	c := Change{Head: "new", Author: Party{"person", uuid.New()}, Pusher: last, Brought: []uuid.UUID{first.ID, last.ID}}
	var given []Given
	for i, p := range []Party{first, last, other} {
		given = append(given, Given{ID: uuid.New(), By: p, Verdict: Approve, Head: "new", Seq: int64(i + 1)})
	}
	if got := Independent(given, c); len(got) != 1 || got[0] != other.ID {
		t.Errorf("independent: %v, want %v alone", got, other.ID)
	}
	if got := Stand(given[:1], c, ReviewRule{NotByPusher: true}); got[0].NotCounted != "" {
		t.Errorf("the rule of the latest pusher holds the first one back: %+v", got[0])
	}
}

func TestARuleIsKeptByTheNamesOfWhatItAsksAndOneItDoesNotKnowIsTheStrictest(t *testing.T) {
	for _, r := range []ReviewRule{{}, {FreshOnly: true}, {NotByAuthor: true}, {NotByPusher: true}, {FreshOnly: true, NotByAuthor: true, NotByPusher: true}} {
		if got := RuleOf(r.Asks()); got != r {
			t.Errorf("%+v was read back as %+v", r, got)
		}
	}
	if got := RuleOf([]string{"signed"}); !got.FreshOnly || !got.NotByAuthor || !got.NotByPusher {
		t.Errorf("a rule that is not understood asks %+v", got)
	}
}
