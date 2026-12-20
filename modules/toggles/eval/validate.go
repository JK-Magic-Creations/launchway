package eval

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Limits on what a definition may hold, so that a ruleset stays small enough to evaluate in a hurry and to download. Evaluation
// enforces the same limits on a ruleset that was never checked: past one it answers ReasonError.
const (
	MaxRules       = 100
	MaxClauses     = 20
	MaxValues      = 200
	MaxBuckets     = 20
	MaxStringBytes = 4096
	MaxJSONBytes   = 16 << 10
	MaxPrereqs     = 10
	MaxSegmentKeys = 5000
	// MaxKeyBytes is the longest toggle key, segment name, rule id, context key and attribute name.
	MaxKeyBytes = 64
	// MaxSegmentKeyBytes is the longest context key listed in a segment, and the longest context key.
	MaxSegmentKeyBytes = 256
	// MaxSaltBytes is the longest salt.
	MaxSaltBytes = 128
	// MaxDescriptionBytes is the longest description.
	MaxDescriptionBytes = 1024
	// MaxToggles is how many toggles a ruleset holds, and MaxSegments how many segments.
	MaxToggles  = 5000
	MaxSegments = 1000
	// MaxContextAttributes is how many attributes a context holds, and MaxContextList how many elements a list attribute holds.
	MaxContextAttributes = 100
	MaxContextList       = 1000
)

// The names of the bounds, as BoundError.Bound reports them.
const (
	BoundRules             = "rules"
	BoundClauses           = "clauses"
	BoundValues            = "values"
	BoundShares            = "shares"
	BoundPrerequisites     = "prerequisites"
	BoundStringBytes       = "string_bytes"
	BoundJSONBytes         = "json_bytes"
	BoundSegmentKeys       = "segment_keys"
	BoundSegmentKeyBytes   = "segment_key_bytes"
	BoundKeyBytes          = "key_bytes"
	BoundSaltBytes         = "salt_bytes"
	BoundDescriptionBytes  = "description_bytes"
	BoundToggles           = "toggles"
	BoundSegments          = "segments"
	BoundContextAttributes = "context_attributes"
	BoundContextList       = "context_list"
	BoundContextTextBytes  = "context_text_bytes"
	BoundContextKeyBytes   = "context_key_bytes"
	BoundContextNameBytes  = "context_name_bytes"
	BoundEnvironmentBytes  = "environment_bytes"
)

// BoundError is the error of an input that is past one of the limits above. Bound names the limit and Limit is its value, so a caller
// can answer with the limit and need not read the message.
type BoundError struct {
	Bound string
	Limit int
	msg   string
}

func (e *BoundError) Error() string { return e.msg }

func bound(name string, limit int, format string, args ...any) error {
	return &BoundError{Bound: name, Limit: limit, msg: fmt.Sprintf(format, args...)}
}

// The patterns are fixed and Go's regexp package is RE2: no backtracking, linear in the length, which the key bound caps.
var (
	keyPattern  = regexp.MustCompile(`^[a-z][a-z0-9]*([-_.][a-z0-9]+)*$`)
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
)

// CheckKey checks a toggle's key: lower-case letters, digits and - _ ., starting with a letter, at most 64 characters.
func CheckKey(k string) error {
	if len(k) > MaxKeyBytes || !keyPattern.MatchString(k) {
		return fmt.Errorf("a toggle's key is lower-case letters and digits, with - _ or . between them, starting with a letter, at most %d characters (%q is not)", MaxKeyBytes, clip(k))
	}
	return nil
}

// CheckSegmentName checks a segment's name: lower-case letters, digits and -.
func CheckSegmentName(n string) error {
	if len(n) > MaxKeyBytes || !namePattern.MatchString(n) {
		return fmt.Errorf("a segment's name is lower-case letters and digits with - between them, starting with a letter, at most %d characters (%q is not)", MaxKeyBytes, clip(n))
	}
	return nil
}

// clip shortens text for an error message.
func clip(s string) string {
	if len(s) > 80 {
		return s[:80] + "..."
	}
	return s
}

// CheckValue checks that v is a value of type t, in its decoded JSON form.
func CheckValue(t ValueType, v any) error {
	switch t {
	case Boolean:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("a boolean toggle serves true or false, not %s", describe(v))
		}
	case String:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("a string toggle serves text, not %s", describe(v))
		}
		if len(s) > MaxStringBytes {
			return bound(BoundStringBytes, MaxStringBytes, "a string value is at most %d bytes", MaxStringBytes)
		}
	case Number:
		if _, ok := number(v); !ok {
			return fmt.Errorf("a number toggle serves a number, not %s", describe(v))
		}
	case JSON:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("a json toggle serves JSON: %w", err)
		}
		if len(b) > MaxJSONBytes {
			return bound(BoundJSONBytes, MaxJSONBytes, "a json value is at most %d bytes", MaxJSONBytes)
		}
	default:
		return fmt.Errorf("type is boolean, string, number or json, not %q", clip(string(t)))
	}
	return nil
}

func describe(v any) string {
	if v == nil {
		return "nothing"
	}
	switch v.(type) {
	case string:
		return "text"
	case bool:
		return "a boolean"
	}
	if _, ok := number(v); ok {
		return "a number"
	}
	return "something else"
}

// CheckState checks a toggle's state in an environment against its type and assigns an id to every rule that has none (r1, r2, ...
// by position; an id that is written stays, so that a rule keeps its identity when others move).
func CheckState(t ValueType, s *State) error { return checkState(t, s, true) }

func checkState(t ValueType, s *State, assignIDs bool) error {
	if err := CheckValue(t, s.OffValue); err != nil {
		return fmt.Errorf("off_value: %w", err)
	}
	if err := checkServe(t, s.Fallthrough); err != nil {
		return fmt.Errorf("fallthrough: %w", err)
	}
	if len(s.Rules) > MaxRules {
		return bound(BoundRules, MaxRules, "at most %d rules", MaxRules)
	}
	if len(s.Prerequisites) > MaxPrereqs {
		return bound(BoundPrerequisites, MaxPrereqs, "at most %d prerequisites", MaxPrereqs)
	}
	for i, p := range s.Prerequisites {
		if err := CheckKey(p.Toggle); err != nil {
			return fmt.Errorf("prerequisite %d: %w", i+1, err)
		}
		if p.Value == nil {
			return fmt.Errorf("prerequisite %d (%s) needs the value it must serve", i+1, p.Toggle)
		}
	}
	return checkRules(t, s.Rules, assignIDs)
}

func checkRules(t ValueType, rules []Rule, assignIDs bool) error {
	seen := make(map[string]bool, len(rules))
	for _, r := range rules {
		if r.ID != "" {
			if seen[r.ID] {
				return fmt.Errorf("two rules have the id %q", clip(r.ID))
			}
			seen[r.ID] = true
		}
	}
	n := 0
	for i := range rules {
		r := &rules[i]
		id := r.ID
		if id == "" {
			for {
				n++
				if cand := "r" + strconv.Itoa(n); !seen[cand] {
					id, seen[cand] = cand, true
					break
				}
			}
			if assignIDs {
				r.ID = id
			}
		}
		if err := checkRule(t, r, id, i); err != nil {
			return err
		}
	}
	return nil
}

func checkRule(t ValueType, r *Rule, id string, i int) error {
	if len(id) > 40 || strings.ContainsAny(id, " \t\n") {
		return fmt.Errorf("rule %d: an id is at most 40 characters with no spaces", i+1)
	}
	if len(r.Description) > MaxDescriptionBytes {
		return bound(BoundDescriptionBytes, MaxDescriptionBytes, "rule %s: a description is at most %d bytes", id, MaxDescriptionBytes)
	}
	if err := checkClauses(r.Clauses); err != nil {
		return fmt.Errorf("rule %s: %w", id, err)
	}
	if err := checkServe(t, r.Serve); err != nil {
		return fmt.Errorf("rule %s: %w", id, err)
	}
	return nil
}

func checkServe(t ValueType, s Serve) error {
	if s.Rollout == nil {
		return CheckValue(t, s.Value)
	}
	if s.Value != nil {
		return fmt.Errorf("serve a value or a rollout, not both")
	}
	r := s.Rollout
	if len(r.Buckets) == 0 || len(r.Buckets) > MaxBuckets {
		return bound(BoundShares, MaxBuckets, "a rollout has 1 to %d shares", MaxBuckets)
	}
	total := 0
	for _, b := range r.Buckets {
		if b.Weight < 0 || b.Weight > BucketCount {
			return fmt.Errorf("a weight is 0 to %d (hundredths of a percent)", BucketCount)
		}
		total += b.Weight
		if err := CheckValue(t, b.Value); err != nil {
			return err
		}
	}
	if total != BucketCount {
		return fmt.Errorf("the weights of a rollout add up to %d (100%%), not %d", BucketCount, total)
	}
	if r.By != "" && !validAttr(r.By) {
		return fmt.Errorf("by is a context attribute name, not %q", clip(r.By))
	}
	return nil
}

// validAttr: no spaces, and no dot: flagd reads a dotted name as a path into nested values.
func validAttr(a string) bool {
	return a != "" && len(a) <= MaxKeyBytes && !strings.ContainsAny(a, " \t\n.")
}

func checkClauses(cs []Clause) error {
	if len(cs) > MaxClauses {
		return bound(BoundClauses, MaxClauses, "at most %d clauses", MaxClauses)
	}
	for i, c := range cs {
		if !slices.Contains(Operators(), c.Op) {
			return fmt.Errorf("clause %d: op is one of %s, not %q", i+1, strings.Join(Operators(), ", "), clip(c.Op))
		}
		if c.Op != OpInSegment && !validAttr(c.Attribute) {
			return fmt.Errorf("clause %d: say which attribute of the context it looks at (at most %d characters, no spaces or dots)", i+1, MaxKeyBytes)
		}
		if len(c.Values) > MaxValues {
			return bound(BoundValues, MaxValues, "clause %d: at most %d values", i+1, MaxValues)
		}
		if c.Op != OpExists && len(c.Values) == 0 {
			return fmt.Errorf("clause %d: %s needs at least one value", i+1, c.Op)
		}
		for _, v := range c.Values {
			if err := checkClauseValue(i+1, c.Op, v); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkClauseValue(n int, op string, v any) error {
	switch x := Normalize(v).(type) {
	case string:
		if len(x) > MaxStringBytes {
			return bound(BoundStringBytes, MaxStringBytes, "clause %d: a value is at most %d bytes", n, MaxStringBytes)
		}
		if strings.HasPrefix(op, "semver_") {
			if _, ok := parseSemver(x); !ok {
				return fmt.Errorf("clause %d: %q is not a version (major.minor.patch, at most %d bytes)", n, clip(x), MaxVersionBytes)
			}
		}
		if strings.HasPrefix(op, "number_") {
			return fmt.Errorf("clause %d: %s compares numbers, and %q is text", n, op, clip(x))
		}
	case float64, bool:
		if strings.HasPrefix(op, "semver_") || op == OpPrefix || op == OpSuffix || op == OpContains {
			return fmt.Errorf("clause %d: %s takes text", n, op)
		}
		if _, isBool := x.(bool); isBool && strings.HasPrefix(op, "number_") {
			return fmt.Errorf("clause %d: %s compares numbers", n, op)
		}
	default:
		return fmt.Errorf("clause %d: a value is text, a number or a boolean", n)
	}
	return nil
}

// CheckSegment checks a segment.
func CheckSegment(name string, s Segment) error {
	if err := CheckSegmentName(name); err != nil {
		return err
	}
	if len(s.Included)+len(s.Excluded) > MaxSegmentKeys {
		return bound(BoundSegmentKeys, MaxSegmentKeys, "a segment lists at most %d keys; use a rule on an attribute instead", MaxSegmentKeys)
	}
	for _, k := range s.Included {
		if err := checkSegmentKey(k); err != nil {
			return err
		}
	}
	for _, k := range s.Excluded {
		if err := checkSegmentKey(k); err != nil {
			return err
		}
	}
	if len(s.Description) > MaxDescriptionBytes {
		return bound(BoundDescriptionBytes, MaxDescriptionBytes, "a description is at most %d bytes", MaxDescriptionBytes)
	}
	if len(s.Rules) > MaxRules {
		return bound(BoundRules, MaxRules, "at most %d rules", MaxRules)
	}
	for i, r := range s.Rules {
		if len(r.Clauses) == 0 {
			return fmt.Errorf("rule %d of the segment has no clauses: it would match everyone", i+1)
		}
		for _, c := range r.Clauses {
			if c.Op == OpInSegment {
				return fmt.Errorf("rule %d: a segment does not name another segment", i+1)
			}
		}
		if err := checkClauses(r.Clauses); err != nil {
			return fmt.Errorf("rule %d: %w", i+1, err)
		}
	}
	return nil
}

func checkSegmentKey(k string) error {
	if k == "" || len(k) > MaxSegmentKeyBytes {
		return bound(BoundSegmentKeyBytes, MaxSegmentKeyBytes, "a key listed in a segment is 1 to %d bytes", MaxSegmentKeyBytes)
	}
	return nil
}

// CheckRuleset checks a whole ruleset, as a loader of one (a relay, an SDK, a module serving it) should before it evaluates: the
// schema, the number of toggles and segments, every toggle's key, type, salt and state, every segment, and that no prerequisite
// loops or names a toggle that is not there. It changes nothing.
func CheckRuleset(rs *Ruleset) error {
	if rs == nil {
		return fmt.Errorf("the ruleset is missing")
	}
	if rs.Schema != SchemaVersion {
		return fmt.Errorf("the ruleset's schema is %d, and this evaluator reads %d", rs.Schema, SchemaVersion)
	}
	if len(rs.Environment) > MaxKeyBytes {
		return bound(BoundEnvironmentBytes, MaxKeyBytes, "an environment's name is at most %d bytes", MaxKeyBytes)
	}
	if len(rs.Toggles) > MaxToggles {
		return bound(BoundToggles, MaxToggles, "a ruleset holds at most %d toggles", MaxToggles)
	}
	if len(rs.Segments) > MaxSegments {
		return bound(BoundSegments, MaxSegments, "a ruleset holds at most %d segments", MaxSegments)
	}
	for k, f := range rs.Toggles {
		if err := checkFlag(k, &f, rs); err != nil {
			return fmt.Errorf("toggle %s: %w", clip(k), err)
		}
	}
	for n, s := range rs.Segments {
		if err := CheckSegment(n, s); err != nil {
			return fmt.Errorf("segment %s: %w", clip(n), err)
		}
	}
	if loop := PrerequisiteLoop(rs.Toggles); loop != nil {
		return fmt.Errorf("prerequisites loop: %s", strings.Join(loop, " -> "))
	}
	return nil
}

// CheckFlag checks what a toggle is apart from its key: its kind, its state and, for a kill switch, that the value it serves when off
// (and so on any evaluation error) is its safe value, the one that stops the risky thing. A kill switch with no safe value, or one
// whose off value is another, is refused: a failure of the evaluator must never leave the risky thing on.
func CheckFlag(f *Flag) error {
	if f.Kind != "" && !f.Kind.Valid() {
		return fmt.Errorf("kind is release, kill, experiment, operational or permission, not %q", clip(string(f.Kind)))
	}
	if err := checkState(f.Type, &f.State, false); err != nil {
		return err
	}
	if f.Kind != KindKill {
		return nil
	}
	if f.SafeValue == nil {
		return fmt.Errorf("a kill switch names its safe value, the one that stops the risky thing")
	}
	if err := CheckValue(f.Type, f.SafeValue); err != nil {
		return fmt.Errorf("safe_value: %w", err)
	}
	if !same(f.OffValue, f.SafeValue) {
		return fmt.Errorf("a kill switch's off value is its safe value: it is what is served when it is off and when anything goes wrong")
	}
	return nil
}

func checkFlag(k string, f *Flag, rs *Ruleset) error {
	if err := CheckKey(k); err != nil {
		return err
	}
	if f.Key != k {
		return fmt.Errorf("the key inside (%q) is not the one it is filed under", clip(f.Key))
	}
	if len(f.Salt) > MaxSaltBytes {
		return bound(BoundSaltBytes, MaxSaltBytes, "a salt is at most %d bytes", MaxSaltBytes)
	}
	if err := CheckFlag(f); err != nil {
		return err
	}
	for _, p := range f.Prerequisites {
		if _, ok := rs.Toggles[p.Toggle]; !ok {
			return fmt.Errorf("prerequisite %s is not in the ruleset", p.Toggle)
		}
	}
	return nil
}

// CheckContext checks a context at the edge, where an application's attributes come in: how many attributes, how long a name, a
// key and a text value may be, and how long a list. Evaluation does not need it to be safe; it is how a service refuses a request
// that would cost more than it should, with an error that says what to shorten. The key may be a string, a number or a boolean.
func CheckContext(c Context) error {
	if len(c) > MaxContextAttributes {
		return bound(BoundContextAttributes, MaxContextAttributes, "a context holds at most %d attributes", MaxContextAttributes)
	}
	for _, name := range slices.Sorted(maps.Keys(c)) { // in key order, so the first error does not depend on the map
		if len(name) > MaxKeyBytes {
			return bound(BoundContextNameBytes, MaxKeyBytes, "an attribute's name is at most %d bytes", MaxKeyBytes)
		}
		if err := checkContextValue(name, c[name], true); err != nil {
			return err
		}
	}
	if s, ok := c["key"].(string); ok && len(s) > MaxSegmentKeyBytes {
		return bound(BoundContextKeyBytes, MaxSegmentKeyBytes, "the key is at most %d bytes", MaxSegmentKeyBytes)
	}
	return nil
}

func checkContextValue(name string, v any, list bool) error {
	switch x := v.(type) {
	case string:
		if len(x) > MaxStringBytes {
			return bound(BoundContextTextBytes, MaxStringBytes, "attribute %s: text is at most %d bytes", name, MaxStringBytes)
		}
	case []any:
		if !list || len(x) > MaxContextList {
			return bound(BoundContextList, MaxContextList, "attribute %s: a list of at most %d scalars", name, MaxContextList)
		}
		for _, el := range x {
			if err := checkContextValue(name, el, false); err != nil {
				return err
			}
		}
	case []string:
		if !list || len(x) > MaxContextList {
			return bound(BoundContextList, MaxContextList, "attribute %s: a list of at most %d scalars", name, MaxContextList)
		}
		for _, el := range x {
			if err := checkContextValue(name, el, false); err != nil {
				return err
			}
		}
	case nil, bool:
	default:
		if _, ok := number(v); !ok {
			return fmt.Errorf("attribute %s: a value is text, a number, a boolean or a list of those", name)
		}
	}
	return nil
}

// PrerequisiteLoop returns a loop of prerequisites among the toggles, as the keys in order, or nil.
func PrerequisiteLoop(flags map[string]Flag) []string {
	const (
		visiting = 1
		done     = 2
	)
	state := make(map[string]int, len(flags))
	var path []string
	var walk func(k string) []string
	walk = func(k string) []string {
		switch state[k] {
		case visiting:
			i := slices.Index(path, k)
			return append(slices.Clone(path[i:]), k)
		case done:
			return nil
		}
		state[k] = visiting
		path = append(path, k)
		for _, p := range flags[k].Prerequisites {
			if loop := walk(p.Toggle); loop != nil {
				return loop
			}
		}
		path = path[:len(path)-1]
		state[k] = done
		return nil
	}
	keys := make([]string, 0, len(flags))
	for k := range flags {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if loop := walk(k); loop != nil {
			return loop
		}
	}
	return nil
}

// Settled reports whether a state is on and hands the same value to everyone, and what that value is, as JSON text: no rules, no
// rollout, no prerequisites. A toggle that stays settled for long is stale.
func Settled(s State) (string, bool) {
	if !s.On {
		return "", false
	}
	if len(s.Rules) > 0 || s.Fallthrough.Rollout != nil || len(s.Prerequisites) > 0 {
		return "", false
	}
	b, err := json.Marshal(s.Fallthrough.Value)
	if err != nil {
		return "", false
	}
	return string(b), true
}
