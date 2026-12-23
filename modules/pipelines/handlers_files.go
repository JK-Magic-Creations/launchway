package pipelines

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"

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
	Flight  *FlightRefBody `json:"flight,omitempty"`
	Read    string         `json:"read_id,omitempty"`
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
	out := PipelineFileBody{
		Path: file.Pipeline.DefinitionPath, Form: file.Form, Text: file.Text, Ref: file.Ref, RefKind: file.RefKind, Commit: file.Commit,
		ReadAt: utc(file.ReadAt), Check: checkedBodyOf(checked, pools),
	}
	if file.Flight != nil {
		out.Flight = flightRefOf(&FlightRef{ID: file.Flight.ID, Number: file.Flight.Number})
	}
	if file.Read != nil {
		out.Read = file.Read.ID.String()
	}
	return out, nil
}

// AskFileReadBody is the body of pipelinesAskFileRead: where to read the file, the default branch when it is empty.
type AskFileReadBody struct {
	Ref string `json:"ref,omitempty"`
}

// FileReadBody is a read of the file of a pipeline that was asked for.
type FileReadBody struct {
	ID        string     `json:"id"`
	Ref       string     `json:"ref,omitempty"`
	Status    string     `json:"status"`
	Wait      string     `json:"wait,omitempty"`
	Code      string     `json:"code,omitempty"`
	Problem   string     `json:"problem,omitempty"`
	RefKind   string     `json:"ref_kind,omitempty"`
	Commit    string     `json:"commit,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
}

func fileReadBodyOf(r FileRead) FileReadBody {
	out := FileReadBody{
		ID: r.ID.String(), Ref: r.Ref, Status: r.Status, Code: r.Code, Problem: r.Problem, RefKind: r.RefKind, Commit: r.Commit, CreatedAt: r.CreatedAt.UTC(), EndedAt: utc(r.EndedAt),
	}
	switch {
	case r.Status != FileReadWaiting:
	case r.Connected:
		out.Wait = "Waiting for a Station of the pipeline's pool to read the file."
	default:
		out.Wait = "No Station of the pipeline's pool is connected: the read waits two minutes for one."
	}
	return out
}

func (h *handlers) askFileRead(ctx context.Context, call *api.OrgCall, in AskFileReadBody) (FileReadBody, error) {
	r, asked, err := h.AskFileRead(ctx, call.Unit, call.Path("pipeline"), in.Ref)
	if err != nil {
		return FileReadBody{}, flightProblem(err)
	}
	if asked {
		call.SetStatus(201)
	}
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/pipelines/" + call.Path("pipeline") + "/file-reads/" + r.ID.String())
	return fileReadBodyOf(r), nil
}

func (h *handlers) getFileRead(ctx context.Context, call *api.OrgCall, _ api.None) (FileReadBody, error) {
	id, err := uuid.Parse(call.Path("read"))
	if err != nil {
		return FileReadBody{}, flightProblem(ErrNoFileRead)
	}
	r, err := h.GetFileRead(ctx, call.Unit, call.Path("pipeline"), id)
	if err != nil {
		return FileReadBody{}, flightProblem(err)
	}
	return fileReadBodyOf(r), nil
}
