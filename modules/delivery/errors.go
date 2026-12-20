package delivery

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// The errors of the module. Match them with errors.Is.
var (
	// ErrInvalid is wrapped by every refusal of a value: a name, a tier, a window, a reason, a time.
	ErrInvalid = errors.New("delivery: a value is not allowed")
	// ErrNotFound means there is no such environment, tier or freeze.
	ErrNotFound = errors.New("delivery: not found")
	// ErrTaken means another environment or tier already has the name or key.
	ErrTaken = errors.New("delivery: the name is taken")
	// ErrVersion means the thing changed since the version the change was made against.
	ErrVersion = errors.New("delivery: it changed since it was read")
	// ErrLimit means the Organization already holds as many as its setting allows.
	ErrLimit = errors.New("delivery: the Organization holds its limit")
	// ErrConfirm means a removal was not confirmed by typing the name.
	ErrConfirm = errors.New("delivery: type the name to remove it for good")
	// ErrInUse means a tier is named by an environment, or an environment is not archived, so it cannot be removed.
	ErrInUse = errors.New("delivery: it is in use")
	// ErrForbidden means a change would make an environment less protected than its tier says, and the one who asked does not hold the
	// permission that lets a person do that (delivery.protect).
	ErrForbidden = errors.New("delivery: this makes a protected environment weaker, which needs the permission to protect")
	// ErrOver means a freeze is over, or already lifted, so it cannot be lifted.
	ErrOver = errors.New("delivery: the freeze is over")
)

// Refusal is an error of the module that says what is wrong in words: Reason is one of the module's errors (errors.Is finds it),
// and Detail is the sentence a person reads.
type Refusal struct {
	Reason error
	Detail string
}

func (r *Refusal) Error() string { return r.Reason.Error() + ": " + r.Detail }

// Unwrap is the reason of the refusal.
func (r *Refusal) Unwrap() error { return r.Reason }

func refuse(reason error, detail string) error { return &Refusal{Reason: reason, Detail: detail} }

// detailOf is the detail a refusal carries, or a plain sentence for an error that carries none.
func detailOf(err error) string {
	if r := (*Refusal)(nil); errors.As(err, &r) {
		return r.Detail
	}
	return "The value is not valid."
}

// PermissionProtect is the permission that lets a person make a production-like environment weaker, which no other permission does.
const PermissionProtect = "delivery.protect"

// The bounds of the values; the migration keeps the same ones, so a value the module accepts always fits its row.
const (
	nameBound        = 64
	stageKeyBound    = 40
	stageLabelBound  = 80
	descriptionBound = 500
	reasonBound      = 300
	// MaxApprovals is the most approvals an environment may ask for.
	MaxApprovals = 10
)

var (
	namePattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	stageKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
)

func validName(s string) error {
	switch {
	case s == "":
		return refuse(ErrInvalid, "an environment's name cannot be empty")
	case len(s) > nameBound:
		return refuse(ErrInvalid, fmt.Sprintf("an environment's name is at most %d characters", nameBound))
	case s == "ensure" || s == "order":
		return refuse(ErrInvalid, fmt.Sprintf("%q is reserved: the Organization's pages sit beside it in an address", s))
	case !namePattern.MatchString(s):
		return refuse(ErrInvalid, "an environment's name starts with a letter or digit and uses only the letters A-Z, digits, '.', '_' and '-'")
	}
	return nil
}

func validDescription(s string) error {
	if len(s) > descriptionBound {
		return refuse(ErrInvalid, fmt.Sprintf("a description is at most %d bytes", descriptionBound))
	}
	return nil
}

func validStageKey(s string) error {
	if len(s) == 0 || len(s) > stageKeyBound || !stageKeyPattern.MatchString(s) {
		return refuse(ErrInvalid, fmt.Sprintf("a tier's key is lower-case letters, digits, '-' and '_', starting with a letter or digit, at most %d characters", stageKeyBound))
	}
	return nil
}

func validLabel(s string) error {
	if strings.TrimSpace(s) == "" || len(s) > stageLabelBound {
		return refuse(ErrInvalid, fmt.Sprintf("a tier's label is 1 to %d characters", stageLabelBound))
	}
	return nil
}

func nameKey(name string) []byte { return []byte(strings.ToLower(name)) }
