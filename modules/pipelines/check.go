package pipelines

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/plan"
)

// Checking a definition file without running it: the text goes through the code a Flight reads its definition with (definition.Parse) and,
// when it reads, through the code that makes the steps of a Flight (plan.Manual). Nothing is read from a repository, no step runs, no
// reference is resolved and nothing is kept.

// fileBound is the longest definition file, in bytes: the one the planner holds a Station's report to and the parser holds a file to,
// and the one a check holds a text to.
func fileBound() int { return definition.DefaultLimits().FileBytes }

// Step kinds of a checked graph.
const (
	// StepAuthored is a step the file wrote.
	StepAuthored = "step"
	// StepCheckout is the clone step the planner adds before the steps that need nothing.
	StepCheckout = "checkout"
)

// CheckedStep is one step of the graph a Flight would run.
type CheckedStep struct {
	Name        string
	Kind        string
	Description string
	Image       string
	Condition   string
	After       string // definition.AfterFailed or AfterAlways, empty for a step that waits for success
	Timeout     int
	Needs       []string
	// Stage is the length of the longest chain of needs that ends at the step, from one: the steps of one stage never wait for each other.
	Stage int
}

// Checked is what the planner would say of a text: the problems it reports, errors and warnings, and when there is no error the steps of
// the graph it would make, in the order the Flight makes them, with the stages that can run at once and what starts a Flight of it.
type Checked struct {
	Valid    bool
	Problems []definition.Problem
	Name     string
	StartsOn []string
	Steps    []CheckedStep
	Stages   [][]string
}

// Check reads a definition text as a Flight would. path is where the file lives in its repository (the default file when empty) and
// pipeline the name of the pipeline, which names the definition when the path gives no name, as the planner does. It reports what is
// wrong in the text; an error is only for a fault of the server.
func Check(ctx context.Context, text, path, pipeline string) (Checked, error) {
	if err := ctx.Err(); err != nil {
		return Checked{}, err
	}
	if path == "" {
		path = definition.DefaultPath
	}
	key, ok := definition.PathKey(path)
	if !ok {
		key = pipeline
	}
	res := definition.Parse([]byte(text), definition.Options{File: path, Key: key, Limits: definition.Limits{FileBytes: fileBound()}})
	out := Checked{Problems: res.Problems}
	if res.Definition == nil { // the parser gives no definition when it found an error
		return out, nil
	}
	p, err := plan.Manual(res.Definition)
	if err != nil {
		return Checked{}, err
	}
	out.Valid, out.Name = true, res.Definition.Name
	out.StartsOn = startsOn(res.Definition)
	out.Steps, out.Stages = graphOf(p)
	return out, nil
}

// startsOn is what starts a Flight of a definition by itself.
func startsOn(def *definition.Definition) []string {
	var out []string
	if def.On.Push != nil {
		out = append(out, EventPush)
	}
	if def.On.PullRequest != nil {
		out = append(out, EventPullRequest)
	}
	return out
}

// graphOf is the steps of a plan with what each needs and the stage it is in, and the names of the steps of each stage.
func graphOf(p plan.Plan) ([]CheckedStep, [][]string) {
	needs := map[string][]string{}
	for _, e := range p.Edges {
		needs[e.To] = append(needs[e.To], e.From)
	}
	stage := map[string]int{}
	var depth func(name string, seen int) int
	depth = func(name string, seen int) int {
		if d, done := stage[name]; done {
			return d
		}
		d := 1
		if seen < len(p.Nodes) { // a graph the parser passed has no loop; the count only keeps a fault from running on
			for _, need := range needs[name] {
				d = max(d, depth(need, seen+1)+1)
			}
		}
		stage[name] = d
		return d
	}
	var steps []CheckedStep
	var stages [][]string
	for _, n := range p.Nodes {
		step := checkedStep(n)
		step.Needs, step.Stage = append([]string{}, needs[n.Name]...), depth(n.Name, 0)
		steps = append(steps, step)
		for len(stages) < step.Stage {
			stages = append(stages, []string{})
		}
		stages[step.Stage-1] = append(stages[step.Stage-1], n.Name)
	}
	return steps, stages
}

// checkedStep is what a node of a plan says of itself.
func checkedStep(n plan.Node) CheckedStep {
	if n.Step == nil {
		return CheckedStep{Name: n.Name, Kind: StepCheckout}
	}
	step := CheckedStep{Name: n.Name, Kind: StepAuthored, Description: n.Step.Description, Image: n.Step.Image.Ref, After: n.Step.After, Timeout: n.Step.TimeoutSeconds}
	if n.Step.When != nil {
		step.Condition = n.Step.When.If
	}
	return step
}
