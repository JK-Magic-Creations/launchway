package blob

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The kinds of entry the part records in the ledger of the Organization, one for each change it makes, each in the transaction of
// the change (Config.Recorder). The program declares them with DeclareKinds before the Recorder is made.
const (
	KindSessionCreated     entry.Kind = "blob.session.created"
	KindUploadStarted      entry.Kind = "blob.upload.started"
	KindPartRecorded       entry.Kind = "blob.part.recorded"
	KindObjectCommitted    entry.Kind = "blob.object.committed"
	KindSessionClosing     entry.Kind = "blob.session.closing"
	KindSessionClosed      entry.Kind = "blob.session.closed"
	KindSessionPurged      entry.Kind = "blob.session.purged"
	KindQuotaCreated       entry.Kind = "blob.quota.created"
	KindObjectLinked       entry.Kind = "blob.object.linked"
	KindObjectUnlinked     entry.Kind = "blob.object.unlinked"
	KindObjectTombstoned   entry.Kind = "blob.object.tombstoned"
	KindObjectRemoved      entry.Kind = "blob.object.removed"
	KindObjectExpired      entry.Kind = "blob.object.expired"
	KindObjectRestored     entry.Kind = "blob.object.restored"
	KindObjectVerified     entry.Kind = "blob.object.verified"
	KindObjectQuarantined  entry.Kind = "blob.object.quarantined"
	KindObjectReleased     entry.Kind = "blob.object.released"
	KindHoldPlaced         entry.Kind = "blob.hold.placed"
	KindHoldReleased       entry.Kind = "blob.hold.released"
	KindSuspended          entry.Kind = "blob.platform_hold.placed"
	KindSuspensionReleased entry.Kind = "blob.platform_hold.released"
	KindPlacementSet       entry.Kind = "blob.placement.set"
	KindURLIssued          entry.Kind = "blob.url.issued"
	KindOrphanRemoved      entry.Kind = "blob.orphan.removed"
	KindGrowingStarted     entry.Kind = "blob.growing.started"
	KindGrowingLeaseTaken  entry.Kind = "blob.growing.lease_taken"
	KindGrowingCommitted   entry.Kind = "blob.growing.committed"
	KindGrowingComposed    entry.Kind = "blob.growing.composed"
	KindGrowingAbandoned   entry.Kind = "blob.growing.abandoned"
	KindGrowingRemoved     entry.Kind = "blob.growing.removed"
)

// The targets of the entries: an object (also while it is being uploaded: the object has the session's id) or the Organization.
const (
	targetObject       = "blob.object"
	targetOrganization = "organization"
)

// The facts an entry may carry: ids, sizes, names from code and states, never content or anything a customer named.
func factFields() []entry.Field {
	return []entry.Field{
		{Name: "blob_kind", Type: entry.FieldString, Max: 32},
		{Name: "store", Type: entry.FieldString, Max: 64},
		{Name: "size", Type: entry.FieldInt},
		{Name: "parts", Type: entry.FieldInt},
		{Name: "part", Type: entry.FieldInt},
		{Name: "seal", Type: entry.FieldString, Max: 16},
		{Name: "checksum_alg", Type: entry.FieldString, Max: 16},
		{Name: "holder_name", Type: entry.FieldString, Max: 64},
		{Name: "holder_id", Type: entry.FieldUUID},
		{Name: "reason", Type: entry.FieldString, Max: 32},
		{Name: "method", Type: entry.FieldString, Max: 8},
		{Name: "valid_seconds", Type: entry.FieldInt},
		{Name: "generation", Type: entry.FieldInt},
		{Name: "lease_token", Type: entry.FieldInt},
	}
}

// Kinds are the declarations of the part's kinds of entry.
func Kinds() []entry.Spec {
	explain := map[entry.Kind]string{
		KindSessionCreated:     "An upload of an object began and took its room from the quota.",
		KindUploadStarted:      "The store was asked to take the parts of an upload.",
		KindPartRecorded:       "A part of an upload was received and its checksum recorded.",
		KindObjectCommitted:    "An upload was completed and its object made.",
		KindSessionClosing:     "An upload was abandoned, by its uploader or because its time ran out.",
		KindSessionClosed:      "An abandoned upload was removed from its store and its room given back.",
		KindSessionPurged:      "The record of a finished upload was removed.",
		KindQuotaCreated:       "The quota of the Organization's storage was set up.",
		KindObjectLinked:       "A record of the Organization began to refer to an object.",
		KindObjectUnlinked:     "A record of the Organization stopped referring to an object.",
		KindObjectTombstoned:   "An object was deleted: it can no longer be read, and can be taken back until its undo window ends.",
		KindObjectRemoved:      "The bytes of a deleted object were removed from its store.",
		KindObjectExpired:      "An object reached the end of its lifetime and was deleted.",
		KindObjectRestored:     "A deleted object was taken back within its undo window.",
		KindObjectVerified:     "The content of an object was read and found to be what its uploader declared.",
		KindObjectQuarantined:  "An object was set apart: its content was not what its uploader declared, or it could not be made from the parts it was written in.",
		KindObjectReleased:     "An object that had been set apart was read again, found to be sound and put back.",
		KindHoldPlaced:         "A hold was placed on an object: it cannot be deleted while the hold is on.",
		KindHoldReleased:       "A hold on an object was released.",
		KindSuspended:          "The platform placed a hold on the Organization: its storage can be read and not written.",
		KindSuspensionReleased: "The platform released a hold on the Organization.",
		KindPlacementSet:       "Where a kind of content of the Organization is stored, and its policy, was set.",
		KindURLIssued:          "A signed address was issued for one request to a store.",
		KindOrphanRemoved:      "Bytes at a store that no record of the Organization named were removed.",
		KindGrowingStarted:     "An object that is written in parts while it is read began, and took its first room from the quota.",
		KindGrowingLeaseTaken:  "Another writer took over an object that is written in parts; the last writer can no longer add to it.",
		KindGrowingCommitted:   "An object that was written in parts was given its final size; nothing more is added to it.",
		KindGrowingComposed:    "An object that was written in parts was made an ordinary object.",
		KindGrowingAbandoned:   "An object that was written in parts was given up, by its writer or because nobody wrote to it for too long.",
		KindGrowingRemoved:     "The parts of an object that was written in parts were removed from its store.",
	}
	out := make([]entry.Spec, 0, len(explain))
	for _, k := range []entry.Kind{KindSessionCreated, KindUploadStarted, KindPartRecorded, KindObjectCommitted, KindSessionClosing, KindSessionClosed,
		KindSessionPurged, KindQuotaCreated, KindObjectLinked, KindObjectUnlinked, KindObjectTombstoned, KindObjectRemoved, KindObjectExpired,
		KindObjectRestored, KindObjectVerified, KindObjectQuarantined, KindObjectReleased, KindHoldPlaced, KindHoldReleased, KindSuspended, KindSuspensionReleased,
		KindPlacementSet, KindURLIssued, KindOrphanRemoved, KindGrowingStarted, KindGrowingLeaseTaken, KindGrowingCommitted, KindGrowingComposed,
		KindGrowingAbandoned, KindGrowingRemoved} {
		out = append(out, entry.Spec{Kind: k, Explain: explain[k], Fields: factFields()})
	}
	return out
}

// DeclareKinds declares the part's kinds of entry in the registry the program's Recorder is made with.
func DeclareKinds(r *entry.Registry) error { return r.Declare(part, Kinds()...) }

// event is one change to record. The zero values of the facts are left out.
type event struct {
	kind entry.Kind
	// object is the object (or upload) the change is about; the zero id means the Organization.
	object     uuid.UUID
	blobKind   string
	store      string
	size       int64
	parts      int
	part       int
	seal       string
	alg        string
	holder     Holder
	reason     string
	method     string
	valid      int64
	generation int64
	token      int64
}

func (e event) facts() map[string]any {
	f := map[string]any{}
	put := func(name string, v any, set bool) {
		if set {
			f[name] = v
		}
	}
	put("blob_kind", e.blobKind, e.blobKind != "")
	put("store", e.store, e.store != "")
	put("size", e.size, e.size != 0)
	put("parts", int64(e.parts), e.parts != 0)
	put("part", int64(e.part), e.part != 0)
	put("seal", e.seal, e.seal != "")
	put("checksum_alg", e.alg, e.alg != "")
	put("holder_name", e.holder.Name, e.holder.Name != "")
	put("holder_id", e.holder.ID, e.holder.ID != uuid.Nil)
	put("reason", e.reason, e.reason != "")
	put("method", e.method, e.method != "")
	put("valid_seconds", e.valid, e.valid != 0)
	put("generation", e.generation, e.generation != 0)
	put("lease_token", e.token, e.token != 0)
	return f
}

// record writes the entry of a change in the transaction of the change: when it fails, the change fails.
func (s *Service) record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e event) error {
	target := entry.Ref{Kind: targetObject, ID: e.object}
	if e.object == uuid.Nil {
		target = entry.Ref{Kind: targetOrganization, ID: scope.Organization().ID()}
	}
	if err := s.cfg.Recorder.Record(ctx, tx, scope, entry.Entry{Kind: e.kind, Target: target, Facts: e.facts()}); err != nil {
		return fmt.Errorf("%w: %w", ErrNoAudit, err)
	}
	return nil
}
