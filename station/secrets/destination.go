package secrets

import (
	"net"
	"strings"
)

// DefaultPort is the port of a list entry that names none: the port of https.
const DefaultPort = "443"

// ParseHostPort reads a list entry, "host" or "host:port", with defaultPort for a host alone. The host is lower-cased. An entry with
// a space, a control character, a slash or an at sign is refused.
func ParseHostPort(entry, defaultPort string) (host, port string, ok bool) {
	entry = strings.ToLower(strings.TrimSpace(entry))
	host, port, err := net.SplitHostPort(entry)
	if err != nil {
		host, port = strings.Trim(entry, "[]"), defaultPort
	}
	if host == "" || port == "" || strings.ContainsAny(entry, " \t\r\n\x00/@") {
		return "", "", false
	}
	return host, port, true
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
