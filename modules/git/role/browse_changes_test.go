package role

import "testing"

// The id of a change is of the two versions of the file and of the name it had: the same change has the same id wherever it is read, and one
// that ends in other content, another mode or comes from another name has another.
func TestTheIdOfAChangeIsOfItsVersionsAndItsOldName(t *testing.T) {
	const from, to, other = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222", "3333333333333333333333333333333333333333"
	one := func(raw string) statusLine {
		t.Helper()
		got := parseRaw([]byte(raw))
		if len(got) != 1 || len(got[0].change) != 64 {
			t.Fatalf("%q reads as %+v", raw, got)
		}
		return got[0]
	}
	edit := ":100644 100644 " + from + " " + to + " M\x00a.go\x00"
	first := one(edit)
	if first.status != "M" || first.path != "a.go" || first.oldp != "" || first.change != one(edit).change {
		t.Errorf("an edit: %+v", first)
	}
	moved := one(":100644 100644 " + from + " " + to + " R090\x00old name.go\x00a.go\x00")
	if moved.status != "R" || moved.oldp != "old name.go" || moved.path != "a.go" {
		t.Errorf("a rename: %+v", moved)
	}
	seen := map[string]string{first.change: "the edit"}
	for name, change := range map[string]string{
		"other content":  one(":100644 100644 " + from + " " + other + " M\x00a.go\x00").change,
		"another mode":   one(":100644 100755 " + from + " " + to + " M\x00a.go\x00").change,
		"a rename":       moved.change,
		"another rename": one(":100644 100644 " + from + " " + to + " R090\x00older.go\x00a.go\x00").change,
	} {
		if before, ok := seen[change]; ok {
			t.Errorf("%s has the id of %s", name, before)
		}
		seen[change] = name
	}
}

// Several changes are read one after the other, and an answer that was cut in the middle of one gives none of it.
func TestTheChangesOfARawAnswerAreReadInTurn(t *testing.T) {
	const from, to = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
	edit := ":100644 100644 " + from + " " + to + " M\x00a.go\x00"
	both := parseRaw([]byte(edit + ":000000 100644 " + from + " " + to + " A\x00b.go\x00"))
	if len(both) != 2 || both[1].path != "b.go" || both[1].status != "A" {
		t.Errorf("two changes read as %+v", both)
	}
	if cut := parseRaw([]byte(":100644 100644 " + from + " " + to + " M")); len(cut) != 0 {
		t.Errorf("an answer that was cut reads as %+v", cut)
	}
}
