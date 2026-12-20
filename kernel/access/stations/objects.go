package stations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The ways a Station's write of an object is refused.
var (
	// ErrNotAnObject: the item's kind declares no object of that name, so nothing is stored for it.
	ErrNotAnObject = errors.New("stations: the kind of item declares no such object")
	// ErrObjectKind: the call is for the other form of the object (a part appended to an object sent whole, or the reverse).
	ErrObjectKind = errors.New("stations: the object is not written in that form")
	// ErrTooBig: the object would hold more than the module's setting allows.
	ErrTooBig = errors.New("stations: the object would be larger than the Organization allows")
	// ErrNoObject: no part was sent for the object under the fence, so there is nothing to commit.
	ErrNoObject = errors.New("stations: the Station sent nothing for the object under that fence")
)

// BlobParts is the part of the blob service a Station's objects use: a growing object, or an upload in parts.
type BlobParts interface {
	CreateGrowing(ctx context.Context, scope tenancy.Scope, p blob.GrowParams) (blob.Growing, blob.Lease, error)
	Append(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token, offset int64, body io.Reader, size int64, sha256hex string) (blob.Appended, error)
	CommitGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token, size int64, digest []byte) (blob.Growing, error)
	AbandonGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token int64) error
	CreateSession(ctx context.Context, scope tenancy.Scope, p blob.SessionParams) (blob.Session, error)
	UploadPart(ctx context.Context, scope tenancy.Scope, id uuid.UUID, n int, body io.Reader, size int64, sha256hex string) (blob.PartInfo, error)
	Commit(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (blob.Object, error)
	GetSession(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (blob.Session, error)
	Abort(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error
	Unlink(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, h blob.Holder) error
}

// Write is an object a Station may write for an item of a kind, as the module declared it.
type Write struct {
	// Module is the module that owns the kind of item; the object is held by it.
	Module string
	// Name is the object's name.
	Name string
	// BlobKind is the kind of stored object it is.
	BlobKind string
	// Growing says the object grows by parts at an offset; otherwise it is sent whole.
	Growing bool
	// MaxBytes reads the most the object may hold, from the module's setting, in the transaction given.
	MaxBytes func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (int64, error)
}

// ObjectsConfig is what the objects of Stations need.
type ObjectsConfig struct {
	// Blob is the blob service. Required.
	Blob BlobParts
	// Writes are the objects Stations may write, by the kind of item and the name. A kind with none is absent.
	Writes map[string]map[string]Write
	// Clock is the clock of the server. Required.
	Clock clock.Clock
	// ListLimit is the most objects an item may have under one fence (default 100).
	ListLimit int
}

// Objects are the stored objects Stations write for the items they hold. A write is two steps. The first (Plan) runs in the unit of the
// request: it checks that the Station holds the item under the fence and that the kind of the item declares the object, and reads the
// module's limit; it holds no byte. The second runs after that unit has ended and moves the bytes: the blob part opens its own
// transactions, and no transaction of the request is open while bytes flow. An object belongs to one fence of one item: what a Station
// writes under a fence it has since lost goes to an object of that fence, which the module never reads (ObjectsOf takes the item's
// current fence) and which is never committed, so the blob part removes it when it expires.
type Objects struct {
	cfg ObjectsConfig
}

// NewObjects makes the objects of Stations, or says what is missing.
func NewObjects(cfg ObjectsConfig) (*Objects, error) {
	if cfg.Blob == nil || cfg.Clock == nil {
		return nil, fmt.Errorf("%w: the objects need the queue, the blob part and a clock", ErrConfig)
	}
	if cfg.ListLimit <= 0 {
		cfg.ListLimit = 100
	}
	return &Objects{cfg: cfg}, nil
}

// Plan is what the unit of a request found: the object may be written, to this extent, for this subject.
type Plan struct {
	Org     tenancy.Scope
	Item    uuid.UUID
	Fence   int64
	Write   Write
	Subject uuid.UUID
	Max     int64
	// Row is the object already made for the item, the name and the fence; nil before the first part.
	Row *ObjectRow
}

// ObjectRow is the note of an object made for an item under a fence.
type ObjectRow struct {
	ID        uuid.UUID
	Growing   bool
	Committed bool
	// Lease is the token the growing object is written under.
	Lease int64
}

// Plan checks, in the transaction of the request, that station holds item under fence and that the item's kind declares the object
// name. Every refusal of the hold is ErrFence, as every form that names a fence answers; an object the kind does not declare is
// ErrNotAnObject.
func (o *Objects) Plan(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, station, item uuid.UUID, fence int64, name string) (Plan, error) {
	db := itemdb.New(tx)
	org := scope.Organization().ID()
	row, err := db.GetItem(ctx, itemdb.GetItemParams{OrgID: org, ID: item})
	if tenancy.IsNoRows(err) {
		return Plan{}, ErrFence
	}
	if err != nil {
		return Plan{}, err
	}
	if row.State != "leased" || row.Fence != fence || row.StationID == nil || *row.StationID != station ||
		row.LeaseExpiresAt == nil || !row.LeaseExpiresAt.After(o.cfg.Clock.Now()) {
		return Plan{}, ErrFence
	}
	w, ok := o.cfg.Writes[row.Topic][name]
	if !ok {
		return Plan{}, ErrNotAnObject
	}
	max, err := w.MaxBytes(ctx, tx, scope)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Org: scope, Item: item, Fence: fence, Write: w, Subject: row.Subject, Max: max}
	got, err := db.GetObject(ctx, itemdb.GetObjectParams{OrgID: org, ItemID: item, Name: name, Fence: fence})
	switch {
	case err == nil:
		p.Row = &ObjectRow{ID: got.ObjectID, Growing: got.Growing, Committed: got.CommittedAt != nil, Lease: got.LeaseToken}
	case !tenancy.IsNoRows(err):
		return Plan{}, err
	}
	return p, nil
}

// holder is the record the object is referred to by: the module's, and the id of the row of the module the item was queued for.
func (p Plan) holder() blob.Holder { return blob.Holder{Name: p.Write.Module, ID: p.Subject} }

// note makes the row of the object, or finds the one a part of the same fence made first (two parts of one object sent at once), and
// says which id stands.
func (o *Objects) note(ctx context.Context, p Plan, id uuid.UUID, growing bool, lease int64) (ObjectRow, error) {
	stands := ObjectRow{ID: id, Growing: growing, Lease: lease}
	err := tenancy.InOrg(ctx, p.Org, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		db := itemdb.New(tx)
		org := p.Org.Organization().ID()
		if _, err := db.InsertObject(ctx, itemdb.InsertObjectParams{OrgID: org, ItemID: p.Item, Name: p.Write.Name, Fence: p.Fence, ObjectID: id, Growing: growing, LeaseToken: lease, Now: o.cfg.Clock.Now()}); err != nil {
			return err
		}
		got, err := db.GetObject(ctx, itemdb.GetObjectParams{OrgID: org, ItemID: p.Item, Name: p.Write.Name, Fence: p.Fence})
		stands = ObjectRow{ID: got.ObjectID, Growing: got.Growing, Lease: got.LeaseToken, Committed: got.CommittedAt != nil}
		return err
	})
	return stands, err
}

// Append appends a part to the growing object of the item, the name and the fence, at offset, making the object with the first part.
// The part is checked against its size and its SHA-256 as it arrives, and a part already held is not kept twice. blob.ErrNotAtEnd
// says where the object ends.
func (o *Objects) Append(ctx context.Context, p Plan, offset int64, body io.Reader, size int64, sha256hex string) (blob.Appended, error) {
	if !p.Write.Growing {
		return blob.Appended{}, ErrObjectKind
	}
	if offset < 0 || size < 0 || offset+size > p.Max {
		return blob.Appended{}, ErrTooBig
	}
	if p.Row != nil && p.Row.Committed {
		return blob.Appended{}, blob.ErrNotGrowing
	}
	row, err := o.growing(ctx, p)
	if err != nil {
		return blob.Appended{}, err
	}
	return o.cfg.Blob.Append(ctx, p.Org, row.ID, row.Lease, offset, body, size, sha256hex)
}

// growing finds or makes the growing object of the plan. The kernel takes the lease once, when it makes the object, and every part is
// written under it: one fence has one object and one writer, so a part is one append and the ledger holds no entry for it.
func (o *Objects) growing(ctx context.Context, p Plan) (ObjectRow, error) {
	if p.Row != nil {
		return *p.Row, nil
	}
	g, lease, err := o.cfg.Blob.CreateGrowing(ctx, p.Org, blob.GrowParams{Kind: p.Write.BlobKind, Holder: p.holder()})
	if err != nil {
		return ObjectRow{}, err
	}
	stands, err := o.note(ctx, p, g.ID, true, lease.Token)
	if err != nil {
		return ObjectRow{}, err
	}
	if stands.ID != g.ID {
		// Another request of the same fence made the object first: ours is given up, and its lease is used.
		if aerr := o.cfg.Blob.AbandonGrowing(ctx, p.Org, g.ID, lease.Token); aerr != nil && !errors.Is(aerr, blob.ErrNotGrowing) {
			return ObjectRow{}, aerr
		}
	}
	return stands, nil
}

// CommitGrowing ends the growth of the object: size is what the Station says it sent (the blob part refuses a size that is not what is
// durable, and says what is), and sha256hex, when given, the SHA-256 of all of it. A commit repeated succeeds.
func (o *Objects) CommitGrowing(ctx context.Context, p Plan, size int64, digest []byte) (blob.Growing, error) {
	if !p.Write.Growing {
		return blob.Growing{}, ErrObjectKind
	}
	if p.Row == nil {
		return blob.Growing{}, ErrNoObject
	}
	g, err := o.cfg.Blob.CommitGrowing(ctx, p.Org, p.Row.ID, p.Row.Lease, size, digest)
	if err != nil {
		return blob.Growing{}, err
	}
	return g, o.committed(ctx, p)
}

// committed notes that the object was committed.
func (o *Objects) committed(ctx context.Context, p Plan) error {
	return tenancy.InOrg(ctx, p.Org, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := itemdb.New(tx).MarkObjectCommitted(ctx, itemdb.MarkObjectCommittedParams{OrgID: p.Org.Organization().ID(), ItemID: p.Item, Name: p.Write.Name, Fence: p.Fence, Now: ptrTime(o.cfg.Clock.Now())})
		return err
	})
}

func ptrTime(t time.Time) *time.Time { return &t }

// Start makes the upload of a whole object of size bytes, or returns the one made under the fence already, and says how it is sent:
// the size of each part and how many there are.
func (o *Objects) Start(ctx context.Context, p Plan, size int64) (blob.Session, error) {
	if p.Write.Growing {
		return blob.Session{}, ErrObjectKind
	}
	if size < 0 || size > p.Max {
		return blob.Session{}, ErrTooBig
	}
	if p.Row != nil {
		return o.cfg.Blob.GetSession(ctx, p.Org, p.Row.ID)
	}
	s, err := o.cfg.Blob.CreateSession(ctx, p.Org, blob.SessionParams{Kind: p.Write.BlobKind, PlainSize: size, Holder: p.holder()})
	if err != nil {
		return blob.Session{}, err
	}
	stands, err := o.note(ctx, p, s.ID, false, 0)
	if err != nil {
		return blob.Session{}, err
	}
	if stands.ID != s.ID {
		if aerr := o.cfg.Blob.Abort(ctx, p.Org, s.ID); aerr != nil {
			return blob.Session{}, aerr
		}
		return o.cfg.Blob.GetSession(ctx, p.Org, stands.ID)
	}
	return s, nil
}

// UploadPart sends part n of a whole object that Start made. A part sent again with the same bytes is not kept twice.
func (o *Objects) UploadPart(ctx context.Context, p Plan, n int, body io.Reader, size int64, sha256hex string) (blob.PartInfo, error) {
	if p.Write.Growing {
		return blob.PartInfo{}, ErrObjectKind
	}
	if p.Row == nil {
		return blob.PartInfo{}, ErrNoObject
	}
	return o.cfg.Blob.UploadPart(ctx, p.Org, p.Row.ID, n, body, size, sha256hex)
}

// CommitWhole finishes the upload and makes the object. A commit repeated returns the same object.
func (o *Objects) CommitWhole(ctx context.Context, p Plan) (blob.Object, error) {
	if p.Write.Growing {
		return blob.Object{}, ErrObjectKind
	}
	if p.Row == nil {
		return blob.Object{}, ErrNoObject
	}
	obj, err := o.cfg.Blob.Commit(ctx, p.Org, p.Row.ID)
	if err != nil {
		return blob.Object{}, err
	}
	return obj, o.committed(ctx, p)
}

// Written is an object a Station wrote for an item, as the module finds it.
type Written struct {
	Name      string
	ID        uuid.UUID
	Growing   bool
	Committed bool
}

// ObjectsOf lists the objects written for the item under the fence it is held under now, in the order of their names. An object of an
// earlier fence is never in it: it is the module that asks, in the unit of the finish, and it reads only what the holder of the
// fence it accepts wrote.
func (o *Objects) ObjectsOf(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, item uuid.UUID, fence int64) ([]Written, error) {
	rows, err := itemdb.New(tx).ListObjectsOfFence(ctx, itemdb.ListObjectsOfFenceParams{OrgID: scope.Organization().ID(), ItemID: item, Fence: fence, RowLimit: clamp32(o.cfg.ListLimit)})
	if err != nil {
		return nil, err
	}
	out := make([]Written, 0, len(rows))
	for _, r := range rows {
		out = append(out, Written{Name: r.Name, ID: r.ObjectID, Growing: r.Growing, Committed: r.CommittedAt != nil})
	}
	return out, nil
}
