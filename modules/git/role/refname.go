package role

import "strings"

// maxRefNameBytes is the longest ref name the server accepts. Git itself has no short limit, but a name is a path on disk and a line
// in every list of refs, and no legitimate ref comes near this.
const maxRefNameBytes = 1024

// validRefName says whether name is a ref name by the rules of git check-ref-format, with at least two components (refs/heads/x,
// not HEAD). It exists so the server and Git read the same name from a push: a name the server judges and a name Git updates must
// be one name, and any byte that Git treats as an end or an escape is refused here.
func validRefName(name string) bool {
	if name == "" || name == "@" || len(name) > maxRefNameBytes {
		return false
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, bad := range []string{"//", "..", "@{"} {
		if strings.Contains(name, bad) {
			return false
		}
	}
	for i := 0; i < len(name); i++ {
		if c := name[i]; c < 0x20 || c == 0x7f || strings.IndexByte(" ~^:?*[\\", c) >= 0 {
			return false
		}
	}
	return validRefComponents(strings.Split(name, "/"))
}

// validRefComponents checks the parts of a ref name between its slashes: there are at least two, none begins with a dot and none ends
// in .lock.
func validRefComponents(components []string) bool {
	if len(components) < 2 {
		return false
	}
	for _, c := range components {
		if strings.HasPrefix(c, ".") || strings.HasSuffix(c, ".lock") {
			return false
		}
	}
	return true
}

// validObjectID says whether id is an object id in lower-case hex of the length the format uses.
func validObjectID(id string, f objectFormat) bool {
	if len(id) != f.hexLen() {
		return false
	}
	for i := 0; i < len(id); i++ {
		if c := id[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
