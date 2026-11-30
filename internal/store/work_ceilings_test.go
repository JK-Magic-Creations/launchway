package store_test

import (
	"fmt"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Every read of the work tables that stops at a ceiling says so (more), and a read that fits does not. The ceilings are lowered
// to 2 and the Organization holds 3 of everything.

func seedCeilings(t *testing.T, p pathBaseTest) {
	t.Helper()
	base := string(p.a.ID())
	run := func(q string, a ...any) {
		t.Helper()
		// The rows are one Organization's: on PostgreSQL the transaction is bound to it, as the product's own writes are
		// (once row-level security is on, a statement on a bare connection of such a role is refused).
		tx, err := p.env.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if p.env.PG {
			if _, err := tx.Exec(`SELECT set_config('app.base_id', ?, true)`, base); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := tx.Exec(q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	number := 0
	for i := 1; i <= 3; i++ {
		run(`INSERT INTO work_scopes(base_id, scope_kind, scope_id, prefix, next_number, settings, created_at) VALUES(?,?,?,?,?,?,?)`, base, "project", fmt.Sprintf("acme/p%d", i), fmt.Sprintf("P%d", i), 1, "{}", 1)
		item := func(id, scope, parent, milestone string, conf int) {
			number++
			run(`INSERT INTO work_items(base_id, id, scope_kind, scope_id, number, title, parent_id, milestone_id, confidential, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,1,1)`,
				base, id, "project", scope, number, "t "+id, parent, milestone, conf)
		}
		// Three confidential items whose ids sort before the public ones, then three public.
		item(fmt.Sprintf("a-conf-%d", i), "acme/x", "", "", 1)
		item(fmt.Sprintf("b-open-%d", i), "acme/x", "", "m1", 0)
		item(fmt.Sprintf("kid-%d", i), fmt.Sprintf("acme/p%d", i), "b-open-1", "", 0)
		for _, id := range []string{fmt.Sprintf("a-conf-%d", i), fmt.Sprintf("b-open-%d", i)} {
			run(`INSERT INTO work_events(item_id, at, actor, actor_kind, via, kind, data) VALUES(?,?,?,?,?,?,?)`, id, i, "ada", "person", "api", "created", `{"state":"backlog"}`)
		}
		run(`INSERT INTO work_watchers(base_id, item_id, who) VALUES(?,?,?)`, base, "b-open-1", fmt.Sprintf("w%d", i))
		run(`INSERT INTO work_links(base_id, id, from_id, to_id, kind, created_by, created_at) VALUES(?,?,?,?,?,?,?)`, base, fmt.Sprintf("l%d", i), "b-open-1", fmt.Sprintf("b-open-%d", i), "blocks", "ada", i)
		run(`INSERT INTO work_comments(base_id, id, item_id, author, body, created_at) VALUES(?,?,?,?,?,?)`, base, fmt.Sprintf("c%d", i), "b-open-1", "ada", "hi", i)
		run(`INSERT INTO work_comment_edits(base_id, comment_id, rev, body, edited_by, at) VALUES(?,?,?,?,?,?)`, base, "c1", i, "earlier", "ada", i)
		run(`INSERT INTO work_code_links(base_id, id, item_id, kind, repo, ref, created_at, updated_at) VALUES(?,?,?,?,?,?,1,1)`, base, fmt.Sprintf("k%d", i), "b-open-1", "commit", "acme/shop", fmt.Sprintf("r%d", i))
		run(`INSERT INTO work_code_links(base_id, id, item_id, kind, repo, ref, created_at, updated_at) VALUES(?,?,?,?,?,?,1,1)`, base, fmt.Sprintf("kk%d", i), fmt.Sprintf("b-open-%d", i), "commit", "acme/shop", "same")
		run(`INSERT INTO work_sprint_items(sprint_id, item_id, estimate_milli, added_at, committed, completed) VALUES('sp1',?,0,1,0,0)`, fmt.Sprintf("b-open-%d", i))
		run(`INSERT INTO work_usage(agent, item_id, at, tokens, cents, seconds, note) VALUES('x',?,1,1,?,1,'')`, fmt.Sprintf("kid-%d", i), i)
		run(`INSERT INTO work_decisions(base_id, item_id, status, answer, superseded_by, superseded_at) VALUES(?,?,?,?,?,?)`, base, fmt.Sprintf("kid-%d", i), "superseded", "", "b-open-1", i)
	}
}

func TestEveryReadThatStopsAtACeilingSaysSo(t *testing.T) {
	p := openPathBases(t)
	seedCeilings(t, p)
	w := p.env.WorkOf(p.a)
	count := func(n *int) func(store.Row) error { return func(store.Row) error { *n++; return nil } }
	type read struct {
		name string
		run  func(limit int) (got int, more bool, err error)
	}
	reads := []read{
		{"Scopes", func(limit int) (int, bool, error) { s, m, err := w.Scopes(false); return len(s), m, err }},
		{"ItemStateEvents", func(limit int) (n int, m bool, err error) {
			m, err = w.ItemStateEvents("project", "acme/x", true, count(&n))
			return
		}},
		{"ItemDescendants", func(limit int) (n int, m bool, err error) { m, err = w.ItemDescendants("b-open-1", count(&n)); return }},
		{"ItemsOfMilestone", func(limit int) (n int, m bool, err error) { m, err = w.ItemsOfMilestone("m1", count(&n)); return }},
		{"WatchersOf", func(limit int) (int, bool, error) { s, m, err := w.WatchersOf("b-open-1"); return len(s), m, err }},
		{"BlockerRows", func(limit int) (n int, m bool, err error) {
			m, err = w.BlockerRows([]string{"b-open-1", "b-open-2", "b-open-3"}, count(&n))
			return
		}},
		{"SprintItemStates", func(limit int) (n int, m bool, err error) { m, err = w.SprintItemStates("sp1", count(&n)); return }},
		{"SprintItemRows", func(limit int) (n int, m bool, err error) { m, err = w.SprintItemRows("sp1", count(&n)); return }},
		{"SprintProgressRows", func(limit int) (n int, m bool, err error) { m, err = w.SprintProgressRows("sp1", count(&n)); return }},
		{"UsageByScope", func(limit int) (n int, m bool, err error) { m, err = w.UsageByScope(count(&n)); return }},
		{"DecisionsSuperseded", func(limit int) (int, bool, error) {
			s, m, err := w.DecisionsSuperseded("b-open-1")
			return len(s), m, err
		}},
		{"CommentsOf", func(limit int) (n int, m bool, err error) {
			m, err = w.CommentsOf("b-open-1", limit, count(&n))
			return
		}},
		{"CommentEdits", func(limit int) (n int, m bool, err error) { m, err = w.CommentEdits("c1", limit, count(&n)); return }},
		{"LinksOf", func(limit int) (n int, m bool, err error) { m, err = w.LinksOf("b-open-1", limit, count(&n)); return }},
		{"LinkBlocks", func(limit int) (int, bool, error) {
			s, m, err := w.LinkBlocks("b-open-1", limit)
			return len(s), m, err
		}},
		{"CodeLinksOf", func(limit int) (n int, m bool, err error) {
			m, err = w.CodeLinksOf("b-open-1", limit, count(&n))
			return
		}},
		{"CodeLinkItems", func(limit int) (int, bool, error) {
			s, m, err := w.CodeLinkItems("commit", "acme/shop", "same", limit)
			return len(s), m, err
		}},
	}
	// Some of these hold 3 and one is a pair of three (descendants are 3 kids plus none below; blockers 3; and so on): all ask for
	// the same ceiling, 2, except the ones that take a limit, which are given 2 above.
	t.Run("fitting", func(t *testing.T) {
		for _, r := range reads {
			if n, more, err := r.run(4); err != nil || more {
				t.Errorf("%s with the real ceiling: %d rows, more=%v, %v", r.name, n, more, err)
			}
		}
	})
	t.Run("lowered", func(t *testing.T) {
		store.LowerWorkCeilings(t, 2)
		for _, r := range reads {
			n, more, err := r.run(2)
			if err != nil || !more || n != 2 {
				t.Errorf("%s stopped at its ceiling of 2: %d rows, more=%v, %v (want 2 rows and more)", r.name, n, more, err)
			}
		}
	})
}

// The history a chart is built from leaves out confidential items in the read itself, so that no ceiling can let them past.
func TestStateEventsOfConfidentialItemsAreNotReadForOthersEvenPastTheCeiling(t *testing.T) {
	p := openPathBases(t)
	seedCeilings(t, p)
	w := p.env.WorkOf(p.a)
	store.LowerWorkCeilings(t, 3)
	var ids []string
	more, err := w.ItemStateEvents("project", "acme/x", false, func(r store.Row) error {
		var id, kind, data string
		var at int64
		if err := r.Scan(&id, &at, &kind, &data); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	})
	if err != nil || more || len(ids) != 3 {
		t.Fatalf("the public history: %v more=%v %v", ids, more, err)
	}
	for _, id := range ids {
		if id[:6] == "a-conf" {
			t.Errorf("the history of a confidential item (%s) was read for a reader who may not see it", id)
		}
	}
}
