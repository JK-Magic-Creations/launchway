package tenancy_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The definitions the kernel's start-up check compares the database with are the data layer's, passed through unchanged: the
// triggers and the policy of the wall, the kernel's other triggers, the ledger's record mark and the functions of the check.
func TestTheDefinitionsOfTheWallAreTheDataLayers(t *testing.T) {
	for _, leaf := range []bool{true, false} {
		if got, want := tenancy.WallTriggers("probe.notes", "probe.notes", leaf), data.WallTriggers("probe.notes", "probe.notes", leaf); !slices.Equal(got, want) {
			t.Errorf("the triggers of the wall (leaf %v): %v, the data layer's %v", leaf, got, want)
		}
	}
	if got, want := tenancy.WallPolicy("probe.notes"), data.WallPolicy("probe.notes"); got != want {
		t.Errorf("the policy of the wall: %q, the data layer's %q", got, want)
	}
	if got, want := tenancy.KernelTriggers(), data.KernelTriggers(); len(got) == 0 || !slices.Equal(got, want) {
		t.Errorf("the kernel's triggers: %v, the data layer's %v", got, want)
	}
	if tenancy.RecordMark != data.RecordMark {
		t.Errorf("the record mark: %q, the data layer's %q", tenancy.RecordMark, data.RecordMark)
	}
	files, lerr := data.Load(data.KernelSource())
	if lerr != nil {
		t.Fatal(lerr)
	}
	var all []int32
	for _, m := range files {
		all = append(all, m.Version)
	}
	schema, err := tenancy.KernelSchemaOf(all)
	if err != nil {
		t.Fatal(err)
	}
	dataSchema, err := data.KernelSchemaOf(all)
	if err != nil {
		t.Fatal(err)
	}
	got, err := schema.UnitFunctions()
	want, werr := dataSchema.UnitFunctions()
	if err != nil || werr != nil || len(got) != 3 || !maps.Equal(got, want) {
		t.Errorf("the functions of the check: %v (%v), the data layer's %v (%v)", got, err, want, werr)
	}
}

// An error that is not the check's refusal at commit is not taken for one (the refusal itself is the data layer's tests'); a
// transaction that was not bound for a unit is not one a unit may begin on; a guarded handle is a handle of its own.
func TestTheChecksOfAUnitAreTheDataLayers(t *testing.T) {
	if _, ok := tenancy.Unrecorded(errors.New("another")); ok {
		t.Error("another error was taken for a refusal at commit")
	}
	if tenancy.CheckedUnit(context.Background(), nil) {
		t.Error("no transaction was taken for one bound for a unit")
	}
	if tenancy.Guarded(nil, shut{}) == nil {
		t.Error("no guarded handle")
	}
}

// shut is a gate that lets nothing through.
type shut struct{}

func (shut) Enter() error { return errors.ErrUnsupported }
func (shut) Leave()       {}
