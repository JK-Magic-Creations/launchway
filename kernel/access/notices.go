package access

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/notice"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// changedAt is the fact of an entry delivered from a notice that says when the change was made: the entry itself carries the
// time it was delivered.
func changedAt() entry.Field { return entry.Field{Name: "changed_at", Type: entry.FieldTime} }

// noticeBatch is how many notices one delivery takes.
const noticeBatch = 100

// NoticeTries is how many times a notice is tried before it is parked: kept, counted (Notices), and not tried again, so a notice
// that cannot be delivered does not hold back the others. Delivery runs every second, so a notice is parked after about that
// many seconds of failures that the database itself could record.
const NoticeTries = 10

// NoticeLateAfter is how long a notice may wait before the identity part warns: it is delivered within seconds when all is well.
const NoticeLateAfter = 5 * time.Minute

// Notice is an entry an Organization's ledger must receive for a change made outside it: queued in the transaction of the change
// (Notify) and delivered once, by its id, in a transaction bound to the Organization that records it and removes it
// (DeliverNotices). Target names the Organization, or one of its members by that Organization's member id only.
type Notice struct {
	Org    uuid.UUID
	Kind   entry.Kind
	Target entry.Ref
	Facts  map[string]any
}

// Notify queues the notice in tx, the transaction of the change it is about, in the name of the actor the context carries: an
// operator, or else the system. A crash after the commit loses nothing: the notice waits for the next delivery.
func (s *Service) Notify(ctx context.Context, tx tenancy.Tx, n Notice) error {
	if _, ok := s.noticeKind(string(n.Kind)); !ok {
		return ErrNoticeKind
	}
	facts, err := json.Marshal(n.Facts)
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	p := accessdb.InsertOrgNoticeParams{
		ID: id, OrganizationID: n.Org, Kind: string(n.Kind), TargetKind: n.Target.Kind, TargetID: n.Target.ID, ActorKind: string(entry.ActorSystem), Facts: facts,
		CreatedAt: s.clock.Now(),
	}
	if a, ok := entry.ActorFrom(ctx); ok && a.Kind == entry.ActorOperator {
		p.ActorKind, p.ActorRef = string(entry.ActorOperator), &a.Ref
	}
	return accessdb.New(tx).InsertOrgNotice(ctx, p)
}

// ErrNoticeKind is a notice of a kind the identity part was not told it delivers (Config.NoticeKinds), or whose facts are not of
// the types the kind declares.
var ErrNoticeKind = errors.New("access: a notice of a kind that is not delivered")

func (s *Service) noticeKind(kind string) (entry.Spec, bool) {
	for _, k := range s.noticeKinds {
		if string(k.Kind) == kind {
			return k, true
		}
	}
	return entry.Spec{}, false
}

// DeliverNotices delivers the queued notices, at most noticeBatch: each is recorded in its Organization's ledger and removed in
// one transaction, so it is recorded once however many servers deliver at the same time. Those that never failed go first, oldest
// first; a notice whose delivery fails is counted and goes behind them, and at NoticeTries it is parked (see Notices). The ledger
// entry says when the change was made (the fact changed_at), so an entry delivered late or out of order still dates the change. A
// notice for an Organization that is being deleted, or is gone, is dropped: its ledger goes with it, and the installation's trail
// keeps the change. Run calls it every second; the operators' part calls it after each change, so the ledger is current when the
// answer returns.
func (s *Service) DeliverNotices(ctx context.Context) error {
	if s.rec == nil {
		return ErrConfig
	}
	var rows []accessdb.ListOrgNoticesRow
	if err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		rows, err = accessdb.New(tx).ListOrgNotices(ctx, noticeBatch)
		return err
	}); err != nil {
		return err
	}
	var errs []error
	for _, r := range rows {
		if err := s.deliver(ctx, r.ID, r.OrganizationID); err != nil {
			errs = append(errs, err, s.failed(ctx, r.ID))
		}
	}
	return errors.Join(errs...)
}

// failed counts a failed delivery of a notice, and parks it at NoticeTries with a warning that names its kind and Organization.
func (s *Service) failed(ctx context.Context, id uuid.UUID) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		row, err := accessdb.New(tx).FailOrgNotice(ctx, accessdb.FailOrgNoticeParams{ID: id, TriesAllowed: NoticeTries, Now: s.clock.Now()})
		if tenancy.IsNoRows(err) {
			return nil // delivered, or parked, by another server
		}
		if err == nil && row.ParkedAt != nil {
			s.log.WarnContext(ctx, "access: a notice for an Organization's ledger is parked after failing every try",
				"notice", id, "kind", row.Kind, "organization", row.OrganizationID)
		}
		return err
	})
}

// NoticeBacklog is the state of the notices not yet delivered: how many wait, how long the oldest of them has waited, and how
// many are parked. Late is set when the oldest has waited NoticeLateAfter or more; a parked notice, or a late one, is what an
// operator must look at.
type NoticeBacklog struct {
	Waiting int64
	Oldest  time.Duration
	Parked  int64
	Late    bool
}

// Notices reads the state of the notices not yet delivered.
func (s *Service) Notices(ctx context.Context) (NoticeBacklog, error) {
	var b NoticeBacklog
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		now := s.clock.Now()
		row, err := accessdb.New(tx).CountOrgNotices(ctx, now)
		if err != nil {
			return err
		}
		b = NoticeBacklog{Waiting: row.Waiting, Parked: row.Parked}
		if b.Waiting > 0 {
			b.Oldest = max(now.Sub(row.Oldest), 0)
			b.Late = b.Oldest >= NoticeLateAfter
		}
		return nil
	})
	return b, err
}

func (s *Service) deliver(ctx context.Context, id, org uuid.UUID) error {
	err := s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		return notice.Deliver(ctx, tx, scope, s.rec, id, s.noticeKind)
	})
	if errors.Is(err, tenancy.ErrGone) || errors.Is(err, tenancy.ErrNotFound) {
		return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
			_, derr := accessdb.New(tx).TakeOrgNotice(ctx, id)
			if tenancy.IsNoRows(derr) {
				return nil
			}
			return derr
		})
	}
	return err
}
