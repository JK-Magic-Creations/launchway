package blob

import (
	"fmt"
	"regexp"
	"time"
)

// Class is how sensitive the content of a kind is.
type Class string

// The classes of data.
const (
	ClassSecret          Class = "secret"
	ClassPersonal        Class = "personal"
	ClassCustomerContent Class = "customer-content"
	ClassOperational     Class = "operational"
	ClassPublic          Class = "public"
)

// The kinds of content the platform keeps. A kind that is not declared (DefaultKinds, or the list in Config.Kinds) cannot be used.
const (
	KindSource     = "source"
	KindArtifact   = "artifact"
	KindLog        = "log"
	KindPackage    = "package"
	KindImageLayer = "image-layer"
	// KindCache is content that can be made again from somewhere else; an object of this kind says where from.
	KindCache = "cache"
)

// KindDecl is the declaration of one kind.
type KindDecl struct {
	Kind      string
	Class     Class
	Encrypted bool
	// LifetimeDays is how long an object of the kind lives before it is deleted by itself; zero means until someone deletes it.
	// LifetimeFrom says what the days count from: LifetimeFromCreated (the default) or LifetimeFromLastUse, which a cache uses.
	// UndoSeconds is how long a deleted object can be taken back before its bytes are removed. These are the defaults of the kind;
	// each Organization can say otherwise in its placement (Placement.LifetimeDays, Placement.Undo).
	LifetimeDays int
	LifetimeFrom string
	UndoSeconds  int
}

// What the days of a lifetime count from.
const (
	LifetimeFromCreated = "created"
	LifetimeFromLastUse = "last-use"
	week                = 7 * 24 * 60 * 60
	hour                = 60 * 60
	minUndoSeconds      = 60
	maxUndoSeconds      = 365 * 24 * 60 * 60
	maxLifetimeDays     = 36500
)

// DefaultKinds is the declaration of every kind: every one is customer content (a log carries what a customer's pipeline printed),
// is encrypted and needs a placement. The lifetimes and undo windows are
// the owner's decision: logs and artifacts live 90 days, a cache 7 days from its last use, everything else until it is deleted; a
// deleted object can be taken back for 7 days, a deleted log or cache for an hour.
func DefaultKinds() []KindDecl {
	return []KindDecl{
		{Kind: KindSource, Class: ClassCustomerContent, Encrypted: true, LifetimeFrom: LifetimeFromCreated, UndoSeconds: week},
		{Kind: KindArtifact, Class: ClassCustomerContent, Encrypted: true, LifetimeDays: 90, LifetimeFrom: LifetimeFromCreated, UndoSeconds: week},
		{Kind: KindLog, Class: ClassCustomerContent, Encrypted: true, LifetimeDays: 90, LifetimeFrom: LifetimeFromCreated, UndoSeconds: hour},
		{Kind: KindPackage, Class: ClassCustomerContent, Encrypted: true, LifetimeFrom: LifetimeFromCreated, UndoSeconds: week},
		{Kind: KindImageLayer, Class: ClassCustomerContent, Encrypted: true, LifetimeFrom: LifetimeFromCreated, UndoSeconds: week},
		{Kind: KindCache, Class: ClassCustomerContent, Encrypted: true, LifetimeDays: 7, LifetimeFrom: LifetimeFromLastUse, UndoSeconds: hour},
	}
}

var kindName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// CheckKinds checks declarations of kinds as the service does when it is made: names, classes, sealing and the lifetime and undo
// policy. The kernel checks a module's kinds with it when the module is loaded, before any service is made.
func CheckKinds(list []KindDecl) error {
	_, err := newKinds(list)
	return err
}

// kinds is the set of declared kinds.
type kinds map[string]KindDecl

func newKinds(list []KindDecl) (kinds, error) {
	k := make(kinds, len(list))
	for _, d := range list {
		if !kindName.MatchString(d.Kind) {
			return nil, fmt.Errorf("%w: the kind name %q is not 1-32 lower-case letters, digits and '-'", ErrInvalid, d.Kind)
		}
		switch d.Class {
		case ClassSecret, ClassPersonal, ClassCustomerContent, ClassOperational, ClassPublic:
		default:
			return nil, fmt.Errorf("%w: the kind %q has the class %q, which is not one of the five", ErrInvalid, d.Kind, d.Class)
		}
		if _, dup := k[d.Kind]; dup {
			return nil, fmt.Errorf("%w: the kind %q is declared twice", ErrInvalid, d.Kind)
		}
		if (d.Class == ClassSecret || d.Class == ClassPersonal || d.Class == ClassCustomerContent) && !d.Encrypted {
			return nil, fmt.Errorf("%w: the kind %q holds %s content and cannot be stored unsealed: there is no setting for that", ErrInvalid, d.Kind, d.Class)
		}
		if d.LifetimeFrom == "" {
			d.LifetimeFrom = LifetimeFromCreated
		}
		if d.UndoSeconds == 0 {
			d.UndoSeconds = week
		}
		if err := d.checkPolicy(); err != nil {
			return nil, err
		}
		k[d.Kind] = d
	}
	return k, nil
}

func (k kinds) get(kind string) (KindDecl, error) {
	d, ok := k[kind]
	if !ok {
		return KindDecl{}, fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	return d, nil
}

// checkPolicy refuses a lifetime or an undo window that makes no sense.
func (d KindDecl) checkPolicy() error {
	switch {
	case d.LifetimeDays < 0 || d.LifetimeDays > maxLifetimeDays:
		return fmt.Errorf("%w: the kind %q has a lifetime of %d days, outside 0..%d", ErrInvalid, d.Kind, d.LifetimeDays, maxLifetimeDays)
	case d.LifetimeFrom != LifetimeFromCreated && d.LifetimeFrom != LifetimeFromLastUse:
		return fmt.Errorf("%w: the kind %q counts its lifetime from %q, which is not %q or %q", ErrInvalid, d.Kind, d.LifetimeFrom, LifetimeFromCreated, LifetimeFromLastUse)
	case d.LifetimeFrom == LifetimeFromLastUse && d.LifetimeDays == 0:
		return fmt.Errorf("%w: the kind %q counts its lifetime from its last use and has none", ErrInvalid, d.Kind)
	case d.UndoSeconds < minUndoSeconds || d.UndoSeconds > maxUndoSeconds:
		return fmt.Errorf("%w: the kind %q has an undo window of %d seconds, outside %d..%d", ErrInvalid, d.Kind, d.UndoSeconds, minUndoSeconds, maxUndoSeconds)
	}
	return nil
}

// Policy is what an Organization's placement and the declaration of the kind settle for objects of the kind: the answer to "how
// long does it live" and "how long can its deletion be undone".
type Policy struct {
	// LifetimeDays is zero for an object that lives until it is deleted.
	LifetimeDays int
	// FromLastUse says the lifetime counts from the last use (the days are renewed when the object is read).
	FromLastUse bool
	// Undo is the window in which a deleted object can be restored.
	Undo time.Duration
}

// policyOf resolves the policy of a kind for a placement: the placement's own numbers where it has them, the declaration's otherwise.
func policyOf(d KindDecl, pl Placement) Policy {
	p := Policy{LifetimeDays: d.LifetimeDays, FromLastUse: d.LifetimeFrom == LifetimeFromLastUse, Undo: time.Duration(d.UndoSeconds) * time.Second}
	if pl.LifetimeDays != nil {
		p.LifetimeDays = *pl.LifetimeDays
	}
	if pl.Undo != nil {
		p.Undo = *pl.Undo
	}
	return p
}
