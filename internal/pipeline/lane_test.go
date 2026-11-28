package pipeline

import "testing"

func TestUrgentSteps(t *testing.T) {
	p, err := Parse([]byte("pipeline: demo\nsteps:\n  build: {image: x, run: y}\n  ok:\n    kind: approval\n    message: Ship it?\n    needs: build\n  after: {image: x, run: y, needs: ok}\n  later: {image: x, run: y, needs: after}\n  test: {image: x, run: y, needs: build}\n"))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"build": false, "ok": true, "after": true, "later": false, "test": false} {
		if got := p.Urgent(p.Step(id)); got != want {
			t.Errorf("%s: urgent %v, want %v", id, got, want)
		}
	}
	if p.Urgent(nil) {
		t.Error("a missing step is urgent")
	}
}
