package check

import (
	"encoding/json"
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"
)

type rulesRule struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Targets []string `json:"targets"`
	Scope   string   `json:"scope"`
	Home    []string `json:"home"`
	MainOK  bool     `json:"main_ok"`
}

type rulesDoc struct {
	CoverageFloor float64     `json:"coverage_floor"`
	Licenses      []string    `json:"licenses"`
	Layers        []string    `json:"layers"`
	Protected     []string    `json:"protected"`
	Bans          []rulesRule `json:"bans"`
}

func parseRules(text string) (rulesDoc, error) {
	var doc rulesDoc
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return doc, fmt.Errorf("does not parse: %w", err)
	}
	return doc, nil
}

// compareRules refuses: a rule or a target removed, a home added, a scope or kind changed to cover less,
// main_ok switched on, the coverage floor lowered (a higher floor is the stricter one), a licence or a
// layer added, and for the list of generated-file outputs, an output added.
func compareRules(base, head string) []string {
	b, err := parseRules(base)
	if err != nil {
		return []string{"the base file " + report.Text(err)}
	}
	h, err := parseRules(head)
	if err != nil {
		return []string{report.Text(err)}
	}
	var out []string
	if h.CoverageFloor < b.CoverageFloor {
		out = append(out, fmt.Sprintf("the coverage floor was lowered from %.0f to %.0f", b.CoverageFloor, h.CoverageFloor))
	}
	if extra := added(b.Licenses, h.Licenses); len(extra) > 0 {
		out = append(out, list("licences added to the permitted list:", extra))
	}
	if extra := added(b.Layers, h.Layers); len(extra) > 0 {
		out = append(out, list("layers added, which admits code the layer rules never judged:", extra))
	}
	if gone := missing(b.Protected, h.Protected); len(gone) > 0 {
		out = append(out, list("paths removed from the protected set:", gone))
	}
	headRules := map[string]rulesRule{}
	for _, r := range h.Bans {
		headRules[r.ID] = r
	}
	for _, r := range b.Bans {
		hr, ok := headRules[r.ID]
		if !ok {
			out = append(out, "rule "+r.ID+" was removed")
			continue
		}
		out = append(out, compareRule(r, hr)...)
	}
	return out
}

func compareRule(b, h rulesRule) []string {
	var out []string
	say := func(format string, args ...any) {
		out = append(out, fmt.Sprintf("rule %s: "+format, append([]any{b.ID}, args...)...))
	}
	if h.Kind != b.Kind {
		say("kind changed from %s to %s", b.Kind, h.Kind)
	}
	if h.Scope != b.Scope && h.Scope != "all" {
		say("scope narrowed from %s to %s", b.Scope, h.Scope)
	}
	if h.MainOK && !b.MainOK {
		say("package main is now exempt")
	}
	if extra := added(b.Home, h.Home); len(extra) > 0 {
		say("%s", list("homes added:", extra))
	}
	if b.Kind == "generated" {
		if extra := added(b.Targets, h.Targets); len(extra) > 0 {
			say("%s", list("generator outputs added:", extra))
		}
	} else if gone := missing(b.Targets, h.Targets); len(gone) > 0 {
		say("%s", list("targets removed:", gone))
	}
	return out
}
