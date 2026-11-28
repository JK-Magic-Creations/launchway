package appconfig

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Type is the type of a setting's value.
type Type string

// The types of a setting.
const (
	String   Type = "string"
	Number   Type = "number"
	Bool     Type = "bool"
	JSON     Type = "json"
	Duration Type = "duration"
	// Secret is a reference to a secret in a store (never the secret).
	Secret Type = "secret"
)

// Types lists every type.
var Types = []Type{String, Number, Bool, JSON, Duration, Secret}

// Valid reports whether t is a type.
func (t Type) Valid() bool {
	for _, x := range Types {
		if x == t {
			return true
		}
	}
	return false
}

// Mode says how a setting reaches the application.
type Mode string

// The modes of a setting.
const (
	// Static settings are delivered to the runtime.
	Static Mode = "static"
	// Live settings are also served as values over OpenFeature.
	Live Mode = "live"
)

// Valid reports whether m is a mode.
func (m Mode) Valid() bool { return m == Static || m == Live }

// Rules are what a value must satisfy, beyond its type. Every field is
// optional.
type Rules struct {
	Regex     string          `json:"regex,omitempty"`
	Min       *float64        `json:"min,omitempty"`
	Max       *float64        `json:"max,omitempty"`
	MinLength *int            `json:"min_length,omitempty"`
	MaxLength *int            `json:"max_length,omitempty"`
	Enum      []string        `json:"enum,omitempty"`
	MinTime   string          `json:"min_duration,omitempty"`
	MaxTime   string          `json:"max_duration,omitempty"`
	Schema    json.RawMessage `json:"schema,omitempty"`
}

// Def defines a setting of one application: its name, type, mode and rules.
type Def struct {
	Name        string `json:"name"`
	Type        Type   `json:"type"`
	Mode        Mode   `json:"mode"`
	Description string `json:"description,omitempty"`
	Rules       Rules  `json:"rules,omitempty"`
	// Safe is the declared safe value: what a retreat goes back to when there
	// is no earlier value. It is a value of the setting's type, or absent.
	Safe any `json:"safe,omitempty"`
}

const (
	maxNameLen  = 128
	maxValueLen = 64 << 10
)

var nameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,127}$`)

// ValidName reports whether a setting name is well formed: letters, digits,
// dot, dash and underscore, beginning with a letter.
func ValidName(n string) error {
	if !nameRE.MatchString(n) {
		return fmt.Errorf("a setting name starts with a letter and has at most %d letters, digits, dots, dashes and underscores", maxNameLen)
	}
	return nil
}

var refRE = regexp.MustCompile(`^[a-z][a-z0-9+.-]*://[^\s]+$`)

// Check says whether a definition is well formed, including its rules and its
// safe value.
func (d *Def) Check() error {
	if err := ValidName(d.Name); err != nil {
		return err
	}
	if !d.Type.Valid() {
		return fmt.Errorf("type is one of string, number, bool, json, duration, secret")
	}
	if d.Mode == "" {
		d.Mode = Static
	}
	if !d.Mode.Valid() {
		return fmt.Errorf("mode is static or live")
	}
	if d.Type == Secret && d.Mode == Live {
		return fmt.Errorf("a secret reference is never served live: the application reads the secret from its store")
	}
	if len(d.Description) > 500 {
		return fmt.Errorf("a description is at most 500 characters")
	}
	if d.Rules.Regex != "" {
		if len(d.Rules.Regex) > 500 {
			return fmt.Errorf("a pattern is at most 500 characters")
		}
		if _, err := regexp.Compile(d.Rules.Regex); err != nil {
			return fmt.Errorf("the pattern is not valid: %v", err)
		}
	}
	if d.Rules.Min != nil && d.Rules.Max != nil && *d.Rules.Min > *d.Rules.Max {
		return fmt.Errorf("min is greater than max")
	}
	for _, s := range []string{d.Rules.MinTime, d.Rules.MaxTime} {
		if s != "" {
			if _, err := time.ParseDuration(s); err != nil {
				return fmt.Errorf("%q is not a duration such as 30s or 5m", s)
			}
		}
	}
	if len(d.Rules.Schema) > 0 {
		if d.Type != JSON {
			return fmt.Errorf("a schema is for a json setting")
		}
		if _, err := compileSchema(d.Rules.Schema); err != nil {
			return fmt.Errorf("the schema is not valid: %v", err)
		}
	}
	if d.Safe != nil {
		if _, err := d.Value(d.Safe); err != nil {
			return fmt.Errorf("the safe value: %v", err)
		}
	}
	return nil
}

func compileSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("schema.json", doc); err != nil {
		return nil, err
	}
	return c.Compile("schema.json")
}

// Value checks v against the definition and returns it in its canonical form:
// a string, a float64, a bool, a decoded JSON value, a duration as its
// canonical text. v may be the typed value or its text (as an environment
// file or a form would give it).
func (d *Def) Value(v any) (any, error) {
	v = normalize(v)
	switch d.Type {
	case String, Secret:
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("a %s setting takes text", d.Type)
		}
		if len(s) > maxValueLen {
			return nil, fmt.Errorf("a value is at most %d bytes", maxValueLen)
		}
		if !utf8.ValidString(s) {
			return nil, fmt.Errorf("a value is text, not bytes")
		}
		if d.Type == Secret {
			if !refRE.MatchString(s) {
				return nil, fmt.Errorf("a secret setting holds a reference such as vault://team/app#key, never the secret itself")
			}
			return s, nil
		}
		if err := d.checkText(s); err != nil {
			return nil, err
		}
		return s, nil
	case Number:
		var f float64
		switch x := v.(type) {
		case float64:
			f = x
		case string:
			if _, err := fmt.Sscanf(strings.TrimSpace(x), "%g", &f); err != nil {
				return nil, fmt.Errorf("%q is not a number", x)
			}
		default:
			return nil, fmt.Errorf("a number setting takes a number")
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("a number is finite")
		}
		if d.Rules.Min != nil && f < *d.Rules.Min {
			return nil, fmt.Errorf("%g is below the minimum %g", f, *d.Rules.Min)
		}
		if d.Rules.Max != nil && f > *d.Rules.Max {
			return nil, fmt.Errorf("%g is above the maximum %g", f, *d.Rules.Max)
		}
		return f, nil
	case Bool:
		switch x := v.(type) {
		case bool:
			return x, nil
		case string:
			switch strings.ToLower(strings.TrimSpace(x)) {
			case "true", "yes", "on", "1":
				return true, nil
			case "false", "no", "off", "0":
				return false, nil
			}
		}
		return nil, fmt.Errorf("a bool setting is true or false")
	case Duration:
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("a duration setting takes text such as 30s or 5m")
		}
		t, err := time.ParseDuration(strings.TrimSpace(s))
		if err != nil {
			return nil, fmt.Errorf("%q is not a duration such as 30s or 5m", s)
		}
		if d.Rules.MinTime != "" {
			if m, _ := time.ParseDuration(d.Rules.MinTime); t < m {
				return nil, fmt.Errorf("%s is below the minimum %s", t, m)
			}
		}
		if d.Rules.MaxTime != "" {
			if m, _ := time.ParseDuration(d.Rules.MaxTime); t > m {
				return nil, fmt.Errorf("%s is above the maximum %s", t, m)
			}
		}
		return t.String(), nil
	case JSON:
		if s, ok := v.(string); ok && d.Type == JSON {
			var decoded any
			if err := json.Unmarshal([]byte(s), &decoded); err != nil {
				return nil, fmt.Errorf("the value is not valid JSON: %v", err)
			}
			v = decoded
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("the value is not valid JSON: %v", err)
		}
		if len(raw) > maxValueLen {
			return nil, fmt.Errorf("a value is at most %d bytes", maxValueLen)
		}
		if len(d.Rules.Schema) > 0 {
			sc, err := compileSchema(d.Rules.Schema)
			if err != nil {
				return nil, err
			}
			var inst any
			_ = json.Unmarshal(raw, &inst)
			if err := sc.Validate(inst); err != nil {
				return nil, fmt.Errorf("the value does not match the schema: %s", firstLine(err.Error()))
			}
		}
		var out any
		_ = json.Unmarshal(raw, &out)
		return out, nil
	}
	return nil, fmt.Errorf("unknown type %q", d.Type)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i > 0 {
		return s[:i]
	}
	return s
}

func (d *Def) checkText(s string) error {
	if d.Rules.MinLength != nil && utf8.RuneCountInString(s) < *d.Rules.MinLength {
		return fmt.Errorf("a value is at least %d characters", *d.Rules.MinLength)
	}
	if d.Rules.MaxLength != nil && utf8.RuneCountInString(s) > *d.Rules.MaxLength {
		return fmt.Errorf("a value is at most %d characters", *d.Rules.MaxLength)
	}
	if len(d.Rules.Enum) > 0 {
		ok := false
		for _, e := range d.Rules.Enum {
			ok = ok || e == s
		}
		if !ok {
			return fmt.Errorf("%q is not one of %s", s, strings.Join(d.Rules.Enum, ", "))
		}
	}
	if d.Rules.Regex != "" {
		re, err := regexp.Compile(d.Rules.Regex)
		if err == nil && !re.MatchString(s) {
			return fmt.Errorf("%q does not match the pattern %s", s, d.Rules.Regex)
		}
	}
	return nil
}

func normalize(v any) any {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case int32:
		return float64(n)
	case float32:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return v
}

// Text is a value as plain text, the way a file or an environment holds it.
func Text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.15g", x), ".0"), ".")
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Canonical is a value as stable JSON (object keys are written in order), for
// comparing and hashing.
func Canonical(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// Same reports whether two values are the same value.
func Same(a, b any) bool { return Canonical(normalize(a)) == Canonical(normalize(b)) }
