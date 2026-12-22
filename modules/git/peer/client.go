package peer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// The times one call may take, beyond what the caller's own context says.
const (
	// ReadTime is the time of a read.
	ReadTime = 30 * time.Second
	// WriteTime is the time of making or publishing a commit.
	WriteTime = time.Minute
)

// Holder says where the server that holds a repository answers its peers, as host and port. Today it is one address for every
// repository, the operator's setting; with several Git servers it is read from the repository's record.
type Holder func(c gitview.Caller) string

// Client is git.Browser answered by another server.
type Client struct {
	peers  atomic.Pointer[connected]
	holder Holder
	// inFlight bounds the calls of this server that are waiting at once. A caller of the API holds a connection of the database while it
	// waits, so a Git server that stops answering must not take them all.
	inFlight chan struct{}
	log      *slog.Logger
}

// connected is what Connect gave.
type connected struct{ http *http.Client }

// NewClient makes a client with no connection yet (Connect). At most inFlight calls wait at once; one more is answered
// gitview.ErrBusy at once.
func NewClient(holder Holder, inFlight int, log *slog.Logger) (*Client, error) {
	if holder == nil || inFlight < 1 || log == nil {
		return nil, errors.New("peer: a client needs an address, a bound and a log")
	}
	return &Client{holder: holder, inFlight: make(chan struct{}, inFlight), log: log}, nil
}

// Connect gives the client the cell's peer HTTP client (cellpeer), which the server can make only after its modules started. Until
// then a call is answered gitview.ErrNotReady.
func (c *Client) Connect(httpClient *http.Client) { c.peers.Store(&connected{http: httpClient}) }

// call makes one call. The error is the other server's (as the sentinels of gitview), or gitview.ErrBusy or gitview.ErrUnreachable;
// publishing says the call moves a branch, so a failure after it may have been sent is gitview.ErrUnknown.
func call[A, R any](ctx context.Context, c *Client, op string, caller gitview.Caller, args A, limit time.Duration, publishing bool) (R, error) {
	var out answer[R]
	peers := c.peers.Load()
	if peers == nil {
		return out.Result, gitview.ErrNotReady
	}
	select {
	case c.inFlight <- struct{}{}:
		defer func() { <-c.inFlight }()
	default:
		return out.Result, gitview.ErrBusy
	}
	body, err := json.Marshal(request[A]{Caller: caller, Args: args})
	if err != nil {
		return out.Result, fmt.Errorf("peer: write the call: %w", err)
	}
	within, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := http.NewRequestWithContext(within, http.MethodPost, "https://"+c.holder(caller)+pathPrefix+op, bytes.NewReader(body))
	if err != nil {
		return out.Result, fmt.Errorf("peer: the address of the Git server: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := peers.http.Do(req)
	if err != nil {
		return out.Result, c.lost(ctx, op, publishing && !notSent(err), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return out.Result, c.lost(ctx, op, publishing, fmt.Errorf("the Git server answered %s", resp.Status))
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&out); err != nil {
		return out.Result, c.lost(ctx, op, publishing, fmt.Errorf("read the answer: %w", err))
	}
	if out.Error != nil {
		return out.Result, out.Error.decode()
	}
	return out.Result, nil
}

// notSent says the connection never opened, so the other server got nothing.
func notSent(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// lost is the error of a call that got no answer.
func (c *Client) lost(ctx context.Context, op string, maybeDone bool, err error) error {
	if ctx.Err() == nil {
		c.log.Warn("the Git server did not answer", "operation", op, "error", err)
	}
	switch {
	case maybeDone:
		return fmt.Errorf("%w: %w", gitview.ErrUnknown, err)
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return fmt.Errorf("%w: %w: %w", gitview.ErrUnreachable, gitview.ErrNotReady, err)
}

// Refs is git.Browser.
func (c *Client) Refs(ctx context.Context, who gitview.Caller, q gitview.RefQuery) (gitview.RefPage, error) {
	return call[gitview.RefQuery, gitview.RefPage](ctx, c, opRefs, who, q, ReadTime, false)
}

// Commits is git.Browser.
func (c *Client) Commits(ctx context.Context, who gitview.Caller, q gitview.CommitQuery) (gitview.CommitPage, error) {
	return call[gitview.CommitQuery, gitview.CommitPage](ctx, c, opCommits, who, q, ReadTime, false)
}

// Commit is git.Browser.
func (c *Client) Commit(ctx context.Context, who gitview.Caller, rev, path string) (gitview.Commit, error) {
	return call[revPath, gitview.Commit](ctx, c, opCommit, who, revPath{rev, path}, ReadTime, false)
}

// Raw is git.Browser.
func (c *Client) Raw(ctx context.Context, who gitview.Caller, rev, path string) ([]byte, error) {
	return call[revPath, []byte](ctx, c, opRaw, who, revPath{rev, path}, ReadTime, false)
}

// Tree is git.Browser.
func (c *Client) Tree(ctx context.Context, who gitview.Caller, q gitview.TreeQuery) (gitview.Tree, error) {
	return call[gitview.TreeQuery, gitview.Tree](ctx, c, opTree, who, q, ReadTime, false)
}

// Blob is git.Browser.
func (c *Client) Blob(ctx context.Context, who gitview.Caller, rev, path string) (gitview.Blob, error) {
	return call[revPath, gitview.Blob](ctx, c, opBlob, who, revPath{rev, path}, ReadTime, false)
}

// Compare is git.Browser.
func (c *Client) Compare(ctx context.Context, who gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	return call[gitview.CompareQuery, gitview.Compare](ctx, c, opCompare, who, q, ReadTime, false)
}

// Blame is git.Browser.
func (c *Client) Blame(ctx context.Context, who gitview.Caller, q gitview.BlameQuery) (gitview.Blame, error) {
	return call[gitview.BlameQuery, gitview.Blame](ctx, c, opBlame, who, q, ReadTime, false)
}

// PrepareWrite is git.Writer.
func (c *Client) PrepareWrite(ctx context.Context, who gitview.Caller, w gitview.Write) (gitview.Prepared, error) {
	return call[gitview.Write, gitview.Prepared](ctx, c, opPrepare, who, w, WriteTime, false)
}

// PublishWrite is git.Writer.
func (c *Client) PublishWrite(ctx context.Context, who gitview.Caller, p gitview.Prepared) (gitview.Published, error) {
	return call[gitview.Prepared, gitview.Published](ctx, c, opPublish, who, p, WriteTime, true)
}

// Holds is git.Writer.
func (c *Client) Holds(ctx context.Context, who gitview.Caller, branch, commit string) (bool, error) {
	return call[branchCommit, bool](ctx, c, opHolds, who, branchCommit{branch, commit}, ReadTime, false)
}
