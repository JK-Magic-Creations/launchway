package faces

import (
	"strings"
	"unicode"
)

// Kebab writes a name in kebab case: camel case is split at its humps, and underscores and spaces become dashes. "pipelinesStartFlight"
// is "pipelines-start-flight", "default_branch" is "default-branch", "Idempotency-Key" is "idempotency-key" and "getHTTPRoute" is
// "get-http-route".
func Kebab(name string) string {
	runes := []rune(name)
	var b strings.Builder
	for i, r := range runes {
		switch {
		case r == '_' || r == ' ' || r == '-':
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
		case unicode.IsUpper(r):
			if i > 0 && b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
					b.WriteByte('-')
				}
			}
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "-")
}

// verbOf is the verb of an operation of an area: the operation id without the area as its prefix, in kebab case. An id that is the
// area alone, or does not begin with it at a hump, keeps its whole name.
func verbOf(area, operationID string) string {
	rest, ok := strings.CutPrefix(operationID, area)
	if ok && rest != "" && unicode.IsUpper([]rune(rest)[0]) {
		return Kebab(rest)
	}
	return Kebab(operationID)
}
