package data

import (
	"errors"
	"testing"
)

func mig(source string, version int32, name, sum string) Migration {
	return Migration{Source: source, Version: version, Name: name, Transactional: true, Checksum: sum}
}

func row(source string, version int32, name, sum string) applied {
	return applied{Source: source, Version: version, Name: name, Checksum: sum}
}

func TestPlanReturnsWhatIsNotAppliedInOrder(t *testing.T) {
	files := []Migration{mig("a", 1, "x", "1"), mig("a", 2, "y", "2"), mig("b", 1, "z", "3")}
	got, err := plan(files, []applied{row("a", 1, "x", "1")}, true)
	if err != nil || len(got) != 2 || got[0].Version != 2 || got[1].Source != "b" {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestPlanRefusesAMigrationAddedBehindTheLedger(t *testing.T) {
	files := []Migration{mig("a", 1, "x", "1"), mig("a", 2, "y", "2"), mig("a", 3, "z", "3")}
	_, err := plan(files, []applied{row("a", 1, "x", "1"), row("a", 3, "z", "3")}, true)
	if !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("got %v", err)
	}
}

func TestPlanLetsALaterSchemaBeAheadOnlyWhenNotStrict(t *testing.T) {
	files := []Migration{mig("a", 1, "x", "1")}
	rows := []applied{row("a", 1, "x", "1"), row("a", 2, "y", "2"), row("other", 1, "w", "9")}
	if _, err := plan(files, rows, true); !errors.Is(err, ErrMissing) {
		t.Errorf("strict: %v", err)
	}
	if got, err := plan(files, rows, false); err != nil || len(got) != 0 {
		t.Errorf("not strict: %v, %v", got, err)
	}
}

func TestFingerprintChangesWithAnyFile(t *testing.T) {
	a := []Migration{mig("a", 1, "x", "1")}
	b := []Migration{mig("a", 1, "x", "2")}
	first, again, other := Fingerprint(a), Fingerprint(a), Fingerprint(b)
	if first != again || first == other {
		t.Fatal("the fingerprint does not follow the files")
	}
}
