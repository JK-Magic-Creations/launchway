package work

import "testing"

// LowerBlockSearch lowers the limits of the search for a cycle among blocks links.
func LowerBlockSearch(t *testing.T, nodes, perItem int) {
	t.Helper()
	old := search
	search.nodes, search.perItem = nodes, perItem
	t.Cleanup(func() { search = old })
}

// LowerDecisionList lowers the most decision records one list or export returns.
func LowerDecisionList(t *testing.T, n int) {
	t.Helper()
	old := decisionListCeiling
	decisionListCeiling = n
	t.Cleanup(func() { decisionListCeiling = old })
}
