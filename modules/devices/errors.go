package devices

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The errors of the records. Match them with errors.Is.
var (
	// ErrInvalid is wrapped by every refusal of a value: a name, a platform, an identifier, a fact, a profile's content.
	ErrInvalid = errors.New("devices: a value is not allowed")
	// ErrNotFound means there is no such record in the Organization.
	ErrNotFound = errors.New("devices: no such record")
	// ErrTaken means another record of the Organization holds the name, or another device holds an identifier.
	ErrTaken = errors.New("devices: another record holds it")
	// ErrVersion means the record changed since the version the change was made against.
	ErrVersion = errors.New("devices: the record changed since it was read")
	// ErrTransition means a device may not move from its state to the one asked: the state machine has no such step, or only the
	// device server may take it.
	ErrTransition = errors.New("devices: the device cannot change to that state")
	// ErrInUse means a record cannot be retired while a live record depends on it.
	ErrInUse = errors.New("devices: a live record depends on it")
	// ErrRetired means a retired record cannot be changed or used.
	ErrRetired = errors.New("devices: the record is retired")
	// ErrSource means a fact was reported under a source its reporter may not use.
	ErrSource = errors.New("devices: the source is not the reporter's to use")
)

// Refusal is an error of the module that says what is wrong in words: Reason is one of the module's errors (errors.Is finds it),
// and Detail is the sentence a person reads, without the reason's text.
type Refusal struct {
	Reason error
	Detail string
}

func (r *Refusal) Error() string { return r.Reason.Error() + ": " + r.Detail }

// Unwrap is the reason.
func (r *Refusal) Unwrap() error { return r.Reason }

// refuse is a refusal for the reason, with the detail a person reads.
func refuse(reason error, format string, args ...any) error {
	return &Refusal{Reason: reason, Detail: fmt.Sprintf(format, args...)}
}

// taken turns the refusal of a unique index (two writers of one name at once) into ErrTaken, with the detail when one is given.
func taken(err error, detail string) error {
	if tenancy.IsDuplicate(err) {
		if detail != "" {
			return refuse(ErrTaken, "%s", detail)
		}
		return ErrTaken
	}
	return err
}

// notFound turns a missing row into ErrNotFound and leaves any other error as it is.
func notFound(err error) error {
	if tenancy.IsNoRows(err) {
		return ErrNotFound
	}
	return err
}

// Bounds the tables keep, by the checks of the migration: a value beyond them is refused here first, with its reason in words.
const (
	nameBound        = 100
	descriptionBound = 500
	reasonBound      = 250
	expressionBound  = 1000
	identifierBound  = 128
	factValueBound   = 4096
	contentBound     = 65536
	originRefBound   = 200
)

var (
	wordPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
	factPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,99}$`)
)

// checkName refuses a name that is empty, too long, or holds a control character; a name is a label for a person to read.
func checkName(what, name string) error {
	if strings.TrimSpace(name) != name || name == "" {
		return refuse(ErrInvalid, "the %s is not empty and has no space at either end", what)
	}
	return checkBytes(what, name, nameBound)
}

// checkText refuses a control character in a text.
func checkText(what, s string) error {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return refuse(ErrInvalid, "the %s holds a control character", what)
		}
	}
	return nil
}

// checkBytes refuses a text of more than bound bytes (a letter outside ASCII takes two to four), or with a control character: a
// text the ledger holds in an entry is bound in bytes, as the entry is.
func checkBytes(what, s string, bound int) error {
	if len(s) > bound {
		return refuse(ErrInvalid, "the %s has at most %d bytes", what, bound)
	}
	return checkText(what, s)
}

// checkLength refuses a text longer than bound characters, or with a control character.
func checkLength(what, s string, bound int) error {
	if len([]rune(s)) > bound {
		return refuse(ErrInvalid, "the %s has at most %d characters", what, bound)
	}
	return checkText(what, s)
}

// nameKey is the name in lower case, as the bytes the tables compare, so a name is unique in any case whatever the database's
// collation.
func nameKey(name string) []byte { return []byte(strings.ToLower(name)) }

func ref(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
