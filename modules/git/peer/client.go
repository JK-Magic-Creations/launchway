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
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// The times one call may take, beyond what the caller's own context says.
const (
	// ReadTime is the time of a read.
	ReadTime = 30 * time.Second
	// ArchiveTime is the time of making a snapshot and sending it.
	ArchiveTime = 5 * time.Minute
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
	// share is the most of those places one Organization may hold, so that its slow reads leave room for every other's.
	share int
	// archives are apart from the places of calls: a download is as slow as who downloads, and must not keep reads and commits out.
	archives *gitview.Places
	mu       sync.Mutex
	held     map[uuid.UUID]int
	log      *slog.Logger
}

// connected is what Connect gave.
type connected struct{ http, archives *http.Client }

// NewClient makes a client with no connection yet (Connect). At most inFlight calls wait at once, half of them at most for one
// Organization; one more is answered gitview.ErrBusy at once.
func NewClient(holder Holder, inFlight int, clk clock.Clock, log *slog.Logger) (*Client, error) {
	if holder == nil || clk == nil || inFlight < 1 || log == nil {
		return nil, errors.New("peer: a client needs an address, a bound and a log")
	}
	return &Client{holder: holder, inFlight: make(chan struct{}, inFlight), share: max(1, inFlight/2), held: map[uuid.UUID]int{}, log: log,
		archives: gitview.NewPlaces(gitview.ArchivesAtOnce, gitview.ArchivesPerOrgAtOnce, clk)}, nil
}

// Connect gives the client the cell's peer HTTP clients (cellpeer), which the server can make only after its modules started: one for
// calls, and one with the longer time of ArchiveTime for archives. Until then a call is answered gitview.ErrNotReady.
func (c *Client) Connect(calls, archives *http.Client) {
	c.peers.Store(&connected{http: calls, archives: archives})
}

// call makes one call. The error is the other server's (as the sentinels of gitview), or gitview.ErrBusy or gitview.ErrUnreachable;
// publishing says the call moves a branch, so a failure after it may have been sent is gitview.ErrUnknown.
// files are the contents that follow the message as they are, in the order of the arguments that name them.
func call[A, R any](ctx context.Context, c *Client, op string, caller gitview.Caller, args A, limit time.Duration, publishing bool, files ...*gitview.Stream) (R, error) {
	var out answer[R]
	peers := c.peers.Load()
	if peers == nil {
		return out.Result, gitview.ErrNotReady
	}
	leave, ok := c.enter(caller.Organization)
	if !ok {
		return out.Result, gitview.ErrBusy
	}
	defer leave()
	body, err := encode(request[A]{Caller: caller, Args: args})
	if err != nil {
		return out.Result, fmt.Errorf("peer: write the call: %w", err)
	}
	if len(body) > maxRequest {
		return out.Result, gitview.ErrTooLarge
	}
	within, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	sent, size := message(body, files)
	req, err := http.NewRequestWithContext(within, http.MethodPost, "https://"+c.holder(caller)+pathPrefix+op, sent)
	if err != nil {
		return out.Result, fmt.Errorf("peer: the address of the Git server: %w", err)
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/json")
	resp, err := peers.http.Do(req)
	if err != nil {
		return out.Result, c.lost(ctx, op, publishing && !notSent(err), err)
	}
	defer c.done(ctx, op, resp.Body)
	if resp.StatusCode == http.StatusRequestEntityTooLarge {
		return out.Result, gitview.ErrTooLarge
	}
	if resp.StatusCode != http.StatusOK {
		return out.Result, c.lost(ctx, op, publishing, fmt.Errorf("the Git server answered %s", resp.Status))
	}
	answered := &io.LimitedReader{R: resp.Body, N: maxAnswer + 1}
	if err = json.NewDecoder(answered).Decode(&out); err != nil {
		if answered.N == 0 && !publishing {
			return out.Result, gitview.ErrTooLarge
		}
		return out.Result, c.lost(ctx, op, publishing, fmt.Errorf("read the answer: %w", err))
	}
	if out.Error != nil {
		return out.Result, out.Error.decode()
	}
	return out.Result, nil
}

// message is what is sent and how long it is: the call, and the contents of the files after it. A call with no file is one the client
// can read again, as for a connection that was closed under it.
func message(body []byte, files []*gitview.Stream) (io.Reader, int64) {
	if len(files) == 0 {
		return bytes.NewReader(body), int64(len(body))
	}
	parts, size := []io.Reader{bytes.NewReader(body)}, int64(len(body))
	for _, f := range files {
		parts, size = append(parts, f.Open()), size+f.Size
	}
	return io.MultiReader(parts...), size
}

// enter takes a place for a call of the Organization, and says whether there was one. What it returns gives the place back.
func (c *Client) enter(org uuid.UUID) (leave func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held[org] >= c.share {
		return nil, false
	}
	select {
	case c.inFlight <- struct{}{}:
	default:
		return nil, false
	}
	c.held[org]++
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.held[org]--; c.held[org] == 0 {
			delete(c.held, org)
		}
		<-c.inFlight
	}, true
}

// done closes an answer that was read; what closing says is only logged, since the answer is already had or lost.
func (c *Client) done(ctx context.Context, op string, body io.Closer) {
	if err := body.Close(); err != nil {
		c.log.LogAttrs(ctx, slog.LevelDebug, "peer: close an answer", slog.String("call", op), slog.Any("error", err))
	}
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

// Names is git.Browser.
func (c *Client) Names(ctx context.Context, who gitview.Caller) ([]gitview.RefAt, error) {
	return call[struct{}, []gitview.RefAt](ctx, c, opNames, who, struct{}{}, ReadTime, false)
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

// Archive is git.Browser. The bytes are read from the other server as the caller reads them, so a place of the archives is kept until
// the answer is closed; a failure comes as an answer of JSON, as every call's does.
func (c *Client) Archive(ctx context.Context, who gitview.Caller, q gitview.ArchiveQuery) (io.ReadCloser, int64, error) {
	peers := c.peers.Load()
	if peers == nil {
		return nil, 0, gitview.ErrNotReady
	}
	leave, ok := c.archives.Enter(who.Organization)
	if !ok {
		return nil, 0, gitview.ErrBusy
	}
	within, cancel := context.WithTimeout(ctx, ArchiveTime)
	end := func() {
		cancel()
		leave()
	}
	resp, err := c.askArchive(within, peers, who, q)
	if err != nil {
		end()
		return nil, 0, c.lost(ctx, opArchive, false, err)
	}
	if resp.StatusCode == http.StatusOK && resp.Header.Get("Content-Type") == archiveType && resp.ContentLength >= 0 {
		return &held{ReadCloser: resp.Body, end: end}, resp.ContentLength, nil
	}
	defer end()
	defer c.done(ctx, opArchive, resp.Body)
	var out answer[struct{}]
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, maxRequest)).Decode(&out) != nil || out.Error == nil {
		return nil, 0, c.lost(ctx, opArchive, false, fmt.Errorf("the Git server answered %s", resp.Status))
	}
	return nil, 0, out.Error.decode()
}

func (c *Client) askArchive(ctx context.Context, peers *connected, who gitview.Caller, q gitview.ArchiveQuery) (*http.Response, error) {
	body, err := encode(request[gitview.ArchiveQuery]{Caller: who, Args: q})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+c.holder(who)+pathPrefix+opArchive, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return peers.archives.Do(req)
}

// held is an answer whose place is given back when it is closed.
type held struct {
	io.ReadCloser
	end  func()
	once sync.Once
}

func (h *held) Close() error {
	defer h.once.Do(h.end)
	return h.ReadCloser.Close()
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
	w, files := apart(w)
	return call[gitview.Write, gitview.Prepared](ctx, c, opPrepare, who, w, WriteTime, false, files...)
}

// PrepareMerge is git.Writer.
func (c *Client) PrepareMerge(ctx context.Context, who gitview.Caller, m gitview.Merge) (gitview.Prepared, error) {
	return call[gitview.Merge, gitview.Prepared](ctx, c, opMerge, who, m, WriteTime, false)
}

// PublishWrite is git.Writer.
func (c *Client) PublishWrite(ctx context.Context, who gitview.Caller, p gitview.Prepared) (gitview.Published, error) {
	return call[gitview.Prepared, gitview.Published](ctx, c, opPublish, who, p, WriteTime, true)
}

// Holds is git.Writer.
func (c *Client) Holds(ctx context.Context, who gitview.Caller, branch, commit string) (bool, error) {
	return call[branchCommit, bool](ctx, c, opHolds, who, branchCommit{branch, commit}, ReadTime, false)
}
