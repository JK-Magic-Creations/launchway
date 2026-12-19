package mask

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// This file checks the Writer against a reference that does no streaming: it reads the whole text in each of the ways a view reads it,
// decodes it, looks for the patterns in the decoded bytes with a plain search, maps each find back to the text, and joins the finds that
// overlap. The Writer, which does the same a byte at a time and holds back only what it must, has to give the same text however the
// text is cut.

// refByte is a byte read from a text, and the range of the text it was read from.
type refByte struct {
	b    byte
	s, e int
}

// refRuns splits text into the runs of characters a base64 or hex view reads as one, with the rule for line breaks the package states.
func refRuns(text string, in func(byte) bool) [][]int {
	var runs [][]int
	var cur []int
	seg, brk := 0, 0
	flush := func() {
		if cur != nil {
			runs = append(runs, cur)
		}
		cur, seg, brk = nil, 0, 0
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '\r' || c == '\n':
			if cur == nil {
				continue
			}
			if brk == 0 {
				if seg < minSegment {
					flush()
					continue
				}
				seg = 0
			}
			brk++
			if brk > 2 {
				flush()
			}
		case in(c):
			cur = append(cur, i)
			seg++
			brk = 0
		default:
			flush()
		}
	}
	flush()
	return runs
}

func isSextet(c byte) bool { _, ok := sextet(c); return ok }
func isNibble(c byte) bool { _, ok := nibble(c); return ok }

// refViews returns, for each way of reading text, the runs of bytes it reads: bytes of different runs are never joined.
func refViews(text string) [][][]refByte {
	plain := make([]refByte, len(text))
	for i := range text {
		plain[i] = refByte{text[i], i, i + 1}
	}
	views := [][][]refByte{{plain}}
	for phase := range 4 {
		views = append(views, refBase64(text, phase))
	}
	for phase := range 2 {
		views = append(views, refHex(text, phase))
	}
	for plus := range 2 {
		views = append(views, [][]refByte{refPercent(text, plus == 1)})
	}
	return views
}

// refBase64 reads each run of text as base64 from the character phase on.
func refBase64(text string, phase int) [][]refByte {
	var v [][]refByte
	for _, run := range refRuns(text, isSextet) {
		var out []refByte
		for k := phase + 1; k < len(run); k++ {
			prev, here := run[k-1], run[k]
			a, _ := sextet(text[prev])
			b, _ := sextet(text[here])
			var by byte
			switch (k - phase) % 4 {
			case 1:
				by = a<<2 | b>>4
			case 2:
				by = (a&0x0f)<<4 | b>>2
			case 3:
				by = (a&0x03)<<6 | b
			default:
				continue
			}
			out = append(out, refByte{by, prev, here + 1})
		}
		v = append(v, out)
	}
	return v
}

// refHex reads each run of text as hex pairs from the character phase on.
func refHex(text string, phase int) [][]refByte {
	var v [][]refByte
	for _, run := range refRuns(text, isNibble) {
		var out []refByte
		for k := phase + 1; k < len(run); k += 2 {
			a, _ := nibble(text[run[k-1]])
			b, _ := nibble(text[run[k]])
			out = append(out, refByte{a<<4 | b, run[k-1], run[k] + 1})
		}
		v = append(v, out)
	}
	return v
}

// refPercent reads text with percent escapes undone, and + as a space if plus.
func refPercent(text string, plus bool) []refByte {
	var out []refByte
	for i := 0; i < len(text); i++ {
		if text[i] == '%' && i+2 < len(text) && isNibble(text[i+1]) && isNibble(text[i+2]) {
			a, _ := nibble(text[i+1])
			b, _ := nibble(text[i+2])
			out = append(out, refByte{a<<4 | b, i, i + 3})
			i += 2
			continue
		}
		c := text[i]
		if c == '+' && plus {
			c = ' '
		}
		out = append(out, refByte{c, i, i + 1})
	}
	return out
}

// reference is what the text should come out as with the patterns hidden.
func reference(text string, patterns []string) string {
	var ranges [][2]int
	for _, view := range refViews(text) {
		for _, run := range view {
			decoded := make([]byte, len(run))
			for i, b := range run {
				decoded[i] = b.b
			}
			for _, p := range patterns {
				for from := 0; ; {
					i := bytes.Index(decoded[from:], []byte(p))
					if i < 0 {
						break
					}
					i += from
					ranges = append(ranges, [2]int{run[i].s, run[i+len(p)-1].e})
					from = i + 1
				}
			}
		}
	}
	slices.SortFunc(ranges, func(a, b [2]int) int { return a[0] - b[0] })
	var merged [][2]int
	for _, r := range ranges {
		if n := len(merged); n > 0 && r[0] < merged[n-1][1] {
			merged[n-1][1] = max(merged[n-1][1], r[1])
			continue
		}
		merged = append(merged, r)
	}
	var out strings.Builder
	at := 0
	for _, r := range merged {
		out.WriteString(text[at:r[0]])
		out.WriteString("***")
		at = r[1]
	}
	out.WriteString(text[at:])
	return out.String()
}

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

// formOf writes v in the form r says, wrapped on lines if it asks.
func formOf(v string, r *rng) string {
	lead := "xyz"[:r.IntN(3)]
	tail := "uvw"[:r.IntN(3)]
	var enc string
	switch r.IntN(7) {
	case 0:
		return v
	case 1:
		enc = base64.StdEncoding.EncodeToString([]byte(lead + v + tail))
	case 2:
		enc = base64.RawURLEncoding.EncodeToString([]byte(lead + v + tail))
	case 3:
		enc = hex.EncodeToString([]byte(v))
	case 4:
		enc = strings.ToUpper(hex.EncodeToString([]byte(v)))
	case 5:
		enc = url.QueryEscape(v)
	default:
		enc = url.PathEscape(v)
	}
	if r.IntN(2) == 0 {
		return wrap(enc, minSegment+r.IntN(6), []string{"\n", "\r\n", "\r"}[r.IntN(3)])
	}
	return enc
}

func TestTheWriterAgreesWithADecodeAndSearchReferenceAtEverySplit(t *testing.T) {
	r := newRNG(77)
	const alphabet = "abXY09-_+/ %.k"
	hidden := 0
	for range 30 {
		var values []string
		for range 1 + r.IntN(2) {
			b := make([]byte, 4+r.IntN(5))
			for i := range b {
				b[i] = alphabet[r.IntN(len(alphabet))]
			}
			values = append(values, string(b))
		}
		var text strings.Builder
		for text.Len() < 70 {
			if r.IntN(3) == 0 {
				for range r.IntN(5) {
					text.WriteByte(alphabet[r.IntN(len(alphabet))])
				}
				continue
			}
			text.WriteString(formOf(values[r.IntN(len(values))], r))
			text.WriteString([]string{" ", "\n", "", "=", "."}[r.IntN(5)])
		}
		var patterns []string
		for _, v := range values {
			patterns = append(patterns, patternsOf(v)...)
		}
		m := must(t, values...)
		want := reference(text.String(), patterns)
		if strings.Contains(want, "***") {
			hidden++
		}
		if got := through(t, m, text.String()); got != want {
			t.Fatalf("values %q text %q:\n got %q\nwant %q", values, text.String(), got, want)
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
	if hidden < 25 {
		t.Fatalf("only %d of 30 texts had a value in them: the test is not testing", hidden)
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
