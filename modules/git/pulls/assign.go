package pulls

import (
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/owners"
)

// The ways of choosing reviewers when a pull request is ready for review.
const (
	// AssignOwners asks every owner of the changed files.
	AssignOwners = "owners"
	// AssignRoundRobin asks one person for each file's owners, by turns.
	AssignRoundRobin = "round_robin"
	// AssignLeastLoaded asks the owner with the fewest open requests.
	AssignLeastLoaded = "least_loaded"
)

// ValidAssignMode says a repository's setting names a way ("" means not at all).
func ValidAssignMode(mode string) bool {
	switch mode {
	case "", AssignOwners, AssignRoundRobin, AssignLeastLoaded:
		return true
	}
	return false
}

// Pick is what choosing reviewers needs.
type Pick struct {
	Mode   string
	Number int
	Author string
	// Done are the people who need no request: those who reviewed and those already asked. The author is always one.
	Done map[string]bool
	// Groups are the groups already asked.
	Groups []string
	// Files are the owners of the changed files, in order.
	Files []owners.FileOwners
	// Load says how many open review requests a person has (used by AssignLeastLoaded).
	Load func(person string) int
}

// Reviewers says who to ask: people, and groups (a group owner is always asked as a group). It never asks the author or a
// person in Done, and asks for no pull request that is a draft or whose title marks work in progress (the caller checks that
// with Eligible). The choice is repeatable: the same input gives the same answer.
func Reviewers(in Pick) (people, groups []string) {
	picked := map[string]bool{}
	load := map[string]int{}
	for _, f := range in.Files {
		cands, covered, fileGroups := splitOwners(in, f.Owners, picked)
		for _, g := range fileGroups {
			if !slices.Contains(groups, g) {
				groups = append(groups, g)
			}
		}
		if covered && in.Mode != AssignOwners || len(cands) == 0 {
			continue
		}
		if in.Mode == AssignOwners {
			for _, c := range cands {
				picked[c] = true
				people = append(people, c)
			}
			continue
		}
		pick := pickOne(in, cands, load)
		picked[pick] = true
		load[pick]++
		people = append(people, pick)
	}
	return people, groups
}

// splitOwners sorts the owners of one file: the people who could be asked, whether one of them is already involved (so the file is
// covered), and the groups not yet asked.
func splitOwners(in Pick, fileOwners []string, picked map[string]bool) (cands []string, covered bool, groups []string) {
	for _, o := range fileOwners {
		if g, ok := strings.CutPrefix(o, owners.GroupPrefix); ok {
			if !slices.Contains(in.Groups, g) {
				groups = append(groups, g)
			}
			covered = true
			continue
		}
		switch {
		case picked[o] || (in.Done[o] && o != in.Author):
			covered = true // one of this file's owners is already involved
		case o != in.Author:
			cands = append(cands, o)
		}
	}
	return cands, covered, groups
}

// pickOne chooses one of the candidates: by turns of the pull request's number, or the one with the fewest open requests.
func pickOne(in Pick, cands []string, load map[string]int) string {
	pick := cands[in.Number%len(cands)]
	if in.Mode != AssignLeastLoaded || in.Load == nil {
		return pick
	}
	best := -1
	for _, c := range cands {
		if _, ok := load[c]; !ok {
			load[c] = in.Load(c)
		}
		if best < 0 || load[c] < best {
			best, pick = load[c], c
		}
	}
	return pick
}

// Eligible says a pull request may be given reviewers by the rule: it is open, ready (not a draft, no work-in-progress title)
// and the repository's setting names a way.
func Eligible(p PullRequest, mode string) bool {
	return mode != "" && p.State == Open && !p.Draft && !IsWIP(p.Title)
}
