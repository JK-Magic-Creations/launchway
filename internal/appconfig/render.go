package appconfig

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Values is the resolved, static settings of one placement, name to value.
type Values map[string]any

// Names returns the names in order.
func (v Values) Names() []string {
	out := make([]string, 0, len(v))
	for k := range v {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Texts returns every value as the text a file holds.
func (v Values) Texts() map[string]string {
	out := make(map[string]string, len(v))
	for k, x := range v {
		out[k] = Text(x)
	}
	return out
}

// Hash is a short fingerprint of the texts: what a drift check compares.
func Hash(texts map[string]string) string {
	names := make([]string, 0, len(texts))
	for k := range texts {
		names = append(names, k)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, k := range names {
		fmt.Fprintf(h, "%d:%s=%d:%s\n", len(k), k, len(texts[k]), texts[k])
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Formats a runtime can be given settings in.
const (
	FormatEnv        = "env"
	FormatProperties = "properties"
	FormatJSON       = "json"
	FormatYAML       = "yaml"
)

// Formats lists them.
var Formats = []string{FormatEnv, FormatProperties, FormatJSON, FormatYAML}

var envName = regexp.MustCompile(`[^A-Za-z0-9]+`)

// EnvName is a setting's name as an environment variable: upper case, with
// anything that is not a letter or digit written as an underscore.
func EnvName(n string) string { return strings.ToUpper(envName.ReplaceAllString(n, "_")) }

// Render writes the values in a format. Every output is sorted by name, so the
// same values are always the same bytes.
func Render(v Values, format string) ([]byte, error) {
	var b bytes.Buffer
	t := v.Texts()
	switch format {
	case FormatEnv:
		for _, k := range v.Names() {
			fmt.Fprintf(&b, "%s=%s\n", EnvName(k), quoteEnv(t[k]))
		}
	case FormatProperties:
		for _, k := range v.Names() {
			fmt.Fprintf(&b, "%s=%s\n", k, strings.ReplaceAll(strings.ReplaceAll(t[k], `\`, `\\`), "\n", `\n`))
		}
	case FormatJSON:
		out, err := json.MarshalIndent(map[string]any(v), "", "  ")
		if err != nil {
			return nil, err
		}
		b.Write(out)
		b.WriteByte('\n')
	case FormatYAML:
		out, err := yaml.Marshal(map[string]any(v))
		if err != nil {
			return nil, err
		}
		b.Write(out)
	default:
		return nil, fmt.Errorf("format is one of %s", strings.Join(Formats, ", "))
	}
	return b.Bytes(), nil
}

func quoteEnv(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n\"'#$`\\") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "$", `\$`, "`", "\\`")
	return `"` + r.Replace(s) + `"`
}

// ---- reading what a team already has ----

// Entry is one name and text found in a file or a ConfigMap.
type Entry struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ParseEnvFile reads KEY=value lines: comments, blank lines, an optional
// "export", single or double quotes and the usual escapes in double quotes.
func ParseEnvFile(text string) ([]Entry, error) {
	var out []Entry
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("line %d is not NAME=value", i+1)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"':
			v = strings.NewReplacer(`\n`, "\n", `\"`, `"`, `\\`, `\`, `\$`, "$", "\\`", "`").Replace(v[1 : len(v)-1])
		case len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'':
			v = v[1 : len(v)-1]
		default:
			if j := strings.Index(v, " #"); j >= 0 {
				v = strings.TrimSpace(v[:j])
			}
		}
		out = append(out, Entry{Name: k, Value: v})
	}
	return out, nil
}

// ParseConfigMap reads the data of a Kubernetes ConfigMap (YAML or JSON): its
// "data" entries. A document that is not a ConfigMap is refused, and so is a
// Secret, whose values this package never reads.
func ParseConfigMap(text string) ([]Entry, error) {
	var doc struct {
		Kind string            `yaml:"kind"`
		Data map[string]string `yaml:"data"`
	}
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("not a ConfigMap: %v", err)
	}
	switch doc.Kind {
	case "ConfigMap":
	case "Secret":
		return nil, fmt.Errorf("that is a Secret: Launchway holds references to secrets, never their values")
	default:
		return nil, fmt.Errorf("the document is of kind %q, not a ConfigMap", doc.Kind)
	}
	names := make([]string, 0, len(doc.Data))
	for k := range doc.Data {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([]Entry, 0, len(names))
	for _, k := range names {
		out = append(out, Entry{Name: k, Value: doc.Data[k]})
	}
	return out, nil
}

var secretish = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[_.-]?key|private[_.-]?key|credential|signing[_.-]?key)`)

// LooksSecret says whether a name suggests the value is a secret. Such an
// entry is not imported as a value: it is listed so that a reference can be
// made in its place.
func LooksSecret(name string) bool { return secretish.MatchString(name) }

// Proposed is what an import would make of one entry.
type Proposed struct {
	Entry
	// Setting is the name the setting would have.
	Setting string `json:"setting"`
	Type    Type   `json:"type"`
	Skip    string `json:"skip,omitempty"`
}

// PlanImport turns entries into proposed settings: the type is inferred from
// the text (bool, number, duration, JSON, else string), a name that looks like
// a secret is skipped, and so is one that cannot be a setting name.
func PlanImport(entries []Entry) []Proposed {
	out := make([]Proposed, 0, len(entries))
	for _, e := range entries {
		p := Proposed{Entry: e, Setting: e.Name, Type: infer(e.Value)}
		switch {
		case ValidName(e.Name) != nil:
			p.Skip = "the name is not a valid setting name"
		case LooksSecret(e.Name):
			p.Skip = "the name looks like a secret: make a secret reference for it instead of importing the value"
			p.Entry.Value = ""
		case len(e.Value) > maxValueLen:
			p.Skip = "the value is too long"
		}
		out = append(out, p)
	}
	return out
}

func infer(v string) Type {
	s := strings.TrimSpace(v)
	switch strings.ToLower(s) {
	case "true", "false":
		return Bool
	}
	var f float64
	if n, err := fmt.Sscanf(s, "%g", &f); n == 1 && err == nil && fmt.Sprintf("%v", f) != "" && regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`).MatchString(s) {
		return Number
	}
	if regexp.MustCompile(`^[0-9]+(\.[0-9]+)?(ns|us|ms|s|m|h)$`).MatchString(s) {
		return Duration
	}
	if (strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")) && json.Valid([]byte(s)) {
		return JSON
	}
	return String
}

// ---- difference ----

// Change is one difference between two sets of values.
type Change struct {
	Name string `json:"name"`
	// Kind is added, removed or changed, from the first set to the second.
	Kind string `json:"kind"`
	From any    `json:"from,omitempty"`
	To   any    `json:"to,omitempty"`
}

// Diff lists what differs from a to b, sorted by name. A setting of a type
// secret shows only its reference.
func Diff(a, b Values) []Change {
	seen := map[string]bool{}
	var out []Change
	for _, k := range a.Names() {
		seen[k] = true
		if bv, ok := b[k]; !ok {
			out = append(out, Change{Name: k, Kind: "removed", From: a[k]})
		} else if !Same(a[k], bv) {
			out = append(out, Change{Name: k, Kind: "changed", From: a[k], To: bv})
		}
	}
	for _, k := range b.Names() {
		if !seen[k] {
			out = append(out, Change{Name: k, Kind: "added", To: b[k]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ---- drift ----

// Drift is one way what runs differs from what Launchway holds.
type Drift struct {
	Name string `json:"name"`
	// Kind is changed (the live text differs), missing (Launchway holds it, the
	// runtime does not) or extra (the runtime has it, Launchway does not).
	Kind     string `json:"kind"`
	Held     string `json:"held,omitempty"`
	Observed string `json:"observed,omitempty"`
}

// FindDrift compares the texts Launchway holds for a placement with the texts
// found where they were delivered.
func FindDrift(held, observed map[string]string) []Drift {
	var out []Drift
	for k, h := range held {
		o, ok := observed[k]
		switch {
		case !ok:
			out = append(out, Drift{Name: k, Kind: "missing", Held: h})
		case o != h:
			out = append(out, Drift{Name: k, Kind: "changed", Held: h, Observed: o})
		}
	}
	for k, o := range observed {
		if _, ok := held[k]; !ok {
			out = append(out, Drift{Name: k, Kind: "extra", Observed: o})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
