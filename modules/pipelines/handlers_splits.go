package pipelines

import (
	"context"
	"strconv"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// StepMemberBody says which part of a divided step a step is.
type StepMemberBody struct {
	Of   string `json:"of"`
	Part int    `json:"part"`
}

// PartWorkBody is what a Station is told of a part of a divided step.
type PartWorkBody struct {
	List  string `json:"list"`
	Part  int    `json:"part"`
	Parts int    `json:"parts"`
}

// StepListBody is what the list of a part printed.
type StepListBody struct {
	Fence int64    `json:"fence"`
	Items []string `json:"items"`
}

// StepShareBody is what a part has to do, or how its list differs.
type StepShareBody struct {
	Items        []string `json:"items"`
	Part         int      `json:"part"`
	Parts        int      `json:"parts"`
	DealtBy      string   `json:"dealt_by"`
	ExpectedMs   int64    `json:"expected_ms"`
	Differs      bool     `json:"differs"`
	Missing      []string `json:"missing,omitempty"`
	New          []string `json:"new,omitempty"`
	MissingCount int      `json:"missing_count,omitempty"`
	NewCount     int      `json:"new_count,omitempty"`
}

func (h *handlers) divideStep(ctx context.Context, call *api.OrgCall, in StepListBody) (StepShareBody, error) {
	item, err := itemOfPath(call)
	if err != nil {
		return StepShareBody{}, flightProblem(err)
	}
	s, err := h.DivideStep(ctx, call.Unit, item, in.Fence, in.Items)
	if err != nil {
		return StepShareBody{}, flightProblem(err)
	}
	return StepShareBody{Items: nonNil(s.Items), Part: s.Part, Parts: s.Parts, DealtBy: s.DealtBy, ExpectedMs: s.ExpectedMs, Differs: s.Differs, Missing: s.Missing, New: s.New,
		MissingCount: s.MissingCount, NewCount: s.NewCount}, nil
}

// FlightSplitsBody is the divided steps of a Flight.
type FlightSplitsBody struct {
	Items []FlightSplitBody `json:"items"`
}

// FlightSplitBody is a divided step with its parts.
type FlightSplitBody struct {
	Step        string          `json:"step"`
	Status      string          `json:"status"`
	Items       int             `json:"items"`
	DealtBy     string          `json:"dealt_by,omitempty"`
	ExpectedMs  *int64          `json:"expected_ms,omitempty"`
	SlowestPart int             `json:"slowest_part,omitempty"`
	Tests       *SplitTestsBody `json:"tests,omitempty"`
	Parts       []SplitPartBody `json:"parts"`
}

// SplitTestsBody is the tests of all parts together.
type SplitTestsBody struct {
	Files      int   `json:"files"`
	Total      int   `json:"total"`
	Passed     int   `json:"passed"`
	Failed     int   `json:"failed"`
	Errored    int   `json:"errored"`
	Skipped    int   `json:"skipped"`
	Flaky      int   `json:"flaky"`
	DurationMs int64 `json:"duration_ms"`
}

// SplitPartBody is one part of a divided step.
type SplitPartBody struct {
	Part       int    `json:"part"`
	Step       string `json:"step"`
	Status     string `json:"status"`
	Attempt    int    `json:"attempt"`
	Items      int    `json:"items"`
	ExpectedMs *int64 `json:"expected_ms,omitempty"`
	TookMs     *int64 `json:"took_ms,omitempty"`
}

// SEAM(repository-permissions): the divided steps ask for pipelines.read of the Organization; when permissions per repository arrive, they follow them.
func (h *handlers) listFlightSplits(ctx context.Context, call *api.OrgCall, _ api.None) (FlightSplitsBody, error) {
	id, err := flightID(call)
	if err != nil {
		return FlightSplitsBody{}, err
	}
	splits, err := h.FlightSplits(ctx, call.Unit, id)
	if err != nil {
		return FlightSplitsBody{}, flightProblem(err)
	}
	out := FlightSplitsBody{Items: make([]FlightSplitBody, 0, len(splits))}
	for _, s := range splits {
		body := FlightSplitBody{Step: s.Step, Status: string(s.Status), Items: s.Items, DealtBy: s.DealtBy, ExpectedMs: s.ExpectedMs, SlowestPart: s.SlowestPart, Parts: make([]SplitPartBody, 0, len(s.Parts))}
		if t := s.Tests; t != nil {
			body.Tests = &SplitTestsBody{Files: t.Files, Total: t.Total, Passed: t.Passed, Failed: t.Failed, Errored: t.Errored, Skipped: t.Skipped, Flaky: t.Flaky, DurationMs: t.DurationMs}
		}
		for _, p := range s.Parts {
			body.Parts = append(body.Parts, SplitPartBody{Part: p.Part, Step: p.Step, Status: string(p.Status), Attempt: p.Attempt, Items: p.Items, ExpectedMs: p.ExpectedMs, TookMs: p.TookMs})
		}
		out.Items = append(out.Items, body)
	}
	return out, nil
}

// SplitItemPage is a page of the items of a part.
type SplitItemPage struct {
	Untrusted  bool            `json:"untrusted"`
	Source     string          `json:"source"`
	Items      []SplitItemBody `json:"items"`
	NextCursor *string         `json:"next_cursor,omitempty"`
}

// SplitItemBody is one item of a part.
type SplitItemBody struct {
	Item    string `json:"item"`
	UsualMs *int64 `json:"usual_ms,omitempty"`
}

// SEAM(repository-permissions): the items of a part ask for pipelines.read of the Organization; when permissions per repository arrive, they follow them.
func (h *handlers) listSplitItems(ctx context.Context, call *api.OrgCall, _ api.None) (SplitItemPage, error) {
	id, err := flightID(call)
	if err != nil {
		return SplitItemPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return SplitItemPage{}, err
	}
	after := ""
	if len(page.After) > 0 {
		after = page.After[0]
	}
	part, err := strconv.Atoi(call.Path("part"))
	if err != nil {
		return SplitItemPage{}, flightProblem(ErrNoPart)
	}
	items, err := h.PartItems(ctx, call.Unit, id, call.Path("step"), part, after, page.Fetch())
	if err != nil {
		return SplitItemPage{}, flightProblem(err)
	}
	items, next, err := api.Paginate(page, items, func(i PartItem) []string { return []string{i.Item} })
	out := SplitItemPage{Untrusted: true, Source: UntrustedSource, Items: make([]SplitItemBody, 0, len(items)), NextCursor: next}
	for _, i := range items {
		out.Items = append(out.Items, SplitItemBody(i))
	}
	return out, err
}
