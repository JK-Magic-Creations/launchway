package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
)

// quality/rls-packages.json lists the test packages whose walled databases carry row-level security (internal/testdb). It
// grows and never shrinks: a package that has its statements bound to an Organization keeps the policies on, the mirror image
// of the quarantine list, which only shrinks. It is checked with the same base copy mechanism.

const rlsListPath = "quality/rls-packages.json"

type rlsList struct {
	Comment  string   `json:"comment"`
	Packages []string `json:"packages"`
}

func readRLS(raw []byte) (rlsList, error) {
	var l rlsList
	if err := json.Unmarshal(raw, &l); err != nil {
		return l, err
	}
	return l, nil
}

// checkRLS checks the list is well formed, sorted, names packages with database tests, and (with a base copy) lost none.
func checkRLS(base string) ([]string, error) {
	raw, err := os.ReadFile(rlsListPath)
	if err != nil {
		return nil, err
	}
	l, err := readRLS(raw)
	if err != nil {
		return []string{fmt.Sprintf("%s does not parse: %v", rlsListPath, err)}, nil
	}
	pk, err := packagesWithTests()
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, p := range pk {
		known[p.Rel] = p.Database
	}
	var out []string
	if !sort.StringsAreSorted(l.Packages) {
		out = append(out, rlsListPath+" is not sorted")
	}
	seen := map[string]bool{}
	for _, p := range l.Packages {
		if seen[p] {
			out = append(out, fmt.Sprintf("%s names %s twice", rlsListPath, p))
		}
		seen[p] = true
		if !known[p] {
			out = append(out, fmt.Sprintf("%s lists %s, which is not a package with database tests", rlsListPath, p))
		}
	}
	if base != "" {
		old, err := os.ReadFile(base)
		if err != nil {
			return nil, fmt.Errorf("the base copy of %s: %w", rlsListPath, err)
		}
		ol, err := readRLS(old)
		if err != nil {
			return nil, fmt.Errorf("the base copy %s does not parse: %w", base, err)
		}
		out = append(out, rlsRemoved(ol.Packages, l.Packages)...)
	}
	return out, nil
}

// rlsRemoved reports the packages the base copy lists and the current list does not.
func rlsRemoved(base, current []string) []string {
	have := map[string]bool{}
	for _, p := range current {
		have[p] = true
	}
	var out []string
	for _, p := range base {
		if !have[p] {
			out = append(out, fmt.Sprintf("%s no longer lists %s: the list only grows, a package whose statements are bound to an Organization keeps its row-level security on", rlsListPath, p))
		}
	}
	return out
}
