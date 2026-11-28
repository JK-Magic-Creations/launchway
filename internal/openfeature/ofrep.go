package openfeature

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"github.com/jk-magic-creations/launchway/internal/toggles"
)

// OFREP error codes, as the protocol names them.
const (
	ErrFlagNotFound       = "FLAG_NOT_FOUND"
	ErrParse              = "PARSE_ERROR"
	ErrTargetingKeyNeeded = "TARGETING_KEY_MISSING"
	ErrInvalidContext     = "INVALID_CONTEXT"
	ErrGeneral            = "GENERAL"
)

// OpenFeature evaluation reasons.
const (
	ReasonStatic         = "STATIC"
	ReasonDefault        = "DEFAULT"
	ReasonTargetingMatch = "TARGETING_MATCH"
	ReasonSplit          = "SPLIT"
	ReasonDisabled       = "DISABLED"
	ReasonError          = "ERROR"
)

// Evaluation is one flag's answer in the shape OFREP gives it: a success has a
// value and a reason, a failure has an error code. The protocol puts the key in
// both.
type Evaluation struct {
	Key          string         `json:"key"`
	Value        any            `json:"value,omitempty"`
	Reason       string         `json:"reason,omitempty"`
	Variant      string         `json:"variant,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	ErrorCode    string         `json:"errorCode,omitempty"`
	ErrorDetails string         `json:"errorDetails,omitempty"`
}

// Failed reports whether the evaluation is an error.
func (e Evaluation) Failed() bool { return e.ErrorCode != "" }

// Context turns an OFREP evaluation context into Launchway's: "targetingKey"
// is the key percentage rollouts bucket by; every other attribute is carried
// as it is. A context that is not an object, or whose targetingKey is not a
// string, is refused with the reason.
func Context(raw map[string]any) (toggles.Context, error) {
	out := toggles.Context{}
	for k, v := range raw {
		out[k] = toggles.Normalize(v)
	}
	if tk, ok := raw["targetingKey"]; ok {
		s, isStr := tk.(string)
		if !isStr {
			return nil, errTargetingKey
		}
		out["key"] = s
		delete(out, "targetingKey")
	}
	return out, nil
}

type contextError string

func (e contextError) Error() string { return string(e) }

const errTargetingKey = contextError("targetingKey is a string")

// Evaluate answers one flag. visible, when not nil, limits which flags the
// caller may see (a client key sees only those marked client-visible): a flag
// it may not see is answered as one that does not exist.
func Evaluate(rs *toggles.Ruleset, key string, ctx toggles.Context, visible func(toggles.Flag) bool) Evaluation {
	f, ok := rs.Toggles[key]
	if !ok || (visible != nil && !visible(f)) {
		return Evaluation{Key: key, ErrorCode: ErrFlagNotFound, ErrorDetails: "there is no flag " + key + " here"}
	}
	r := toggles.Evaluate(rs, key, ctx)
	out := Evaluation{Key: key, Value: r.Value, Variant: variantText(r.Value), Metadata: map[string]any{"kind": string(f.Kind)}}
	if f.Kind == "" {
		out.Metadata = nil
	}
	switch r.Reason {
	case toggles.ReasonOff, toggles.ReasonPrerequisite:
		out.Reason = ReasonDisabled
	case toggles.ReasonRule:
		out.Reason = ReasonTargetingMatch
		if rolloutServed(f, r) {
			out.Reason = ReasonSplit
		}
	case toggles.ReasonFallthrough:
		out.Reason = ReasonStatic
		if len(f.Rules) > 0 || len(f.Prerequisites) > 0 {
			out.Reason = ReasonDefault
		}
		if f.Fallthrough.Rollout != nil {
			out.Reason = ReasonSplit
		}
	case toggles.ReasonNoBucketKey:
		return Evaluation{Key: key, ErrorCode: ErrTargetingKeyNeeded, ErrorDetails: "this flag splits by " + bucketAttr(f) + ": the context needs it (targetingKey)"}
	default:
		return Evaluation{Key: key, ErrorCode: ErrGeneral, ErrorDetails: "the flag could not be evaluated"}
	}
	return out
}

func bucketAttr(f toggles.Flag) string {
	by := "targetingKey"
	for _, r := range f.Rules {
		if r.Serve.Rollout != nil && r.Serve.Rollout.By != "" && r.Serve.Rollout.By != "key" {
			by = r.Serve.Rollout.By
		}
	}
	if f.Fallthrough.Rollout != nil && f.Fallthrough.Rollout.By != "" && f.Fallthrough.Rollout.By != "key" {
		by = f.Fallthrough.Rollout.By
	}
	return by
}

func rolloutServed(f toggles.Flag, r toggles.Result) bool {
	for _, rule := range f.Rules {
		if rule.ID == r.RuleID && rule.ID != "" {
			return rule.Serve.Rollout != nil
		}
	}
	return false
}

// variantText names the value for clients that show a variant: booleans and
// strings; a number or an object has no variant name.
func variantText(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		if len(x) <= 64 {
			return x
		}
	}
	return ""
}

// BulkResponse is the answer to evaluating every flag: the flags in key order.
type BulkResponse struct {
	Flags []Evaluation `json:"flags"`
}

// EvaluateAll answers every flag the caller may see, in key order, and the
// ETag of the answer (so that a client can ask again and be told nothing
// changed).
func EvaluateAll(rs *toggles.Ruleset, ctx toggles.Context, visible func(toggles.Flag) bool) (BulkResponse, string) {
	keys := make([]string, 0, len(rs.Toggles))
	for k, f := range rs.Toggles {
		if visible == nil || visible(f) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := BulkResponse{Flags: make([]Evaluation, 0, len(keys))}
	for _, k := range keys {
		out.Flags = append(out.Flags, Evaluate(rs, k, ctx, visible))
	}
	b, _ := json.Marshal(out)
	sum := sha256.Sum256(b)
	return out, `"` + hex.EncodeToString(sum[:8]) + `"`
}

// Configuration is what a provider asks first: what this server supports.
type Configuration struct {
	Name         string `json:"name"`
	Capabilities struct {
		CacheInvalidation struct {
			Polling struct {
				Enabled         bool `json:"enabled"`
				MinPollingIntMs int  `json:"minPollingIntervalMs"`
			} `json:"polling"`
		} `json:"cacheInvalidation"`
		FlagEvaluation struct {
			SupportedTypes []string `json:"supportedTypes"`
		} `json:"flagEvaluation"`
	} `json:"capabilities"`
}

// ServerConfiguration describes Launchway as an OFREP server.
func ServerConfiguration() Configuration {
	var c Configuration
	c.Name = "launchway"
	c.Capabilities.CacheInvalidation.Polling.Enabled = true
	c.Capabilities.CacheInvalidation.Polling.MinPollingIntMs = 5000
	c.Capabilities.FlagEvaluation.SupportedTypes = []string{"boolean", "string", "integer", "float", "object"}
	return c
}
