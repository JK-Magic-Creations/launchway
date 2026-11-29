package work_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/work"
)

// A link that would close a cycle must not get through because the search for one stopped at a limit: the link is refused.
func TestABlocksLinkIsRefusedWhenTheSearchForACycleCannotFinish(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	var it []*work.Item
	for i := 0; i < 6; i++ {
		it = append(it, mustCreate(t, s, ada, work.NewItem{Title: fmt.Sprintf("item %d", i)}))
	}
	for i := 0; i < 4; i++ {
		if _, err := s.AddLink(ctx, ada, it[i].Ref, work.LinkBlocks, it[i+1].Ref); err != nil {
			t.Fatal(err)
		}
	}
	// Control: with the real limits an unrelated item may block the head of the chain.
	l, err := s.AddLink(ctx, ada, it[5].Ref, work.LinkBlocks, it[0].Ref)
	if err != nil {
		t.Fatalf("a link that closes no cycle was refused at the real limits: %v", err)
	}
	if err := s.RemoveLink(ctx, ada, l.ID); err != nil {
		t.Fatal(err)
	}
	t.Run("too many items to visit", func(t *testing.T) {
		work.LowerBlockSearch(t, 3, work.MaxLinksPerItem)
		_, err := s.AddLink(ctx, ada, it[5].Ref, work.LinkBlocks, it[0].Ref)
		wantErr(t, err, "too long to check for a cycle")
	})
	t.Run("one item blocks too many", func(t *testing.T) {
		work.LowerBlockSearch(t, 5000, 0)
		_, err := s.AddLink(ctx, ada, it[5].Ref, work.LinkBlocks, it[0].Ref)
		wantErr(t, err, "too many to check for a cycle")
	})
}
