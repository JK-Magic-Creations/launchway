package mirror

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// Kind is the kind of the items this handler takes.
const Kind = "git.mirror_push"

// The result codes the handler reports. The text of a failure stays on the Station.
const (
	CodePushed         = "pushed"
	CodeNoSource       = "no_source"
	CodeRefused        = "credential_refused"
	CodeUnsupported    = "unsupported_address"
	CodeAddressRefused = "address_refused"
	CodeUnresolved     = "unresolved"
	CodeSourceEmpty    = "source_empty"
	CodeWouldDeleteAll = "would_delete_all"
	CodeReadFailed     = "read_failed"
	CodePushFailed     = "push_failed"
	// CodeTargetMoved is a push that did not go because the refs of the target had moved since the Station listed them (another push, or
	// another Station, got there first): nothing was overwritten, and the push is tried again.
	CodeTargetMoved = "target_moved"
)

const (
	outcomeSucceeded = "succeeded"
	outcomeFailed    = "failed"
)

// Caller makes the Station's signed requests to a module's routes. *client.Client is one.
type Caller interface {
	Module(ctx context.Context, method, tail string, body []byte) ([]byte, error)
}

// Mirrorer copies refs from one repository to another. *git.Client is one.
type Mirrorer interface {
	Mirror(ctx context.Context, from, to git.Source, o git.MirrorOptions) error
}

// Handler handles the items of kind git.mirror_push.
type Handler struct {
	Git Mirrorer
	// Resolve looks a host up; the default is the system's resolver. The addresses it gives are checked, and the one pushed to is pinned.
	Resolve Resolver
	// AllowHosts are hosts, named by the operator of this Station, whose addresses may be in a range that is not public (an in-house Git
	// host). It is empty unless the operator names some.
	AllowHosts []string
	// Log gets the failure of a push, as git said it with the credential masked and every address redacted.
	Log *slog.Logger
	// Caller is the server the work is asked of and the result reported to; the default is the client the agent hands the item.
	Caller func(w agent.Work) Caller
}

var _ agent.Handler = (*Handler)(nil)

type fenceBody struct {
	Fence int64 `json:"fence"`
}

type credentialRef struct {
	Store string `json:"store"`
	Key   string `json:"key"`
	Field string `json:"field,omitempty"`
}

// pushWork is what the server says to push, as the module's route answers it (modules/git/contract.yaml, GitMirrorPushHeld).
type pushWork struct {
	Mirror         string        `json:"mirror"`
	Repository     string        `json:"repository"`
	URL            string        `json:"url"`
	Credential     credentialRef `json:"credential_ref"`
	Refs           []string      `json:"refs"`
	Attempt        int           `json:"attempt"`
	Prune          bool          `json:"prune"`
	AllowDeleteAll bool          `json:"allow_delete_all"`
	// AllowInternal is the choice of the mirror, made with a fresh passkey, to push to a name or an address inside a network. The Station
	// pushes to one only when its own list of hosts allows the host as well.
	AllowInternal bool   `json:"allow_internal"`
	SourceURL     string `json:"source_url"`
	SourceToken   string `json:"source_token"`
}

type pushResult struct {
	Fence   int64  `json:"fence"`
	Outcome string `json:"outcome"`
	Code    string `json:"result"`
}

// Handle asks the server what to push, pushes it and reports. A push that fails is a result with a code, which the server retries after
// a backoff; an error is a failure to reach the server or a fence it no longer honors, and the item is left to the lease.
func (h *Handler) Handle(ctx context.Context, w agent.Work) (agent.Result, error) {
	c, err := h.callerOf(w)
	if err != nil {
		return agent.Result{}, err
	}
	var work pushWork
	if err = call(ctx, c, "held", w.Item, fenceBody{Fence: w.Fence}, &work); err != nil {
		return agent.Result{}, fmt.Errorf("mirror: reading the push: %w", err)
	}
	res := h.push(ctx, work)
	if res.Code != CodePushed && ctx.Err() != nil {
		return agent.Result{}, ctx.Err() // the lease is lost or the Station is stopping: the item is not reported on
	}
	res.Fence = w.Fence
	if err = report(ctx, c, w, res); err != nil {
		return agent.Result{}, fmt.Errorf("mirror: reporting the push: %w", err)
	}
	return agent.Result{Outcome: res.Outcome, Code: res.Code, Reported: true}, nil
}

func (h *Handler) callerOf(w agent.Work) (Caller, error) {
	if h.Caller != nil {
		return h.Caller(w), nil
	}
	if w.Client == nil {
		return nil, errors.New("mirror: the work has no client to call the server with")
	}
	c, ok := any(w.Client).(Caller)
	if !ok {
		return nil, errors.New("mirror: the client cannot call a module's routes")
	}
	return c, nil
}

// push makes the copy and says what came of it.
func (h *Handler) push(ctx context.Context, work pushWork) pushResult {
	if work.SourceURL == "" || work.SourceToken == "" {
		return failed(CodeNoSource)
	}
	from, ok := sourceWithToken(work.SourceURL, work.SourceToken)
	if !ok {
		return failed(CodeRefused)
	}
	to, ok := sourceOf(work.URL, &work.Credential)
	if !ok {
		return failed(CodeUnsupported)
	}
	pins, err := h.checkedPins(ctx, work.URL, work.AllowInternal)
	if err != nil {
		h.logFailure("the mirror's address was refused", err)
		return failed(codeOf(err))
	}
	to.Pin = pins
	if err = h.Git.Mirror(ctx, from, to, git.MirrorOptions{Prefixes: work.Refs, Prune: work.Prune, AllowDeleteAll: work.AllowDeleteAll}); err != nil {
		h.logFailure("a mirror push failed", err)
		return failed(codeOf(err))
	}
	return pushResult{Outcome: outcomeSucceeded, Code: CodePushed}
}

func failed(code string) pushResult { return pushResult{Outcome: outcomeFailed, Code: code} }

// sourceWithToken is the repository address the server named, with the read credential it made for this push: https, no user part, and the
// token goes to that address only (git.Auth.Token).
func sourceWithToken(raw, token string) (git.Source, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return git.Source{}, false
	}
	return git.Source{URL: raw, Auth: git.Auth{Token: token}}, true
}

// sourceOf is a repository address with the credential it may be read or written with: the reference, and the one address it may be
// sent to (host and path of the address itself). A field of a credential, or an address that is not https, is not one a Git credential
// can be sent as.
func sourceOf(raw string, cred *credentialRef) (git.Source, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || cred.Field != "" || cred.Store == "" || cred.Key == "" {
		return git.Source{}, false
	}
	return git.Source{URL: raw, Auth: git.Auth{Credential: cred.Store + ":" + cred.Key, Hosts: []string{u.Host + strings.TrimRight(u.Path, "/")}}}, true
}

// codeOf is the result code of a failed copy: a credential that could not be had or may not go where it was asked to, an address the
// Station does not serve, or a read or a push that git refused.
func codeOf(err error) string {
	switch {
	case credentialRefused(err):
		return CodeRefused
	case errors.Is(err, errAddressRefused):
		return CodeAddressRefused
	case errors.Is(err, git.ErrTargetMoved):
		return CodeTargetMoved
	case errors.Is(err, errUnresolved):
		return CodeUnresolved
	case errors.Is(err, git.ErrSourceEmpty):
		return CodeSourceEmpty
	case errors.Is(err, git.ErrWouldDeleteAll):
		return CodeWouldDeleteAll
	case errors.Is(err, git.ErrScheme), errors.Is(err, git.ErrURL), errors.Is(err, git.ErrLocal), errors.Is(err, git.ErrMirrorRefs), errors.Is(err, git.ErrPlainHTTP):
		return CodeUnsupported
	}
	var ce *git.CommandError
	if errors.As(err, &ce) && ce.Op == "push" {
		return CodePushFailed
	}
	if errors.As(err, &ce) {
		return CodeReadFailed
	}
	return CodePushFailed
}

func credentialRefused(err error) bool {
	for _, target := range []error{
		git.ErrNoCredential, git.ErrShortCredential, git.ErrUnknownStore, git.ErrCredentialHost, git.ErrCredentialScheme, git.ErrCredentialPath,
		secrets.ErrNotFound, secrets.ErrRefused, secrets.ErrUnavailable, secrets.ErrRead, secrets.ErrNotAllowed,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// call makes one request of the module's route for an item, with the body as JSON, and decodes a JSON answer into out when it is not nil.
func call(ctx context.Context, c Caller, part string, item fmt.Stringer, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	raw, err := c.Module(ctx, http.MethodPut, "/git/mirror-pushes/"+item.String()+"/"+part, body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err = json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("mirror: the answer of %s: %w", part, err)
	}
	return nil
}

// report sends the result once. The server takes the same result again under the same fence, so a result whose answer was lost does no
// harm when the lease brings the item back; when the agent's retry (agent.Work.Retry, which FP5 adds) is on this branch, the report goes
// through it.
func report(ctx context.Context, c Caller, w agent.Work, res pushResult) error {
	return call(ctx, c, "result", w.Item, res, nil)
}

// logFailure says on the Station why a push failed. The error is git's own words, written by the git client with the credential masked
// and every address redacted; none of it is reported to the server, which is given only the code.
func (h *Handler) logFailure(what string, err error) {
	if h.Log != nil {
		h.Log.Warn(what, "error", err)
	}
}
