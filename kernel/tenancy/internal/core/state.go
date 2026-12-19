package core

import (
	"fmt"
	"regexp"
	"slices"
)

// State is where an Organization stands in its life.
type State string

// The states, in the order of the line an Organization moves along: active, then suspended and back, then deleting, then
// deleted. The table of Organizations refuses any other step (see kernel/data/migrations/0002_organizations.sql).
const (
	// Active is served in full: reads and writes.
	Active State = "active"
	// Suspended is served for reads only. Nothing new is written, so the operator can look, export and decide.
	Suspended State = "suspended"
	// Deleting is served for nothing: the sweep is removing the Organization's rows.
	Deleting State = "deleting"
	// Deleted is the end. The row stays as a record, so the slug is never given to another.
	Deleted State = "deleted"
)

// States lists every state, in the order of the line.
func States() []State { return []State{Active, Suspended, Deleting, Deleted} }

// Valid says whether s is one of the four states.
func (s State) Valid() bool { return slices.Contains(States(), s) }

// CanStep says whether the line of states allows moving from one state to another.
func CanStep(from, to State) bool {
	switch from {
	case Active:
		return to == Suspended || to == Deleting
	case Suspended:
		return to == Active || to == Deleting
	case Deleting:
		return to == Deleted
	}
	return false
}

// before lists the states from which a step to s is allowed: the ones the transition query may start from.
func (s State) before() []string {
	var out []string
	for _, from := range States() {
		if CanStep(from, s) {
			out = append(out, string(from))
		}
	}
	return out
}

// The grammar of a slug and of a cell name: lower-case letters and digits in words joined by single hyphens, starting with a
// letter. The table of Organizations holds the same rule as a CHECK, and a test runs both on the same cases.
const (
	minSlug = 3
	maxSlug = 40
	minKey  = 8
	maxKey  = 128
)

var (
	wordsPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	uuidPattern  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// CannotBeSlug says that no Organization can hold the word: it breaks the slug grammar, or it is one of the kernel's own reserved
// words. The table can reserve more words, but a word only ever becomes reserved while no Organization holds it, so a part that
// keeps a word for its own addresses (a prefix of the Git transport, a route of the interface, a path of the web interface) asks
// this at start, and a word it adds later must be checked against the existing Organizations at upgrade before it is reserved.
func CannotBeSlug(word string) bool {
	return ValidateSlug(word) != nil || slices.Contains(reservedSlugs(), word)
}

// reservedSlugs are the words the kernel keeps for the product's own addresses and words. They are put into the table of
// reserved words when a Cell starts working (kernel.reserved_slugs holds the live list, to which an operator can add); the
// database refuses a new Organization that takes one. Adding a word blocks new Organizations from taking it and does not
// rename the ones that already hold it.
func reservedSlugs() []string {
	return []string{"about", "abuse", "account", "accounts", "admin", "api", "app", "assets", "auth", "billing", "blog", "callback",
		"careers", "cdn", "cell", "console", "contact", "css", "dashboard", "demo", "dev", "docs", "download", "downloads", "example",
		"favicon", "ftp", "git", "graphql", "grpc", "health", "help", "hostmaster", "images", "img", "internal", "jobs", "js", "kernel",
		"launchway", "legal", "localhost", "login", "logout", "mail", "me", "metrics", "new", "no-reply", "noreply", "null", "oauth",
		"oidc", "operator", "organization", "organizations", "partners", "postmaster", "press", "pricing", "privacy", "prod",
		"production", "ready", "register", "rest", "robots", "root", "saml", "sandbox", "security", "settings", "signin", "signout", "signup",
		"sitemap", "sso", "ssh", "staging", "static", "status", "support", "system", "team", "teams", "terms", "test", "token",
		"tokens", "undefined", "user", "users", "v1", "v2", "webhooks", "webmaster", "well-known", "ws", "wss", "www"}
}

// ValidateSlug says why a slug is refused: ErrInvalidSlug when it breaks the grammar (3 to 40 characters, lower-case
// letters and digits in words joined by single hyphens, starting with a letter, and not shaped like an id). Whether it is a
// reserved word is the table's to say (Create returns ErrReservedSlug), because the list can grow without a release.
func ValidateSlug(slug string) error {
	switch {
	case len(slug) < minSlug || len(slug) > maxSlug || !wordsPattern.MatchString(slug) || uuidPattern.MatchString(slug):
		return fmt.Errorf("%w: %d to %d characters, lower-case letters and digits in words joined by single hyphens, starting with a letter", ErrInvalidSlug, minSlug, maxSlug)
	}
	return nil
}

func validateKey(key string) error {
	if len(key) < minKey || len(key) > maxKey {
		return fmt.Errorf("%w: %d to %d characters", ErrInvalidKey, minKey, maxKey)
	}
	return nil
}
