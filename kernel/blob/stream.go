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
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// An upload is an object of a module's own kind that a client sends in parts over many requests, to any server, and that is committed once
// under a digest the part checked while the bytes went by. It is a growing object (grow.go) with the forms a module needs: each decides in
// the module's unit of work and holds the Organization of that unit, which the module cannot name, and the bytes move after the unit has
// ended, so no transaction is open while a body streams. A module keeps what it must to go on in its own row: the id, the lease token, how
// far the object had come and the state of the running digest (Streamed.State), which is not a secret but is kept sealed all the same.

// ErrTooLarge says an upload would hold more than the limit the module gave it. Nothing past the limit was kept.
var ErrTooLarge = errors.New("blob: the upload would be larger than its limit")

// ErrDigestState says the state of a running digest is not that of the bytes the upload holds at the offset given: it is not a state of
// this package's making, or it stands for another number of bytes. Upload.DigestAt makes the state again from the bytes.
var ErrDigestState = errors.New("blob: the state of the running digest does not belong to this offset")

// UploadStart is the decision to start an upload of a kind of the module, made in its unit of work.
type UploadStart struct {
	s      *Service
	scope  tenancy.Scope
	kind   string
	holder Holder
}

// Upload is an upload of the module's, as it was decided in a unit of work. It holds the Organization the unit was for.
type Upload struct {
	s     *Service
	scope tenancy.Scope
	id    uuid.UUID
	// State is how far the object had come when the unit decided: how many bytes are durable.
	State Growing
}

// StartUploadIn decides, in the unit of work, to start an upload of a kind the module declared (its name starts with the module's), held by
// a record of the module (the holder's name is the module's). It makes nothing: Create does, after the unit.
func (b *Units) StartUploadIn(ctx context.Context, u *work.Unit, kind string, holder Holder) (UploadStart, error) {
	_, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return UploadStart{}, err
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
	return UploadStart{s: b.s, scope: k.Scope, kind: kind, holder: holder}, nil
}

// Create makes the growing object and gives the writer its lease. It runs after the unit, in transactions of its own: when the module's
// unit then fails to keep the id, the object is one nobody writes and the sweep removes it when it has been idle.
func (st UploadStart) Create(ctx context.Context) (Upload, Lease, error) {
	g, lease, err := st.s.CreateGrowing(ctx, st.scope, GrowParams{Kind: st.kind, Holder: st.holder})
	if err != nil {
		return Upload{}, Lease{}, err
	}
	return Upload{s: st.s, scope: st.scope, id: g.ID, State: g}, lease, nil
}

// UploadIn decides, in the unit of work, to go on with an upload of the module's: it is there and of a kind of the module's, and it says how far
// it has come. Another Organization's object, another module's and none are all ErrNotFound.
func (b *Units) UploadIn(ctx context.Context, u *work.Unit, id uuid.UUID) (Upload, error) {
	r, err := b.ReadIn(ctx, u, id)
	if err != nil {
		return Upload{}, err
	}
	return Upload{s: r.s, scope: r.scope, id: id, State: r.State}, nil
}

// ID is the id of the object.
func (up Upload) ID() uuid.UUID { return up.id }

// TakeLease gives the lease to a new writer once the last one's has run out, and says how many bytes are durable (see Service.TakeLease).
func (up Upload) TakeLease(ctx context.Context) (Lease, Appended, error) {
	return up.s.TakeLease(ctx, up.scope, up.id)
}

// Abandon gives the upload up, for the holder of the lease: its parts are removed and its room given back.
func (up Upload) Abandon(ctx context.Context, token int64) error {
	return up.s.AbandonGrowing(ctx, up.scope, up.id, token)
}

// StreamParams says where a body goes in an upload.
type StreamParams struct {
	// Token is the lease the writer holds.
	Token int64
	// Offset is where the body starts: how many bytes the writer believes are durable. A different place is an OffsetError that says where.
	Offset int64
	// Body is read until it ends. It is read in parts of at most Segment bytes, each held in memory while it is sent.
	Body io.Reader
	// Max is the most bytes the whole upload may hold, from a setting of the module; more is ErrTooLarge, and nothing past it is kept.
	Max int64
	// Segment is the size of a part, at most the part's own limit; zero is the limit. A module with a budget of buffered bytes sets it.
	Segment int64
	// State is the state of the running digest at Offset (nil at 0), as the last Stream or DigestAt gave it.
	State []byte
}

// Streamed is how far a Stream came, whether it ended well or not: what is durable, and the state of the running digest at that place.
type Streamed struct {
	Received int64
	State    []byte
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

// Stream reads the body into parts, appends each at the offset it belongs and runs the SHA-256 of the whole upload over what was made
// durable. A part that did not arrive whole (the body failed while it was read) is not kept; what came before it is, and the answer says
// where the upload stands, with the error. A body that ends makes the last part short, and that is no error.
func (up Upload) Stream(ctx context.Context, p StreamParams) (Streamed, error) {
	seg, err := p.segment(up.s.cfg.Grow.MaxSegmentSize)
	if err != nil {
		return Streamed{}, err
	}
	h, err := resumeDigest(p.State, p.Offset)
	if err != nil {
		return Streamed{}, err
	}
	at := p.Offset
	done := func(err error) (Streamed, error) {
		state, merr := marshalDigest(h)
		return Streamed{Received: at, State: state}, errors.Join(err, merr)
	}
	for {
		buf := make([]byte, min(seg, p.Max-at+1))
		n, rerr := io.ReadFull(p.Body, buf)
		last := errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF)
		switch {
		case rerr != nil && !last:
			return done(rerr)
		case int64(n) > p.Max-at:
			return done(ErrTooLarge)
		case n == 0:
			return done(nil)
		}
		part := buf[:n]
		got, aerr := up.s.Append(ctx, up.scope, up.id, p.Token, at, bytes.NewReader(part), int64(n), store.SHA256Hex(part))
		switch {
		case aerr != nil:
			return done(aerr)
		case got.Received != at+int64(n):
			// The object already held a part at this place (an append sent again): the digest cannot say what it ran over.
			return done(&OffsetError{Received: got.Received})
		}
		if _, werr := h.Write(part); werr != nil {
			return done(werr)
		}
		at += int64(n)
		if last {
			return done(nil)
		}
	}
}

// DigestAt makes the state of the running digest again from the first upto bytes the upload holds, for a module whose row of the state is
// behind what is durable (it stopped between the part and the row).
func (up Upload) DigestAt(ctx context.Context, upto int64) (state []byte, err error) {
	r, _, err := up.s.OpenGrowing(ctx, up.scope, up.id, 0, upto)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := r.Close(); cerr != nil && err == nil {
			state, err = nil, cerr
		}
	}()
	h, err := resumeDigest(nil, 0)
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(h, r)
	if err != nil {
		return nil, err
	}
	if n != upto {
		return nil, &OffsetError{Received: n}
	}
	return marshalDigest(h)
}

// Commit ends the upload when the digest of what it holds is the one the client declared: size is what is durable and state the running
// digest at that place. A digest that is not want abandons the upload, so nothing of it is kept, and is ErrIntegrity. The blob part then
// makes the ordinary object and checks the digest again.
func (up Upload) Commit(ctx context.Context, token, size int64, want, state []byte) (Growing, error) {
	if len(want) != sha256.Size {
		return Growing{}, fmt.Errorf("%w: the digest declared for an upload is %d bytes, not %d", ErrInvalid, len(want), sha256.Size)
	}
	h, err := resumeDigest(state, size)
	if err != nil {
		return Growing{}, err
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

// resumeDigest makes the running digest of a state that stands for exactly n bytes; no state is the digest of none.
func resumeDigest(state []byte, n int64) (runningDigest, error) {
	m, ok := sha256.New().(runningDigest)
	if !ok {
		return nil, fmt.Errorf("%w: the digest cannot keep its state", ErrInvalid)
	}
	if len(state) == 0 && n == 0 {
		return m, nil
	}
	if len(state) != digestStateLen || strconv.FormatUint(binary.BigEndian.Uint64(state[digestStateLen-8:]), 10) != strconv.FormatInt(n, 10) || m.UnmarshalBinary(state) != nil {
		return nil, ErrDigestState
	}
	return m, nil
}

func marshalDigest(h runningDigest) ([]byte, error) { return h.MarshalBinary() }
