package pulls

import (
	"errors"
	"fmt"
	"strings"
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
	Draft        bool
}

// The bounds of what a person types. A title is counted in characters, a description in bytes.
const (
	MaxTitle = 256
	MaxBody  = 256 * 1024
)

// Validate checks what a person typed and cleans it: the title trimmed.
func (n *New) Validate() error {
	n.Title = strings.TrimSpace(n.Title)
	switch {
	case n.Title == "":
		return invalid("a pull request needs a title")
	case !validText(n.Title):
		return invalid("the title cannot hold a control character, such as a line break, a character that reorders or hides text, or text that is not valid UTF-8")
	case utf8.RuneCountInString(n.Title) > MaxTitle:
		return invalid("the title is %d characters, more than the %d allowed", utf8.RuneCountInString(n.Title), MaxTitle)
	case len(n.Body) > MaxBody:
		return invalid("the description is %d KiB, more than the %d KiB allowed", len(n.Body)/1024, MaxBody/1024)
	case n.SourceBranch == "" || n.TargetBranch == "":
		return invalid("name the branch with the changes and the branch they go to")
	case n.SourceBranch == n.TargetBranch:
		return invalid("the branch %s is both the source and the target; choose two different branches", n.SourceBranch)
	}
	return nil
}

// validText says a one-line text is valid UTF-8 with no control character (a NUL, a line break, a tab or an escape in a title breaks the
// places that show or store it) and none that reorders or hides what is shown: the bidirectional overrides and isolates (U+202A to
// U+202E, U+2066 to U+2069), and the zero-width and direction marks and the byte order mark (U+200B to U+200F, U+FEFF), with which a title
// can be made to read as something it is not.
func validText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || hidesText(r) {
			return false
		}
	}
	return true
}

func hidesText(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || (r >= 0x200B && r <= 0x200F) || r == 0xFEFF
}
