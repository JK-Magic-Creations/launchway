package pipelines

import (
	"context"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
)

// checker reads a definition and says what is wrong with it, or what a Flight of it would run (Check).
type checker func(ctx context.Context, text, path, pipeline string) (Checked, error)

// CheckBody is the body of pipelinesValidateDefinition: the text of a definition file, where it would live in its repository, and the
// name of the pipeline it would be the definition of.
type CheckBody struct {
	Definition string `json:"definition"`
	Path       string `json:"path,omitempty"`
	Pipeline   string `json:"pipeline,omitempty"`
}

// GraphStepBody is one step of the graph a Flight would run.
type GraphStepBody struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Description string   `json:"description,omitempty"`
	Image       string   `json:"image,omitempty"`
	Condition   string   `json:"condition,omitempty"`
	After       string   `json:"after,omitempty"`
	Timeout     int      `json:"timeout_seconds,omitempty"`
	Needs       []string `json:"needs"`
	Stage       int      `json:"stage"`
}

// GraphBody is the graph of a definition that reads: its steps in the order a Flight makes them, and the stages of steps that never wait
// for each other.
type GraphBody struct {
	StartsOn []string        `json:"starts_on"`
	Steps    []GraphStepBody `json:"steps"`
	Stages   [][]string      `json:"stages"`
}

// CheckedBody is the answer of pipelinesValidateDefinition.
type CheckedBody struct {
	Valid    bool          `json:"valid"`
	Name     string        `json:"name,omitempty"`
	Problems []ProblemBody `json:"problems"`
	Graph    *GraphBody    `json:"graph,omitempty"`
}

func (h *handlers) validateDefinition(ctx context.Context, call *api.OrgCall, in CheckBody) (CheckedBody, error) {
	if _, has := call.Header("Idempotency-Key"); has {
		return CheckedBody{}, api.NewError("unprocessable", "A check takes no Idempotency-Key: it changes nothing, and a stored answer would be replayed after the rules changed.")
	}
	if in.Path != "" {
		if err := validPath(in.Path); err != nil {
			return CheckedBody{}, problem(err)
		}
	}
	if in.Pipeline != "" {
		if err := validName(in.Pipeline); err != nil {
			return CheckedBody{}, problem(err)
		}
	}
	// The pools the file names are asked while the unit of the request is open, and only of a file that writes a station at all.
	pools, err := h.checkedPools(ctx, call.Unit, in)
	if err != nil {
		return CheckedBody{}, flightProblem(err)
	}
	// The definition is read after the unit of the request has ended: a check changes nothing, and reading a long file is no reason to
	// hold a transaction and its connection open.
	api.Later(call.Call, func(ctx context.Context) (any, error) { return checkedBody(ctx, h.check, in, pools) })
	return CheckedBody{}, nil
}

func checkedBody(ctx context.Context, check checker, in CheckBody, pools []definition.Problem) (CheckedBody, error) {
	checked, err := check(ctx, in.Definition, in.Path, in.Pipeline)
	if err != nil {
		return CheckedBody{}, err
	}
	return checkedBodyOf(checked, pools), nil
}

// checkedBodyOf is what a check found: in the file itself, and in the pools it names.
func checkedBodyOf(checked Checked, pools []definition.Problem) CheckedBody {
	out := CheckedBody{Valid: checked.Valid && len(pools) == 0, Name: checked.Name, Problems: problemsOf(slices.Concat(checked.Problems, pools))}
	if out.Valid {
		g := &GraphBody{StartsOn: nonNil(checked.StartsOn), Steps: make([]GraphStepBody, 0, len(checked.Steps)), Stages: checked.Stages}
		for _, s := range checked.Steps {
			g.Steps = append(g.Steps, GraphStepBody(s))
		}
		out.Graph = g
	}
	return out
}
