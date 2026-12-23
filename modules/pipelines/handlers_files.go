package pipelines

import (
	"context"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
)

// PipelineFileBody is the answer of pipelinesGetPipelineFile: the file as a Station read it, from where, and what the planner makes of it.
type PipelineFileBody struct {
	Path    string         `json:"path"`
	Form    string         `json:"form"`
	Text    string         `json:"text"`
	Ref     string         `json:"ref"`
	RefKind string         `json:"ref_kind,omitempty"`
	Commit  string         `json:"commit,omitempty"`
	ReadAt  *time.Time     `json:"read_at,omitempty"`
	Flight  *FlightRefBody `json:"flight"`
	Check   CheckedBody    `json:"check"`
}

func (h *handlers) getPipelineFile(ctx context.Context, call *api.OrgCall, _ api.None) (PipelineFileBody, error) {
	ref, _ := call.Query("ref")
	var number int64
	if raw, given := call.Query("flight"); given {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			return PipelineFileBody{}, flightProblem(ErrNoFlight)
		}
		number = n
	}
	if ref != "" && number != 0 {
		return PipelineFileBody{}, api.NewError("unprocessable", "Give the ref or the number of the Flight, not both.")
	}
	file, err := h.FileOf(ctx, call.Unit, call.Path("pipeline"), ref, number)
	if err != nil {
		return PipelineFileBody{}, flightProblem(err)
	}
	pools, err := h.checkedPools(ctx, call.Unit, CheckBody{Definition: file.Text, Path: file.Pipeline.DefinitionPath, Pipeline: file.Pipeline.Name})
	if err != nil {
		return PipelineFileBody{}, flightProblem(err)
	}
	// The file is planned after the unit of the request has ended, as in a check of a text.
	api.Later(call.Call, func(ctx context.Context) (any, error) { return pipelineFileBody(ctx, file, pools) })
	return PipelineFileBody{}, nil
}

func pipelineFileBody(ctx context.Context, file ReadFile, pools []definition.Problem) (PipelineFileBody, error) {
	checked, err := file.Checked(ctx)
	if err != nil {
		return PipelineFileBody{}, err
	}
	return PipelineFileBody{
		Path: file.Pipeline.DefinitionPath, Form: file.Form, Text: file.Text, Ref: file.Flight.Ref, RefKind: file.Flight.RefKind, Commit: file.Flight.Commit,
		ReadAt: utc(file.ReadAt), Flight: flightRefOf(&FlightRef{ID: file.Flight.ID, Number: file.Flight.Number}), Check: checkedBodyOf(checked, pools),
	}, nil
}
