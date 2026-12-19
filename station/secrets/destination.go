package secrets

import (
	"strconv"
	"strings"
)

// DefaultPort is the port of a list entry that names none: the port of https.
const DefaultPort = "443"

// ParseHostPort reads a list entry, "host" or "host:port", with defaultPort for a host alone. The host is lower-cased and is either a
// name of letters, digits, hyphens and dots (no empty label) or an IPv6 address in brackets. A wildcard, a space, a slash, an at sign
// or any other character is refused, as is an unbracketed IPv6 address, a port that is not a number from 1 to 65535 and an empty host.
func ParseHostPort(entry, defaultPort string) (host, port string, ok bool) {
	host, port, ok = splitHostPort(strings.ToLower(strings.TrimSpace(entry)), defaultPort)
	return host, port, ok && validPort(port)
}

// splitHostPort splits an entry into a checked host and the port text, which is defaultPort when the entry names none.
func splitHostPort(entry, defaultPort string) (host, port string, ok bool) {
	if inside, rest, found := strings.Cut(strings.TrimPrefix(entry, "["), "]"); strings.HasPrefix(entry, "[") {
		if !found || !isIPv6(inside) {
			return "", "", false
		}
		switch {
		case rest == "":
			return inside, defaultPort, true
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
	return name, defaultPort, true
}

// isHostName reports whether s is a name of non-empty labels of letters, digits and hyphens.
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

// isIPv6 reports whether s, the inside of brackets, is made only of what an IPv6 address is made of and has a colon.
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

// validPort reports whether s is a decimal port from 1 to 65535.
func validPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1 && n <= 65535 && strconv.Itoa(n) == s
}

// PlainSegments reports whether every "/"-separated segment of a decoded path is not empty, ".", "..", and has no percent sign (a
// decoded percent sign comes from an encoded %25).
func PlainSegments(p string) bool {
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, "%") {
			return false
		}
	}
	return true
}

// Entry is one parsed destination of a list: a host and port, and a path prefix ("" for the whole host, else "/a/b").
type Entry struct {
	Host, Port, Prefix string
}

// ParseEntry reads an entry of a destination list: host[:port] or host[:port]/prefix. A host alone is port 443. The host is compared
// without regard to case, the prefix exactly. A prefix is one or more plain segments.
func ParseEntry(entry string) (Entry, bool) {
	hostPart, rest, hasPath := strings.Cut(strings.TrimSpace(entry), "/")
	host, port, ok := ParseHostPort(hostPart, DefaultPort)
	if !ok {
		return Entry{}, false
	}
	if !hasPath {
		return Entry{Host: host, Port: port}, true
	}
	if !PlainSegments(rest) || strings.ContainsAny(rest, "\\ \t\r\n\x00") {
		return Entry{}, false
	}
	return Entry{Host: host, Port: port, Prefix: "/" + rest}, true
}

// Covers reports whether the entry covers the address: the same host and port, and a path that is the prefix or under it at a segment
// boundary. An entry without a prefix covers every path of its host.
func (e Entry) Covers(host, port, path string) bool {
	if e.Host != host || e.Port != port {
		return false
	}
	return e.Prefix == "" || path == e.Prefix || strings.HasPrefix(path, e.Prefix+"/")
}

// Match returns the prefix of the most specific entry of the list that covers the address, and whether any does. An entry that does
// not parse covers nothing. host is lower case; path is "/a/b" or "" for none.
func Match(entries []string, host, port, path string) (prefix string, ok bool) {
	for _, raw := range entries {
		e, valid := ParseEntry(raw)
		if !valid || !e.Covers(host, port, path) {
			continue
		}
		if !ok || len(e.Prefix) > len(prefix) {
			prefix, ok = e.Prefix, true
		}
	}
	return prefix, ok
}
