package refrule

import (
	"errors"
	"strings"
	"testing"
)

func TestAPatternCoversTheWholeNameWithStarInOneSegmentAndDoubleStarAcross(t *testing.T) {
	for _, c := range []struct {
		pattern, ref string
		want         bool
	}{
		{"refs/heads/main", "refs/heads/main", true},
		{"refs/heads/main", "refs/heads/main2", false},
		{"refs/heads/main", "refs/heads/xmain", false},
		{"refs/heads/main", "refs/tags/main", false},
		{"refs/heads/release/*", "refs/heads/release/1.0", true},
		{"refs/heads/release/*", "refs/heads/release/1.0/hotfix", false},
		{"refs/heads/release/*", "refs/heads/release", false},
		{"refs/heads/release/**", "refs/heads/release/1.0/hotfix", true},
		{"refs/heads/release/**", "refs/heads/release", true},
		{"refs/heads/**", "refs/heads/a/b/c", true},
		{"refs/tags/v*", "refs/tags/v1.2.3", true},
		{"refs/tags/v*", "refs/tags/x1", false},
		{"refs/tags/v*", "refs/heads/v1", false},
		{"refs/heads/*", "refs/heads/a/b", false},
		{"refs/heads/a*c", "refs/heads/abc", true},
		{"refs/heads/a*c", "refs/heads/ab", false},
		{"refs/**/x", "refs/heads/a/x", true},
		{"refs/**/x", "refs/x", true},
		{"main", "refs/heads/main", false},
		{"refs/heads/ma[a-z]n", "refs/heads/main", false},
	} {
		if got := Match(c.pattern, c.ref); got != c.want {
			t.Errorf("%s covers %s: %v, want %v", c.pattern, c.ref, got, c.want)
		}
	}
}

func TestPatternsThatAreNotRefPatternsAreRefused(t *testing.T) {
	for _, p := range []string{"", "main", "refs/", "refs/heads/", "refs/heads//x", "refs/heads/.x", "refs/heads/a b", "refs/heads/a**b", "refs/heads/a?",
		"refs/heads/[a]", "refs/heads/a..b", "refs/heads/x.lock", "refs/heads/\x01", "refs/heads/" + strings.Repeat("a", 200)} {
		if err := ValidPattern(p); !errors.Is(err, ErrPattern) {
			t.Errorf("%q: %v, want ErrPattern", p, err)
		}
	}
	for _, p := range []string{"refs/heads/main", "refs/heads/release/*", "refs/tags/v*", "refs/**", "refs/heads/feature-1_x"} {
		if err := ValidPattern(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
}
