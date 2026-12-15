package definition

import (
	"regexp"
	"strings"
	"sync"
)

// A definition lives in Git and is read by many people, so it never holds a secret value (decision 2,
// PIPE-25). A secret is a reference that a Station resolves. These checks find a value that looks like a
// credential so that it is refused before it is committed, and say what kind of thing it looks like without
// repeating it.

type secretShape struct {
	kind string
	re   *regexp.Regexp
}

// secretShapes are credentials with a fixed, recognisable form. They are specific enough to refuse on sight.
var secretShapes = sync.OnceValue(func() []secretShape {
	shapes := []struct{ kind, pattern string }{
		{"a private key", `-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`},
		{"a Git host access token", `\b(?:gh[pousr]_[A-Za-z0-9]{36,}|` + "git" + `hub_pat_[A-Za-z0-9_]{22,})`},
		{"a Git host token", `\bglpat-[A-Za-z0-9_-]{20,}`},
		{"a chat service token", `\bxox[abprs]-[A-Za-z0-9-]{10,}`},
		{"a cloud access key", `\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`},
		{"a cloud API key", `\bAIza[0-9A-Za-z_-]{35}`},
		{"a payment service key", `\b[sr]k_live_[0-9a-zA-Z]{24,}`},
		{"a package registry token", `\bnpm_[A-Za-z0-9]{36}\b`},
		{"an API key", `\bsk-[A-Za-z0-9_-]{40,}`},
		{"a JSON web token", `\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`},
		{"a password in an address", `://[^/\s:@$<{]+:[^/\s@$<{][^/\s@]*@`},
	}
	out := make([]secretShape, len(shapes))
	for i, s := range shapes {
		out[i] = secretShape{kind: s.kind, re: regexp.MustCompile(s.pattern)}
	}
	return out
})

// findSecret reports the kind of credential text holds, and where it starts, or "" when it holds none.
func findSecret(text string) (kind string, offset int) {
	for _, s := range secretShapes() {
		if loc := s.re.FindStringIndex(text); loc != nil {
			return s.kind, loc[0]
		}
	}
	return "", 0
}

// redactSecrets replaces every part of text that has the shape of a credential, so that a message never
// repeats the value it refuses.
func redactSecrets(text string) string {
	for _, s := range secretShapes() {
		if s.re.MatchString(text) {
			text = s.re.ReplaceAllString(text, "[redacted]")
		}
	}
	return text
}

// secretWords are the last words of a variable name that say it holds a credential.
func secretName(name string) bool {
	parts := strings.Split(strings.ToLower(name), "_")
	last := parts[len(parts)-1]
	switch last {
	case "password", "passwd", "secret", "token", "apikey", "credentials", "passphrase":
		return true
	case "key":
		if len(parts) > 1 {
			switch parts[len(parts)-2] {
			case "api", "access", "private", "secret", "signing":
				return true
			}
		}
	}
	return false
}

// literalLooksSecret reports whether a literal value, given to a variable whose name says it holds a
// credential, could be one: it is long enough to be a credential and is not an obvious non-secret.
func literalLooksSecret(value string) bool {
	v := strings.TrimSpace(value)
	if len(v) < 8 || strings.ContainsAny(v, " \t\n") {
		return false
	}
	switch strings.ToLower(v) {
	case "true", "false", "enabled", "disabled", "required", "optional", "none", "null":
		return false
	}
	return !strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "./") && !strings.HasPrefix(v, "$") && !strings.Contains(v, "://")
}

// substitution syntaxes of other tools. A value is never filled in, so text like this reaches the step as it
// is written (PIPE-7); a warning says so, because the author probably expected it to be replaced.
func substitutionMarks() []string { return []string{"${{", "$[[", "<<", "<+", "{{"} }

func looksLikeSubstitution(value string) (string, bool) {
	for _, m := range substitutionMarks() {
		if strings.Contains(value, m) {
			return m, true
		}
	}
	return "", false
}
