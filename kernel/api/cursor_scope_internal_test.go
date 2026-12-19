package api

import (
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// Two different sets of values must never make the same scope text, or a cursor of one would be good for the other.
func TestDifferentPathAndQueryValuesNeverShareAScope(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	codec, err := NewCursorCodec(clk, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	pathA := pathOf(map[string]string{"path:a": "1&b=2", "path:b": "3"})
	pathB := pathOf(map[string]string{"path:a": "1", "path:b": "2&b=3"})
	queryA := filterOf(map[string]string{"a": "1&b=2", "b": "3"})
	queryB := filterOf(map[string]string{"a": "1", "b": "2&b=3"})
	for name, c := range map[string]struct{ one, other CursorScope }{
		"path":  {CursorScope{Operation: "x", Path: pathA}, CursorScope{Operation: "x", Path: pathB}},
		"query": {CursorScope{Operation: "x", Filter: queryA}, CursorScope{Operation: "x", Filter: queryB}},
	} {
		token, err := codec.Encode(c.one, []string{"p"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := codec.Decode(c.other, token); !errors.Is(err, ErrCursor) {
			t.Errorf("%s: a cursor of one value set was accepted for another: %v", name, err)
		}
	}
}
