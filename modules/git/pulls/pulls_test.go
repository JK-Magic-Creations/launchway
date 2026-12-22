package pulls

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestOpeningNeedsWhatAPersonMustSay(t *testing.T) {
	ok := New{Title: "  Add b ", SourceBranch: "feature", TargetBranch: "main"}
	if err := ok.Validate(); err != nil || ok.Title != "Add b" {
		t.Fatalf("%+v %v", ok, err)
	}
	for name, n := range map[string]New{
		"no title":               {Title: " ", SourceBranch: "a", TargetBranch: "b"},
		"long title":             {Title: strings.Repeat("t", MaxTitle+1), SourceBranch: "a", TargetBranch: "b"},
		"long body":              {Title: "x", Body: strings.Repeat("b", MaxBody+1), SourceBranch: "a", TargetBranch: "b"},
		"no source":              {Title: "x", TargetBranch: "b"},
		"no target":              {Title: "x", SourceBranch: "a"},
		"same":                   {Title: "x", SourceBranch: "main", TargetBranch: "main"},
		"nul title":              {Title: "a\x00b", SourceBranch: "a", TargetBranch: "b"},
		"line break":             {Title: "a\nb", SourceBranch: "a", TargetBranch: "b"},
		"bad utf8":               {Title: "a\xffb", SourceBranch: "a", TargetBranch: "b"},
		"right to left override": {Title: "gpj.exe\u202Etxt", SourceBranch: "a", TargetBranch: "b"},
	} {
		if err := n.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A title is counted in characters, as its message says: 256 characters of more than one byte each are allowed, and one more is not.
func TestATitleIsCountedInCharactersNotBytes(t *testing.T) {
	long := New{Title: strings.Repeat("é", MaxTitle), SourceBranch: "a", TargetBranch: "b"}
	if err := long.Validate(); err != nil {
		t.Errorf("%d characters of two bytes each are within the limit: %v", MaxTitle, err)
	}
	over := New{Title: strings.Repeat("é", MaxTitle+1), SourceBranch: "a", TargetBranch: "b"}
	err := over.Validate()
	if !errors.Is(err, ErrInvalid) || !strings.Contains(Words(err), "257 characters") {
		t.Errorf("one character over the limit: %v", err)
	}
}

// Every character that reorders or hides text is refused in a title, and the edges of each range with it; the characters next to the
// ranges are plain text.
func TestATitleRefusesCharactersThatReorderOrHideText(t *testing.T) {
	for _, r := range []rune{0x202A, 0x202C, 0x202E, 0x2066, 0x2067, 0x2069, 0x200B, 0x200D, 0x200F, 0xFEFF} {
		n := New{Title: "pay" + string(r) + "ment", SourceBranch: "a", TargetBranch: "b"}
		if err := n.Validate(); !errors.Is(err, ErrInvalid) || !strings.Contains(Words(err), "reorders or hides") {
			t.Errorf("U+%04X was taken: %v", r, err)
		}
	}
	for _, r := range []rune{0x202F, 0x2065, 0x206A, 0x200A, 0x2010, 0xFEFE} {
		n := New{Title: "pay" + string(r) + "ment", SourceBranch: "a", TargetBranch: "b"}
		if err := n.Validate(); err != nil {
			t.Errorf("U+%04X was refused: %v", r, err)
		}
	}
}

func TestStates(t *testing.T) {
	for _, s := range States() {
		if !s.Valid() {
			t.Errorf("%s", s)
		}
	}
	if State("draft").Valid() {
		t.Error("a draft is a mark, not a state")
	}
	if !errors.Is(Refuse("x"), ErrConflict) {
		t.Error("Refuse")
	}
	if Words(errors.New("plain")) != "" {
		t.Error("an error that is not a refusal has no words")
	}
}

func TestADraftIsMarkedReadyAndBackAndAClosedOneIsReopened(t *testing.T) {
	type step struct {
		ev    Event
		state State
		draft bool
	}
	walk := func(state State, draft bool, steps ...step) string {
		for _, s := range steps {
			var err error
			state, draft, err = Next(state, draft, s.ev)
			if err != nil || state != s.state || draft != s.draft {
				return fmt.Sprintf("%s: %s draft=%v, want %s draft=%v (refused: %t)", s.ev, state, draft, s.state, s.draft, err != nil)
			}
		}
		return ""
	}
	for i, got := range []string{
		walk(Open, true, step{EventReady, Open, false}, step{EventDraft, Open, true}, step{EventReady, Open, false}, step{EventClose, Closed, false}),
		walk(Open, true, step{EventClose, Closed, true}, step{EventReopen, Open, true}),
		walk(Open, false, step{EventClose, Closed, false}, step{EventReopen, Open, false}),
	} {
		if got != "" {
			t.Errorf("path %d: %s", i, got)
		}
	}
}

func TestTheStateMachineRefusesWhatTheDiagramHasNoEdgeFor(t *testing.T) {
	cases := []struct {
		state State
		draft bool
		ev    Event
		say   string
	}{
		{Open, false, EventReady, "draft"}, {Queued, false, EventReady, "draft"}, {Open, true, EventDraft, "ready"}, {Closed, false, EventDraft, "ready"},
		{Closed, false, EventClose, "already closed"}, {Queued, false, EventClose, "queue"},
		{Open, false, EventReopen, "closed"}, {Merged, false, EventReopen, "merged"}, {Merged, false, EventClose, "merged"},
	}
	for _, c := range cases {
		s, d, err := Next(c.state, c.draft, c.ev)
		if !errors.Is(err, ErrConflict) || !strings.Contains(Words(err), c.say) || s != c.state || d != c.draft {
			t.Errorf("%s %v %s: %s %v %v", c.state, c.draft, c.ev, s, d, err)
		}
	}
	if _, _, err := Next("weird", false, EventClose); !errors.Is(err, ErrInvalid) {
		t.Errorf("a state that is none: %v", err)
	}
	if _, _, err := Next(Open, false, "explode"); !errors.Is(err, ErrInvalid) {
		t.Errorf("an event that is none: %v", err)
	}
}
