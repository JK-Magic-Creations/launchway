// Package plan builds the step graph for a manual start from a normalized pipeline definition.
package plan

import (
	"crypto/sha256"
	"errors"
	"maps"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
)

const checkoutName = "checkout"

// ErrInvalidDefinition means no usable normalized definition was supplied.
var ErrInvalidDefinition = errors.New("planning requires a normalized definition with steps")

// Plan is the graph and the canonical definition it came from. The digest covers only DefinitionJSON,
// not the graph or any options supplied at Flight start.
type Plan struct {
	DefinitionJSON   []byte
	DefinitionDigest [sha256.Size]byte
	// Nodes are in file order with any synthetic checkout first. Edges are in destination node order,
	// then in the parser's normalized needs order.
	Nodes []Node
	Edges []Edge
	// Roots are node names in node order. They have no unmet graph dependencies, but any conditions
	// must still be checked before queueing. Station placement and availability are not decided here.
	Roots []string
}

// Node holds either an authored step or the options for the native checkout step, never both.
type Node struct {
	Name     string
	Step     *definition.Step
	Checkout *definition.Checkout
}

// Edge points from a prerequisite to the step that needs it.
type Edge struct {
	From string
	To   string
}

// Manual plans a manual start, ignoring trigger filters. The definition must come from a successful Parse
// or from Decode of trusted, previously validated JSON. Manual does not revalidate fields or the graph.
// It does not evaluate conditions, resolve references or change the input.
func Manual(d *definition.Definition) (Plan, error) {
	switch {
	case d == nil || d.Schema < 1 || len(d.Steps) == 0:
		return Plan{}, ErrInvalidDefinition
	case d.Schema > definition.SchemaVersion:
		return Plan{}, definition.ErrNewerSchema
	}
	body, err := d.JSON()
	if err != nil {
		return Plan{}, err
	}
	p := Plan{DefinitionJSON: body, DefinitionDigest: sha256.Sum256(body)}
	checkout := d.Checkout.Enabled && !slices.ContainsFunc(d.Steps, func(s definition.Step) bool {
		return s.Name == checkoutName
	})
	if checkout {
		options := d.Checkout
		options.Sparse = slices.Clone(options.Sparse)
		p.Nodes = append(p.Nodes, Node{Name: checkoutName, Checkout: &options})
		p.Roots = append(p.Roots, checkoutName)
	}
	for _, s := range d.Steps {
		step := cloneStep(s)
		p.Nodes = append(p.Nodes, Node{Name: step.Name, Step: &step})
		if len(step.Needs) == 0 {
			// Checkout runs first. Joining it only to the authored roots leaves every
			// authored dependency intact, and removing checkout removes only its own edges.
			if checkout {
				p.Edges = append(p.Edges, Edge{From: checkoutName, To: step.Name})
			} else {
				p.Roots = append(p.Roots, step.Name)
			}
		}
		for _, need := range step.Needs {
			p.Edges = append(p.Edges, Edge{From: need, To: step.Name})
		}
	}
	return p, nil
}

func cloneStep(s definition.Step) definition.Step {
	s.Needs = slices.Clone(s.Needs)
	if s.When != nil {
		when := *s.When
		s.When = &when
	}
	s.Env = maps.Clone(s.Env)
	s.Secrets = maps.Clone(s.Secrets)
	s.Artifacts = slices.Clone(s.Artifacts)
	for i := range s.Artifacts {
		s.Artifacts[i].Paths = slices.Clone(s.Artifacts[i].Paths)
	}
	return s
}
