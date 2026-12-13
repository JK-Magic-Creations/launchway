package blob

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The actions of the audit records the part emits, one for each change of state.
const (
	ActionSessionCreated   = "blob.session.created"
	ActionUploadStarted    = "blob.upload.started"
	ActionPartRecorded     = "blob.part.recorded"
	ActionSessionCommitted = "blob.session.committed"
	ActionSessionClosing   = "blob.session.closing"
	ActionSessionClosed    = "blob.session.closed"
	ActionSessionPurged    = "blob.session.purged"
	ActionQuotaCreated     = "blob.quota.created"
	ActionObjectLinked     = "blob.object.linked"
	ActionObjectUnlinked   = "blob.object.unlinked"
	ActionObjectTombstoned = "blob.object.tombstoned"
	ActionObjectRemoved    = "blob.object.removed"
	ActionHoldPlaced       = "blob.hold.placed"
	ActionHoldReleased     = "blob.hold.released"
	ActionPlacementDecided = "blob.placement.decided"
	ActionURLIssued        = "blob.url.issued"
	ActionOrphanRemoved    = "blob.orphan.removed"
	// The events of the life of an object: its lifetime ended, it was taken back, its digest was checked, it was set apart, and
	// the holds of the platform.
	ActionObjectExpired        = "blob.object.expired"
	ActionObjectRestored       = "blob.object.restored"
	ActionDigestVerified       = "blob.object.verified"
	ActionObjectQuarantined    = "blob.object.quarantined"
	ActionPlatformHoldPlaced   = "blob.platform_hold.placed"
	ActionPlatformHoldReleased = "blob.platform_hold.released"
	// ActionErasureOverdue is an operational event: the bytes of a deleted Organization are still there after the deadline.
	ActionErasureOverdue = "blob.erasure.overdue"
)

// AuditEvent is what happened. Detail is a short text with no secret in it (a part number, a reason); a URL is never in it.
type AuditEvent struct {
	Action    string
	Kind      string
	ObjectID  uuid.UUID
	SessionID uuid.UUID
	Store     string
	Size      int64
	Detail    string
	Actor     string
}

// Auditor writes the audit record of a change. It is called in the transaction that makes the change, with that transaction, so
// the record and the change commit together or not at all; an error from it fails the change. The kernel's audit part is what
// implements it in the program; the tests use a recording one.
type Auditor interface {
	Record(ctx context.Context, tx tenancy.Tx, org uuid.UUID, e AuditEvent) error
}

// Reporter is told of an operational event that happens where no transaction of the change can carry a record: the erasure of a
// deleted Organization, which may not add a row. It is optional; without one such an event is not raised.
type Reporter interface {
	Report(ctx context.Context, org uuid.UUID, e AuditEvent)
}

type actorKey struct{}

// WithActor says who is asking, for the audit records of what the request changes: a person, a Station, a service.
func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

func actorOf(ctx context.Context) string {
	if a, ok := ctx.Value(actorKey{}).(string); ok {
		return a
	}
	return ""
}
