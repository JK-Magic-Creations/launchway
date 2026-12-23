package git_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// The rules of one repository, and the Organization's own, are read by an index that names the place, however many rules the other
// repositories of the Organization have: each new repository has one.
func TestTheRulesOfAPlaceAreReadWithoutTheRulesOfOtherPlaces(t *testing.T) {
	w := newWorld(t)
	const repositories = 300
	first := w.mustCreate(t, w.a, "rules-000")
	for i := 1; i < repositories; i++ {
		w.mustCreate(t, w.a, fmt.Sprintf("rules-%03d", i))
	}
	testlib.Analyze(t, w.url, "git.ref_rules")
	lit := func(s string) string { return "'" + s + "'::uuid" }
	org, repo, start := lit(w.a.Organization().ID().String()), lit(first.ID.String()), lit(uuid.Nil.String())
	for _, c := range []struct {
		query string
		args  []string
	}{
		{"listRefRules", []string{org, repo, start, "20"}},
		{"countRefRules", []string{org, repo}},
		{"listOrgRefRules", []string{org, start, "20"}},
		{"countOrgRefRules", []string{org}},
		{"refRulesOf", []string{"1000", org, repo}},
	} {
		p := testlib.ExplainGenericBound(t, w.url, w.a.Organization().ID().String(), "modules/git/gitdb", c.query, c.args...)
		// The rules of the one repository are one row, and the Organization has none of its own.
		if len(p.SeqScans) != 0 || p.Read > 2 || p.Discarded != 0 {
			t.Errorf("%s reads %d rows and throws %d away (tables read whole: %v), want only the rules of its place; %v", c.query, p.Read, p.Discarded, p.SeqScans, p.IndexConds)
		}
		if c.query != "refRulesOf" && strings.HasSuffix(c.query, "OrgRefRules") == strings.Contains(strings.Join(p.IndexConds, " "), "repository_id") {
			t.Errorf("%s: the index conditions are %v", c.query, p.IndexConds)
		}
	}
}
