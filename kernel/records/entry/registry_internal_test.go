package entry

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// Once the registry is frozen, making a row takes no lock on it: a row is made while something else holds the registry's lock for
// writing. (A row that waited for the lock would not be made before the test gives up and lets the lock go.)
func TestAFrozenRegistryIsReadWithoutItsLock(t *testing.T) {
	reg := NewRegistry()
	reg.Freeze()
	m := Maker{Registry: reg, Clock: clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)), NewID: uuid.NewV7}
	ctx := WithActor(t.Context(), Actor{Kind: ActorSystem, Via: ViaJob})
	org := uuid.MustParse("0192a3b4-0000-7000-8000-000000000001")

	reg.mu.Lock()
	task := spawn.Go(ctx, "make a row", func(ctx context.Context) error {
		_, err := m.Row(ctx, org, Entry{Kind: CallKind, Target: TargetOfCall(org)})
		return err
	})
	waited, stop := context.WithTimeout(t.Context(), 10*time.Second)
	err := task.Wait(waited)
	stop()
	reg.mu.Unlock()
	if err != nil {
		t.Errorf("a row was not made while the registry's lock was held: %v", err)
	}
	if werr := task.Wait(t.Context()); werr != nil {
		t.Fatal(werr)
	}
}

// A declaration keeps its own copy of the facts it was given: the caller's slice changed afterwards changes nothing.
func TestADeclarationKeepsItsOwnFields(t *testing.T) {
	reg := NewRegistry()
	fields := []Field{{Name: "store", Type: FieldString}}
	if err := reg.Declare("blob", Spec{Kind: "blob.object.kept", Explain: "An object was kept.", Fields: fields}); err != nil {
		t.Fatal(err)
	}
	fields[0] = Field{Name: "other", Type: FieldBool}
	spec, ok := reg.Lookup("blob.object.kept")
	if !ok || spec.Fields[0].Name != "store" {
		t.Errorf("the declaration changed with the caller's slice: %+v", spec.Fields)
	}
}
