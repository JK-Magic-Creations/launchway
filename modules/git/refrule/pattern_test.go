package refrule

import (
	"errors"
	"strings"
	"testing"
	"time"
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
		{"refs/heads/fix{*}", "refs/heads/fix{12}", true},
		{"refs/heads/fix{1,2}", "refs/heads/fix1", false},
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
		"refs/heads/[a]", "refs/heads/a..b", "refs/heads/a@{b}", "refs/heads/@{", "refs/heads/x.lock", "refs/heads/\x01", "refs/heads/" + strings.Repeat("a", 200)} {
		if err := ValidPattern(p); !errors.Is(err, ErrPattern) {
			t.Errorf("%q: %v, want ErrPattern", p, err)
		}
	}
	for _, p := range []string{"refs/heads/main", "refs/heads/release/*", "refs/tags/v*", "refs/**", "refs/heads/feature-1_x", "refs/heads/fix{1}", "refs/heads/{*}", "refs/heads/@", "refs/heads/a@b"} {
		if err := ValidPattern(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
}

// matchedBefore is the matcher this package had before the table: a recursion that starts again at every "**". It stays here, as the
// meaning the new one must keep on every ordinary pattern.
func matchedBefore(pat, ref []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := 0; i <= len(ref); i++ {
				if matchedBefore(pat[1:], ref[i:]) {
					return true
				}
			}
			return false
		}
		if len(ref) == 0 || !matchSegment(pat[0], ref[0]) {
			return false
		}
		pat, ref = pat[1:], ref[1:]
	}
	return len(ref) == 0
}

func TestTheTableMatcherAgreesWithTheRecursionOnOrdinaryPatterns(t *testing.T) {
	patterns := []string{"refs/heads/main", "refs/heads/*", "refs/heads/**", "refs/**", "refs/heads/release/**", "refs/**/v1", "refs/heads/**/x/**",
		"refs/tags/v*", "refs/heads/*/*", "refs/*/main", "refs/**/main", "refs/heads/f*o/**"}
	refs := []string{"refs/heads/main", "refs/heads/dev", "refs/heads/release/1", "refs/heads/release/1/2", "refs/tags/v1", "refs/tags/v10", "refs/heads/a/x/b",
		"refs/heads/x/x", "refs/heads/foo", "refs/heads/foo/bar", "refs/heads/a/b/v1", "refs/notes/main", "refs/heads/release", "refs/heads/a/x"}
	for _, p := range patterns {
		for _, r := range refs {
			if got, want := Match(p, r), matchedBefore(strings.Split(p, "/"), strings.Split(r, "/")); got != want {
				t.Errorf("%q against %q: %v, the recursion said %v", p, r, got, want)
			}
		}
	}
}

func TestAPatternWithManyStarsAgainstADeepRefIsDecidedInBoundedTime(t *testing.T) {
	// The recursion took seconds for eight "**" over 42 parts. The patterns that were that bad are no longer patterns; the ones that remain
	// (two "**") are decided by the table in the time of the parts times the parts, and a deep ref is no harder.
	deep := "refs/heads/" + strings.Repeat("a/", 500) + "z"
	start := time.Now()
	for i := 0; i < 200; i++ {
		if !Match("refs/**/a/**/z", deep) || Match("refs/**/a/**/y", deep) {
			t.Fatal("the deep ref was not matched as it should")
		}
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("200 matches against a ref of 500 parts took %v", took)
	}
	// The table is bounded whatever the pattern: ten "**" over forty parts that cannot match, asked of the matcher itself, which the
	// recursion took more than a minute to answer.
	pat := append([]string{"refs"}, strings.Split(strings.Repeat("**/a/", 10)+"y", "/")...)
	ref := strings.Split("refs/"+strings.Repeat("a/", 40)+"z", "/")
	start = time.Now()
	if matchSegments(pat, ref) || time.Since(start) > 2*time.Second {
		t.Errorf("ten ** against forty parts: took %v", time.Since(start))
	}
	many := "refs/" + strings.Repeat("**/", 10) + "z"
	if Match(many, deep) || ValidPattern(many) == nil {
		t.Error("a pattern of ten ** is not a pattern")
	}
	if ValidPattern("refs/heads/**/**/x") == nil || ValidPattern("refs/**/a/**/b/**") == nil {
		t.Error("two ** together, or more than two, are refused")
	}
	if ValidPattern("refs/**/a/**") != nil {
		t.Error("two ** apart are a pattern")
	}
}

func TestACompiledPatternIsCheckedOnceAndCoversWhatMatchSays(t *testing.T) {
	if _, err := Compile("heads/main"); err == nil {
		t.Error("a pattern that is not valid compiled")
	}
	c, err := Compile("refs/heads/release/**")
	if err != nil || !c.Matches("refs/heads/release/1") || c.Matches("refs/heads/main") {
		t.Errorf("compiled: %v", err)
	}
	if (Pattern{}).Matches("refs/heads/main") {
		t.Error("the zero pattern covers nothing")
	}
}
