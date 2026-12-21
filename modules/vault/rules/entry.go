package rules

import (
	"errors"
	"regexp"
	"strings"
)

// Use says what an entry is for, which decides where its value may go. The values are those of station/secrets, so a Station reads the
// use as the platform wrote it.
type Use string

const (
	// UseEnv is a value handed to a step as a variable of its environment. It goes nowhere else.
	UseEnv Use = "env"
	// UseGit is a credential sent to a Git server.
	UseGit Use = "git"
	// UseRegistry is a credential sent to a container or package registry.
	UseRegistry Use = "registry"
)

// Valid says whether u is one of the uses.
func (u Use) Valid() bool { return u == UseEnv || u == UseGit || u == UseRegistry }

// Sent says whether a value of this use is sent to an address, and so has hosts to check.
func (u Use) Sent() bool { return u == UseGit || u == UseRegistry }

// The kinds of store an entry may name.
const (
	StoreOwn        = "own"
	StoreVault      = "vault"
	StoreKubernetes = "kubernetes"
)

// Bounds of an entry's fields. They are those of a grant in the pipelines module, so an entry's reference fits where a grant's does.
const (
	StoreBytes       = 100
	KeyBytes         = 200
	FieldBytes       = 100
	DescriptionBytes = 500
)

// Refusals of an entry that is not usable. Each text is fixed and names a rule, never what was written.
var (
	ErrInvalidName  = errors.New("vault: a name is lower-case letters, digits, dots, hyphens and underscores, from 1 to 63 characters")
	ErrInvalidUse   = errors.New("vault: the use is env, git or registry")
	ErrInvalidStore = errors.New("vault: the store kind is own, vault or kubernetes, and a store name is lower-case letters, digits, - and _")
	ErrInvalidKey   = errors.New("vault: a key has plain segments (none empty, . or ..) and no more than 200 characters")
	ErrInvalidField = errors.New("vault: a field is at most 100 characters of letters, digits, dots, hyphens and underscores")
	ErrInvalidAbout = errors.New("vault: a description is at most 500 characters and has no control character")
)

// Entry is what the platform keeps of a secret: a name, where its value is kept and what it is for. It has no value and no field that
// could hold one.
type Entry struct {
	Name        string
	StoreKind   string
	StoreName   string
	Key         string
	Field       string
	Use         Use
	Description string
}

var (
	storeNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	fieldPattern     = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// Validate holds the entry to the rules. A key with an empty, "." or ".." segment is refused because a Station's store resolves it to
// another key than the one a binding was written for. A store of kind own is read by the Station under its own name, so its StoreName
// is the store's name on the Station; the other kinds name a store of the Station's file the same way.
func (e Entry) Validate() error {
	switch {
	case !ValidName(e.Name):
		return ErrInvalidName
	case !e.Use.Valid():
		return ErrInvalidUse
	case !validStoreKind(e.StoreKind) || !storeNamePattern.MatchString(e.StoreName) || len(e.StoreName) > StoreBytes:
		return ErrInvalidStore
	case e.Key == "" || len(e.Key) > KeyBytes || !plainSegments(e.Key) || strings.ContainsAny(e.Key, "\x00*"):
		return ErrInvalidKey
	case e.Field != "" && (len(e.Field) > FieldBytes || !fieldPattern.MatchString(e.Field)):
		return ErrInvalidField
	case len(e.Description) > DescriptionBytes || hasControl(e.Description):
		return ErrInvalidAbout
	}
	return nil
}

func validStoreKind(k string) bool { return k == StoreOwn || k == StoreVault || k == StoreKubernetes }

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f {
			return true
		}
	}
	return false
}
