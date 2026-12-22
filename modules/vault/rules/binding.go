package rules

import (
	"errors"
	"regexp"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/pattern"
)

// Any is the one list entry that stands for every value: every Project, every ref that is a branch or a tag, every event. A list that is
// empty holds nothing, so a binding allows only what it names; nothing is allowed by leaving a list out. For hosts there is no Any.
const Any = "*"

// Limits of a binding, so a row and an answer stay small.
const (
	MaxListLen    = 50
	MaxPatternLen = 256
)

// Why a binding refuses. Each is a fixed code: it names the part of the binding that did not match and never repeats what was asked.
type Why string

const (
	// Allowed is the empty answer: the binding allows the request.
	Allowed Why = ""
	// WhyProject means the Project is not one the binding names.
	WhyProject Why = "project"
	// WhyRef means the ref is not one the binding names, or is a commit, or is not known.
	WhyRef Why = "ref"
	// WhyEvent means the event is not one the binding names, or is not known.
	WhyEvent Why = "event"
	// WhyHost means the address is not one the binding lists, or the entry is a credential and none was given.
	WhyHost Why = "host"
)

// Binding limits an entry to Projects, refs and events and, for a credential, to hosts. It can only narrow: it holds no way to say
// "anything the rules before it said". Projects are ids, Refs are patterns on full ref names such as refs/heads/main or
// refs/heads/release-* (a star stands for any characters inside one name of the ref and never across a slash), Events are the exact names
// of what started the run (push, manual), and Hosts are destinations (see ParseDestination) a credential may be sent to.
type Binding struct {
	Projects []string
	Refs     []string
	Events   []string
	Hosts    []string
}

// Request is what a step asks: the Project, the full ref and whether it is a branch, a tag or a commit, the event, and for a credential
// the address it is to be sent to (host and port in lower case, and a path "/a/b" or "" for none).
type Request struct {
	Project string
	Ref     string
	// RefKind is "branch", "tag" or "commit"; a commit is never allowed, since it names no ref a person reviewed.
	RefKind string
	Event   string
	Host    string
	Port    string
	Path    string
}

var eventPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,31}$`)

// ErrBinding is the class of every refusal of a binding that is not usable.
var ErrBinding = errors.New("vault: the binding is not usable")

// Validate checks that the binding is usable for an entry of the use. A credential (a git or registry use) needs hosts and a variable
// (the env use) takes none; every list is bounded; each project is Any or an id; each ref pattern parses, starts with refs/ and is not
// the whole of the ref namespace; each event is Any or a word; each host parses and is never a wildcard.
func (b Binding) Validate(use Use) error {
	if !use.Valid() {
		return ErrInvalidUse
	}
	if !b.listsAreBounded() || !b.valuesParse() {
		return ErrBinding
	}
	if use.Sent() != (len(b.Hosts) > 0) {
		return ErrBinding
	}
	for _, h := range b.Hosts {
		if _, ok := ParseDestination(h); !ok {
			return ErrBinding
		}
	}
	return nil
}

// listsAreBounded says whether every list is short, holds no empty or long entry, and the lists of Projects, refs and events are not empty.
func (b Binding) listsAreBounded() bool {
	for _, l := range [][]string{b.Projects, b.Refs, b.Events, b.Hosts} {
		if len(l) > MaxListLen || slices.ContainsFunc(l, func(s string) bool { return s == "" || len(s) > MaxPatternLen }) {
			return false
		}
	}
	return len(b.Projects) > 0 && len(b.Refs) > 0 && len(b.Events) > 0
}

// valuesParse says whether each Project is Any or an id, each ref pattern parses and each event is Any or a word.
func (b Binding) valuesParse() bool {
	return !slices.ContainsFunc(b.Projects, func(p string) bool { return p != Any && !validProjectID(p) }) &&
		!slices.ContainsFunc(b.Refs, func(r string) bool { return !validRefPattern(r) }) &&
		!slices.ContainsFunc(b.Events, func(e string) bool { return e != Any && !eventPattern.MatchString(e) })
}

// Allows decides whether the binding lets the request use the entry. It returns Allowed, or the first part that refused, checked in the
// order Project, ref, event, host. A request the binding cannot answer (no ref, a commit, no event) is refused: the limit fails closed.
// The host is checked only when the use sends the value somewhere.
func (b Binding) Allows(use Use, r Request) Why {
	switch {
	case !slices.ContainsFunc(b.Projects, func(p string) bool { return p == Any || p == r.Project }) || r.Project == "":
		return WhyProject
	case !b.refAllowed(r):
		return WhyRef
	case r.Event == "" || !slices.ContainsFunc(b.Events, func(e string) bool { return e == Any || e == r.Event }):
		return WhyEvent
	case use.Sent() && (r.Host == "" || r.Port == "" || !MatchDestination(b.Hosts, r.Host, r.Port, r.Path)):
		return WhyHost
	}
	return Allowed
}

// refAllowed says whether the request's ref is a branch or a tag the binding names. A commit, or a ref that does not start with refs/, is
// never allowed, so what a pull request or a bare commit runs can never take a secret the branch rule was written for.
func (b Binding) refAllowed(r Request) bool {
	if r.Ref == "" || (r.RefKind != "branch" && r.RefKind != "tag") || !hasRefsPrefix(r.Ref) {
		return false
	}
	return slices.ContainsFunc(b.Refs, func(p string) bool {
		if p == Any {
			return true
		}
		return pattern.Scope(p, r.Ref)
	})
}

func hasRefsPrefix(s string) bool { return len(s) > len("refs/") && s[:len("refs/")] == "refs/" }

// validRefPattern says whether p is Any or a pattern that parses and names a place under refs/heads/ or refs/tags/.
func validRefPattern(p string) bool {
	if p == Any {
		return true
	}
	if err := pattern.CheckScope(p); err != nil {
		return false
	}
	for _, prefix := range []string{"refs/heads/", "refs/tags/"} {
		if len(p) > len(prefix) && p[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

func validProjectID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id.String() == s
}
