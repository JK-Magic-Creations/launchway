package expression

import (
	"slices"
	"sort"
	"testing"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/ext"
)

func overloadIDs(t *testing.T, opts ...cel.EnvOption) []string {
	t.Helper()
	env, err := cel.NewEnv(opts...)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for name, f := range env.Functions() {
		for _, o := range f.OverloadDecls() {
			ids = append(ids, name+"/"+o.ID())
		}
	}
	for _, m := range env.Macros() {
		ids = append(ids, "macro/"+m.Function())
	}
	sort.Strings(ids)
	return ids
}

// TestPinsAreTheNewestVersionsOfThePinnedRelease fails when an upgrade of cel-go adds a function to a library: the new
// function then has to be looked at (priced, documented, allowed or disabled), and the pin raised with LibraryVersion.
func TestPinsAreTheNewestVersionsOfThePinnedRelease(t *testing.T) {
	newest := []cel.EnvOption{
		cel.OptionalTypes(), ext.Strings(), ext.Math(), ext.Lists(), ext.Sets(), ext.Encoders(ext.EncodersVersion(pinEncoders)),
		ext.Regex(), ext.Bindings(), ext.TwoVarComprehensions(),
	}
	if got, want := overloadIDs(t, extensions(false)...), overloadIDs(t, newest...); !slices.Equal(got, want) {
		t.Errorf("a pinned library differs from the newest: pinned has %d overloads and the newest %d", len(got), len(want))
	}
}

func TestLibraryVersionIsRecordedWithWhatWasChecked(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	c := mustCheck(t, s, "count + 1")
	if c.LibraryVersion() != LibraryVersion || (Checked{}).LibraryVersion() != 0 {
		t.Errorf("LibraryVersion() = %d, zero value %d", c.LibraryVersion(), (Checked{}).LibraryVersion())
	}
	tpl, ps := Template(s, "${{ count }}")
	if len(ps) > 0 || tpl.LibraryVersion() != LibraryVersion {
		t.Errorf("template version = %d, %v", tpl.LibraryVersion(), ps)
	}
	if !slices.Contains(SupportedLibraryVersions(), LibraryVersion) {
		t.Error("the current version is not among the supported versions")
	}
}

func TestAnExpressionSavedUnderAnUnsupportedVersionIsRefusedWithAWayOut(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	if _, ps := CheckVersion(s, "count + 1", LibraryVersion); len(ps) > 0 {
		t.Errorf("the current version: %v", ps)
	}
	_, ps := CheckVersion(s, "count + 1", LibraryVersion+7)
	if len(ps) != 1 || ps[0].Suggestion == "" {
		t.Errorf("an unknown version gave %v, want one problem with a suggestion", ps)
	}
	_, ps = CheckVersion(s, "count + 1", 0)
	if len(ps) != 1 {
		t.Errorf("version 0 gave %v", ps)
	}
}
