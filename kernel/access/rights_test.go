package access

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// The memory of rights holds at most its budget: past it, the rights used least recently go first, and a right read before a drop
// is not kept.
func TestTheMemoryOfRightsKeepsItsBudget(t *testing.T) {
	now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	r := newRights(3 * rightSize)
	keys := make([]memberKey, 5)
	for i := range keys {
		keys[i] = memberKey{org: uuid.New(), member: uuid.New()}
		r.put(&right{key: keys[i], role: RoleOwner, readAt: now}, r.epoch)
	}
	if r.order.Len() != 3 {
		t.Fatalf("%d rights kept for a budget of three", r.order.Len())
	}
	if _, ok := r.get(keys[0], now); ok {
		t.Error("the right used least recently is still kept")
	}
	if role, ok := r.get(keys[4], now); !ok || role != RoleOwner {
		t.Error("the right used last is gone")
	}
	stale := r.epoch
	r.dropOrg(keys[4].org)
	r.put(&right{key: keys[4], role: RoleOwner, readAt: now}, stale)
	if _, ok := r.get(keys[4], now); ok {
		t.Error("a right read before a drop was kept")
	}
}
