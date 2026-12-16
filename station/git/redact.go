package git

import (
	"net/url"
	"regexp"
	"strings"
)

// userinfo matches the user[:password]@ part of a URL.
var userinfo = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/@\s]+@`)

// secretQuery matches a token-style query parameter and its value.
var secretQuery = regexp.MustCompile(`(?i)([?&](?:access_token|private_token|token|api_?key|apikey|key|password|passwd|secret|sig|signature|auth)=)[^&\s#]+`)

// redactURLs replaces the credentials in any URL inside s: https://user:token@host/repo becomes https://***@host/repo, and
// https://host/r?token=abc becomes https://host/r?token=***.
func redactURLs(s string) string {
	s = userinfo.ReplaceAllString(s, "${1}***@")
	return secretQuery.ReplaceAllString(s, "${1}***")
}

// hasSecretQuery reports whether a URL carries a query parameter that usually holds a credential.
func hasSecretQuery(u *url.URL) bool {
	for name := range u.Query() {
		if secretQuery.MatchString("?" + strings.ToLower(name) + "=x") {
			return true
		}
	}
	return false
}
