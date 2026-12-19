package mask

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

// countWriter counts what it is given and keeps the first and last bytes, so a test can stream far more than it holds.
type countWriter struct {
	n    int64
	head []byte
}

func (c *countWriter) Write(p []byte) (int, error) {
	if len(c.head) < 16 {
		c.head = append(c.head, p[:min(len(p), 16-len(c.head))]...)
	}
	c.n += int64(len(p))
	return len(p), nil
}

// TestTheTextAStreamHoldsIsBoundedOnAdversarialInput streams text built to make the matcher hold as much as it can, in five kinds, and
// checks that the text and the ranges held never pass the bound the package states and that the output is what it should be. Each
// stream is several times as long as the bound, so the bound is reached and held. The longest value a step may have is tried with the
// worst of the kinds (percent escapes, three bytes held for each); the others use a value a quarter as long, since the run is
// sized for the gate, where the race detector and coverage make each byte about a hundred times dearer (a stream of 100 MiB takes 21 s
// plain). The bound does not depend on the length of the stream.
func TestTheTextAStreamHoldsIsBoundedOnAdversarialInput(t *testing.T) {
	const quarter = MaxValueBytes / 4
	for _, tc := range []struct {
		name   string
		n      int                       // the length of the value
		stream int                       // bytes of text
		unit   func(value string) string // the text the stream repeats
		almost bool                      // the value is one byte off, so it never completes
	}{
		{"the value itself, over and over, as one long chain of matches", quarter, 10 * quarter, constUnit("a"), false},
		{"almost the value, which never completes", quarter, 10 * quarter, constUnit("a"), true},
		{"the value as percent escapes", quarter, 10 * quarter, constUnit("%61"), false},
		{"the value as base64", quarter, 10 * quarter, constUnit("YWFh"), false},
		{"the value as hex", quarter, 10 * quarter, constUnit("61"), false},
		{"the value as hex, on lines of four", quarter, 10 * quarter, wrapped(hexOf, minSegment, "\r\n"), false},
		{"almost the value as hex, on lines of four", quarter, 10 * quarter, wrapped(hexOf, minSegment, "\r\n"), true},
		{"the value as base64, on lines of 76", quarter, 10 * quarter, wrapped(b64Of, 76, "\n"), false},
		{"the value as base64, on lines of four", quarter, 10 * quarter, wrapped(b64Of, minSegment, "\r\n"), false},
		{"the longest value as percent escapes", MaxValueBytes, 26 * quarter, constUnit("%61"), false},
		{"the longest value as hex, on lines of four", MaxValueBytes, 26 * quarter, wrapped(hexOf, minSegment, "\r\n"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := strings.Repeat("a", tc.n)
			if tc.almost {
				value = value[1:] + "b"
			}
			m := must(t, value)
			bound := holdBound(m.a.longest)
			sink := &countWriter{}
			w := m.Writer(sink)
			unit := tc.unit(strings.Repeat("a", tc.n))
			block := []byte(strings.Repeat(unit, max(1, (16<<10)/len(unit))))
			for written := 0; written < tc.stream; written += len(block) {
				if _, err := w.Write(block); err != nil {
					t.Fatal(err)
				}
				if len(w.buf) > bound || len(w.out) > outChunk+2*len(block) {
					t.Fatalf("after %d bytes the stream holds %d bytes of text and %d of output", written, len(w.buf), len(w.out))
				}
			}
			if err := w.Flush(); err != nil {
				t.Fatal(err)
			}
			checkBound(t, w, m, sink, tc.stream, tc.almost)
		})
	}
}

// constUnit is a stream that repeats one small piece of text, which stands for a byte of the value.
func constUnit(piece string) func(string) string { return func(string) string { return piece } }

func hexOf(value string) string { return hex.EncodeToString([]byte(value)) }
func b64Of(value string) string { return base64.StdEncoding.EncodeToString([]byte(value)) }

// wrapped is the value in a form, on lines of the width.
func wrapped(form func(string) string, width int, nl string) func(string) string {
	return func(value string) string { return wrap(form(value), width, nl) + nl }
}

// TestOneHugeWriteIsReleasedAsItGoes: a single write of many times the bound, which the caller holds, does not make the stream hold it too.
func TestOneHugeWriteIsReleasedAsItGoes(t *testing.T) {
	m := must(t, strings.Repeat("a", MaxValueBytes/4-1)+"b")
	sink := &countWriter{}
	w := m.Writer(sink)
	text := []byte(strings.Repeat("a", 6*holdBound(m.a.longest)))
	if _, err := w.Write(text); err != nil {
		t.Fatal(err)
	}
	if w.peak > holdBound(m.a.longest) {
		t.Fatalf("held %d bytes while taking one write, over the bound of %d", w.peak, holdBound(m.a.longest))
	}
	if err := w.Flush(); err != nil || sink.n != int64(len(text)) {
		t.Fatalf("all of it is written: %d of %d bytes, %v", sink.n, len(text), err)
	}
}

// TestTheMatcherOfAMegabyteOfValuesFitsItsStatedSize builds the matcher for the most a step may hand it, each value its own, and adds up
// what it holds.
func TestTheMatcherOfAMegabyteOfValuesFitsItsStatedSize(t *testing.T) {
	values := make([]string, MaxTotalBytes/MaxValueBytes)
	for i := range values {
		values[i] = longFrom(MaxValueBytes, uint64(i+10))
	}
	m := must(t, values...)
	a := m.a
	size := len(a.fail)*4 + len(a.out)*4 + len(a.edgeStart)*4 + len(a.ebyte) + len(a.eto)*4 + len(a.levelStart)*4 + len(a.root)*4
	const stated = 17 << 20
	if size > stated+(1<<20) {
		t.Fatalf("the matcher holds %d bytes, over the %d the package states", size, stated)
	}
	t.Logf("%d bytes of values make a matcher of %d bytes (%.1f per byte)", MaxTotalBytes, size, float64(size)/MaxTotalBytes)
}

// checkBound checks what a stream held after the stream of the given length: against the bound on text, the figure for the positions
// the views remember, the whole against what the package states, and the output against the text.
func checkBound(t *testing.T, w *Writer, m *Masker, sink *countWriter, stream int, almost bool) {
	t.Helper()
	bound := holdBound(m.a.longest)
	if stream < 2*bound {
		t.Fatalf("a stream of %d bytes does not test a bound of %d", stream, bound)
	}
	// The positions the views remember are 8 bytes for each of L+1 bytes in each of eight views; the whole of what a stream holds
	// stays under what the package states.
	rings := 0
	for i := range w.views {
		rings += len(w.views[i].ring) * 8
	}
	if want := 64 * (m.a.longest + 1); rings != want {
		t.Fatalf("the views remember %d bytes of positions, the package says %d", rings, want)
	}
	if total := w.peak + rings + 16*w.peakPend; total > 5<<20 {
		t.Fatalf("a stream held %d bytes, over the 5.0 MiB the package states", total)
	}
	if w.peak > bound {
		t.Fatalf("held %d bytes, over the bound of %d", w.peak, bound)
	}
	if w.peakPend > bound/MinMask+2 {
		t.Fatalf("held %d ranges", w.peakPend)
	}
	if !almost && sink.n*50 > w.pos {
		t.Fatalf("the text is all the value, but %d of %d bytes came out", sink.n, w.pos)
	}
	if almost && sink.n != w.pos {
		t.Fatalf("text that is not the value is written whole: %d of %d bytes", sink.n, w.pos)
	}
}
