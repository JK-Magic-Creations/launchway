package pattern

import "testing"

// What a pattern of the scope of a grant covers: the server and the Station both ask Scope, so this is what both do.
func TestAStarOfAScopeStaysWithinOnePartOfTheName(t *testing.T) {
	for p, c := range map[string]struct{ covers, not []string }{
		"refs/heads/main":       {[]string{"refs/heads/main"}, []string{"refs/tags/main", "refs/heads/main2"}},
		"refs/heads/release/*":  {[]string{"refs/heads/release/1"}, []string{"refs/heads/release", "refs/heads/release/1/2"}},
		"refs/heads/release/**": {[]string{"refs/heads/release/1"}, []string{"refs/heads/release", "refs/heads/release/1/2"}},
		"refs/**":               {[]string{"refs/heads"}, []string{"refs/heads/main"}},
		"refs/tags/v[0-9]*":     {[]string{"refs/tags/v1.2"}, []string{"refs/tags/vx", "refs/tags/v1/2"}},
		"refs/heads/[":          {nil, []string{"refs/heads/[", "refs/heads/a"}},
		// A range in brackets never takes a slash, whatever it says.
		"refs/heads/release[^0-9]*": {[]string{"refs/heads/release-next"}, []string{"refs/heads/release/evil"}},
		"refs/tags/v[.-9]*":         {[]string{"refs/tags/v.1"}, []string{"refs/tags/v/x"}},
		"team[^a-z]prod":            {[]string{"team-prod"}, []string{"team/prod"}},
		"refs/heads/x[^/]":          {[]string{"refs/heads/xy"}, []string{"refs/heads/x/"}},
	} {
		for _, name := range c.covers {
			if !Scope(p, name) {
				t.Errorf("%q does not cover %q", p, name)
			}
		}
		for _, name := range c.not {
			if Scope(p, name) {
				t.Errorf("%q covers %q", p, name)
			}
		}
	}
	if CheckScope("refs/heads/*") != nil || CheckScope("refs/heads/[") == nil {
		t.Error("CheckScope does not tell a pattern from what is not one")
	}
}
