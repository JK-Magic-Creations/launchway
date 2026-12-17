package git

import (
	"errors"
	"testing"
)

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
