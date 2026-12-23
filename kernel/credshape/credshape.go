// Package credshape is the one list of the shapes a credential has: what is told apart from configuration by its look. A value
// that members read (a variable, its description, an input of a Flight) is refused when it has one, and a pipeline file that
// writes one out is refused. It imports the standard library only, so every program may use it.
//
// What masks secrets out of a scanner's report (station/reports/security) is another thing with its own patterns, which hide more
// and may hide what is no credential; a test there holds it to every shape of this list.
package credshape

import (
	"regexp"
	"strings"
	"sync"
)

// Shape is one kind of credential.
type Shape struct {
	// Kind says what it is, in words a message may use.
	Kind string
	// Sample is a made-up text of this shape, for the tests of what must refuse or hide it.
	Sample string

	re *regexp.Regexp
}

var shapes = sync.OnceValue(func() []Shape {
	// The samples are put together from parts, so that no scanner takes this file for one that holds a credential.
	const run = "a1B2c3D4e5F6g7H8i9J0k1L2m3N4o5P6q7R8s9T0"
	list := []struct{ kind, pattern, sample string }{
		{"a private key", `-----BEGIN [A-Z0-9 ]*PRIVATE KEY`, "-----BEGIN X25519 " + "PRIVATE KEY-----"},
		{"a Git host access token", `\b(?:gh[pousr]_[A-Za-z0-9]{36,}|` + "git" + `hub_pat_[A-Za-z0-9_]{22,})`, "git" + "hub_pat_" + run[:22]},
		{"a Git host token", `\bglpat-[A-Za-z0-9_-]{20,}`, "glp" + "at-" + run[:20]},
		{"a chat service token", `\bxox[abprs]-[A-Za-z0-9-]{10,}`, "xox" + "b-" + run[:12]},
		{"a cloud access key", `\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`, "AKI" + "A" + strings.ToUpper(run[:16])},
		{"a cloud API key", `\bAIza[0-9A-Za-z_-]{35}`, "AIz" + "a" + run[:35]},
		{"a payment service key", `\b[sr]k_live_[0-9a-zA-Z]{24,}`, "sk_" + "live_" + run[:24]},
		{"a package registry token", `\bnpm_[A-Za-z0-9]{36}\b`, "npm" + "_" + run[:36]},
		{"an API key", `\bsk-[A-Za-z0-9_-]{40,}`, "sk" + "-" + run},
		{"a token of this server", `\blw[a-z]_[A-Za-z0-9_-]{40,}`, "lwj" + "_" + run},
		{"a JSON web token", `\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`, "eyJ" + run[:12] + ".eyJ" + run[:12] + "." + run[:12]},
		// A reference ($NAME, <name>, {name}) in the place of the password is no password.
		{"a password in an address", `://[^/\s:@$<{]+:[^/\s@$<{][^/\s@]*@`, "postgres://app:" + "hunter2" + "@db/x"},
	}
	out := make([]Shape, len(list))
	for i, s := range list {
		out[i] = Shape{Kind: s.kind, Sample: s.sample, re: regexp.MustCompile(s.pattern)}
	}
	return out
})

// Shapes is the list.
func Shapes() []Shape { return append([]Shape(nil), shapes()...) }

// Find reports the kind of credential text holds, and where it starts; "" when it holds none.
func Find(text string) (kind string, offset int) {
	for _, s := range shapes() {
		if loc := s.re.FindStringIndex(text); loc != nil {
			return s.Kind, loc[0]
		}
	}
	return "", 0
}

// Looks says whether text has the shape of a credential.
func Looks(text string) bool {
	kind, _ := Find(text)
	return kind != ""
}

// Redact replaces every part of text that has the shape of a credential.
func Redact(text string) string {
	for _, s := range shapes() {
		if s.re.MatchString(text) {
			text = s.re.ReplaceAllString(text, "[redacted]")
		}
	}
	return text
}
