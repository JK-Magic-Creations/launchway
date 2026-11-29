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

// The export of decision records says when it was cut, and the list records the cut.
func TestTheDecisionExportSaysWhenItWasCut(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	for i := 0; i < 3; i++ {
		d := mustCreate(t, s, ada, work.NewItem{Title: fmt.Sprintf("decide %d", i), Type: work.TypeDecision})
		if _, err := s.AcceptDecision(ctx, ada, d.Ref, "yes"); err != nil {
			t.Fatal(err)
		}
	}
	files, err := s.ExportDecisions(ctx, ada, "", "docs/decisions")
	if err != nil || len(files) != 3 {
		t.Fatalf("an export that fits: %d files, %v", len(files), err)
	}
	work.LowerDecisionList(t, 2)
	cctx, cuts := work.WithCuts(ctx)
	files, err = s.ExportDecisions(cctx, ada, "", "docs/decisions")
	if err != nil || len(files) != 3 { // two decisions and the note
		t.Fatalf("a cut export: %d files, %v", len(files), err)
	}
	if last := files[len(files)-1]; last.Path != "docs/decisions/TRUNCATED.md" {
		t.Errorf("the export does not say it was cut: last file %s", last.Path)
	}
	if len(cuts.List()) == 0 {
		t.Error("the cut was not recorded")
	}
	cctx, cuts = work.WithCuts(ctx)
	if rows, err := s.ListDecisions(cctx, ada, nil, "", ""); err != nil || len(rows) != 2 || len(cuts.List()) != 1 {
		t.Errorf("a cut list: %d rows, cuts %v, %v", len(rows), cuts.List(), err)
	}
}
