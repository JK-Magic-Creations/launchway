package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// An upload is an object of a module's own kind that a client sends in parts over many requests, to any server, and that is committed once
// under a digest the kernel checked while the bytes went by. It is a growing object (grow.go) with the forms a module needs: each decides in
// the module's unit of work and holds the Organization of that unit, which the module cannot name, and the caller of the unit, in whose
// name every form after the unit records what it changes. The bytes move after the unit has ended, so no transaction is open while a body
// streams. The running SHA-256 is the kernel's: its state is kept, sealed, in the growing object's own row, written in the statement that
// makes a part durable, so it stands for exactly the bytes the row holds and no module can supply or change it.

// ErrTooLarge says an upload would hold more than the limit the module gave it. Nothing past the limit was kept.
var ErrTooLarge = errors.New("blob: the upload would be larger than its limit")

// ErrTooManyUploads says the Organization has as many uploads open as it may (GrowConfig.MaxOpenUploads).
var ErrTooManyUploads = errors.New("blob: the Organization has too many uploads open")

// ErrTruncated says the body of a part ended with an error (the client went away) and not with its end: the part it was reading was not
// kept. TruncatedError says where the upload stands.
var ErrTruncated = errors.New("blob: the body of the part did not end cleanly")

// TruncatedError is a body that failed while a part was read: Received is how many bytes the upload holds (what came before that part),
// where the writer sends again from, and Err is what the body failed with.
type TruncatedError struct {
	Received int64
	Err      error
}

func (e *TruncatedError) Error() string {
	return ErrTruncated.Error() + ": the upload holds " + strconv.FormatInt(e.Received, 10) + " bytes: " + e.Err.Error()
}

// Is makes a TruncatedError ErrTruncated.
func (*TruncatedError) Is(target error) bool { return target == ErrTruncated }

// Unwrap is what the body failed with.
func (e *TruncatedError) Unwrap() error { return e.Err }

// caller is who asked, and through what: what the unit of the module carried, kept by the forms of an upload so that each form that
// runs after the unit can hold the context it is given to it. The context is the one the part that authenticated the caller made (the API
// part's door puts it in the request a handler is given), and a form does not make one: it checks the one it is given.
type caller struct {
	actor entry.Actor
	call  entry.Call
	set   bool
}

func callerOf(ctx context.Context) caller {
	actor, ok := entry.ActorFrom(ctx)
	call, _ := entry.CallFrom(ctx)
	return caller{actor: actor, call: call, set: ok}
}

// holds says the context names the caller of the unit, and through the same call, so the entries recorded in it name them.
func (c caller) holds(ctx context.Context) error {
	if !c.set || callerOf(ctx) != c {
		return fmt.Errorf("%w: %w", ErrInvalid, ErrCaller)
	}
	return nil
}

// UploadStart is the decision to start an upload of a kind of the module, made in its unit of work.
type UploadStart struct {
	s      *Service
	scope  tenancy.Scope
	kind   string
	holder Holder
	who    caller
}

// Upload is an upload of the module's, as it was decided in a unit of work. It holds the Organization the unit was for and the caller.
type Upload struct {
	s     *Service
	scope tenancy.Scope
	id    uuid.UUID
	who   caller
	// State is how far the object had come when the unit decided: how many bytes are durable.
	State Growing
}

// StartUploadIn decides, in the unit of work, to start an upload of a kind the module declared (its name starts with the module's), held by
// a record of the module (the holder's name is the module's). The unit changes things (a read-only unit is refused) and has a caller,
// whom Create and the forms after it name in the ledger. It makes nothing: Create does, after the unit.
func (b *UploadUnits) StartUploadIn(ctx context.Context, u *work.Unit, kind string, holder Holder) (UploadStart, error) {
	_, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return UploadStart{}, err
	}
	if u.ReadOnly() {
		return UploadStart{}, fmt.Errorf("%w: an upload starts in a unit that may change things", ErrInvalid)
	}
	if !strings.HasPrefix(kind, u.Module()+"-") {
		return UploadStart{}, fmt.Errorf("%w: %q is not a kind of module %s", ErrUnknownKind, kind, u.Module())
	}
	if holder.Name != u.Module() {
		return UploadStart{}, fmt.Errorf("%w: the holder of an upload is a record of the module %s", ErrInvalid, u.Module())
	}
	if err = holder.valid(); err != nil {
		return UploadStart{}, err
	}
	who := callerOf(ctx)
	if !who.set {
		return UploadStart{}, ErrCaller
	}
	return UploadStart{s: b.s, scope: k.Scope, kind: kind, holder: holder, who: who}, nil
}

// Create makes the growing object and gives the writer its lease, in the name of the caller of the unit. It runs after the unit, in
// transactions of its own: when the module's unit then fails to keep the id, the object is one nobody writes and the sweep removes it
// when it has been idle. An Organization with as many uploads open as it may have is refused (ErrTooManyUploads).
func (st UploadStart) Create(ctx context.Context) (Upload, Lease, error) {
	if err := st.who.holds(ctx); err != nil {
		return Upload{}, Lease{}, err
	}
	g, lease, err := st.s.CreateGrowing(ctx, st.scope, GrowParams{Kind: st.kind, Holder: st.holder, Note: st.withinOpenCap})
	if err != nil {
		return Upload{}, Lease{}, err
	}
	return Upload{s: st.s, scope: st.scope, id: g.ID, who: st.who, State: g}, lease, nil
}

// withinOpenCap refuses, in the transaction that makes the upload and with its row written, an upload past the Organization's cap: the
// count includes this one, and the lock makes the uploads of the Organization count one after the other, so the cap holds however many
// start at once.
func (st UploadStart) withinOpenCap(ctx context.Context, tx tenancy.Tx, _ uuid.UUID, _ int64) error {
	q, org := blobdb.New(tx), st.scope.Organization().ID()
	if err := q.LockOpenUploads(ctx, org); err != nil {
		return err
	}
	open, err := q.CountOpenGrowing(ctx, blobdb.CountOpenGrowingParams{OrgID: org, HolderName: st.holder.Name})
	switch {
	case err != nil:
		return err
	case open > int64(st.s.cfg.Grow.MaxOpenUploads):
		return fmt.Errorf("%w: the most an Organization may have open is %d", ErrTooManyUploads, st.s.cfg.Grow.MaxOpenUploads)
	}
	return nil
}

// UploadIn decides, in the unit of work, to go on with an upload of the module's: it is there and of a kind of the module's, and it says how far
// it has come. Another Organization's object, another module's and none are all ErrNotFound. The forms after the unit are in the name of
// the unit's caller, and only a unit that may change things gives them one: an upload resumed in a read-only unit carries no caller, so
// it says how far it has come (State, ID) and every form that changes it is ErrCaller. A module resumes an upload it means to write in a
// unit that may change things, which asks for a permission to write.
func (b *UploadUnits) UploadIn(ctx context.Context, u *work.Unit, id uuid.UUID) (Upload, error) {
	r, err := (&Units{s: b.s}).ReadIn(ctx, u, id)
	if err != nil {
		return Upload{}, err
	}
	var who caller
	if !u.ReadOnly() {
		who = callerOf(ctx)
	}
	return Upload{s: r.s, scope: r.scope, id: id, who: who, State: r.State}, nil
}

// ID is the id of the object.
func (up Upload) ID() uuid.UUID { return up.id }

// TakeLease gives the lease to a new writer once the last one's has run out, and says how many bytes are durable (see Service.TakeLease).
func (up Upload) TakeLease(ctx context.Context) (Lease, Appended, error) {
	if err := up.who.holds(ctx); err != nil {
		return Lease{}, Appended{}, err
	}
	return up.s.TakeLease(ctx, up.scope, up.id)
}

// Abandon gives the upload up, for the holder of the lease: its parts are removed and its room given back.
func (up Upload) Abandon(ctx context.Context, token int64) error {
	if err := up.who.holds(ctx); err != nil {
		return err
	}
	return up.s.AbandonGrowing(ctx, up.scope, up.id, token)
}

// StreamParams says where a body goes in an upload.
type StreamParams struct {
	// Token is the lease the writer holds.
	Token int64
	// Offset is where the body starts: how many bytes the writer believes are durable. A different place is an OffsetError that says where.
	Offset int64
	// Body is read until it ends. It is read in parts of at most Segment bytes, one buffer for the whole call.
	Body io.Reader
	// Max is the most bytes the whole upload may hold, from a setting of the module; more is ErrTooLarge, and nothing past it is kept.
	Max int64
	// Segment is the size of a part, at most the part's own limit; zero is the limit.
	Segment int64
}

// Streamed is how far a Stream came, whether it ended well or not: how many bytes are durable.
type Streamed struct {
	Received int64
}

// segment is the size of the parts of a Stream, or the refusal of its parameters.
func (p StreamParams) segment(limit int64) (int64, error) {
	if p.Offset < 0 || p.Max <= 0 || p.Body == nil {
		return 0, fmt.Errorf("%w: an upload part starts at 0 or after, with a body and a limit", ErrInvalid)
	}
	if p.Segment > 0 {
		return min(limit, p.Segment), nil
	}
	return limit, nil
}

// growingRow reads the row of the upload as it stands, and the running digest it holds: the state sealed in the row (a fresh digest for
// a row that holds nothing). A row whose state is not the state of exactly its bytes is ErrInvalid: no digest of it can be checked.
func (up Upload) growingRow(ctx context.Context) (blobdb.KernelBlobGrowing, runningDigest, error) {
	var row blobdb.KernelBlobGrowing
	var state []byte
	err := up.s.tx(ctx, up.scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) (qerr error) {
		if row, qerr = q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: up.scope.Organization().ID(), ID: up.id}); qerr != nil {
			return notFound(qerr)
		}
		if !row.DigestStateSealed.IsZero() {
			state, qerr = up.s.openDigestState(ctx, tx, up.scope, up.id, row.DigestStateSealed)
		}
		return qerr
	})
	if err != nil {
		return row, nil, err
	}
	h, err := resumeDigest(state, row.PlainSize)
	return row, h, err
}

// Stream reads the body into parts, appends each at the offset it belongs and runs the SHA-256 of the whole upload over what was made
// durable, keeping the digest's state in the upload's row. The offset must be where the upload stands (an OffsetError says where
// otherwise). A part that did not arrive whole is not kept, and what came before it is: a body that fails (the client went away) is a
// TruncatedError that names where the upload stands, and only a body that ends cleanly makes the last part short, which is no error.
// The call holds one buffer, of the size of its parts, for as long as it runs, taken from the part's budget of upload memory
// (Config.MaxUploadBufferBytes, of which an Organization holds at most Config.MaxUploadBufferBytesPerOrg): a call that finds none after
// the wait is told ErrBusy and may try again. It records its entries in the
// name of the caller of the unit that decided the upload.
func (up Upload) Stream(ctx context.Context, p StreamParams) (Streamed, error) {
	ctx, h, buf, release, at, err := up.prepare(ctx, p)
	if err != nil {
		return at, err
	}
	defer release()
	return up.pump(ctx, p, h, buf, at.Received)
}

// prepare checks the call against the upload and takes what the call needs: the context that names the caller, the running digest made
// again from the kernel's sealed state, and the one buffer of the call. The Streamed it returns says where the upload stands, for an
// error to be answered with.
func (up Upload) prepare(ctx context.Context, p StreamParams) (context.Context, runningDigest, []byte, func(), Streamed, error) {
	if err := up.who.holds(ctx); err != nil {
		return nil, nil, nil, nil, Streamed{}, err
	}
	seg, err := p.segment(up.s.cfg.Grow.MaxSegmentSize)
	if err != nil {
		return nil, nil, nil, nil, Streamed{}, err
	}
	row, h, err := up.growingRow(ctx)
	switch {
	case err != nil:
		return nil, nil, nil, nil, Streamed{}, err
	case row.State != GrowingOpen:
		return nil, nil, nil, nil, Streamed{}, ErrNotGrowing
	case row.PlainSize != p.Offset:
		return nil, nil, nil, nil, Streamed{Received: row.PlainSize}, &OffsetError{Received: row.PlainSize}
	case p.Offset > p.Max:
		return nil, nil, nil, nil, Streamed{Received: p.Offset}, ErrTooLarge
	}
	buf, release, err := up.s.uploadBuffer(ctx, up.scope.Organization().ID(), min(seg, roomAndOne(p.Max, p.Offset)))
	if err != nil {
		return nil, nil, nil, nil, Streamed{Received: p.Offset}, err
	}
	return ctx, h, buf, release, Streamed{Received: p.Offset}, nil
}

// pump reads the body into parts of the buffer's size and appends each at the offset it belongs.
func (up Upload) pump(ctx context.Context, p StreamParams, h runningDigest, buf []byte, at int64) (Streamed, error) {
	var err error
	for {
		n, eof, rerr := fill(p.Body, buf[:min(int64(len(buf)), roomAndOne(p.Max, at))])
		switch {
		case rerr != nil:
			return Streamed{Received: at}, &TruncatedError{Received: at, Err: rerr}
		case int64(n) > p.Max-at:
			return Streamed{Received: at}, ErrTooLarge
		case n == 0:
			return Streamed{Received: at}, nil
		}
		part := buf[:n]
		if _, err = h.Write(part); err != nil {
			return Streamed{Received: at}, err
		}
		state, merr := h.MarshalBinary()
		if merr != nil {
			return Streamed{Received: at}, merr
		}
		got, aerr := up.s.appendPart(ctx, up.scope, up.id, p.Token, at, bytes.NewReader(part), int64(n), store.SHA256Hex(part), state)
		switch {
		case aerr != nil:
			return Streamed{Received: at}, aerr
		case got.Received != at+int64(n):
			// The object already held a part at this place (an append sent again): the digest cannot say what it ran over.
			return Streamed{Received: at}, &OffsetError{Received: got.Received}
		}
		at += int64(n)
		if eof {
			return Streamed{Received: at}, nil
		}
	}
}

// roomAndOne is how many bytes may be read where at of limit are held: the room that is left and one byte more, which is how a body
// past the limit is seen. A limit at the end of the integers stays there instead of going past it to a negative count.
func roomAndOne(limit, at int64) int64 {
	if left := limit - at; left < math.MaxInt64 {
		return left + 1
	}
	return math.MaxInt64
}

// uploadBuffer takes a buffer of n bytes of an Organization's from the budget of upload memory, waiting for room at most
// Config.UploadBufferWait, and gives it back with release. The bytes are given back too when the buffer cannot be made.
func (s *Service) uploadBuffer(ctx context.Context, org uuid.UUID, n int64) (buf []byte, release func(), err error) {
	waited, cancel := context.WithTimeout(ctx, s.cfg.UploadBufferWait)
	defer cancel()
	if err = s.uploadBuffers.take(waited, org, n); err != nil {
		switch {
		case errors.Is(err, ErrInvalid):
			return nil, nil, err
		case ctx.Err() != nil:
			return nil, nil, ctx.Err()
		}
		return nil, nil, fmt.Errorf("%w: the memory for the parts of uploads is in use", ErrBusy)
	}
	give := func() { s.uploadBuffers.give(org, n) }
	defer func() {
		if buf == nil {
			give()
		}
	}()
	return make([]byte, n), give, nil
}

// fill reads p until it is full or the body ends. A body ends with io.EOF and nothing else: any other error (an io.ErrUnexpectedEOF a
// connection that went away gives, too) is a body that failed, and the bytes read are not a part.
func fill(body io.Reader, p []byte) (n int, eof bool, err error) {
	for n < len(p) {
		m, rerr := body.Read(p[n:])
		n += m
		switch {
		case errors.Is(rerr, io.EOF):
			return n, true, nil
		case rerr != nil:
			return n, false, rerr
		}
	}
	return n, false, nil
}

// Commit ends the upload when the digest of what it holds is the one the client declared: size is how many bytes the client says it sent,
// which must be what is durable, and the digest is checked against the running digest the kernel kept in the upload's row. A digest that
// is not want abandons the upload, so nothing of it is kept, and is ErrIntegrity. The blob part then makes the ordinary object and checks
// the digest again.
func (up Upload) Commit(ctx context.Context, token, size int64, want []byte) (Growing, error) {
	if err := up.who.holds(ctx); err != nil {
		return Growing{}, err
	}
	if len(want) != sha256.Size {
		return Growing{}, fmt.Errorf("%w: the digest declared for an upload is %d bytes, not %d", ErrInvalid, len(want), sha256.Size)
	}
	row, h, err := up.growingRow(ctx)
	switch {
	case err != nil:
		return Growing{}, err
	case row.State != GrowingOpen:
		return Growing{}, ErrNotGrowing
	case row.PlainSize != size:
		return Growing{}, &OffsetError{Received: row.PlainSize}
	}
	got := h.Sum(nil)
	if !sameDigest(got, want) {
		if aerr := up.Abandon(ctx, token); aerr != nil {
			return Growing{}, errors.Join(fmt.Errorf("%w: the bytes of the upload are not the digest declared for it", ErrIntegrity), aerr)
		}
		return Growing{}, fmt.Errorf("%w: the bytes of the upload are not the digest declared for it", ErrIntegrity)
	}
	return up.s.CommitGrowing(ctx, up.scope, up.id, token, size, got)
}

// runningDigest is a SHA-256 that can keep its state between requests.
type runningDigest interface {
	io.Writer
	Sum([]byte) []byte
	encoding.BinaryMarshaler
	encoding.BinaryUnmarshaler
}

// digestStateLen is the size of the state of a SHA-256: the magic, eight words, a block and the count of bytes.
const digestStateLen = 4 + 8*4 + 64 + 8

// resumeDigest makes the running digest of the state a row holds, which must stand for exactly n bytes; no state is the digest of none.
func resumeDigest(state []byte, n int64) (runningDigest, error) {
	m, ok := sha256.New().(runningDigest)
	if !ok {
		return nil, fmt.Errorf("%w: the digest cannot keep its state", ErrInvalid)
	}
	if len(state) == 0 && n == 0 {
		return m, nil
	}
	if len(state) != digestStateLen || !digestCounts(state, n) || m.UnmarshalBinary(state) != nil {
		return nil, fmt.Errorf("%w: the upload holds no digest state for its %d bytes", ErrInvalid, n)
	}
	return m, nil
}

// digestCounts says the running digest state in state is over exactly n bytes: the count is the state's last eight bytes.
func digestCounts(state []byte, n int64) bool {
	counted := binary.BigEndian.Uint64(state[digestStateLen-8:])
	return counted <= math.MaxInt64 && int64(counted) == n
}
