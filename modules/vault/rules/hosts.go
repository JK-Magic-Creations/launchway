package rules

import (
	"strconv"
	"strings"
)

// DefaultPort is the port of a destination that names none: the port of https.
const DefaultPort = "443"

// Destination is one entry of a credential's list of places it may be sent: a host, a port and a path prefix ("" for the whole host,
// else "/a/b").
type Destination struct {
	Host, Port, Prefix string
}

// ParseDestination reads host, host:port, or either with a path prefix of plain segments. The host is lower-cased and is a name of
// letters, digits and hyphens in non-empty labels, or an IPv6 address in brackets; a wildcard, a user name, a space, an empty or
// dotted path segment, a percent sign and a port outside 1 to 65535 are refused. A host alone is port 443.
func ParseDestination(entry string) (Destination, bool) {
	hostPart, rest, hasPath := strings.Cut(strings.TrimSpace(entry), "/")
	host, port, ok := splitHostPort(strings.ToLower(hostPart))
	if !ok || !validPort(port) {
		return Destination{}, false
	}
	if !hasPath {
		return Destination{Host: host, Port: port}, true
	}
	if !plainSegments(rest) || strings.ContainsAny(rest, "\\ \t\r\n\x00") {
		return Destination{}, false
	}
	return Destination{Host: host, Port: port, Prefix: "/" + rest}, true
}

// Covers says whether the destination covers the address: the same host and port, and a path that is the prefix or is under it at a
// segment boundary. A destination with no prefix covers every path of its host. host is lower case; path is "/a/b" or "" for none.
func (d Destination) Covers(host, port, path string) bool {
	if d.Host != host || d.Port != port {
		return false
	}
	return d.Prefix == "" || path == d.Prefix || strings.HasPrefix(path, d.Prefix+"/")
}

// MatchDestination says whether some entry of the list covers the address. An entry that does not parse covers nothing.
func MatchDestination(entries []string, host, port, path string) bool {
	for _, raw := range entries {
		if d, ok := ParseDestination(raw); ok && d.Covers(host, port, path) {
			return true
		}
	}
	return false
}

func splitHostPort(entry string) (host, port string, ok bool) {
	if strings.HasPrefix(entry, "[") {
		inside, rest, found := strings.Cut(entry[1:], "]")
		if !found || !isIPv6(inside) {
			return "", "", false
		}
		switch {
		case rest == "":
			return inside, DefaultPort, true
		case strings.HasPrefix(rest, ":"):
			return inside, rest[1:], true
		}
		return "", "", false
	}
	name, after, hasPort := strings.Cut(entry, ":")
	if !isHostName(name) {
		return "", "", false
	}
	if hasPort {
		return name, after, true
	}
	return name, DefaultPort, true
}

func isHostName(s string) bool {
	if s == "" {
		return false
	}
	for label := range strings.SplitSeq(s, ".") {
		if label == "" {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
}

func isIPv6(s string) bool {
	if !strings.Contains(s, ":") {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'f') && (r < '0' || r > '9') && r != ':' && r != '.' {
			return false
		}
	}
	return true
}

func validPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1 && n <= 65535 && strconv.Itoa(n) == s
}

// plainSegments says whether every "/"-separated segment is not empty, ".", ".." or one that holds a percent sign.
func plainSegments(p string) bool {
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, "%") {
			return false
		}
	}
	return true
}
