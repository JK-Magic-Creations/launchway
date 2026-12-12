package expression

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// Value is what an expression gave. Its native form is one of: nil, bool, int64, uint64, float64, string,
// []byte, time.Time, time.Duration, []any and map[string]any.
type Value struct{ v any }

// Native returns the value as plain Go data.
func (v Value) Native() any { return v.v }

// Bool returns the value when it is true or false.
func (v Value) Bool() (bool, bool) { b, ok := v.v.(bool); return b, ok }

// Text returns the value when it is text.
func (v Value) Text() (string, bool) { s, ok := v.v.(string); return s, ok }

// Strings returns the value when it is a list of text.
func (v Value) Strings() ([]string, bool) {
	list, ok := v.v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		text, isText := item.(string)
		if !isText {
			return nil, false
		}
		out = append(out, text)
	}
	return out, true
}

// Map returns the value when it is a map.
func (v Value) Map() (map[string]any, bool) { m, ok := v.v.(map[string]any); return m, ok }

// Float returns the value as a float when it is a number.
func (v Value) Float() (float64, bool) {
	switch n := v.v.(type) {
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// Int returns the value when it is a whole number that fits an int64.
func (v Value) Int() (int64, bool) {
	switch n := v.v.(type) {
	case int64:
		return n, true
	case uint64:
		if n <= math.MaxInt64 {
			return int64(n), true
		}
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
			return int64(n), true
		}
	}
	return 0, false
}

// JSON encodes the value as JSON. Keys are in sorted order, so the same value always gives the same bytes.
// Bytes are base64, times are RFC 3339 in UTC and durations are text such as "1h30m0s".
func (v Value) JSON() ([]byte, error) { return encodeJSON(v.v) }

// String is the value as a person reads it: text as it is, everything else as JSON.
func (v Value) String() string {
	if s, ok := v.v.(string); ok {
		return s
	}
	b, err := v.JSON()
	if err != nil {
		return fmt.Sprintf("%v", v.v)
	}
	return string(b)
}

// encodeJSON writes natives as JSON with sorted keys and without HTML escaping.
func encodeJSON(native any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(jsonReady(native)); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func jsonReady(v any) any {
	switch x := v.(type) {
	case []byte:
		return base64.StdEncoding.EncodeToString(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case time.Duration:
		return x.String()
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = jsonReady(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = jsonReady(item)
		}
		return out
	}
	return v
}
