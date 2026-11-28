package appconfig

import (
	"fmt"
	"sort"
	"strings"
)

// Owner says whose layer it is: the application's own, or the Repository's,
// shared by every application of the Repository. The nearer owner wins.
const (
	OwnerApplication = "application"
	OwnerRepository  = "repository"
)

// Layer is one value of one setting, and the places it applies to. An empty
// Environment or Zone means any.
type Layer struct {
	Owner       string `json:"owner"`
	Environment string `json:"environment,omitempty"`
	Zone        string `json:"zone,omitempty"`
	Value       any    `json:"value"`
	Version     int    `json:"version,omitempty"`
}

// Placement is a place a value is wanted for.
type Placement struct {
	Environment string `json:"environment"`
	Zone        string `json:"zone,omitempty"`
}

func (p Placement) String() string {
	if p.Zone == "" {
		return p.Environment
	}
	return p.Environment + "/" + p.Zone
}

func ownerRank(o string) int {
	if o == OwnerApplication {
		return 2
	}
	return 1
}

// matches reports whether the layer applies to the placement, and how
// specific it is: 3 for environment and zone together, 2 for one of them, 1
// for any.
func (l Layer) matches(p Placement) (int, bool) {
	if l.Environment != "" && l.Environment != p.Environment {
		return 0, false
	}
	if l.Zone != "" && (p.Zone == "" || l.Zone != p.Zone) {
		return 0, false
	}
	switch {
	case l.Environment != "" && l.Zone != "":
		return 3, true
	case l.Environment != "" || l.Zone != "":
		return 2, true
	}
	return 1, true
}

func (l Layer) label() string {
	where := "any place"
	switch {
	case l.Environment != "" && l.Zone != "":
		where = "environment " + l.Environment + " and zone " + l.Zone
	case l.Environment != "":
		where = "environment " + l.Environment
	case l.Zone != "":
		where = "zone " + l.Zone
	}
	return l.Owner + " layer for " + where
}

// Shadowed is a layer that matched but did not win, and why.
type Shadowed struct {
	Layer Layer  `json:"layer"`
	Why   string `json:"why"`
}

// Explanation is the answer to "why this value": the winning layer, those it
// shadowed, and the rule in one sentence.
type Explanation struct {
	Placement Placement  `json:"placement"`
	Winner    *Layer     `json:"winner,omitempty"`
	Shadowed  []Shadowed `json:"shadowed,omitempty"`
	Rule      string     `json:"rule"`
}

// Conflict is returned when two layers could both apply to a place with
// different values and nothing says which wins.
type Conflict struct {
	Placement Placement
	A, B      Layer
}

func (c *Conflict) Error() string {
	return fmt.Sprintf("the %s and the %s both apply to %s with different values: add a layer for environment %s and zone %s to say which value is meant",
		c.A.label(), c.B.label(), c.Placement, c.Placement.Environment, c.Placement.Zone)
}

// Resolve picks the layer that wins for a placement. The rules are the same
// for every kind of lever: the nearer owner wins, within an owner the more
// specific place wins, and an environment-only layer and a zone-only layer
// never beat each other (a Conflict is returned rather than a silent pick).
// A value is replaced whole by the winning layer; nothing is merged.
func Resolve(layers []Layer, p Placement) (Explanation, error) {
	ex := Explanation{Placement: p}
	type cand struct {
		l    Layer
		spec int
	}
	var cs []cand
	for _, l := range layers {
		if s, ok := l.matches(p); ok {
			cs = append(cs, cand{l, s})
		}
	}
	if len(cs) == 0 {
		ex.Rule = "no layer applies here, so the setting has no value: the application uses its own default"
		return ex, nil
	}
	sort.SliceStable(cs, func(i, j int) bool {
		if ownerRank(cs[i].l.Owner) != ownerRank(cs[j].l.Owner) {
			return ownerRank(cs[i].l.Owner) > ownerRank(cs[j].l.Owner)
		}
		return cs[i].spec > cs[j].spec
	})
	top := cs[0]
	// Layers of the same owner and the same specificity that disagree.
	for _, c := range cs[1:] {
		if ownerRank(c.l.Owner) == ownerRank(top.l.Owner) && c.spec == top.spec && !Same(c.l.Value, top.l.Value) {
			if top.spec == 2 {
				return ex, &Conflict{Placement: p, A: top.l, B: c.l}
			}
		}
	}
	w := top.l
	ex.Winner = &w
	for _, c := range cs[1:] {
		why := "an owner nearer the application wins"
		if ownerRank(c.l.Owner) == ownerRank(top.l.Owner) {
			why = "a more specific place wins within the same owner"
			if c.spec == top.spec {
				why = "the same layer, the same value"
			}
		}
		ex.Shadowed = append(ex.Shadowed, Shadowed{Layer: c.l, Why: why})
	}
	switch {
	case top.l.Owner == OwnerApplication && top.spec == 3:
		ex.Rule = "the application's layer for exactly this environment and zone wins"
	case top.l.Owner == OwnerApplication && top.spec == 2:
		ex.Rule = "the application's layer for this " + oneOf(top.l) + " wins over its layer for any place"
	case top.l.Owner == OwnerApplication:
		ex.Rule = "the application's layer for any place applies: nothing narrower matches"
	default:
		ex.Rule = "the Repository's layer applies: the application has none of its own that matches"
	}
	return ex, nil
}

func oneOf(l Layer) string {
	if l.Environment != "" {
		return "environment"
	}
	return "zone"
}

// CheckLayers looks at every place the layers talk about and returns the first
// conflict, so that the write that makes one is refused. The places are finite:
// every environment and zone any layer names, with and without a zone.
func CheckLayers(layers []Layer) error {
	envs, zones := map[string]bool{}, map[string]bool{"": true}
	for _, l := range layers {
		if l.Environment != "" {
			envs[l.Environment] = true
		}
		if l.Zone != "" {
			zones[l.Zone] = true
		}
	}
	if len(envs) == 0 {
		envs[""] = true
	}
	var es, zs []string
	for e := range envs {
		es = append(es, e)
	}
	for z := range zones {
		zs = append(zs, z)
	}
	sort.Strings(es)
	sort.Strings(zs)
	for _, e := range es {
		for _, z := range zs {
			if _, err := Resolve(layers, Placement{Environment: e, Zone: z}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Effective is the value a placement gets, or nil and false when no layer
// applies.
func Effective(layers []Layer, p Placement) (any, bool, error) {
	ex, err := Resolve(layers, p)
	if err != nil || ex.Winner == nil {
		return nil, false, err
	}
	return ex.Winner.Value, true, nil
}

// Join writes names the way a message does.
func Join(xs []string) string { return strings.Join(xs, ", ") }
