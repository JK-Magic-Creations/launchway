package inventory

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The errors of the records. Match them with errors.Is.
var (
	// ErrInvalid is wrapped by every refusal of a value: a name, a slug, an owner, a tag, a link, a filter.
	ErrInvalid = errors.New("inventory: a value is not allowed")
	// ErrNotFound means there is no such record in the Organization.
	ErrNotFound = errors.New("inventory: no such record")
	// ErrTaken means another record of the Organization holds the slug.
	ErrTaken = errors.New("inventory: another record holds it")
	// ErrVersion means the record changed since the version the change was made against.
	ErrVersion = errors.New("inventory: the record changed since it was read")
	// ErrLimit means the Organization, or a person, holds as many as a setting allows, or a search found more than a setting allows.
	ErrLimit = errors.New("inventory: past a limit")
	// ErrArchived means an archived record cannot be given to a Project, or a frozen Project cannot be changed.
	ErrArchived = errors.New("inventory: the record is archived")
	// ErrPerson means the act belongs to a person: a star is a person's own bookmark, and a list of "mine" is a person's.
	ErrPerson = errors.New("inventory: only a person can do this")
	// ErrNotYours means the field may be changed only by the owner of the record it is on.
	ErrNotYours = errors.New("inventory: only the owner of the record may change it")
	// ErrNotAvailable means a value waits for something the platform does not have yet: a lookup of the members and groups of the
	// Organization, which a person or a group named in a value must be checked against.
	ErrNotAvailable = errors.New("inventory: not available yet")
)

// Refusal is an error of the module that says what is wrong in words: Reason is one of the module's errors (errors.Is finds it),
// and Detail is the sentence a person reads.
type Refusal struct {
	Reason error
	Detail string
}

func (r *Refusal) Error() string { return r.Reason.Error() + ": " + r.Detail }

// Unwrap is the reason.
func (r *Refusal) Unwrap() error { return r.Reason }

func refuse(reason error, format string, args ...any) error {
	return &Refusal{Reason: reason, Detail: fmt.Sprintf(format, args...)}
}

// detailOf is the sentence of a refusal, or a plain one for an error that carries none.
func detailOf(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Detail
	}
	return "The value is not allowed"
}

func notFound(err error) error {
	if tenancy.IsNoRows(err) {
		return ErrNotFound
	}
	return err
}

// Bounds the tables keep, by the checks of the migration: a value beyond them is refused here first, with its reason in words.
const (
	nameBound        = 100
	descriptionBound = 1000
	groupBound       = 100
	tagBound         = 40
	linkLabelBound   = 80
	linkURLBound     = 500
	slugBound        = 60
	factsBound       = 200
	termsBound       = 100
	keysBound        = 250
	levelWordBound   = 40
	patternBound     = 200
	identifierBound  = 200
	choiceCount      = 50
	choiceBound      = 60
	fieldTextBound   = 500
)

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,58}[a-z0-9])?$`)
	tagPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,39}$`)
	nonSlug     = regexp.MustCompile(`[^a-z0-9]+`)
	// pathText is the grammar of the text the kernel's list finds in a path.
	pathText = regexp.MustCompile(`^[a-z0-9][a-z0-9/-]*$`)
)

// Slug makes a short name from a name: lower-case letters, digits and hyphens, at most 60.
func Slug(s string) string {
	s = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > slugBound {
		s = strings.Trim(s[:slugBound], "-")
	}
	return s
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

// checkLength refuses a text longer than bound characters, or with a control character.
func checkLength(what, s string, bound int) error {
	if len([]rune(s)) > bound {
		return refuse(ErrInvalid, "the %s has at most %d characters", what, bound)
	}
	return checkText(what, s)
}

// checkName refuses a name that is empty, too long, or has a space at either end.
func checkName(what, name string) error {
	if strings.TrimSpace(name) != name || name == "" {
		return refuse(ErrInvalid, "the %s is not empty and has no space at either end", what)
	}
	return checkLength(what, name, nameBound)
}

// checkSlug refuses a short name outside the grammar.
func checkSlug(slug string) error {
	if !slugPattern.MatchString(slug) {
		return refuse(ErrInvalid, "the short name is lower-case letters, digits and dashes, starting and ending with a letter or digit, at most %d", slugBound)
	}
	return nil
}

func checkImportance(v string) error {
	switch v {
	case "critical", "high", "medium", "low":
		return nil
	}
	return refuse(ErrInvalid, "the importance is critical, high, medium or low")
}

// checkURL refuses an address that is not http or https, holds a user name or a password, or is too long.
func checkURL(what, s string) error {
	if len(s) > linkURLBound {
		return refuse(ErrInvalid, "the %s has at most %d bytes", what, linkURLBound)
	}
	if err := checkText(what, s); err != nil {
		return err
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return refuse(ErrInvalid, "the %s is an http or https address with no user name or password", what)
	}
	return nil
}

// bound32 is n held to what an int32 carries; the module's limits are far inside it.
func bound32(n int64) int32 { return int32(max(min(n, math.MaxInt32), math.MinInt32)) }

// checkImportanceOrNone accepts an importance, or the empty text that clears it.
func checkImportanceOrNone(v string) error {
	if v == "" {
		return nil
	}
	return checkImportance(v)
}

// mapRows turns the rows a query returned into the module's values.
func mapRows[R, T any](rows []R, fn func(R) T) []T {
	out := make([]T, 0, len(rows))
	for _, r := range rows {
		out = append(out, fn(r))
	}
	return out
}

// bySubject groups the rows of a read of many records by the record they are of, in the order the rows came.
func bySubject[R, V any](rows []R, subject func(R) uuid.UUID, value func(R) V) map[uuid.UUID][]V {
	out := map[uuid.UUID][]V{}
	for _, r := range rows {
		out[subject(r)] = append(out[subject(r)], value(r))
	}
	return out
}

var notWord = regexp.MustCompile(`[^a-z0-9]+`)

// wordsOf are the words of the texts, in lower case: runs of letters and digits of two to forty characters, each once, at most
// termsBound of them. They are what a search names and what a Project is found by.
func wordsOf(texts ...string) []string {
	var out []string
	for _, t := range texts {
		for _, w := range notWord.Split(strings.ToLower(t), -1) {
			if len(w) >= 2 && len(w) <= 40 && !slices.Contains(out, w) && len(out) < termsBound {
				out = append(out, w)
			}
		}
	}
	return out
}
