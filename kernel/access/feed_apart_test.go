package access_test

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// stuckRecorder holds the write of an entry of the use of a token until it is released, as a slow database would.
type stuckRecorder struct {
	access.Recorder
	once           sync.Once
	stuck, release chan struct{}
}

func (r *stuckRecorder) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if e.Kind == access.KindTokenUsed {
		r.once.Do(func() { close(r.stuck) })
		select {
		case <-r.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return r.Recorder.Record(ctx, tx, scope, e)
}

// The cache of credentials is trusted only while the feed is read, so the housekeeping of a server, however long it takes, does not
// hold up the next read of the feed.
func TestSlowHousekeepingDoesNotDelayTheFeed(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	slow := &stuckRecorder{Recorder: tw.w.rec, stuck: make(chan struct{}), release: make(chan struct{})}
	b := tw.w.serverRecording(slow)
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	if r := b.do(newBrowser("192.0.2.60"), "GET", membersPath, nil, as(m)...); r.status != 200 {
		t.Fatalf("the use of the token: %d %s", r.status, r.body)
	}
	tw.w.clk.Advance(time.Hour) // the hour of that use has closed, so the write of it makes an entry
	b.run()
	t.Cleanup(func() { close(slow.release) })
	// second moves time by a second and says whether the server read its feed.
	second := func() bool {
		tw.w.clk.Advance(time.Second)
		b.pacer.Advance(time.Second)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		select {
		case err := <-b.polls:
			if err != nil {
				t.Fatalf("a read of the feed failed: %v", err)
			}
		case <-ctx.Done():
			return false
		}
		return true
	}
	stuck := func() bool {
		select {
		case <-slow.stuck:
			return true
		default:
			return false
		}
	}
	// Move time until the write of the use is held; from then on the feed must be read at every second as before.
	read := true
	for n := 0; read && !stuck(); n++ {
		if n == 2000 {
			t.Fatal("the use of the token was not written")
		}
		read = second()
		runtime.Gosched()
	}
	for n := 0; read && n < 5; n++ {
		read = second()
	}
	if !read {
		t.Fatalf("the feed was not read while the housekeeping was held up (the write of the use is held: %t)", stuck())
	}
}
