package judging

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// none stands for a pin one side does not have.
const none = "(none)"

// pinChanges names what changed in one file the tools are made from, pin by pin where the file has pins: the
// *_VERSION variables of the Makefile, the packages of a lock, the requirements of go.mod, the lines of a .pins file.
// Any other file is named as changed.
func pinChanges(path string, before, after []byte) []string {
	switch {
	case path == "Makefile":
		return pairs(path, makeVersions(before), makeVersions(after))
	case strings.HasSuffix(path, "package-lock.json"):
		b, errB := lockVersions(before)
		a, errA := lockVersions(after)
		if errB != nil || errA != nil {
			return []string{path + ": changed (it cannot be read as a lock)"}
		}
		return pairs(path, b, a)
	case path == "go.mod":
		return pairs(path, requirements(before), requirements(after))
	case strings.HasSuffix(path, ".pins"):
		return lineChanges(path, before, after)
	}
	return []string{path + ": changed"}
}

// pairs names each key whose value differs between the two maps, in order of the keys.
func pairs(path string, before, after map[string]string) []string {
	keys := slices.Sorted(maps.Keys(before))
	for k := range after {
		if _, ok := before[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []string
	for _, k := range keys {
		b, a := valueOr(before, k), valueOr(after, k)
		if b != a {
			out = append(out, path+": "+k+" "+b+" -> "+a)
		}
	}
	return out
}

func valueOr(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return none
}

func makeVersions(text []byte) map[string]string {
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^([A-Z0-9_]+_VERSION)\s*[:?]?=\s*(\S*)`).FindAllSubmatch(text, -1) {
		out[string(m[1])] = string(m[2])
	}
	return out
}

func lockVersions(text []byte) (map[string]string, error) {
	var lock struct {
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(text, &lock); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for p, v := range lock.Packages {
		if name, ok := strings.CutPrefix(p, "node_modules/"); ok {
			out[name] = v.Version
		}
	}
	return out, nil
}

func requirements(text []byte) map[string]string {
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^(?:require\s+|\s+)([^\s()]+\.[^\s()]+)\s+(v\S+)`).FindAllSubmatch(text, -1) {
		out[string(m[1])] = string(m[2])
	}
	return out
}

func lineChanges(path string, before, after []byte) []string {
	b, a := strings.Split(string(before), "\n"), strings.Split(string(after), "\n")
	var out []string
	for _, l := range b {
		if l != "" && !slices.Contains(a, l) {
			out = append(out, path+": -"+l)
		}
	}
	for _, l := range a {
		if l != "" && !slices.Contains(b, l) {
			out = append(out, path+": +"+l)
		}
	}
	return out
}
