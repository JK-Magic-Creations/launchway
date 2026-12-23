package definition

import (
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/credshape"
)

// A definition lives in Git and is read by many people, so it never holds a secret value (decision 2,
// PIPE-25). A secret is a reference that a Station resolves. These checks find a value that looks like a
// credential so that it is refused before it is committed, and say what kind of thing it looks like without
// repeating it.

// findSecret reports the kind of credential text holds, and where it starts, or "" when it holds none.
func findSecret(text string) (kind string, offset int) { return credshape.Find(text) }

// redactSecrets replaces every part of text that has the shape of a credential, so that a message never
// repeats the value it refuses.
func redactSecrets(text string) string { return credshape.Redact(text) }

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
