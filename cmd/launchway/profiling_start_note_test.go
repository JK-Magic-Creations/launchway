package main

import (
	"strings"
	"testing"
	"unicode"

	"github.com/jk-magic-creations/launchway/internal/verify"
)

// TestProfilingStartNotesReadAsInfo guards the INFO start-up lines of the profiling start code: the deployment
// check counts any line with an error word (internal/verify ErrorWords, whole word, ignoring case) as an error
// line, so a healthy start must not carry one. A note that refuses or fails for a normal reason is reworded, not
// logged at a level the check reads as a failure.
func TestProfilingStartNotesReadAsInfo(t *testing.T) {
	notes := []string{profilingNoTokenNote}
	words := map[string]bool{}
	for _, w := range verify.ErrorWords() {
		words[w] = true
	}
	if len(words) == 0 {
		t.Fatal("verify.ErrorWords returned no words")
	}
	for _, note := range notes {
		if verify.IsErrorText(note) {
			t.Errorf("start-up note %q reads as an error to the deployment check", note)
		}
		for _, w := range strings.FieldsFunc(note, func(r rune) bool { return !unicode.IsLetter(r) }) {
			if words[strings.ToLower(w)] {
				t.Errorf("start-up note %q contains the error word %q", note, w)
			}
		}
	}
}
