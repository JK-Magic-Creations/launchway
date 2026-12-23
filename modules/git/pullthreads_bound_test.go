package git_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// A page of threads is bounded by what its comments come to, not only by their number: a thread is never divided, the threads that do
// not fit are on the next page, and none is left out.
func TestAPageOfThreadsStopsAtItsBytes(t *testing.T) {
	s := newThreadServer(t)
	long := strings.Repeat("x", pulls.MaxComment)
	// The first thread is full of the longest comments, the second is large enough not to fit beside it.
	for _, comments := range []int{100, 30, 1} {
		made := s.comment(t, "bob", fmt.Sprintf(`{"head":%q,"body":%q}`, tipSource, long))
		expect(t, "a thread", made, 201)
		for range comments - 1 {
			s.w.clk.Advance(time.Minute) // past the limit on how fast one caller asks
			expect(t, "a reply", s.w.as(t, "bob", "POST", pullOne+"/threads/"+fmt.Sprint(made.body["id"])+"/comments", fmt.Sprintf(`{"body":%q}`, long)), 201)
		}
	}
	held := func(v any) int { return len(itemsOf(t, object(t, v)["comments"])) }
	first := s.w.as(t, "bob", "GET", pullOne+"/threads", "")
	expect(t, "the first page", first, 200)
	if got := items(t, first); len(got) != 1 || held(got[0]) != 100 {
		t.Fatalf("the first page holds %d threads", len(got))
	}
	cursor, ok := first.body["next_cursor"].(string)
	if !ok || cursor == "" {
		t.Fatal("the first page names no next one")
	}
	second := s.w.as(t, "bob", "GET", pullOne+"/threads?cursor="+cursor, "")
	expect(t, "the second page", second, 200)
	if got := items(t, second); len(got) != 2 || held(got[0]) != 30 || held(got[1]) != 1 || second.body["next_cursor"] != nil {
		t.Errorf("the second page holds %d threads, next %v", len(got), second.body["next_cursor"])
	}
}
