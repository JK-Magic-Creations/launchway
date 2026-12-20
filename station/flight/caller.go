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
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// Caller makes the Station's signed requests to a module's routes. *client.Client is one.
type Caller interface {
	Module(ctx context.Context, method, tail string, body []byte) ([]byte, error)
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
// run it is read for. The Station's ceiling narrows the list further.
func authOf(cred *credentialRef, repoURL string, run secrets.Request) (git.Auth, error) {
	if cred == nil {
		return git.Auth{}, nil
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

// Backoff says how long to wait before the next try of a report, after attempt tries that failed (the first is 1).
type Backoff func(attempt int) time.Duration

// defaultBackoff doubles from a second to half a minute.
func defaultBackoff(attempt int) time.Duration {
	return min(time.Second<<min(attempt-1, 5), 30*time.Second)
}

// mayTryAgain says whether a failed report can be sent again under the same fence: the server did not answer, or it answered that it is
// in trouble. Any other answer (a refused fence, an item that is not there, a refused credential, a bad result) is final.
func mayTryAgain(err error) bool {
	var answer *client.Error
	if errors.As(err, &answer) {
		return answer.Status >= 500 || answer.Status == http.StatusTooManyRequests
	}
	return client.IsNetwork(err)
}

// report sends a result to a module route and sends it again while the server cannot be reached or is in trouble, until it is accepted,
// the server gives a final answer, or ctx ends (the lease is lost or the Station is stopping). The same result under the same fence is
// replayed by the server, so a try that did arrive and was lost on the way back does no harm.
func report(ctx context.Context, c Caller, item fmt.Stringer, part string, body any, backoff Backoff) error {
	if backoff == nil {
		backoff = defaultBackoff
	}
	for attempt := 1; ; attempt++ {
		err := call(ctx, c, item, part, body, nil)
		if err == nil || !mayTryAgain(err) {
			return err
		}
		if werr := wait.For(ctx, "the report of "+part+" to be sent again", backoff(attempt)); werr != nil {
			return errors.Join(err, werr)
		}
	}
}
