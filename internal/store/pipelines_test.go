package store

import "testing"

func TestPipelineKeyOrder(t *testing.T) {
	a, b, c := PipelineKey{"a", ""}, PipelineKey{"a", "nightly"}, PipelineKey{"b", ""}
	if !a.Less(b) || !b.Less(c) || c.Less(a) || a.Less(a) {
		t.Fatal("pipelines are ordered by Repository, then file")
	}
}
