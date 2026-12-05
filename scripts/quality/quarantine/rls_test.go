package main

import (
	"strings"
	"testing"
)

func TestAPackageCannotLeaveTheRLSList(t *testing.T) {
	base := []string{"internal/api", "internal/work"}
	if got := rlsRemoved(base, []string{"internal/api", "internal/work", "internal/engine"}); len(got) != 0 {
		t.Errorf("a list that only grew was refused: %v", got)
	}
	got := rlsRemoved(base, []string{"internal/api"})
	if len(got) != 1 || !strings.Contains(got[0], "internal/work") || !strings.Contains(got[0], "only grows") {
		t.Fatalf("a package left the list and the check did not say so: %v", got)
	}
	if got := rlsRemoved(base, nil); len(got) != 2 {
		t.Errorf("an emptied list lost two packages, the check names %d", len(got))
	}
}
