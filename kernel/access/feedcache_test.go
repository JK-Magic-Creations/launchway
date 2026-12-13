package access

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// memory is a cache that has read the feed once, at the fake clock's time.
func memory(t *testing.T) (*cache, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC))
	c := newCache(clk)
	c.apply(nil, 100, clk.Now(), clk.Now(), false)
	return c, clk
}

func sessionOf(operator uuid.UUID, clk *clock.Fake, readXmin int64) cached {
	now := clk.Now()
	return cached{operator: operator, expiresAt: now.Add(SessionLife), lastSeen: now, lastStored: now, readAt: now, readXmin: readXmin}
}

// A session the feed said ended is not kept by a read of the database that ran at the same time: its snapshot may predate the end.
func TestASessionTheFeedEndedIsNotKeptByARead(t *testing.T) {
	c, clk := memory(t)
	id, operator := uuid.New(), uuid.New()
	epoch := c.begin()
	c.apply([]accessdb.ReadFeedRow{{ID: uuid.New(), Txid: 120, Kind: feedSession, SessionID: &id}}, 110, clk.Now(), clk.Now(), false)
	c.put(id, sessionOf(operator, clk, 105), epoch)
	if _, ok := c.get(id); ok {
		t.Error("a session the feed ended was kept")
	}
}

// A session of an operator whose every session the feed said ended is not kept by a read whose snapshot may not have seen that
// end, and is kept by one that saw it.
func TestASessionOfAnEndedOperatorIsKeptOnlyByAReadThatSawTheEnd(t *testing.T) {
	c, clk := memory(t)
	operator := uuid.New()
	c.apply([]accessdb.ReadFeedRow{{ID: uuid.New(), Txid: 120, Kind: feedOperator, OperatorID: &operator}}, 110, clk.Now(), clk.Now(), false)
	before, after := uuid.New(), uuid.New()
	epoch := c.begin()
	c.put(before, sessionOf(operator, clk, 120), epoch)
	c.put(after, sessionOf(operator, clk, 121), epoch)
	if _, ok := c.get(before); ok {
		t.Error("a session read in a snapshot that may not have seen its operator's end was kept")
	}
	if _, ok := c.get(after); !ok {
		t.Error("a session read after its operator's end was not kept")
	}
}

// The first read of the feed empties the memory: a session read before it may predate a row below its snapshot's xmin, which
// no read finds.
func TestTheFirstReadOfTheFeedEmptiesTheMemory(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC))
	c := newCache(clk)
	id := uuid.New()
	c.put(id, sessionOf(uuid.New(), clk, 90), c.begin())
	c.apply(nil, 100, clk.Now(), clk.Now(), false)
	if _, ok := c.get(id); ok {
		t.Error("a session read before the first read of the feed was kept")
	}
}

// A read of the feed that found more rows than it read empties the memory: a row it did not read may end a session it holds.
func TestAReadOfTheFeedThatOverflowsEmptiesTheMemory(t *testing.T) {
	c, clk := memory(t)
	id := uuid.New()
	c.put(id, sessionOf(uuid.New(), clk, 100), c.begin())
	if _, ok := c.get(id); !ok {
		t.Fatal("a session was not kept")
	}
	c.apply(nil, 110, clk.Now(), clk.Now(), true)
	if _, ok := c.get(id); ok {
		t.Error("a session was kept through a read that left rows unread")
	}
}
