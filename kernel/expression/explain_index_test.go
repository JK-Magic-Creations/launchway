package expression

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestIndexingAValueOfUnknownKindSaysWhatTheValueWas: reading x[k] where x came from a payload fails the same way in the
// library whatever is wrong, so the message is worked out from the two sides, and says which it was.
func TestIndexingAValueOfUnknownKindSaysWhatTheValueWas(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	for text, want := range map[string]string{
		"dyn(5)[0]":                "this value is a whole number, and only a list or a map can be read with [ ]",
		"dyn('abc')[0]":            "this value is text, and only a list or a map",
		"dyn(true)['a']":           "this value is true or false, and only a list or a map",
		"payload.items['name']":    "this value is a list, and a list is read by a position that is a whole number, not text",
		"payload.items[1.5]":       "a list is read by a position that is a whole number, not a decimal number",
		"build.labels[0]":          "this value is a map, and its keys are text, not a whole number",
		"payload.items[0]['zzz']":  `this value is a map, and the key "zzz" is not in it`,
		"payload.items[7]":         "this value is a list of 2 items, and it has no item at position 7",
		"payload.items[count]":     "this value is a list of 2 items, and it has no item at position 3",
		"build.labels[branch]":     `the key "release/1.2" is not in it`,
		"payload.items[0].name[0]": "this value is text, and only a list or a map",
	} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			t.Errorf("%s: %v", text, ps)
			continue
		}
		_, err := c.Eval(context.Background(), testValues())
		var ee *EvalError
		if !errors.As(err, &ee) || !strings.Contains(ee.Message, want) {
			t.Errorf("%s: err = %v, want a message with %q", text, err, want)
		}
	}
}
