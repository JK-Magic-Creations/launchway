package invariant_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/invariant"
)

func panicText(f func()) (text string) {
	defer func() {
		if v := recover(); v != nil {
			if msg, ok := v.(string); ok {
				text = msg
			}
		}
	}()
	f()
	return ""
}

func TestBrokenPanicsWithTheReason(t *testing.T) {
	if got := panicText(func() { invariant.Broken("closed set") }); !strings.Contains(got, "closed set") {
		t.Fatalf("panic text %q does not carry the reason", got)
	}
}

func TestRequirePassesWhenTrueAndPanicsWhenFalse(t *testing.T) {
	if got := panicText(func() { invariant.Require(true, "x") }); got != "" {
		t.Fatalf("a true condition panicked: %q", got)
	}
	if got := panicText(func() { invariant.Require(false, "x") }); got == "" {
		t.Fatal("a false condition did not panic")
	}
}

func TestSurfaceIsPinned(t *testing.T) {
	testlib.PinSurface(t, ".", []string{"Broken", "Require"})
}
