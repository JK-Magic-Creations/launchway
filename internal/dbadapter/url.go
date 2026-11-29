package dbadapter

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// MinSecretLen is the shortest password the helper accepts. A shorter one
// cannot be hidden in text without mangling the text around it ("a", "head").
const MinSecretLen = 8

// URLSecrets returns the pieces of a database address that must never appear
// in a result, a log line or an error message: the address as given, the same
// address without a "+driver" part of its scheme, user information that has a
// password, the password in every form it can take, and the values of
// password-like query parameters. Empty pieces are left out.
//
// Engines do not agree on where a password ends: Go's parser, SQLAlchemy
// (a password is everything between the first ":" and the last "@") and libpq
// differ for a password that holds "/", "#", a space or a bad escape such as
// "%zz". So every plausible split is tried, and each password is listed
// as written, decoded, and percent-encoded the ways Go and Python do it, in
// both cases of hex digits.
func URLSecrets(raw string) []string {
	if raw == "" {
		return nil
	}
	set := newStringSet()
	set.add(raw)
	if i := strings.Index(raw, "://"); i > 0 {
		if scheme, plus, ok := strings.Cut(raw[:i], "+"); ok && plus != "" {
			set.add(scheme + raw[i:])
		}
	}
	for _, c := range credentialCandidates(raw) {
		if c.password == "" {
			continue
		}
		set.add(c.user + ":" + c.password)
		for _, f := range passwordForms(c.password) {
			set.add(f)
		}
	}
	if u, err := url.Parse(raw); err == nil {
		for k, vs := range u.Query() {
			switch strings.ToLower(k) {
			case "password", "sslpassword", "passwd", "token", "secret", "sslkey":
				for _, v := range vs {
					for _, f := range passwordForms(v) {
						set.add(f)
					}
				}
			}
		}
	}
	return set.list
}

// URLIdentity returns the host name and the user name of an address, the
// parts that are not secret on their own but that a result should not carry.
func URLIdentity(raw string) (host, user string) {
	if u, err := url.Parse(raw); err == nil {
		host = u.Hostname()
		if u.User != nil {
			user = u.User.Username()
		}
	}
	if host == "" {
		rest := raw
		if i := strings.Index(rest, "://"); i >= 0 {
			rest = rest[i+3:]
		}
		if i := strings.LastIndex(rest, "@"); i >= 0 {
			rest = rest[i+1:]
		}
		if i := strings.IndexAny(rest, ":/?#"); i >= 0 {
			rest = rest[:i]
		}
		host = rest
	}
	if user == "" {
		for _, c := range credentialCandidates(raw) {
			if c.user != "" {
				user = c.user
				break
			}
		}
	}
	return host, user
}

// CheckURL refuses an address the helper cannot hide safely: not an address
// at all, one that cannot be parsed and has no findable password, or a
// password shorter than MinSecretLen. Its error never contains the address.
func CheckURL(raw string) error {
	if raw == "" {
		return errors.New("the database address is empty")
	}
	if !strings.Contains(raw, "://") {
		return errors.New("the database address is not a URL (no scheme)")
	}
	var found bool
	for _, c := range credentialCandidates(raw) {
		if c.password == "" {
			continue
		}
		found = true
		if len(c.password) < MinSecretLen {
			return fmt.Errorf("the database password has fewer than %d bytes; use a longer one so that it can be hidden in output", MinSecretLen)
		}
	}
	if u, perr := url.Parse(raw); perr == nil {
		for k, vs := range u.Query() {
			switch strings.ToLower(k) {
			case "password", "sslpassword", "passwd", "token", "secret":
				for _, v := range vs {
					if v != "" && len(v) < MinSecretLen {
						return fmt.Errorf("the %s in the database address has fewer than %d bytes; use a longer one so that it can be hidden in output", strings.ToLower(k), MinSecretLen)
					}
				}
			}
		}
	}
	if _, err := url.Parse(raw); err != nil && !found {
		return errors.New("the database address cannot be parsed and its password cannot be found; refusing to use it")
	}
	return nil
}

type credential struct{ user, password string }

// credentialCandidates reads the user information the ways the parsers of the
// engines do. It may return several readings of one address.
func credentialCandidates(raw string) []credential {
	var out []credential
	if u, err := url.Parse(raw); err == nil && u.User != nil {
		pw, _ := u.User.Password()
		out = append(out, credential{u.User.Username(), pw})
	}
	i := strings.Index(raw, "://")
	if i < 0 {
		return out
	}
	rest := raw[i+3:]
	ats := []int{strings.Index(rest, "@"), strings.LastIndex(rest, "@")}
	if q := strings.IndexAny(rest, "?"); q >= 0 {
		ats = append(ats, strings.LastIndex(rest[:q], "@"))
	}
	for _, at := range ats {
		if at < 0 {
			continue
		}
		ui := rest[:at]
		user, pw, ok := strings.Cut(ui, ":")
		if !ok || strings.Contains(user, "/") {
			continue
		}
		out = append(out, credential{user, pw})
	}
	return out
}

// passwordForms lists a password as written, percent-decoded, and encoded the
// ways url.QueryEscape, url.PathEscape and Python's quote do, in both cases of
// hex digits.
func passwordForms(pw string) []string {
	set := newStringSet()
	bases := []string{pw}
	if d, err := url.PathUnescape(pw); err == nil {
		bases = append(bases, d)
	}
	if d, err := url.QueryUnescape(pw); err == nil {
		bases = append(bases, d)
	}
	for _, b := range bases {
		for _, f := range []string{b, url.QueryEscape(b), url.PathEscape(b), pyQuote(b), pyQuoteSafe(b, " +"), sqlaOldQuote(b)} {
			set.add(f)
			set.add(lowerHex(f))
			set.add(upperHex(f))
		}
	}
	return set.list
}

var hexEscape = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)

func lowerHex(s string) string { return hexEscape.ReplaceAllStringFunc(s, strings.ToLower) }
func upperHex(s string) string { return hexEscape.ReplaceAllStringFunc(s, strings.ToUpper) }

// pyQuote is urllib.parse.quote(s, safe=""): everything but letters, digits
// and "_.-~" is escaped.
func pyQuote(s string) string { return pyQuoteSafe(s, "") }

// pyQuoteSafe is urllib.parse.quote(s, safe=safe). SQLAlchemy 2.0 writes a
// password as quote(password, safe=" +").
func pyQuoteSafe(s, safe string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '.', c == '-', c == '~', strings.IndexByte(safe, c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// sqlaOldQuote is how SQLAlchemy 1.4 writes a password in str(url): only ":",
// "@" and "/" are escaped, "%" and everything else is left as it is.
func sqlaOldQuote(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c == ':' || c == '@' || c == '/' {
			fmt.Fprintf(&b, "%%%X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

type stringSet struct {
	seen map[string]bool
	list []string
}

func newStringSet() *stringSet { return &stringSet{seen: map[string]bool{}} }

func (s *stringSet) add(v string) {
	if v != "" && !s.seen[v] {
		s.seen[v] = true
		s.list = append(s.list, v)
	}
}

// Family names the database family from an address's scheme:
// "postgresql+asyncpg://..." is "postgresql". It returns "unknown" for a
// scheme it does not recognise, and "" when there is no scheme.
func Family(raw string) string {
	i := strings.Index(raw, "://")
	if i <= 0 {
		return ""
	}
	scheme, _, _ := strings.Cut(strings.ToLower(raw[:i]), "+")
	switch scheme {
	case "postgresql", "postgres":
		return "postgresql"
	case "mysql", "mariadb":
		return "mysql"
	case "sqlite":
		return "sqlite"
	case "mssql":
		return "sqlserver"
	case "oracle":
		return "oracle"
	}
	return "unknown"
}
