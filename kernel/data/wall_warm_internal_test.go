package data

import "testing"

// The bodies the start-up check compares the database's functions with are read once, and are the ones the last applied migration
// that writes each function wrote.
func TestTheUnitFunctionBodiesReadOnceAreTheLastAppliedMigrationsOwn(t *testing.T) {
	files, err := Load(KernelSource())
	if err != nil {
		t.Fatal(err)
	}
	var recorded []int32
	for _, m := range files {
		recorded = append(recorded, m.Version)
	}
	k, err := KernelSchemaOf(recorded)
	if err != nil {
		t.Fatal(err)
	}
	got, err := k.UnitFunctions()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range UnitFunctionNames() {
		var want string
		for _, m := range files {
			if body, ok := functionBody(m.SQL, name); ok {
				want = body
			}
		}
		if want == "" || got[name] != want {
			t.Errorf("kernel.%s: the body read once differs from the last migration's own", name)
		}
	}
}
