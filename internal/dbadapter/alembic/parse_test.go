package alembic

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

var releases = []string{"1.14.1", "1.20.1"}

const (
	a = "1a2b3c4d5e6f"
	b = "2b3c4d5e6f70"
	c = "3c4d5e6f7081"
	d = "4d5e6f708192"
	e = "5e6f70819203"
	f = "6f7081920314"
)

func fixture(t *testing.T, release, name string) string {
	t.Helper()
	p, err := os.ReadFile(filepath.Join("testdata", release, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(p)
}

func parse(t *testing.T, release, name string) []Revision {
	t.Helper()
	revs, err := ParseRevisions(fixture(t, release, name))
	if err != nil {
		t.Fatalf("%s/%s: %v", release, name, err)
	}
	return revs
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

func byID(t *testing.T, revs []Revision, id string) Revision {
	t.Helper()
	for _, r := range revs {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("revision %s not in %v", id, IDs(revs))
	return Revision{}
}

func TestLinear(t *testing.T) {
	for _, rel := range releases {
		h := parse(t, rel, "linear-heads.stdout")
		if len(h) != 1 || h[0].ID != c || !h[0].Head || !reflect.DeepEqual(h[0].Parents, []string{b}) {
			t.Errorf("%s heads: %+v", rel, h)
		}
		if h[0].Doc != "add order index" || !strings.HasSuffix(h[0].Path, "/migrations/versions/3c4d5e6f7081_x.py") {
			t.Errorf("%s heads doc/path: %q %q", rel, h[0].Doc, h[0].Path)
		}
		hist := parse(t, rel, "linear-history.stdout")
		if !reflect.DeepEqual(IDs(hist), []string{c, b, a}) {
			t.Errorf("%s history: %v", rel, IDs(hist))
		}
		if first := byID(t, hist, a); len(first.Parents) != 0 || first.Head {
			t.Errorf("%s first revision: %+v", rel, first)
		}
		if !reflect.DeepEqual(IDs(OldestFirst(hist)), []string{a, b, c}) {
			t.Errorf("%s oldest first: %v", rel, IDs(OldestFirst(hist)))
		}
		rng := parse(t, rel, "linear-history-range.stdout")
		if !reflect.DeepEqual(IDs(rng), []string{c, b}) {
			t.Errorf("%s range: %v", rel, IDs(rng))
		}
		mid := parse(t, rel, "linear-current-mid.stdout")
		if len(mid) != 1 || mid[0].ID != b || mid[0].Head {
			t.Errorf("%s current at the middle: %+v", rel, mid)
		}
		if cur := parse(t, rel, "linear-current-head.stdout"); len(cur) != 1 || cur[0].ID != c || !cur[0].Head {
			t.Errorf("%s current at head: %+v", rel, cur)
		}
	}
}

func TestEmptyDatabaseHasNoRevisions(t *testing.T) {
	for _, rel := range releases {
		if revs := parse(t, rel, "empty-current.stdout"); len(revs) != 0 {
			t.Errorf("%s: %+v", rel, revs)
		}
	}
}

func TestBranchPointAndTwoHeads(t *testing.T) {
	for _, rel := range releases {
		h := parse(t, rel, "branch-heads.stdout")
		if !reflect.DeepEqual(sorted(HeadIDs(h)), []string{b, d}) {
			t.Errorf("%s two heads: %v", rel, HeadIDs(h))
		}
		hist := parse(t, rel, "branch-history.stdout")
		root := byID(t, hist, a)
		if !root.BranchPoint || !reflect.DeepEqual(sorted(root.BranchesInto), []string{b, d}) {
			t.Errorf("%s branch point: %+v", rel, root)
		}
		if got := sorted(HeadIDs(hist)); !reflect.DeepEqual(got, []string{b, d}) {
			t.Errorf("%s heads in history: %v", rel, got)
		}
	}
}

func TestMerge(t *testing.T) {
	for _, rel := range releases {
		h := parse(t, rel, "merge-heads.stdout")
		if len(h) != 1 || h[0].ID != e || !h[0].MergePoint || !h[0].Head {
			t.Fatalf("%s: %+v", rel, h)
		}
		if !reflect.DeepEqual(sorted(h[0].Parents), []string{b, d}) {
			t.Errorf("%s merge parents: %v", rel, h[0].Parents)
		}
		hist := parse(t, rel, "merge-history.stdout")
		if len(hist) != 4 || !byID(t, hist, a).BranchPoint {
			t.Errorf("%s merge history: %v", rel, IDs(hist))
		}
		if cur := parse(t, rel, "merge-current.stdout"); len(cur) != 1 || cur[0].ID != e {
			t.Errorf("%s merge current: %+v", rel, cur)
		}
	}
}

func TestDependsOnAndBranchLabels(t *testing.T) {
	for _, rel := range releases {
		h := parse(t, rel, "depends-heads.stdout")
		feature := byID(t, h, f)
		if len(feature.Parents) != 0 || !reflect.DeepEqual(feature.Dependencies, []string{b}) ||
			!reflect.DeepEqual(feature.BranchLabels, []string{"feature"}) {
			t.Errorf("%s feature: %+v", rel, feature)
		}
		// with -v Alembic never prints "(effective head)": the revision others depend on is still "(head)"
		if !byID(t, h, b).Head || byID(t, h, b).EffectiveHead {
			t.Errorf("%s: %+v", rel, byID(t, h, b))
		}
	}
}

func TestEffectiveHeadMarkerOfTheShortForm(t *testing.T) {
	for _, rel := range releases {
		revs, err := ParseShort(fixture(t, rel, "depends-heads-short.stdout"))
		if err != nil {
			t.Fatal(err)
		}
		if got := byID(t, revs, b); !got.EffectiveHead || got.Head {
			t.Errorf("%s: %+v", rel, got)
		}
		if got := byID(t, revs, f); !got.Head || !reflect.DeepEqual(got.BranchLabels, []string{"feature"}) {
			t.Errorf("%s: %+v", rel, got)
		}
		if !reflect.DeepEqual(sorted(HeadIDs(revs)), []string{b, f}) {
			t.Errorf("%s heads: %v", rel, HeadIDs(revs))
		}
		one, err := ParseShort(fixture(t, rel, "linear-heads-short.stdout"))
		if err != nil || len(one) != 1 || one[0].ID != c || !one[0].Head {
			t.Errorf("%s linear short: %v %+v", rel, err, one)
		}
	}
}

func TestUnknownRevisionIsAFailureNotARevision(t *testing.T) {
	for _, rel := range releases {
		for _, name := range []string{"unknown-current.stdout", "unknown-history.stdout", "unknown-upgrade.stdout"} {
			out := fixture(t, rel, name)
			fail := FindFailure(out)
			if fail == nil || fail.UnknownRevision != "ffffffffffff" {
				t.Errorf("%s/%s: %+v", rel, name, fail)
			}
			if revs, err := ParseRevisions(out); err != nil || len(revs) != 0 {
				t.Errorf("%s/%s: %v %v", rel, name, revs, err)
			}
		}
		if FindFailure(fixture(t, rel, "linear-heads.stdout")) != nil {
			t.Errorf("%s: a failure found in good output", rel)
		}
	}
}

func TestUpgradeLog(t *testing.T) {
	for _, rel := range releases {
		steps, err := ParseUpgradeLog(fixture(t, rel, "linear-upgrade-b.stderr"))
		if err != nil {
			t.Fatal(err)
		}
		want := []UpgradeStep{{To: a, Doc: "create shop tables"}, {From: []string{a}, To: b, Doc: "add orders"}}
		if !reflect.DeepEqual(steps, want) {
			t.Errorf("%s: %+v", rel, steps)
		}
		steps, err = ParseUpgradeLog(fixture(t, rel, "merge-upgrade.stderr"))
		if err != nil || len(steps) != 4 {
			t.Fatalf("%s merge: %v %+v", rel, err, steps)
		}
		last := steps[len(steps)-1]
		if last.To != e || !reflect.DeepEqual(sorted(last.From), []string{b, d}) || last.Doc != "merge left and right" {
			t.Errorf("%s merge step: %+v", rel, last)
		}
	}
}

func TestRefusesWhatItDoesNotUnderstand(t *testing.T) {
	bad := map[string]string{
		"text before the first revision": "hello\nRev: abc (head)\n",
		"bad id":                         "Rev: ab;cd (head)\nParent: <base>\n",
		"unknown marker":                 "Rev: abc (sideways)\nParent: <base>\n",
		"line without a key":             "Rev: abc\nnonsense\n",
		"bad parent":                     "Rev: abc\nParent: x;y\n",
		"huge line":                      "Rev: abc\nPath: " + strings.Repeat("x", MaxLineBytes) + "\n",
	}
	for name, in := range bad {
		if _, err := ParseRevisions(in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ParseRevisions(strings.Repeat("Rev: x\nParent: <base>\n\n", MaxRevisions+1)); err == nil {
		t.Error("too many revisions accepted")
	}
	if _, err := ParseRevisions(strings.Repeat(" ", MaxOutput+1)); err == nil {
		t.Error("oversize output accepted")
	}
	if _, err := ParseShort("a;b (head)\n"); err == nil {
		t.Error("short form: a bad id was accepted")
	}
	if _, err := ParseUpgradeLog("INFO Running upgrade nonsense\n"); err == nil {
		t.Error("garbled upgrade line accepted")
	}
}

func TestADescriptionCannotStartARevision(t *testing.T) {
	in := "Rev: abc (head)\nParent: <base>\nPath: /app/m/abc.py\n\n    first line\n    Rev: evil (head)\n\n    second paragraph\n"
	revs, err := ParseRevisions(in)
	if err != nil || len(revs) != 1 || revs[0].ID != "abc" || revs[0].Doc != "first line\nRev: evil (head)" {
		t.Fatalf("%v %+v", err, revs)
	}
}
