package faces_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// What a terminal or an agent is shown never holds a character that moves the cursor, ends a sequence, or turns a line around.
func TestCleanTextReplacesWhatMovesATerminalOrTurnsALineAround(t *testing.T) {
	bad := []rune{0x00, 0x07, 0x08, 0x0d, 0x1b, 0x7f, 0x80, 0x9b, 0x9f, 0x061c, 0x200e, 0x200f, 0x202a, 0x202e, 0x2066, 0x2069}
	for _, r := range bad {
		if !faces.UnsafeRune(r) {
			t.Errorf("%U is safe", r)
		}
		if got := faces.CleanText("a" + string(r) + "b"); got != "a b" {
			t.Errorf("%U left %q", r, got)
		}
	}
	for _, r := range []rune{'\n', '\t', 'a', ' ', 'é', '日', 0xa0, 0x200b} {
		if faces.UnsafeRune(r) {
			t.Errorf("%U is unsafe", r)
		}
	}
	if got := faces.CleanText("line one\n\tline two"); got != "line one\n\tline two" {
		t.Errorf("the line end and the tab were changed: %q", got)
	}
}

// A JSON answer keeps what it says: an unsafe character in a string becomes its escape, which reads as the same character, and
// text that is not JSON is cleaned as text.
func TestCleanJSONEscapesInsideStringsAndKeepsTheMeaning(t *testing.T) {
	got := string(faces.CleanJSON([]byte("{\n  \"a\": \"x\\u001by\u009bz\u202ew\",\r\n \"b\": 1\n}")))
	if got != "{\"a\":\"x\\u001by\\u009bz\\u202ew\",\"b\":1}" {
		t.Errorf("the answer is %s", got)
	}
	if got = string(faces.CleanJSON([]byte("not\x1bjson"))); got != "not json" {
		t.Errorf("text that is not JSON is %q", got)
	}
	if strings.ContainsRune(string(faces.CleanJSON([]byte("[\"\u200e\"]"))), '\u200e') {
		t.Error("a turning mark is left in a string")
	}
}
