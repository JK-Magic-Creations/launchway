package pipelines

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// KeptArtifactBody is a kept artifact as the API shows it: where it came from, how many files and bytes it holds, and the files.
type KeptArtifactBody struct {
	ID        string          `json:"id"`
	Step      string          `json:"step"`
	Attempt   int             `json:"attempt"`
	Name      string          `json:"name"`
	Files     int             `json:"files"`
	Bytes     int64           `json:"bytes"`
	Manifest  []ManifestEntry `json:"manifest"`
	CreatedAt time.Time       `json:"created_at"`
}

// KeptArtifactPage is a page of the artifacts of a Flight.
type KeptArtifactPage struct {
	Items      []KeptArtifactBody `json:"items"`
	NextCursor *string            `json:"next_cursor,omitempty"`
}

// LogTextBody is a bounded piece of a step's log as text.
type LogTextBody struct {
	Attempt    int    `json:"attempt"`
	Offset     int64  `json:"offset"`
	NextOffset int64  `json:"next_offset"`
	Size       int64  `json:"size"`
	Complete   bool   `json:"complete"`
	Text       string `json:"text"`
}

func keptArtifactBodyOf(a Artifact) KeptArtifactBody {
	m := a.Manifest
	if m == nil {
		m = []ManifestEntry{}
	}
	return KeptArtifactBody{ID: a.ID.String(), Step: a.Step, Attempt: a.Attempt, Name: a.Name, Files: a.Files, Bytes: a.Bytes, Manifest: m, CreatedAt: a.CreatedAt.UTC()}
}

// logAsked reads what a read of a log asks for from the query: the attempt, where to start, how much, the last bytes, and how long to wait.
func logAsked(call *api.OrgCall) LogRead {
	var in LogRead
	if n, ok := call.QueryInt("attempt"); ok {
		in.Attempt = n
	}
	if n, ok := call.QueryInt("offset"); ok {
		in.Offset = int64(n)
	}
	if n, ok := call.QueryInt("length"); ok {
		in.Length = int64(n)
	}
	if n, ok := call.QueryInt("tail"); ok {
		in.Tail = int64(n)
	}
	if n, ok := call.QueryInt("wait_ms"); ok {
		in.Wait = time.Duration(min(n, MaxLogWait)) * time.Millisecond
	}
	return in
}

func (h *handlers) readStepLog(ctx context.Context, call *api.OrgCall, _ api.None) (api.File, error) {
	id, err := flightID(call)
	if err != nil {
		return api.File{}, err
	}
	call.SetReadTarget(TargetFlight, id)
	file, err := h.LogFile(ctx, call.Unit, id, call.Path("step"), logAsked(call))
	if err != nil {
		return api.File{}, flightProblem(err)
	}
	return file, nil
}

func (h *handlers) readStepLogText(ctx context.Context, call *api.OrgCall, _ api.None) (LogTextBody, error) {
	id, err := flightID(call)
	if err != nil {
		return LogTextBody{}, err
	}
	call.SetReadTarget(TargetFlight, id)
	asked := logAsked(call)
	tail, _ := call.Query("tail")
	read, err := h.LogTextOf(ctx, call.Unit, id, call.Path("step"), asked.Attempt, asked.Offset, asked.Length, tail == "true")
	if err != nil {
		return LogTextBody{}, flightProblem(err)
	}
	api.Later(call.Call, func(ctx context.Context) (any, error) {
		t, rerr := read(ctx)
		if rerr != nil {
			return nil, flightProblem(rerr)
		}
		return LogTextBody{Attempt: t.Attempt, Offset: t.Offset, NextOffset: t.NextOffset, Size: t.Size, Complete: t.Complete, Text: t.Text}, nil
	})
	return LogTextBody{}, nil
}

func (h *handlers) listFlightArtifacts(ctx context.Context, call *api.OrgCall, _ api.None) (KeptArtifactPage, error) {
	id, err := flightID(call)
	if err != nil {
		return KeptArtifactPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return KeptArtifactPage{}, err
	}
	var step, name string
	var attempt int64
	if len(page.After) > 0 {
		if len(page.After) != 3 {
			return KeptArtifactPage{}, api.ErrCursor
		}
		step, name = page.After[0], page.After[2]
		if attempt, err = strconv.ParseInt(page.After[1], 10, 32); err != nil || attempt < 1 {
			return KeptArtifactPage{}, api.ErrCursor
		}
	}
	rows, err := h.ListArtifacts(ctx, call.Unit, id, step, int(attempt), name, page.Fetch())
	if err != nil {
		return KeptArtifactPage{}, flightProblem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(a Artifact) []string { return []string{a.Step, strconv.Itoa(a.Attempt), a.Name} })
	out := KeptArtifactPage{Items: make([]KeptArtifactBody, 0, len(rows)), NextCursor: next}
	for _, a := range rows {
		out.Items = append(out.Items, keptArtifactBodyOf(a))
	}
	return out, err
}

func (h *handlers) downloadArtifact(ctx context.Context, call *api.OrgCall, _ api.None) (api.File, error) {
	flightID, err := flightID(call)
	if err != nil {
		return api.File{}, err
	}
	id, err := uuid.Parse(call.Path("artifact"))
	if err != nil {
		return api.File{}, flightProblem(ErrNoArtifact)
	}
	file, art, err := h.ArtifactFile(ctx, call.Unit, flightID, id)
	if err != nil {
		return api.File{}, flightProblem(err)
	}
	call.SetReadTarget(TargetFlight, flightID)
	call.SetReadFacts(map[string]any{"filter_target": art.ID})
	return file, nil
}
