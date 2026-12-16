package git

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// maskText is text with the test value in it, to be written in pieces.
const maskText = "before " + testSecret + " after\n"

func TestMaskerHidesAValueWhateverTheWriteBoundaries(t *testing.T) {
	for split := 0; split <= len(maskText); split++ {
		var out bytes.Buffer
		w := newMasker(testSecret).writer(&out)
		if _, err := w.Write([]byte(maskText[:split])); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(maskText[split:])); err != nil {
			t.Fatal(err)
		}
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), testSecret) || out.String() != "before *** after\n" {
			t.Fatalf("split at %d: got %q", split, out.String())
		}
	}
}

func TestMaskerHidesAValueWrittenOneByteAtATime(t *testing.T) {
	var out bytes.Buffer
	w := newMasker(testSecret).writer(&out)
	for i := range len(maskText) {
		if _, err := w.Write([]byte{maskText[i]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "before *** after\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestMaskerWritesWholeLinesAtOnce(t *testing.T) {
	var out bytes.Buffer
	w := newMasker(testSecret).writer(&out)
	if _, err := w.Write([]byte("first line\n")); err != nil {
		t.Fatal(err)
	}
	if out.String() != "first line\n" {
		t.Fatalf("a finished line is written before the stream ends: %q", out.String())
	}
}

func TestMaskerHoldsAPartialLineUntilFlush(t *testing.T) {
	var out bytes.Buffer
	w := newMasker(testSecret).writer(&out)
	if _, err := w.Write([]byte("end " + testSecret)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), testSecret) {
		t.Fatalf("the value is never written unmasked: %q", out.String())
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "end ***" {
		t.Fatalf("the held line is masked at flush: %q", out.String())
	}
}

func TestMaskerLeavesShortValuesAlone(t *testing.T) {
	var out bytes.Buffer
	w := newMasker("abc", testSecret).writer(&out)
	mustWrite(t, w, "abc "+testSecret+"\n")
	if out.String() != "abc ***\n" {
		t.Fatalf("a value under four characters is not masked, and a longer one is: %q", out.String())
	}
}

func TestMaskerHidesTheLongerOfOverlappingValues(t *testing.T) {
	var out bytes.Buffer
	w := newMasker("abcd", "abcdefgh").writer(&out)
	mustWrite(t, w, "abcdefgh\n")
	if out.String() != "***\n" {
		t.Fatalf("the longer value is hidden whole: %q", out.String())
	}
}

func TestCaptureRefusesWhatPassesItsLimit(t *testing.T) {
	c := &capture{limit: 4, fail: true}
	if _, err := c.Write([]byte("abcd")); err != nil {
		t.Fatalf("a write that fits is kept: %v", err)
	}
	if _, err := c.Write([]byte("e")); !errors.Is(err, ErrOutputTooLarge) {
		t.Fatalf("a failing capture refuses the bytes past its limit: %v", err)
	}
	keep := &capture{limit: 4}
	n, err := keep.Write([]byte("abcdef"))
	if err != nil || n != 6 || keep.buf.String() != "abcd" {
		t.Fatalf("a keeping capture drops the rest and keeps the first bytes: %d, %v, %q", n, err, keep.buf.String())
	}
}

// mustWrite writes text through a masking writer and flushes it, failing the test on any error.
func mustWrite(t *testing.T, w *maskWriter, text string) {
	t.Helper()
	if _, err := w.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
}
