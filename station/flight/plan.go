package flight

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jk-magic-creations/launchway-kernel/station/client"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

var _ agent.Handler = (*PlanHandler)(nil)

// PlanHandler handles the items of kind pipelines.plan: it reads the definition file of a Flight at the Flight's ref and reports the
// text, the commit and the kind of the ref to the module, which parses and plans it. The server never reaches the repository: only this
// Station does, with a credential it resolves itself.
type PlanHandler struct {
	Git    Git
	Caller CallerOf
	// Log is the Station's own log; nil says nothing.
	Log *slog.Logger
}

// Handle reads the plan work the item holds, reads the file, and reports. A file that cannot be read is a result with a code, not an
// error of the handler: the Flight fails with it. An error is a failure to reach the server, or a fence the server no longer honors.
func (h *PlanHandler) Handle(ctx context.Context, w agent.Work) (agent.Result, error) {
	c, err := callerOf(h.Caller, w)
	if err != nil {
		return agent.Result{}, err
	}
	var work planWork
	if err = readWork(ctx, c, w, "plan", &work); err != nil {
		return readFailed(ctx, err)
	}
	res, cause := h.read(ctx, work)
	res.Fence = w.Fence
	if h.Log != nil && (res.Code == planDenied || res.Code == planUnreachable || res.Code == planGitFailed || res.Code == planNoRepository) && ctx.Err() == nil {
		h.Log.Warn("the Station could not read the repository", append([]any{"item", w.Item, "reason", res.Code}, ownRefusal(cause)...)...)
	}
	if res.Code == planGitFailed && ctx.Err() != nil {
		return agent.Result{Started: true}, ctx.Err() // the lease is lost or the Station is stopping: the item is not reported on
	}
	err = report(ctx, c, w, "plan-result", res)
	var rejected *client.Error
	if res.Code == planNoRepository && errors.As(err, &rejected) && rejected.Status == http.StatusUnprocessableEntity {
		// A server from before this code takes the failure under the one it knows.
		res.Code = planGitFailed
		err = report(ctx, c, w, "plan-result", res)
	}
	if err != nil {
		return agent.Result{Started: true, Reported: ctx.Err() == nil}, fmt.Errorf("flight: reporting the plan: %w", err)
	}
	return agent.Result{Outcome: res.Outcome, Code: res.Code, Reported: true}, nil
}

// read fetches the file and says what came of it, with the failure when there was one.
func (h *PlanHandler) read(ctx context.Context, work planWork) (planResult, error) {
	auth, err := authOf(work.Credential, work.CloneToken, work.RepositoryURL, secrets.Request{Repository: repositoryName(work.RepositoryURL)})
	if err != nil {
		return planFailed(planDenied), err
	}
	var buf bytes.Buffer
	got, err := h.Git.FetchFileRef(ctx, git.Source{URL: work.RepositoryURL, Ref: work.Ref, Auth: auth}, work.DefinitionPath, &buf)
	if err != nil {
		return planFailed(planCodeOf(err)), err
	}
	return planResult{Outcome: outcomeSucceeded, Code: planRead, Commit: got.Commit, RefKind: string(got.Kind), Definition: buf.String()}, nil
}

func planFailed(code string) planResult { return planResult{Outcome: outcomeFailed, Code: code} }

// ownRefusal is the attribute that says why the Station itself would not or could not give the credential, so its owner can tell the
// ceiling's refusal from a store that gave nothing and from a Git server that said no. These texts are constants of this program;
// nothing of Git's or a store's is in them.
func ownRefusal(err error) []any {
	var refused secrets.Refusal
	switch {
	case errors.As(err, &refused):
		return []any{"refusal", refused}
	case errors.Is(err, secrets.ErrUnavailable):
		return []any{"refusal", secrets.ErrUnavailable}
	}
	return nil
}

// planCodeOf is the code of a definition that could not be read. The text of a Git failure stays on the Station.
func planCodeOf(err error) string {
	switch {
	case errors.Is(err, git.ErrNoRef), errors.Is(err, git.ErrNoCommit):
		return planNoRef
	case errors.Is(err, git.ErrNoFile), errors.Is(err, git.ErrPath):
		return planNoFile
	case errors.Is(err, git.ErrTooLarge):
		return planFileTooLarge
	case credentialRefused(err), git.Refused(err):
		return planDenied
	case git.Unreachable(err):
		return planUnreachable
	case git.NoRepository(err):
		return planNoRepository
	}
	return planGitFailed
}

// credentialRefused says whether the failure is that a credential could not be had or may not go where it was asked to.
func credentialRefused(err error) bool {
	var refused secrets.Refusal
	if errors.As(err, &refused) {
		return true
	}
	for _, target := range []error{
		git.ErrNoCredential, git.ErrShortCredential, git.ErrUnknownStore, git.ErrCredentialHost, git.ErrCredentialScheme, git.ErrCredentialPath,
		errCredentialField, secrets.ErrNotFound, secrets.ErrRefused, secrets.ErrUnavailable, secrets.ErrRead, secrets.ErrNotAllowed,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}
