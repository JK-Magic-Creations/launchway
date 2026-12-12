package expression

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// withTestVersion2 adds a version 2 to the surface that differs from version 1 in one function: path.base gives its argument
// with a prefix. Nothing else changes, and the table is version 1's.
func withTestVersion2(t *testing.T, s *Surface) {
	t.Helper()
	changed := cel.Function("path.base", cel.Overload("path_base_string", []*cel.Type{cel.StringType}, cel.StringType,
		cel.UnaryBinding(func(v ref.Val) ref.Val {
			return types.String("v2:" + fmt.Sprint(v.Value()))
		})))
	if err := s.addLanguage(2, extendTable(languageTable(1), nil), changed); err != nil {
		t.Fatal(err)
	}
}

// TestAnExpressionIsRunByTheVersionItWasCheckedUnder: the same source, checked under version 1 and under a version 2 that
// changes one function, gives the two different answers side by side, whichever was made first and whatever exists
// when it runs; the version is recorded with what was checked.
func TestAnExpressionIsRunByTheVersionItWasCheckedUnder(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	if got := s.LibraryVersions(); !slices.Equal(got, []int{1}) {
		t.Fatalf("versions before = %v", got)
	}
	before, ps := CheckVersion(s, "path.base('a/b')", 1)
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	withTestVersion2(t, s)
	if got := s.LibraryVersions(); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("versions after = %v, want 1 and 2", got)
	}
	v2, ps := CheckVersion(s, "path.base('a/b')", 2)
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	v1, ps := CheckVersion(s, "path.base('a/b')", 1)
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	for name, want := range map[string]struct {
		c       Checked
		version int
		answer  string
	}{"saved before version 2 existed": {before, 1, "b"}, "checked under 1 after": {v1, 1, "b"}, "checked under 2": {v2, 2, "v2:a/b"}} {
		got, err := want.c.Eval(context.Background(), testValues())
		if err != nil || got.String() != want.answer || want.c.LibraryVersion() != want.version {
			t.Errorf("%s: gives %v (%v) under version %d, want %s under %d", name, got, err, want.c.LibraryVersion(), want.answer, want.version)
		}
	}
	if current, _ := Check(s, "path.base('a/b')"); current.LibraryVersion() != LibraryVersion {
		t.Errorf("Check records version %d, the current is %d", current.LibraryVersion(), LibraryVersion)
	}
	if _, ps := CheckVersion(s, "path.base('a/b')", 3); len(ps) == 0 {
		t.Error("a version the surface does not have was accepted")
	}
	if !slices.Equal(SupportedLibraryVersions(), []int{LibraryVersion}) {
		t.Errorf("the release supports %v", SupportedLibraryVersions())
	}
}
