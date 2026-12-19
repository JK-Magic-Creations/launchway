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

// TestTheTextAStreamHoldsIsBoundedOnAdversarialInput streams 25 MiB (100 MiB takes 21 s plain but 5 min under the race detector, so the test is sized for the gate; the bound does not depend on length), in five kinds of text built to make the matcher hold as
// much as it can, through a Writer whose longest pattern is the largest a step may have, and checks that the text and the ranges held
// never pass the bound the package states, and that the output is what it should be.
func TestTheTextAStreamHoldsIsBoundedOnAdversarialInput(t *testing.T) {
	const total = 25 << 20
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
			if !tc.hidden && sink.n != w.pos {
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
