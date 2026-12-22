package access

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// A flood of junk ids fills the open places and no more: what was lately found good still reads.
func TestJunkCredentialsCannotTakeThePlacesKeptForGoodOnes(t *testing.T) {
	f := newFallback(4, time.Millisecond)
	good := uuid.New()
	f.good(good)
	for range 2 {
		if _, ok := f.take(t.Context(), uuid.New()); !ok {
			t.Fatal("an open place")
		}
	}
	if _, ok := f.take(t.Context(), uuid.New()); ok {
		t.Error("junk took a place kept for the known")
	}
	release, ok := f.take(t.Context(), good)
	if !ok {
		t.Fatal("a known id was starved by junk")
	}
	release()
	if _, ok = f.takeKnown(t.Context()); !ok {
		t.Error("an accepted caller's read was starved by junk")
	}
}
