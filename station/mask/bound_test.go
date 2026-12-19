package mask

import (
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

// TestTheTextAStreamHoldsIsBoundedOn100MiBOfAdversarialInput streams 100 MiB (10 MiB under the race detector), in five kinds of text built to make the matcher hold as
// much as it can, through a Writer whose longest pattern is the largest a step may have, and checks that the text and the ranges held
// never pass the bound the package states, and that the output is what it should be.
func TestTheTextAStreamHoldsIsBoundedOn100MiBOfAdversarialInput(t *testing.T) {
	if testing.Short() {
		t.Skip("streams 100 MiB")
	}
	const total = streamBytes
	longestRun := strings.Repeat("a", MaxValueBytes)
	almost := strings.Repeat("a", MaxValueBytes-1) + "b"
	for _, tc := range []struct {
		name   string
		value  string
		unit   string
		hidden bool // the text is the value over and over, so all of it is one range
	}{
		{"the value itself, over and over, as one long chain of matches", longestRun, "a", true},
		{"almost the value, which never completes", almost, "a", false},
		{"the value as percent escapes", longestRun, "%61", true},
		{"the value as base64", longestRun, "YWFh", true},
		{"the value as hex", longestRun, "61", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := must(t, tc.value)
			sink := &countWriter{}
			w := m.Writer(sink)
			block := []byte(strings.Repeat(tc.unit, (64<<10)/len(tc.unit)))
			for written := 0; written < total/5; written += len(block) {
				if _, err := w.Write(block); err != nil {
					t.Fatal(err)
				}
				if len(w.buf) > holdBound(m.a.longest) || len(w.out) > outChunk+2*len(block) {
					t.Fatalf("after %d bytes the stream holds %d bytes of text and %d of output", written, len(w.buf), len(w.out))
				}
			}
			if err := w.Flush(); err != nil {
				t.Fatal(err)
			}
			if w.peak > holdBound(m.a.longest) {
				t.Fatalf("held %d bytes, over the bound of %d", w.peak, holdBound(m.a.longest))
			}
			if w.peakPend > holdBound(m.a.longest)/MinMask+2 {
				t.Fatalf("held %d ranges", w.peakPend)
			}
			if tc.hidden && sink.n > 16 {
				t.Fatalf("the text is all the value, but %d bytes came out", sink.n)
			}
			if !tc.hidden && sink.n != int64(w.pos) {
				t.Fatalf("text that is not the value is written whole: %d of %d bytes", sink.n, w.pos)
			}
		})
	}
}

// TestOneHugeWriteIsReleasedAsItGoes: a single write of many megabytes, which the caller holds, does not make the stream hold it too.
func TestOneHugeWriteIsReleasedAsItGoes(t *testing.T) {
	m := must(t, strings.Repeat("a", MaxValueBytes-1)+"b")
	sink := &countWriter{}
	w := m.Writer(sink)
	text := []byte(strings.Repeat("a", 12<<20))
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
