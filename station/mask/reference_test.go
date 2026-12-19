package mask

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"testing"
)

// This file checks the Writer on texts built with the standard library's encoders, which share nothing with the Writer's own decoding:
// each text is values written in the forms a program might use, among filler that no form of a value can match. Every inserted form
// must be covered (no part of its interior is left in the output), and the output must be the same however the text is cut.

// wrap puts nl after every width characters of s.
func wrap(s string, width int, nl string) string {
	var b strings.Builder
	for len(s) > width {
		b.WriteString(s[:width] + nl)
		s = s[width:]
	}
	b.WriteString(s)
	return b.String()
}

// form is a value as it was written into a text: the text, and the windows of three characters that lie wholly inside the part of it
// that only the value carries and that the output must therefore not contain.
type form struct {
	text    string
	windows []string
}

// windowsOf returns the windows of three characters of enc that have a letter or a digit in them and lie, from edge characters in from
// each end, within one line of width characters (a width of 0 is one line).
func windowsOf(enc string, edge, width int) []string {
	var out []string
	for i := edge; i+3 <= len(enc)-edge; i++ {
		w := enc[i : i+3]
		if width > 0 && i/width != (i+2)/width {
			continue
		}
		if strings.IndexFunc(w, func(r rune) bool { return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }) >= 0 {
			out = append(out, w)
		}
	}
	return out
}

// formOf writes v in a form the random generator picks, wrapped on lines if it asks.
func formOf(v string, r *rng) form {
	lead, tail := "xyz"[:r.IntN(3)], "uvw"[:r.IntN(3)]
	var enc string
	edge := 0
	kind := r.IntN(7)
	switch kind {
	case 0:
		return form{v, windowsOf(v, 0, 0)}
	case 1:
		enc, edge = base64.StdEncoding.EncodeToString([]byte(lead+v+tail)), 4
	case 2:
		enc, edge = base64.RawURLEncoding.EncodeToString([]byte(lead+v+tail)), 4
	case 3:
		enc = hex.EncodeToString([]byte(v))
	case 4:
		enc = strings.ToUpper(hex.EncodeToString([]byte(v)))
	case 5:
		enc = url.QueryEscape(v)
	default:
		enc = url.PathEscape(v)
	}
	// Only base64 and hex are wrapped by the programs that write them; nobody wraps percent escapes.
	if kind <= 4 && r.IntN(2) == 0 {
		width := minSegment + r.IntN(6)
		return form{wrap(enc, width, []string{"\n", "\r\n", "\r"}[r.IntN(3)]), windowsOf(enc, edge, width)}
	}
	return form{enc, windowsOf(enc, edge, 0)}
}

func TestEveryFormInsertedByTheStandardEncodersIsCoveredAtEverySplit(t *testing.T) {
	r := newRNG(77)
	const alphabet = "abXY09 /+%?"
	covered := 0
	for range 30 {
		var values []string
		for range 1 + r.IntN(2) {
			b := make([]byte, 8+r.IntN(5))
			for i := range b {
				b[i] = alphabet[r.IntN(len(alphabet))]
			}
			values = append(values, string(b))
		}
		var text strings.Builder
		var windows []string
		for text.Len() < 90 {
			// The filler has no letter or digit, so no window of a form is found in it.
			for range r.IntN(4) {
				text.WriteByte(".~ \n"[r.IntN(4)])
			}
			f := formOf(values[r.IntN(len(values))], r)
			text.WriteString(f.text)
			windows = append(windows, f.windows...)
			text.WriteString([]string{" ", "\n", ".", "="}[r.IntN(4)])
		}
		m := must(t, values...)
		want := through(t, m, text.String())
		for _, w := range windows {
			if strings.Contains(want, w) {
				t.Fatalf("values %q: %q of an inserted form is in the output\ntext %q\nout  %q", values, w, text.String(), want)
			}
		}
		if len(windows) > 0 {
			covered++
		}
		for i := 1; i < text.Len(); i++ {
			if got := through(t, m, text.String(), i); got != want {
				t.Fatalf("values %q text %q split at %d:\n got %q\nwant %q", values, text.String(), i, got, want)
			}
		}
		if got := byteByByte(t, m, text.String()); got != want {
			t.Fatalf("values %q text %q byte by byte:\n got %q\nwant %q", values, text.String(), got, want)
		}
	}
	if covered < 25 {
		t.Fatalf("only %d of 30 texts had a form with an interior to check: the test is not testing", covered)
	}
}

// TestAWriterThatFindsAMatchBeforeWhatItHasWrittenFailsLoudly: a find that began before bytes already written means the hold was wrong
// and part of a value is out; the Writer stops writing and says so, instead of hiding what is left and going on.
func TestAWriterThatFindsAMatchBeforeWhatItHasWrittenFailsLoudly(t *testing.T) {
	var out bytes.Buffer
	w := must(t, testSecret).Writer(&out)
	if _, err := w.Write([]byte("some ordinary text that is written at once\n")); err != nil {
		t.Fatal(err)
	}
	if w.base == 0 {
		t.Fatal("the test needs text that is already written")
	}
	w.cover(0, 4)
	written := out.Len()
	if _, err := w.Write([]byte("more text\n")); !errors.Is(err, ErrLateMatch) {
		t.Fatalf("Write after a late match gave %v", err)
	}
	if err := w.Flush(); !errors.Is(err, ErrLateMatch) || out.Len() != written {
		t.Fatalf("Flush gave %v and %d more bytes were written", err, out.Len()-written)
	}
}
