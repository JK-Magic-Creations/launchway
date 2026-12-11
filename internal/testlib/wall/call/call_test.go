package call

import (
	"slices"
	"testing"

	"github.com/google/uuid"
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
