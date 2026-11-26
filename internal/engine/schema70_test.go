package engine

import (
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A change that several pipelines act on is claimed once for each pipeline, and then for the ref: a claim tried again
// is refused for every pipeline already claimed, and the ref moves once.
func TestPushIsClaimedOncePerPipeline(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	defer e.Close()
	if err := e.SeedRefs("demo", map[string]string{"refs/heads/main": "aaa"}, 1); err != nil {
		t.Fatal(err)
	}
	change := RefChange{Ref: "refs/heads/main", Old: "aaa", New: "bbb", SeenAt: 2, Spread: true}
	for try := 0; try < 2; try++ {
		for _, key := range []string{"release", "nightly"} {
			c := change
			c.Pipeline, c.More = key, true
			claimed, err := e.RecordPush("demo", c, PushDecision{Ref: c.Ref, SHA: "bbb", Outcome: "ignored"})
			if err != nil || claimed != (try == 0) {
				t.Fatalf("try %d, pipeline %s: claimed %v, %v", try, key, claimed, err)
			}
		}
		claimed, err := e.RecordPush("demo", change, PushDecision{Ref: change.Ref, SHA: "bbb", Outcome: "ignored"})
		if err != nil || claimed != (try == 0) {
			t.Fatalf("try %d, the ref: claimed %v, %v", try, claimed, err)
		}
	}
	// A later push of the ref forgets the claims of the earlier commit.
	next := RefChange{Ref: change.Ref, Old: "bbb", New: "ccc", SeenAt: 3, Spread: true}
	if ok, err := e.RecordPush("demo", next, PushDecision{Ref: next.Ref, SHA: "ccc", Outcome: "ignored"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM push_pipelines`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d claims are left, %v", n, err)
	}
}
