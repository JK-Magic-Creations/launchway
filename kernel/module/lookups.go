package module

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// LookupKind is a kind of thing a module can say exists in an Organization, by id, to a module that needs it: a repository of the Git
// module, say. A module keeps its records apart from every other's, so a link from one module's record to another's is checked through
// this and by no other way.
type LookupKind struct {
	// Kind is the lookup's name: the module's name, a dot and lower-case letters, digits, '_' and '-'.
	Kind string
	// Explain says what the lookup finds.
	Explain string
}

// Found is what a lookup knows of a thing it found.
type Found struct {
	// Name is the thing's name in its Organization, such as the name of a repository.
	Name string
	// DefaultBranch is the thing's default branch, for a repository; Address is the address a client reads it from, without a trailing
	// ".git", as the server itself writes it; both are empty for a kind of thing that has none.
	DefaultBranch, Address string
	// ProtectedRefs are, for a repository, the patterns of full ref names (the form is stated in the Git design, docs/architecture/git/transport.md) that a rule protects: a rule of the repository or of
	// its Organization that forbids a direct push, a deletion or a forced update of them. A ref is protected when one of these patterns
	// covers it (whole-name matching, `*` within one part and `**` across parts); the list is empty for a kind of thing that has none, and for a repository no rule protects.
	ProtectedRefs []string
	// Attributes are the other facts a kind of thing has that the asker may need, by name, as text (the Delivery module says an
	// environment's tier and whether it is production-like); nil for a kind that has none.
	Attributes map[string]string
}

// LookupFunc finds the thing of an id in the Organization of the unit, in the unit of the module that asks. It answers false when there is
// none; a thing of another Organization is none.
type LookupFunc func(ctx context.Context, u *work.Unit, id uuid.UUID) (Found, bool, error)

// LookupByKeyFunc finds the thing of a key (a name, say) in the Organization of the unit, in the unit of the module that asks, for a kind
// of thing that also has a key besides its id. It answers false when there is none. The Organization is the unit's by construction: a
// key names nothing in another's.
type LookupByKeyFunc func(ctx context.Context, u *work.Unit, key string) (Found, bool, error)

// The bounds of what a lookup answers and is asked, which hold whatever module binds it.
const (
	// MaxLookupKey is the most bytes of a key a lookup is asked.
	MaxLookupKey = 128
	// MaxFoundAttributes is the most attributes a Found has.
	MaxFoundAttributes = 16
	// MaxFoundValue is the most bytes of the value of an attribute.
	MaxFoundValue = 256
)

var attributeName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// ErrLookup means a lookup was not made: its kind is not one of a module the asker needs, or it was not bound.
var ErrLookup = errors.New("module: the lookup is not made")

var lookupKindName = regexp.MustCompile(`^[a-z][a-z0-9]{0,63}\.[a-z][a-z0-9_-]{0,63}$`)

// Lookup binds the function of a lookup the module declared (Manifest.Lookups).
func (k *Kit) Lookup(kind string, fn LookupFunc) error {
	switch {
	case k.closed:
		return fmt.Errorf("%w: module %s bound lookup %s after it started", ErrStart, k.name, kind)
	case fn == nil || !slices.ContainsFunc(k.declare.Lookups, func(l LookupKind) bool { return l.Kind == kind }):
		return fmt.Errorf("%w: module %s binds lookup %s, which its manifest does not declare, or binds no function", ErrStart, k.name, kind)
	}
	k.set.lookups[kind] = fn
	return nil
}

// LookupByKey binds the function that finds the thing of a key, for a lookup the module declared (Manifest.Lookups), beside the one by id
// that Lookup binds. A kind with no such function is not found by key.
func (k *Kit) LookupByKey(kind string, fn LookupByKeyFunc) error {
	switch {
	case k.closed:
		return fmt.Errorf("%w: module %s bound lookup %s by key after it started", ErrStart, k.name, kind)
	case fn == nil || !slices.ContainsFunc(k.declare.Lookups, func(l LookupKind) bool { return l.Kind == kind }):
		return fmt.Errorf("%w: module %s binds lookup %s by key, which its manifest does not declare, or binds no function", ErrStart, k.name, kind)
	}
	k.set.byKey[kind] = fn
	return nil
}

// Lookups is how a module finds things of the modules it needs (Kit.Lookups).
type Lookups struct {
	set     *Set
	allowed map[string]bool
}

// Find asks the module that declared kind whether the id names a thing in the Organization of the unit. The kind must be one of a module
// the asker lists in Needs.
func (l *Lookups) Find(ctx context.Context, u *work.Unit, kind string, id uuid.UUID) (Found, bool, error) {
	if l == nil || !l.allowed[kind] {
		return Found{}, false, fmt.Errorf("%w: %q is not a lookup of a module this one needs", ErrLookup, kind)
	}
	fn := l.set.lookups[kind]
	if fn == nil {
		return Found{}, false, fmt.Errorf("%w: %q is not bound", ErrLookup, kind)
	}
	found, ok, err := fn(ctx, u, id)
	return checkedFound(kind, found, ok, err)
}

// FindByKey asks the module that declared kind whether the key names a thing in the Organization of the unit (by its name, say). The kind
// must be one of a module the asker lists in Needs, and its module must have bound the lookup by key. A key is 1 to MaxLookupKey bytes.
func (l *Lookups) FindByKey(ctx context.Context, u *work.Unit, kind, key string) (Found, bool, error) {
	if l == nil || !l.allowed[kind] {
		return Found{}, false, fmt.Errorf("%w: %q is not a lookup of a module this one needs", ErrLookup, kind)
	}
	if key == "" || len(key) > MaxLookupKey {
		return Found{}, false, fmt.Errorf("%w: a key is 1 to %d bytes", ErrLookup, MaxLookupKey)
	}
	fn := l.set.byKey[kind]
	if fn == nil {
		return Found{}, false, fmt.Errorf("%w: %q is not found by key", ErrLookup, kind)
	}
	found, ok, err := fn(ctx, u, key)
	return checkedFound(kind, found, ok, err)
}

// checkedFound holds what a lookup answers to the bounds of a Found: at most MaxFoundAttributes attributes, each named in lower case and
// underscores and of a value of at most MaxFoundValue bytes. An answer outside them is refused whole, so that a module cannot hand
// another an unbounded body.
func checkedFound(kind string, found Found, ok bool, err error) (Found, bool, error) {
	if err != nil || !ok {
		return found, ok, err
	}
	if len(found.Attributes) > MaxFoundAttributes {
		return Found{}, false, fmt.Errorf("%w: %s answered %d attributes, and %d is the most", ErrLookup, kind, len(found.Attributes), MaxFoundAttributes)
	}
	for name, value := range found.Attributes {
		if !attributeName.MatchString(name) || len(value) > MaxFoundValue {
			return Found{}, false, fmt.Errorf("%w: %s answered an attribute that is not a lower-case name or whose value is over %d bytes", ErrLookup, kind, MaxFoundValue)
		}
	}
	return found, true, nil
}

// Lookups is how the module finds things of the modules it needs.
func (k *Kit) Lookups() *Lookups { return k.finders }

// newLookups makes the finder of a module: it may ask the lookups of the modules it needs.
func (s *Set) newLookups(man Manifest) *Lookups {
	allowed := map[string]bool{}
	for i, m := range s.manifests {
		if slices.Contains(man.Needs, m.Name) {
			for _, l := range s.manifests[i].Lookups {
				allowed[l.Kind] = true
			}
		}
	}
	return &Lookups{set: s, allowed: allowed}
}

func checkLookups(m Manifest) error {
	seen := map[string]bool{}
	for _, l := range m.Lookups {
		if err := checkDeclared(m.Name, "lookup", lookupKindName, l.Kind, l.Explain, seen); err != nil {
			return err
		}
	}
	return nil
}

// checkDeclared holds one declared name of a module (a lookup, say) to its rules: the module's name, a dot and a lower-case name, once, and
// something said of what it is for.
func checkDeclared(module, noun string, pattern *regexp.Regexp, kind, explain string, seen map[string]bool) error {
	switch {
	case !pattern.MatchString(kind) || !strings.HasPrefix(kind, module+"."):
		return fmt.Errorf("the %s %q is not its name, a dot and a lower-case name", noun, kind)
	case seen[kind]:
		return fmt.Errorf("the %s %s is declared twice", noun, kind)
	case strings.TrimSpace(explain) == "":
		return fmt.Errorf("the %s %s says nothing of what it is for", noun, kind)
	}
	seen[kind] = true
	return nil
}

// completeLookups refuses a module that left a lookup it declared without its function.
func (k *Kit) completeLookups() error {
	for _, l := range k.declare.Lookups {
		if k.set.lookups[l.Kind] == nil {
			return fmt.Errorf("%w: module %s declares lookup %s and bound no function for it", ErrStart, k.name, l.Kind)
		}
	}
	return nil
}

// Lookups is how a module that started finds things of the modules it needs, for the code that composes the server and its tests, which
// make a module's work outside its Start. It is nil for a module that did not start.
func (s *Started) Lookups(module string) *Lookups { return s.finders[module] }
