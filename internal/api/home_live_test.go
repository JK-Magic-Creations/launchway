package api

import (
	"net/http"
	"slices"
	"testing"
	"time"
)

// Notices reach only the people who may read the Flight, say what changed (not the thing), and a Clearance notice
// follows a Flight that began to wait.
func TestNoticesAreFilteredByWhatThePersonMaySee(t *testing.T) {
	e := setupAuth(t, envOpts{ping: 50 * time.Millisecond})
	streams := map[string]*sse{}
	for _, user := range []string{"nobody", "vic", "dana", "ada"} {
		streams[user] = e.signIn(t, user).stream(t, e.srv.URL+"/api/v1/stream?notices=1")
		if streams[user].status != http.StatusOK {
			t.Fatalf("%s: %d", user, streams[user].status)
		}
	}
	e.startRun(t, "pay-api")
	e.startRun(t, "web")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(streams["ada"].seen()) < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	for user, want := range map[string]string{"vic": "notice pay-api", "dana": "notice web"} {
		got := slices.Compact(slices.Sorted(slices.Values(streams[user].seen())))
		if !slices.Equal(got, []string{want}) {
			t.Errorf("%s saw %v, want only %q", user, got, want)
		}
	}
	if got := streams["nobody"].seen(); len(got) != 0 {
		t.Errorf("a person who may see nothing was told %v", got)
	}
	if got := slices.Compact(slices.Sorted(slices.Values(streams["ada"].seen()))); !slices.Equal(got, []string{"notice pay-api", "notice web"}) {
		t.Errorf("ada saw %v", got)
	}
}

// A person holds a few channels; the next is turned away with a time to try again, and the page falls back to reading.
func TestNoticeChannelsAreBounded(t *testing.T) {
	e := setupAuth(t, envOpts{ping: time.Minute})
	ada := e.signIn(t, "ada")
	for i := 0; i < noticesPerPerson; i++ {
		if s := ada.stream(t, e.srv.URL+"/api/v1/stream?notices=1"); s.status != http.StatusOK {
			t.Fatalf("channel %d: %d", i+1, s.status)
		}
	}
	if s := ada.stream(t, e.srv.URL+"/api/v1/stream?notices=1"); s.status != http.StatusTooManyRequests {
		t.Errorf("one channel too many: %d", s.status)
	}
	if s := e.signIn(t, "vic").stream(t, e.srv.URL+"/api/v1/stream?notices=1"); s.status != http.StatusOK {
		t.Errorf("another person is not held back by ada's channels: %d", s.status)
	}
}

func TestNoticeCountsGiveBackWhatTheyTake(t *testing.T) {
	n := &noticeCounts{person: map[string]int{}}
	r1, ok1 := n.take("a", 1, 2)
	_, ok2 := n.take("a", 1, 2)
	r3, ok3 := n.take("b", 1, 2)
	_, ok4 := n.take("c", 1, 2)
	if !ok1 || ok2 || !ok3 || ok4 {
		t.Fatalf("takes: %v %v %v %v", ok1, ok2, ok3, ok4)
	}
	r1()
	r1() // twice is once
	r3()
	if n.total != 0 || len(n.person) != 0 {
		t.Errorf("not given back: %+v", n)
	}
}
