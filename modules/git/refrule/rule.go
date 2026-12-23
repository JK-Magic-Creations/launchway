package refrule

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// The two places a rule can come from.
const (
	ScopeOrganization = "organization"
	ScopeRepository   = "repository"
	// ScopeDefault is the place of what holds where no rule covers a ref: a branch is not forced, and a tag is not moved or removed.
	ScopeDefault = "default"
)

// Bounds on the rules of a place.
const (
	MaxRules   = 100
	MaxPeople  = 50
	MaxReasons = 200
)

// Rule is what may be done to the refs a pattern covers. A ref no rule covers is free of rules.
type Rule struct {
	ID    uuid.UUID
	Scope string
	// Pattern covers full ref names (see ValidPattern).
	Pattern string
	// AllowDelete, AllowForce, AllowDirect and AllowCreate say what may be done: false forbids it. AllowForce is the update that is not
	// a fast-forward; AllowDirect is a push of any change to the ref, so a ref that does not allow it changes only by a move the server
	// makes itself (a merge it was asked to make, for instance); AllowCreate is the making of a ref the pattern covers.
	AllowDelete, AllowForce, AllowDirect, AllowCreate bool
	// Creators may make a ref the rule covers although AllowCreate is false.
	Creators []uuid.UUID
	// Bypass are the people, service accounts, agents and deploy keys that may do what the rule forbids, by their ids, and Reason says
	// why they may; every use is recorded with who and the reason.
	Bypass       []uuid.UUID
	BypassReason string
	// Default is the rule a repository was made with, which no person has changed since.
	Default bool

	pat      Pattern
	prepared bool
}

// ErrUnreadable is a stored rule whose pattern is not a pattern: a rule that cannot be read is never taken to cover nothing, since a ref it
// was meant to hold would be free. What judges, or says what is protected, fails with it instead.
var ErrUnreadable = errors.New("refrule: a rule's pattern is not a pattern")

// Prepare compiles the pattern of each rule once, so that judging the many refs of a push neither checks nor splits a pattern again.
// It fails, naming the rule, when any pattern does not compile: the rules are then not all there, and nothing is judged by them.
func Prepare(rules []Rule) ([]Rule, error) {
	out := make([]Rule, len(rules))
	for i, r := range rules {
		if !r.prepared {
			c, err := Compile(r.Pattern)
			if err != nil {
				return nil, fmt.Errorf("%w: rule %s: %w", ErrUnreadable, r.ID, err)
			}
			r.pat, r.prepared = c, true
		}
		out[i] = r
	}
	return out, nil
}

// Actor is who pushes: the id the credential acts as, and no other. A person's token acts as the person, a service account's as the
// service account, a deploy key as the key, and a Station's item as the item: listing a Station names no one, so no item that runs on it
// bypasses a rule because of where it runs.
type Actor struct{ ID uuid.UUID }

func (a Actor) in(ids []uuid.UUID) bool { return a.ID != uuid.Nil && slices.Contains(ids, a.ID) }

// Change is one ref a push moves.
type Change struct {
	Ref string
	// Created and Deleted say the push makes or removes the ref; neither is an update.
	Created, Deleted bool
	// ServerMove says the server makes the move itself, as a merge it was asked for: the one change a ref that does not allow a direct
	// push takes.
	ServerMove bool
}

// What a rule forbade.
const (
	KindDelete = "delete"
	KindDirect = "direct"
	KindCreate = "create"
	KindForce  = "force"
	// KindMaybeForce is what a bypass of a rule that forbids forcing a branch records: whether the push forced it is Git's to say, once it has
	// the objects, so the entry says the bypasser may have, not that they did.
	KindMaybeForce = "force_maybe"
)

// Use is a rule's forbidding of a change, and whether the actor bypassed it.
type Use struct {
	Rule     uuid.UUID
	Scope    string
	Pattern  string
	Kind     string
	Bypassed bool
	Reason   string
}

// Verdict is what the rules say of one change.
type Verdict struct {
	Ref string
	// Err is set when a rule could not be read (ErrUnreadable): nothing else of the verdict is then to be taken.
	Err error
	// Refused are the rules that forbid the change and were not bypassed, each with what it forbade.
	Refused []Use
	// Bypassed are the rules that forbid the change and were bypassed; each is recorded.
	Bypassed []Use
	// NeedsFastForward says the change is an update of a branch that a rule forbids to force, so it is allowed only if it is a fast-forward:
	// that is known when the objects of the push are, which is Git's to say. Git says it for branches only: its receive holds no tag or
	// other ref to a fast-forward, so an update of one that a rule forbids to force is refused here, by name, whatever it points at.
	NeedsFastForward bool
}

// Allowed says nothing refuses the change before the objects are looked at.
func (v Verdict) Allowed() bool { return len(v.Refused) == 0 }

// Covering are the rules that cover the ref, in the order given. A rule whose pattern is not a pattern is an error, not a rule that
// covers nothing.
func Covering(rules []Rule, ref string) ([]Rule, error) {
	rules, err := Prepare(rules)
	if err != nil {
		return nil, err
	}
	var out []Rule
	for _, r := range rules {
		if r.pat.Matches(ref) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Judge holds one change to every rule that covers its ref. A ref is held to the strictest of them: each rule that forbids what the
// change does refuses it, unless the actor is in that rule's bypass.
func Judge(rules []Rule, who Actor, ch Change) Verdict {
	v := Verdict{Ref: ch.Ref}
	covering, err := Covering(rules, ch.Ref)
	if err != nil {
		v.Err = err
		return v
	}
	if len(covering) == 0 {
		v.addDefault(ch)
	}
	for _, r := range covering {
		for _, kind := range forbidden(r, who, ch) {
			use := Use{Rule: r.ID, Scope: r.Scope, Pattern: r.Pattern, Kind: kind}
			if who.in(r.Bypass) {
				use.Bypassed, use.Reason = true, r.BypassReason
				if kind == KindForce && !ch.Created && strings.HasPrefix(ch.Ref, "refs/heads/") {
					use.Kind = KindMaybeForce
				}
				v.Bypassed = append(v.Bypassed, use)
				continue
			}
			if kind == KindForce && strings.HasPrefix(ch.Ref, "refs/heads/") {
				v.NeedsFastForward = true
				continue
			}
			v.Refused = append(v.Refused, use)
		}
	}
	return v
}

// addDefault holds a change to a ref that no rule covers to what holds without one: a branch is not forced (so the update must be a
// fast-forward, which Git says), and a tag is neither moved nor removed. A rule that covers the ref and allows it is how it is done; no
// bypass applies, because there is no rule to bypass.
func (v *Verdict) addDefault(ch Change) {
	switch {
	case ch.Created:
	case strings.HasPrefix(ch.Ref, "refs/heads/"):
		if !ch.Deleted {
			v.NeedsFastForward = true
		}
	case strings.HasPrefix(ch.Ref, "refs/tags/"):
		kind := KindForce
		if ch.Deleted {
			kind = KindDelete
		}
		v.Refused = append(v.Refused, Use{Scope: ScopeDefault, Kind: kind})
	}
}

// forbidden are the kinds of change the rule forbids that the change is.
func forbidden(r Rule, who Actor, ch Change) []string {
	var out []string
	switch {
	case ch.Deleted:
		if !r.AllowDelete {
			out = append(out, KindDelete)
		}
	case ch.Created:
		if !r.AllowCreate && !who.in(r.Creators) {
			out = append(out, KindCreate)
		}
	case !r.AllowForce:
		out = append(out, KindForce)
	}
	if !r.AllowDirect && !ch.ServerMove {
		out = append(out, KindDirect)
	}
	return out
}

// Protected says whether any rule covers the ref and forbids a direct push, a deletion or a forced update of it: the answer other
// modules ask to decide, for instance, which refs may be given secrets.
func Protected(rules []Rule, ref string) (bool, error) {
	covering, err := Covering(rules, ref)
	if err != nil {
		return false, err
	}
	for _, r := range covering {
		if !r.AllowDelete || !r.AllowForce || !r.AllowDirect {
			return true, nil
		}
	}
	return false, nil
}
