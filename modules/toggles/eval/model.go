package eval

import "encoding/json"

// ValueType is the type of the values a toggle serves.
type ValueType string

// The types of toggle.
const (
	Boolean ValueType = "boolean"
	String  ValueType = "string"
	Number  ValueType = "number"
	JSON    ValueType = "json"
)

// Valid reports whether t is a type of toggle.
func (t ValueType) Valid() bool { return t == Boolean || t == String || t == Number || t == JSON }

// Kind says what a toggle is for. A kill switch is a toggle that turns a capability off in an emergency: it has a safe value, and
// turning it to that value is never held for an approval.
type Kind string

// The five kinds of toggle.
const (
	KindRelease    Kind = "release"
	KindKill       Kind = "kill"
	KindExperiment Kind = "experiment"
	KindOperations Kind = "operational"
	KindPermission Kind = "permission"
)

// Valid reports whether k is a kind.
func (k Kind) Valid() bool {
	switch k {
	case KindRelease, KindKill, KindExperiment, KindOperations, KindPermission:
		return true
	}
	return false
}

// Context is what an application says about who or what is asking: "key" is the identifier that percentage rollouts bucket by (a
// user, an account, a device; anything stable), and the other attributes are what rules look at. A value is a string, a number, a
// boolean, or a list of those; any other type matches nothing.
type Context map[string]any

// Clause is one condition of a rule: the attribute's value tested with an operator against Values. A clause on an attribute the
// context does not have is false, whatever the operator, and Negate turns it into true. A clause on an attribute of a type that
// cannot be compared is false even when negated: an unknown type never matches.
type Clause struct {
	Attribute string `json:"attribute,omitempty"`
	Op        string `json:"op"`
	Values    []any  `json:"values,omitempty"`
	Negate    bool   `json:"negate,omitempty"`
}

// The operators of a clause.
const (
	OpEquals    = "equals"     // the attribute equals the first value
	OpIn        = "in"         // the attribute equals any value
	OpPrefix    = "prefix"     // a string attribute starts with any value
	OpSuffix    = "suffix"     // ends with any value
	OpContains  = "contains"   // contains any value
	OpExists    = "exists"     // the context has the attribute
	OpInSegment = "in_segment" // the context is in any of the named segments (Attribute is not used)
	OpSemverEq  = "semver_eq"  // a version attribute equals the first value, by semantic versioning
	OpSemverLt  = "semver_lt"  // less than
	OpSemverLte = "semver_lte" // less than or equal
	OpSemverGt  = "semver_gt"  // greater than
	OpSemverGte = "semver_gte" // greater than or equal
	OpNumberEq  = "number_eq"  // a numeric attribute equals the first value
	OpNumberLt  = "number_lt"  // less than
	OpNumberLte = "number_lte" // less than or equal
	OpNumberGt  = "number_gt"  // greater than
	OpNumberGte = "number_gte" // greater than or equal
)

// Operators lists every operator. There is no regular-expression operator: a rule that needs one is written with prefix, suffix,
// contains or a segment, so that no definition can cost more than its size.
func Operators() []string {
	return []string{OpEquals, OpIn, OpPrefix, OpSuffix, OpContains, OpExists, OpInSegment,
		OpSemverEq, OpSemverLt, OpSemverLte, OpSemverGt, OpSemverGte, OpNumberEq, OpNumberLt, OpNumberLte, OpNumberGt, OpNumberGte}
}

// Share is one share of a rollout: a value and its weight, in hundredths of a percent (2500 is 25%). The weights of a rollout add
// up to 10000.
type Share struct {
	Value  any `json:"value"`
	Weight int `json:"weight"`
}

// Rollout serves values by percentage. By names the context attribute the percentage is taken over ("key" when not written).
type Rollout struct {
	By      string  `json:"by,omitempty"`
	Buckets []Share `json:"buckets"`
}

// Serve is what a rule or the fallthrough hands out: one value, or a rollout.
type Serve struct {
	Value   any      `json:"value,omitempty"`
	Rollout *Rollout `json:"rollout,omitempty"`
}

// Rule serves when every clause matches.
type Rule struct {
	ID          string   `json:"id,omitempty"`
	Description string   `json:"description,omitempty"`
	Clauses     []Clause `json:"clauses,omitempty"`
	Serve       Serve    `json:"serve"`
}

// Prerequisite makes a toggle depend on another: unless Toggle serves Value in the same environment and context, the toggle serves
// its off value.
type Prerequisite struct {
	Toggle string `json:"toggle"`
	Value  any    `json:"value"`
}

// State is a toggle's behavior in one environment.
type State struct {
	On            bool           `json:"on"`
	OffValue      any            `json:"off_value"`
	Prerequisites []Prerequisite `json:"prerequisites,omitempty"`
	Rules         []Rule         `json:"rules,omitempty"`
	Fallthrough   Serve          `json:"fallthrough"`
}

// Flag is a toggle as an application sees it in one environment: the definition's type and salt, with the environment's state. It is
// the unit of a Ruleset.
type Flag struct {
	Key           string    `json:"key"`
	Type          ValueType `json:"type"`
	Kind          Kind      `json:"kind,omitempty"`
	ClientVisible bool      `json:"client_visible,omitempty"`
	Salt          string    `json:"salt"`
	// SafeValue is the value of a kill switch that stops the risky thing. A kill switch's off value is its safe value, and so is the
	// answer to every evaluation error: see CheckFlag.
	SafeValue any `json:"safe_value,omitempty"`
	State
}

// SegmentRule is a group of clauses that all must match.
type SegmentRule struct {
	Clauses []Clause `json:"clauses"`
}

// Segment is a named, reusable set of rules. A context is in it when its key is not excluded and is included, or when any rule
// matches. An included or excluded key is a person's identifier and can be personal data: prefer rules.
type Segment struct {
	Description string        `json:"description,omitempty"`
	Included    []string      `json:"included,omitempty"`
	Excluded    []string      `json:"excluded,omitempty"`
	Rules       []SegmentRule `json:"rules,omitempty"`
}

// SchemaVersion is the version of the ruleset format.
const SchemaVersion = 1

// Ruleset is everything an application needs to evaluate the toggles of one environment on its own.
type Ruleset struct {
	Schema      int                `json:"schema"`
	Environment string             `json:"environment"`
	Toggles     map[string]Flag    `json:"toggles"`
	Segments    map[string]Segment `json:"segments,omitempty"`
}

// Result is the outcome of an evaluation.
type Result struct {
	Value  any    `json:"value"`
	Reason string `json:"reason"`
	RuleID string `json:"rule_id,omitempty"`
}

// The reasons of a Result.
const (
	ReasonNotFound     = "not_found"           // no such toggle: the caller's default applies
	ReasonOff          = "off"                 // the toggle is off in this environment
	ReasonPrerequisite = "prerequisite_failed" // a prerequisite did not serve its value
	ReasonRule         = "rule_match"
	ReasonFallthrough  = "fallthrough"
	ReasonNoBucketKey  = "missing_bucket_key" // a rollout could not bucket: the context lacks the attribute
	ReasonError        = "error"              // the ruleset is malformed or past a bound (a loop of prerequisites, too many rules)
)

// Normalize makes a decoded value comparable: numbers of every Go type become float64, so that a context built in Go and one
// decoded from JSON agree. Other values are returned as they are.
func Normalize(v any) any {
	if f, ok := number(v); ok {
		return f
	}
	return v
}

// number returns the numeric value of v when it is a number of any Go type, without allocating.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return f, true
	}
	return 0, false
}
