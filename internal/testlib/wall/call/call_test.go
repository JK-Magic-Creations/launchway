package call

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

type name string

func TestTheCollectorsAddEverythingAValueHolds(t *testing.T) {
	id := uuid.MustParse("00000000-0000-7000-8000-000000000001")
	text := "t"
	var got []string
	ID(&got, id)
	IDPtr(&got, &id)
	IDPtr(&got, nil)
	IDs(&got, []uuid.UUID{id})
	Text(&got, name("n"))
	TextPtr(&got, &text)
	TextPtr[string](&got, nil)
	Texts(&got, []string{"a", "b"})
	Bytes(&got, []byte("raw"))
	Each(&got, []string{"x", "y"}, func(dst *[]string, s string) { Text(dst, s) })
	Deref(&got, &text, func(dst *[]string, s string) { Text(dst, s+"!") })
	Deref[string](&got, nil, func(dst *[]string, s string) { Text(dst, s) })
	want := []string{id.String(), id.String(), id.String(), "n", "t", "a", "b", "raw", "x", "y", "t!"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestTuneCallsTheHookOnlyWhenThereIsOne(t *testing.T) {
	var seen []string
	v := 1
	Tune(nil, "Q", &v)
	Tune(func(query string, params any) {
		seen = append(seen, query)
		if p, ok := params.(*int); ok {
			*p = 2
		}
	}, "Q", &v)
	if v != 2 || !slices.Equal(seen, []string{"Q"}) {
		t.Fatalf("v %d, seen %v", v, seen)
	}
	if p := Ptr(5); *p != 5 {
		t.Fatal("Ptr")
	}
}

func TestATableMustHoldACallForEveryNameAndNothingElse(t *testing.T) {
	whole := Table[int]{Names: []string{"A", "B"}, Calls: []Call[int]{{Name: "A"}, {Name: "B"}}}
	if got := whole.Problems(); len(got) != 0 {
		t.Fatalf("a whole table: %v", got)
	}
	for name, tb := range map[string]Table[int]{
		"cut":        {Names: []string{"A", "B"}, Calls: []Call[int]{{Name: "A"}}},
		"extra":      {Names: []string{"A"}, Calls: []Call[int]{{Name: "A"}, {Name: "Z"}}},
		"empty":      {},
		"twice":      {Names: []string{"A", "A"}, Calls: []Call[int]{{Name: "A"}}},
		"two calls":  {Names: []string{"A"}, Calls: []Call[int]{{Name: "A"}, {Name: "A"}}},
		"names cut":  {Names: []string{"A"}, Calls: []Call[int]{{Name: "A"}, {Name: "B"}}},
		"only names": {Names: []string{"A"}},
	} {
		if len(tb.Problems()) == 0 {
			t.Errorf("%s: a broken table was accepted", name)
		}
	}
}

// Sealed has the shape the check of a sealed column holds a value to (its first byte is the version, its length at least the shortest envelope),
// and the key service reads it as an envelope; a value that did not parse would be empty.
func TestSealedHasTheShapeOfASealedValue(t *testing.T) {
	b := Sealed().Bytes()
	if len(b) != crypt.MinSealedBytes || b[0] != 1 {
		t.Fatalf("%d bytes that begin with %v, want %d that begin with 1", len(b), b[:min(len(b), 1)], crypt.MinSealedBytes)
	}
	if _, err := crypt.ParseSealed(b); err != nil {
		t.Errorf("it does not read as a sealed value: %v", err)
	}
}
