package flight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// Caller makes the Station's signed requests to a module's routes. *client.Client is one.
type Caller interface {
	Module(ctx context.Context, method, tail string, body []byte) ([]byte, error)
	// ModulePart reads length bytes, from first on, of a file a module's route gives for the item held under the fence.
	ModulePart(ctx context.Context, tail string, fence, first, length int64) ([]byte, error)
}

// CallerOf says which Caller an item's calls go to. The default is the client the agent hands the item in its Work.
type CallerOf func(w agent.Work) Caller

// callerOf is the Caller of the work: the override, or the Work's own client.
func callerOf(of CallerOf, w agent.Work) (Caller, error) {
	if of != nil {
		return of(w), nil
	}
	if w.Client == nil {
		return nil, errors.New("flight: the work has no client to call the server with")
	}
	return w.Client, nil
}

// call makes one request of a module's route for an item, with the body as JSON, and decodes a JSON answer into out when it is not nil.
func call(ctx context.Context, c Caller, item fmt.Stringer, part string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	raw, err := c.Module(ctx, http.MethodPut, "/flight-work/"+item.String()+"/"+part, body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err = json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("flight: the answer of %s: %w", part, err)
	}
	return nil
}

// Git is the part of the Station's git client the handlers use. *git.Client is one.
type Git interface {
	FetchFileRef(ctx context.Context, src git.Source, name string, w io.Writer) (git.FileRef, error)
	Clone(ctx context.Context, src git.Source, dir string, co git.Checkout) (string, error)
}

// repositoryName is the name of the repository a limited rule of the Station's ceiling is written for: the path of its address with the
// slashes at the ends and a trailing .git taken off, such as acme/payments.
func repositoryName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
}

// authOf is the credential of a source: the reference, the one address it may be sent to (the repository's own, host and path), and the
// run it is read for. The Station's ceiling narrows the list further. With no reference, a token the server made for the item is the
// credential: it is no secret of the customer's stores, so no store or ceiling is asked, and git sends it to that one address only.
func authOf(cred *credentialRef, token, repoURL string, run secrets.Request) (git.Auth, error) {
	if cred == nil {
		return git.Auth{Token: token}, nil
	}
	if cred.Field != "" {
		return git.Auth{}, errCredentialField
	}
	u, err := url.Parse(repoURL)
	if err != nil || u.Host == "" {
		return git.Auth{}, errCredentialField
	}
	return git.Auth{
		Credential: cred.Store + ":" + cred.Key,
		Hosts:      []string{u.Host + strings.TrimRight(u.Path, "/")},
		Repository: run.Repository, Branch: run.Branch, Event: run.Event,
	}, nil
}

// errCredentialField is the refusal of a credential the Station cannot send as a Git credential.
var errCredentialField = errors.New("flight: the credential of a repository is a whole value of a store, with no field, and the address must be a plain one")

// reportStep reports the result of a step. A server from before the cause of a refused log was a field of the result refuses the field: the result
// goes to it once more without, and says only that the log is not whole.
func reportStep(ctx context.Context, c Caller, w agent.Work, r stepResult) error {
	err := report(ctx, c, w, "step-result", r)
	if r.LogRefused == "" || !errors.Is(err, client.ErrRejected) {
		return err
	}
	r.LogRefused = ""
	return report(ctx, c, w, "step-result", r)
}

// report sends a result to a module route through the agent's retry (w.Retry), which sends it again while the server cannot be reached or
// is in trouble, until it is taken, the server gives a final answer, or the lease is lost. The server replays the same result under the
// same fence, so a try that did arrive and was lost on the way back does no harm. Without a Retry the result is sent once.
func report(ctx context.Context, c Caller, w agent.Work, part string, body any) error {
	// Only the server's own answer says that the result was taken: a page something on the way answered with 200 is trouble.
	send := func(ctx context.Context) error {
		var said json.RawMessage
		var answer struct {
			Replayed *bool `json:"replayed"`
		}
		err := call(ctx, c, w.Item, part, body, &said)
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) || err == nil && (json.Unmarshal(said, &answer) != nil || answer.Replayed == nil) {
			return &client.Unreached{Status: http.StatusOK}
		}
		return err
	}
	if w.Retry == nil {
		return send(ctx)
	}
	return w.Retry(ctx, "the "+part+" to reach the server", send)
}
