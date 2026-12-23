package entry

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// FieldType is the type of a fact: the only types a fact has, so that what the database stores as JSON reads back as the same
// canonical bytes.
type FieldType string

// The types of a fact, and the Go type each takes.
const (
	// FieldString is a string of at most Field.Max bytes (128 when Max is zero, 256 at most).
	FieldString FieldType = "string"
	// FieldInt is an int64 within 2^53.
	FieldInt FieldType = "int"
	// FieldBool is a bool.
	FieldBool FieldType = "bool"
	// FieldUUID is a uuid.UUID.
	FieldUUID FieldType = "uuid"
	// FieldTime is a time.Time.
	FieldTime FieldType = "time"
)

// Limits of a declaration and of an entry.
const (
	// DefaultStringMax is the longest string of a fact that does not say otherwise, in bytes.
	DefaultStringMax = 128
	// MaxStringMax is the longest string any fact may be declared to hold.
	MaxStringMax = 256
	// MaxFields is the most facts one kind declares.
	MaxFields = 16
	// MaxFactsBytes is the most canonical JSON the facts of one entry may take.
	MaxFactsBytes = 2048
	// MaxExplain is the longest explanation of a kind.
	MaxExplain = 240
)

// Field declares one fact of a kind.
type Field struct {
	Name string
	Type FieldType
	// Max is the longest a FieldString may be, in bytes; zero means DefaultStringMax.
	Max int
}

// Spec declares one kind: what it is, in one sentence, and the facts an entry of it may carry. Everything else about an entry
// (who, when, where, what it is about) is common to all kinds.
type Spec struct {
	Kind Kind
	// Explain is one sentence that says what the entry records, in plain words; the product shows it next to the entry.
	Explain string
	Fields  []Field
	// Controlled marks a kind that change control must allow. Entries of it are refused until change control exists.
	Controlled bool
}

// Registry is the catalogue of declared kinds. A part declares its kinds when the program starts; the Recorder freezes it when it
// is made (the test double of the recorder at its first entry). Once frozen it never changes again, and is read without a lock.
type Registry struct {
	// mu guards kinds while declarations are open. Freeze takes it once, after which kinds is never written and the readers
	// read it without the lock: frozen is set under mu, so every declaration made before is seen by a reader that sees it set.
	mu     sync.Mutex
	frozen atomic.Bool
	kinds  map[Kind]Spec
}

var (
	kindGrammar   = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){1,4}$`)
	nameGrammar   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	targetGrammar = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){0,4}$`)
)

// isReserved says whether a fact name is one of what every entry has already: a fact of that name would read as the thing it is not.
func isReserved(name string) bool {
	switch name {
	case "org_id", "id", "at", "kind", "outcome", "actor", "actor_kind", "actor_ref", "on_behalf_ref", "via", "token_ref", "delegation_ref", "operation",
		"request", "target", "target_kind", "target_id", "change_id", "decision_id", "private", "subject":
		return true
	}
	return false
}

// MaxKindLength is the longest kind and target kind, in bytes.
const MaxKindLength = 80

// CallKind is the kind EndCall writes for a call that changed something.
const CallKind Kind = "api.call"

// NewRegistry makes a registry that holds the kinds the Recorder itself writes.
func NewRegistry() *Registry {
	r := &Registry{kinds: map[Kind]Spec{}}
	r.kinds[CallKind] = Spec{Kind: CallKind, Explain: "A request to the platform changed something in the Organization."}
	return r
}

// Declare adds the kinds of one part. Every kind starts with the part's name and a dot; a kind declared twice, a field named
// twice, a field of a type that is not one of the five, a missing or long explanation, or a declaration after the registry
// was frozen is refused, and nothing of the call is kept.
func (r *Registry) Declare(part string, specs ...Spec) error {
	if !nameGrammar.MatchString(part) {
		return fmt.Errorf("%w: %q is not the name of a part", ErrBadDeclaration, part)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen.Load() {
		return ErrFrozen
	}
	added := map[Kind]Spec{}
	for _, s := range specs {
		if err := check(part, s); err != nil {
			return err
		}
		if _, dup := r.kinds[s.Kind]; dup {
			return fmt.Errorf("%w: %s", ErrDuplicateKind, s.Kind)
		}
		if _, dup := added[s.Kind]; dup {
			return fmt.Errorf("%w: %s", ErrDuplicateKind, s.Kind)
		}
		s.Fields = slices.Clone(s.Fields)
		added[s.Kind] = s
	}
	for k, s := range added {
		r.kinds[k] = s
	}
	return nil
}

func check(part string, s Spec) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s: %s", ErrBadDeclaration, s.Kind, fmt.Sprintf(format, args...))
	}
	switch {
	case len(s.Kind) > MaxKindLength || !kindGrammar.MatchString(string(s.Kind)):
		return bad("not a kind (lower-case words joined by dots, two to five of them)")
	case !strings.HasPrefix(string(s.Kind), part+"."):
		return bad("a part declares only the kinds that start with its own name, %q", part)
	case strings.TrimSpace(s.Explain) == "" || len(s.Explain) > MaxExplain || !utf8.ValidString(s.Explain) || strings.ContainsAny(s.Explain, "\r\n"):
		return bad("it needs one sentence of at most %d bytes that says what it records", MaxExplain)
	case len(s.Fields) > MaxFields:
		return bad("more than %d facts", MaxFields)
	}
	seen := map[string]bool{}
	for _, f := range s.Fields {
		if !nameGrammar.MatchString(f.Name) || len(f.Name) > 40 || seen[f.Name] || isReserved(f.Name) {
			return bad("the fact %q is not a name, is named twice, or is the name of something every entry has", f.Name)
		}
		seen[f.Name] = true
		if err := checkField(f); err != nil {
			return bad("%v", err)
		}
	}
	return nil
}

func checkField(f Field) error {
	switch f.Type {
	case FieldString:
		if f.Max < 0 || f.Max > MaxStringMax {
			return fmt.Errorf("the fact %q holds at most %d bytes", f.Name, MaxStringMax)
		}
	case FieldInt, FieldBool, FieldUUID, FieldTime:
		if f.Max != 0 {
			return fmt.Errorf("the fact %q has a length but is not a string", f.Name)
		}
	default:
		return fmt.Errorf("the fact %q has the type %q: string, int, bool, uuid or time", f.Name, f.Type)
	}
	return nil
}

// Freeze ends the declarations. The Recorder freezes the registry when it is made, and the test double at its first entry, so
// what is declared is what is recorded from the start.
func (r *Registry) Freeze() {
	if r.frozen.Load() {
		return
	}
	r.mu.Lock()
	r.frozen.Store(true)
	r.mu.Unlock()
}

// Frozen says whether the declarations have ended.
func (r *Registry) Frozen() bool { return r.frozen.Load() }

// Lookup returns the declaration of a kind. On a frozen registry it takes no lock.
func (r *Registry) Lookup(k Kind) (Spec, bool) {
	if !r.frozen.Load() {
		r.mu.Lock()
		defer r.mu.Unlock()
	}
	s, ok := r.kinds[k]
	return s, ok
}

// Kinds lists every declared kind in order, for the catalogue the product shows.
func (r *Registry) Kinds() []Spec {
	if !r.frozen.Load() {
		r.mu.Lock()
		defer r.mu.Unlock()
	}
	out := make([]Spec, 0, len(r.kinds))
	for _, s := range r.kinds {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Spec) int { return strings.Compare(string(a.Kind), string(b.Kind)) })
	return out
}
