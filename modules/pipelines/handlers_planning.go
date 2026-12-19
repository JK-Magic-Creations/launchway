package pipelines

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// PlanFence is the body of a Station's read of a plan item it holds: the fence of its claim.
type PlanFence struct {
	Fence int64 `json:"fence"`
}

// CredentialRefBody names where a credential is kept: a store, a key and a field. It is a reference; the value is never in it.
type CredentialRefBody struct {
	Store string `json:"store"`
	Key   string `json:"key"`
	Field string `json:"field,omitempty"`
}

// PlanWorkBody is what a Station reads of a plan item: where the Flight's definition is read from.
type PlanWorkBody struct {
	RepositoryURL  string             `json:"repository_url"`
	Credential     *CredentialRefBody `json:"credential,omitempty"`
	Ref            string             `json:"ref"`
	DefinitionPath string             `json:"definition_path"`
}

// PlanResultBody is a Station's report of a plan item.
type PlanResultBody struct {
	Fence      int64  `json:"fence"`
	Outcome    string `json:"outcome"`
	Code       string `json:"code"`
	Commit     string `json:"commit,omitempty"`
	RefKind    string `json:"ref_kind,omitempty"`
	Definition string `json:"definition,omitempty"`
}

// PlanFinishedBody answers a report: Replayed says the same report was made before, and nothing changed now.
type PlanFinishedBody struct {
	Replayed bool `json:"replayed"`
}

// itemOfPath reads the item of the path; an id that is not one is the conflict a Station's route answers.
func itemOfPath(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("item"))
	if err != nil {
		return uuid.Nil, ErrNotHeld
	}
	return id, nil
}

func (h *handlers) heldPlan(ctx context.Context, call *api.OrgCall, in PlanFence) (PlanWorkBody, error) {
	item, err := itemOfPath(call)
	if err != nil {
		return PlanWorkBody{}, flightProblem(err)
	}
	w, err := h.HeldPlan(ctx, call.Unit, item, in.Fence)
	if err != nil {
		return PlanWorkBody{}, flightProblem(err)
	}
	out := PlanWorkBody{RepositoryURL: w.RepositoryURL, Ref: w.Ref, DefinitionPath: w.DefinitionPath}
	if w.Credential != nil {
		out.Credential = &CredentialRefBody{Store: w.Credential.Store, Key: w.Credential.Key, Field: w.Credential.Field}
	}
	return out, nil
}

func (h *handlers) finishPlan(ctx context.Context, call *api.OrgCall, in PlanResultBody) (PlanFinishedBody, error) {
	item, err := itemOfPath(call)
	if err != nil {
		return PlanFinishedBody{}, flightProblem(err)
	}
	replayed, err := h.FinishPlan(ctx, call.Unit, item, PlanResult{
		Fence: in.Fence, Outcome: in.Outcome, Code: in.Code, Commit: in.Commit, RefKind: in.RefKind, Definition: in.Definition,
	})
	if err != nil {
		return PlanFinishedBody{}, flightProblem(err)
	}
	return PlanFinishedBody{Replayed: replayed}, nil
}
