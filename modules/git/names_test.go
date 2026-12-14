package git

import (
	"errors"
	"strings"
	"testing"
)

func TestHostileNamesAreRefused(t *testing.T) {
	bad := []string{"", ".", "..", "../x", "a/../b", "a/b", "/abs", "x.git", "X.GIT", "x.lock", "x.", ".hidden", "-lead", "_lead", "a..b",
		"na\x00me", "tab\tname", "new\nline", "sp ace", "back\\slash", "ünï", "а-cyrillic", "name\u202eexe", "emoji😀", "a:b", "a*b",
		strings.Repeat("a", 5000), strings.Repeat("a", nameBound+1), "con", "NUL", "API", "git", "Settings", "refs", "projects",
		"Trash", "info", "objects", "HEAD", "com1", "COM9", "lpt1", "Lpt9"}
	for _, n := range bad {
		if err := validName(n, nameBound); !errors.Is(err, ErrBadName) {
			t.Errorf("%q was accepted (%v)", n, err)
		}
	}
	for _, n := range []string{"a", "demo", "platform-gitops", "My_Repo.v2", "x1", "1x", strings.Repeat("a", nameBound)} {
		if err := validName(n, nameBound); err != nil {
			t.Errorf("%q refused: %v", n, err)
		}
	}
}

func TestANameHasOneKeyWhateverItsCase(t *testing.T) {
	if string(nameKey("My_Repo.v2")) != "my_repo.v2" || string(nameKey("DEMO")) != string(nameKey("demo")) {
		t.Errorf("keys: %q %q", nameKey("My_Repo.v2"), nameKey("DEMO"))
	}
}

func TestAPrefixBoundsEveryNameThatStartsWithItAndNoOther(t *testing.T) {
	lo, hi := prefixBounds("Ab")
	if string(lo) != "ab" || string(hi) != "ac" {
		t.Fatalf("bounds %q %q", lo, hi)
	}
	for _, in := range []string{"ab", "ab-", "ab.x", "abzzz", "ab_9"} {
		if k := nameKey(in); string(k) < string(lo) || string(k) >= string(hi) {
			t.Errorf("%q is outside [%q, %q)", in, lo, hi)
		}
	}
	for _, out := range []string{"a", "aa", "ac", "b", "a-b"} {
		if k := nameKey(out); string(k) >= string(lo) && string(k) < string(hi) {
			t.Errorf("%q is inside [%q, %q)", out, lo, hi)
		}
	}
	if lo, hi = prefixBounds(""); len(lo) != 0 || hi != nil {
		t.Errorf("an empty prefix bounds nothing: %q %q", lo, hi)
	}
}
