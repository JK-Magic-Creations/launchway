package dbadapter

import (
	"net/url"
	"strings"
)

// URLSecrets returns the pieces of a database address that must never appear
// in a result, a log line or an error message: the address as given, the same
// address without a "+driver" part of its scheme, the user information, the
// password and the values of password-like query parameters. Empty pieces are
// left out.
func URLSecrets(raw string) []string {
	if raw == "" {
		return nil
	}
	out := []string{raw}
	if i := strings.Index(raw, "://"); i > 0 {
		if scheme, plus, ok := strings.Cut(raw[:i], "+"); ok && plus != "" {
			out = append(out, scheme+raw[i:])
		}
	}
	if u, err := url.Parse(raw); err == nil {
		if u.User != nil {
			if pw, ok := u.User.Password(); ok && pw != "" {
				out = append(out, pw)
			}
			if ui := u.User.String(); ui != "" {
				out = append(out, ui)
			}
		}
		for k, vs := range u.Query() {
			switch strings.ToLower(k) {
			case "password", "sslpassword", "passwd", "token", "secret", "sslkey":
				for _, v := range vs {
					if v != "" {
						out = append(out, v)
					}
				}
			}
		}
	}
	return out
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
