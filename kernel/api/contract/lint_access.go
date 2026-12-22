package contract

import (
	"fmt"
	"regexp"
	"strings"
)

// The keys of the contract that belong to the identity part, and the one any operation may use to ask for a recent passkey.
const (
	ceremonyKey    = "x-launchway-ceremony"
	setsCookiesKey = "x-launchway-sets-cookies"
	stepUpKey      = "x-launchway-step-up"
)

// CeremonyClass is the route class of the steps of a passkey ceremony, and of nothing else.
const CeremonyClass = "ceremony"

// MaxStepUpSeconds is the longest an operation may accept since the caller's last passkey assertion: a step-up older than this
// is not a step-up.
const MaxStepUpSeconds = 900

// CeremonySteps are the steps of the ceremonies that prove who someone is, with a passkey or at a provider, the only operations that change something and need no authentication: a
// caller cannot be authenticated before they have signed in, and the first operator has no credential before setup. The list is
// closed: a new step is a change to the identity part and to this list together.
func CeremonySteps() []string {
	return []string{
		"setup_start", "setup_finish", "sign_in_start", "sign_in_finish", "invitation_start", "invitation_finish",
		"member_sign_in_start", "member_sign_in_finish", "member_recovery_start", "member_recovery_finish", "station_join", "role_join",
		"provider_sign_in_start", "provider_finish", "invitation_read", "invitation_passkey_start", "invitation_passkey_finish", "provider_invitation_start",
	}
}

// cookieName is the grammar of a cookie the contract may name: the __Host- prefix, so the browser holds it to this origin, to a
// secure connection, to the whole path and to no domain.
func cookieName() *regexp.Regexp { return regexp.MustCompile(`^__Host-[a-z][a-z0-9_-]{0,30}$`) }

// identityOnly finds, in a fragment, what only the identity part's fragment may declare: a ceremony, a cookie to set or a cookie
// parameter. It returns where, or "".
func identityOnly(tree node) string {
	for _, key := range []string{ceremonyKey, setsCookiesKey} {
		if where := findKey(tree, key, "root"); where != "" {
			return where
		}
	}
	return findCookieParam(tree, "root")
}

// findCookieParam finds an object that says in: cookie.
func findCookieParam(v any, at string) string {
	switch t := v.(type) {
	case node:
		if getString(t, "in") == "cookie" {
			return at + ".in"
		}
		for _, k := range sortedKeys(t) {
			if w := findCookieParam(t[k], at+"."+k); w != "" {
				return w
			}
		}
	case []any:
		for i, e := range t {
			if w := findCookieParam(e, fmt.Sprintf("%s[%d]", at, i)); w != "" {
				return w
			}
		}
	}
	return ""
}

// access checks what the identity part declares and the step-up any operation may ask for.
func (l *linter) access(id string, op Operation) {
	raw := l.doc.rawOperation(op)
	if _, has := raw[ceremonyKey]; has || op.Class == CeremonyClass {
		l.ceremony(id, op)
	}
	if _, has := raw[stepUpKey]; has {
		l.stepUp(id, op)
	}
	l.cookies(id, op)
	l.csrf(id, op)
}

// CSRFHeader is the header a route that needs authentication and changes something requires, with the one value 1: a form or
// a script of another site cannot send it without the server's leave.
const CSRFHeader = "X-Launchway-CSRF"

// csrf holds every route that needs authentication and changes something to the header against requests forged by another
// site, which the server requires when the caller is authenticated by a session cookie: declared, with the one value 1. A route
// of an Organization leaves it optional, so that a credential other than the session need not send it once one exists; the
// identity part's routes require it. A route that accepts a Station's credential is outside the rule: a Station sends no cookie,
// every request it makes is signed for its own method and path, so there is no session for another site to ride on. The contract does not yet say which credentials a route accepts, so outside any
// Organization the rule accepts both, and a route there that accepts only the session cookie can declare the header optional
// unrefused. A route outside any Organization that accepts a bearer token (x-launchway-bearer) declares it optional too: only a
// session cookie needs the header, and a bearer token is sent by no browser of another site on its own.
func (l *linter) csrf(id string, op Operation) {
	if op.Auth != "required" || op.Safe() || op.Credential == CredentialStation || op.Credential == CredentialRole {
		return
	}
	p, ok := op.Param("header", CSRFHeader)
	values := getList(p.Schema, "enum")
	if !ok || getString(p.Schema, "type") != "string" || len(values) != 1 || values[0] != "1" {
		l.add(id, "csrf", "a route that needs authentication and changes something declares the header %s with the one value 1", CSRFHeader)
	} else if p.Required && (op.Scope != "global" || op.Bearer) {
		l.add(id, "csrf", "a route of an Organization, or one that accepts a bearer token, declares %s optional, so that a credential other than the session need not send it", CSRFHeader)
	}
}

// ceremony holds a step of a passkey ceremony to its one shape: a named step, a POST outside any Organization that needs no
// authentication, takes a required body and no idempotency key, in the ceremony class, never a list, a stream or a step-up.
func (l *linter) ceremony(id string, op Operation) {
	switch {
	case !containsString(CeremonySteps(), op.Ceremony):
		l.add(id, "ceremony", "%s must be one of %s", ceremonyKey, strings.Join(CeremonySteps(), ", "))
	case op.Class != CeremonyClass:
		l.add(id, "ceremony", "a ceremony is in the class %s", CeremonyClass)
	case op.Auth != "none" || op.Method != "POST" || op.Scope != "global":
		l.add(id, "ceremony", "a ceremony is a POST outside any Organization that needs no authentication")
	case op.Idempotency != "none" || op.Concurrency != "none":
		l.add(id, "ceremony", "a ceremony takes no idempotency key and no If-Match")
	case op.Stream != nil || op.List != nil || op.StepUp != 0:
		l.add(id, "ceremony", "a ceremony is not a stream, a list or a step-up")
	case op.Body == nil || !op.Body.Required:
		l.add(id, "ceremony", "a ceremony takes a required body")
	}
}

// stepUp holds the step-up to a number of seconds up to MaxStepUpSeconds, on an operation that needs authentication and declares
// the error it answers when the caller's passkey assertion is older.
func (l *linter) stepUp(id string, op Operation) {
	switch {
	case op.StepUp < 1 || op.StepUp > MaxStepUpSeconds:
		l.add(id, "step-up", "%s is a whole number of seconds from 1 to %d", stepUpKey, MaxStepUpSeconds)
	case op.Auth != "required":
		l.add(id, "step-up", "a step-up needs authentication")
	case !containsString(op.ErrorCodes, "step_up_required"):
		l.add(id, "step-up", "a step-up route declares the error step_up_required")
	}
}

// cookies holds every cookie an operation reads or sets to the __Host- grammar, outside any Organization, read as a bounded text.
func (l *linter) cookies(id string, op Operation) {
	for _, p := range op.Params {
		if p.In != "cookie" {
			continue
		}
		_, hasMax := getNumber(p.Schema, "maxLength")
		if !cookieName().MatchString(p.Name) || op.Scope != "global" || getString(p.Schema, "type") != "string" || getString(p.Schema, "pattern") == "" || !hasMax {
			l.add(id, "cookie", "cookie %s is named __Host- and lower-case words, read outside any Organization as a text with a pattern and a maxLength", p.Name)
		}
	}
	for _, name := range op.SetsCookies {
		if !cookieName().MatchString(name) || op.Scope != "global" || op.Safe() {
			l.add(id, "cookie", "cookie %s is set by a route outside any Organization that changes something, and named __Host- and lower-case words", name)
		}
	}
	if raw := l.doc.rawOperation(op); raw[setsCookiesKey] != nil && len(getList(raw, setsCookiesKey)) != len(op.SetsCookies) {
		l.add(id, "cookie", "%s is a list of names", setsCookiesKey)
	}
}

// ceremoniesOnce refuses a step of a ceremony that two operations declare.
func (l *linter) ceremoniesOnce() {
	seen := map[string]string{}
	for _, op := range l.doc.ops {
		if op.Ceremony == "" {
			continue
		}
		if first, taken := seen[op.Ceremony]; taken {
			l.add(op.ID, "ceremony", "the step %s is declared by %s too", op.Ceremony, first)
			continue
		}
		seen[op.Ceremony] = op.ID
	}
}
