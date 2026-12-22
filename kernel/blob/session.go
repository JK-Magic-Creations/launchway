package blob

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The states of an upload session.
const (
	SessionOpen      = "open"
	SessionCommitted = "committed"
	SessionClosing   = "closing"
	SessionClosed    = "closed"
)

// Session is an upload in progress.
type Session struct {
	// ID is the id of the session and of the object it will make.
	ID         uuid.UUID
	Kind       string
	Store      string
	State      string
	PlainSize  int64
	StoredSize int64
	PartSize   int64
	Parts      int
	Multipart  bool
	SealMode   string
	ExpiresAt  time.Time
	// Direct says the store can take the bytes straight from the client by signed URL for this upload.
	Direct bool
	// key is where the bytes of this upload go at the store: the row's, which is not to be made again from the ids.
	key string
}

func (s *Service) sessionOf(r blobdb.KernelBlobSession) (Session, layout, error) {
	lay, err := newLayout(r.PlainSize, r.PartSize, 1, r.SealMode != sealNone)
	if err != nil {
		return Session{}, lay, err
	}
	spec, _ := s.cfg.Stores.get(r.Store)
	return Session{ID: r.ID, Kind: r.KindName, Store: r.Store, State: r.State, PlainSize: r.PlainSize, StoredSize: r.Size, PartSize: r.PartSize, Parts: lay.parts(),
		Multipart: r.IsMultipart, SealMode: r.SealMode, ExpiresAt: r.ExpiresAt, Direct: spec.signs() && r.SealMode != sealHosted,
		key: r.StoreKey}, lay, nil
}

// CreateSession starts an upload: it checks the placement and the policy, reserves the quota, and records the session, in one
// transaction, with a job that will clean the session up if nobody commits it. The key of the object's bytes is made here, from
// the Organization, the kind and a new id.
func (s *Service) CreateSession(ctx context.Context, scope tenancy.Scope, p SessionParams) (Session, error) {
	if err := s.mayAddTo(ctx, scope, p.ContentScope); err != nil {
		return Session{}, err
	}
	id, err := newID()
	if err != nil {
		return Session{}, err
	}
	gen, version, err := s.firstLook(ctx, scope, &p, id)
	if err != nil {
		return Session{}, err
	}
	var out Session
	var refusal error
	err = s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		out, refusal = s.createIn(ctx, q, tx, scope, &p, id, version, gen)
		if refusal != nil && isQuotaRefusal(refusal) {
			// Nothing was taken, but the changes that are waiting may hold what the Organization needs: look at them soon.
			return s.scheduleFold(ctx, tx, scope)
		}
		return refusal
	})
	if err != nil {
		return Session{}, err
	}
	if refusal != nil {
		return Session{}, refusal
	}
	return s.startUpload(ctx, scope, out)
}

func isQuotaRefusal(err error) bool { return errorsIs(err, ErrQuotaExceeded) || errorsIs(err, ErrBusy) }

// firstLook decides the upload in a transaction that only reads and, for an object the control plane seals, derives its key once,
// so that a session is not made for an Organization whose keys are gone. The version of the data key it was derived from is kept
// with the session and the object, which are opened with that version after the Organization rotates.
func (s *Service) firstLook(ctx context.Context, scope tenancy.Scope, p *SessionParams, id uuid.UUID) (plan, *int32, error) {
	var pn plan
	var version *int32
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		var perr error
		if pn, perr = s.makePlan(ctx, q, scope, p); perr != nil || pn.seal != sealHosted {
			return perr
		}
		k, kerr := s.cfg.Keys.ObjectKey(ctx, tx, scope, Binding{Org: scope.Organization().ID(), Object: id, Kind: p.Kind}.AAD())
		if kerr != nil {
			return fmt.Errorf("deriving the key of the object: %w", kerr)
		}
		v := clamp32(int(k.KeyVersion()))
		version = &v
		return nil
	})
	return pn, version, err
}

// mayAddTo refuses a content scope the actor may not add content to, as one that is not there (ErrNotFound); with no authority over
// content scopes, every one is refused.
func (s *Service) mayAddTo(ctx context.Context, scope tenancy.Scope, contentScope *uuid.UUID) error {
	switch {
	case contentScope == nil:
		return nil
	case s.cfg.ContentScopes == nil:
		return errNoContentScopes()
	}
	may, err := s.cfg.ContentScopes.MayWrite(ctx, scope, *contentScope)
	if err == nil && !may {
		err = fmt.Errorf("%w: the content scope", ErrNotFound)
	}
	return err
}

// createIn is the transaction of CreateSession. A refusal for quota is returned apart from the error, so the caller can commit
// the work that does not depend on it.
func (s *Service) createIn(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, p *SessionParams, id uuid.UUID, version *int32, first plan) (Session, error) {
	pn, err := s.planWrite(ctx, q, tx, scope, p, first)
	if err != nil {
		return Session{}, err
	}
	if err = s.checkSource(ctx, q, scope, p); err != nil {
		return Session{}, err
	}
	if err = s.ensureQuota(ctx, q, tx, scope); err != nil {
		return Session{}, err
	}
	if err = s.gate(ctx, q, scope.Organization().ID()); err != nil {
		return Session{}, err
	}
	res, err := s.reserve(ctx, q, scope, id, pn.lay.stored())
	if err != nil {
		return Session{}, err
	}
	row, err := s.sessionRow(ctx, tx, scope, p, id, version, pn, res)
	if err != nil {
		return Session{}, err
	}
	if err = q.InsertSession(ctx, row); err != nil {
		return Session{}, err
	}
	if p.Note != nil {
		if err = p.Note(ctx, tx, id); err != nil {
			return Session{}, err
		}
	}
	if err = s.hold(ctx, q, scope, row.Size); err != nil {
		return Session{}, err
	}
	if err = s.enqueue(ctx, tx, scope, jobExpire, idPayload{ID: id}, jobRunAt(row.ExpiresAt), dedup("blob.expire:"+id.String())); err != nil {
		return Session{}, err
	}
	if err = s.scheduleFold(ctx, tx, scope); err != nil {
		return Session{}, err
	}
	if err = s.record(ctx, tx, scope, event{kind: KindSessionCreated, object: id, blobKind: p.Kind, store: pn.spec.ID, size: row.Size,
		parts: int(row.PartCount), seal: pn.seal}); err != nil {
		return Session{}, err
	}
	sess, _, err := s.sessionOf(blobdb.KernelBlobSession{ID: id, KindName: p.Kind, State: SessionOpen, Store: row.Store, StoreKey: row.StoreKey, Size: row.Size, PlainSize: row.PlainSize,
		PartSize: row.PartSize, SealMode: row.SealMode, IsMultipart: row.IsMultipart, ExpiresAt: row.ExpiresAt})
	return sess, err
}

// sessionRow is the row of a new session. A digest the uploader declares is sealed for the row.
func (s *Service) sessionRow(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p *SessionParams, id uuid.UUID, version *int32, pn plan, res reservation) (blobdb.InsertSessionParams, error) {
	org := scope.Organization().ID()
	now := s.now()
	row := blobdb.InsertSessionParams{OrgID: org, ID: id, KindName: p.Kind, Store: pn.spec.ID, StoreKey: storeKey(org, p.Kind, id), IsMultipart: pn.lay.parts() > 1,
		Size: pn.lay.stored(), PlainSize: p.PlainSize, PartSize: pn.partSize, PartCount: clamp32(pn.lay.parts()), SealMode: pn.seal, KeyVersion: version, ContentCheck: digestNone,
		IsCache: p.Cache != nil, HolderName: p.Holder.Name, HolderID: p.Holder.ID, RetentionDays: clamp32(pn.pl.RetentionDays), LifetimeDays: clamp32(pn.policy.LifetimeDays), ContentScope: p.ContentScope, Slices: res.slices,
		SliceBytes: res.bytes, SliceObjects: res.objects, Now: now, ExpiresAt: now.Add(pn.ttl)}
	if len(p.ContentDigest) > 0 {
		sealed, err := s.sealDigest(ctx, tx, scope, tableSessions, id, p.ContentDigest)
		if err != nil {
			return row, err
		}
		row.ContentDigestSealed, row.ContentCheck = sealed, digestAsserted
	}
	if p.Cache != nil && p.Cache.ObjectID != uuid.Nil {
		row.SourceObjectID = &p.Cache.ObjectID
	}
	return row, nil
}

// checkSource refuses a cache object whose source object is not an object of this Organization (the wall makes another
// Organization's object invisible, so this is the same answer as for an id that does not exist).
func (*Service) checkSource(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, p *SessionParams) error {
	if p.Cache == nil || p.Cache.ObjectID == uuid.Nil {
		return nil
	}
	o, err := q.GetObject(ctx, blobdb.GetObjectParams{OrgID: scope.Organization().ID(), ID: p.Cache.ObjectID})
	if tenancy.IsNoRows(err) || (err == nil && o.State != objLive) {
		return fmt.Errorf("%w: the source object of the cache object", ErrNotFound)
	}
	return err
}

// startUpload creates the upload at the store, for every object (an object of one part too, so that a URL for it stops working
// when the upload ends), and records its token. A store that cannot be reached closes the session again, so the reservation is
// not held for nothing; a session that was closed meanwhile has its upload aborted at once, so no upload is left behind.
func (s *Service) startUpload(ctx context.Context, scope tenancy.Scope, sess Session) (Session, error) {
	spec, _ := s.cfg.Stores.get(sess.Store)
	key := sess.key
	token, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) (string, error) { return spec.Store.CreateUpload(ctx, key) })
	if err == nil {
		var rows int64
		err = s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
			var serr error
			rows, serr = q.SetUploadHandle(ctx, blobdb.SetUploadHandleParams{OrgID: scope.Organization().ID(), ID: sess.ID, StoreKey: key, UploadToken: &token})
			if serr != nil || rows == 0 {
				return serr
			}
			return s.record(ctx, tx, scope, event{kind: KindUploadStarted, object: sess.ID, blobKind: sess.Kind, store: sess.Store})
		})
		if err == nil && rows == 0 {
			err = errors.Join(storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.AbortUpload(ctx, key, token) }),
				fmt.Errorf("%w: the session was closed while the upload was started", ErrSessionClosed))
			return Session{}, err
		}
	}
	if err != nil {
		if cerr := s.closeSession(ctx, scope, sess.ID, sess.key, reasonAborted); cerr != nil {
			return Session{}, fmt.Errorf("starting the upload at the store: %w (and closing the session: %w)", err, cerr)
		}
		return Session{}, fmt.Errorf("starting the upload at the store: %w", err)
	}
	return sess, nil
}

// GetSession reads a session of the Organization.
func (s *Service) GetSession(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (Session, error) {
	var out Session
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		r, err := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: scope.Organization().ID(), ID: id})
		if err != nil {
			return notFound(err)
		}
		out, _, err = s.sessionOf(r)
		return err
	})
	return out, err
}

// openSession reads a session that may take a write now, and checks the policy again: the placement may have changed since the
// session was made, and a store it no longer allows is never written.
func (s *Service) openSession(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (blobdb.KernelBlobSession, StoreSpec, layout, error) {
	var row blobdb.KernelBlobSession
	var spec StoreSpec
	var lay layout
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		r, err := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: scope.Organization().ID(), ID: id})
		if err != nil {
			return notFound(err)
		}
		if r.State != SessionOpen || !r.ExpiresAt.After(s.now()) {
			return fmt.Errorf("%w: it is %s", ErrSessionClosed, r.State)
		}
		pl, err := placementIn(ctx, q, scope, r.KindName)
		if err != nil {
			return err
		}
		sp, ok := s.cfg.Stores.get(r.Store)
		if !ok {
			return fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, r.Store)
		}
		if err = pl.allows(sp); err != nil {
			return err
		}
		_, l, err := s.sessionOf(r)
		row, spec, lay = r, sp, l
		return err
	})
	return row, spec, lay, err
}

// Abort abandons an upload: the uploader gave up. The bytes are removed and the reservation given back.
func (s *Service) Abort(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	row, err := s.sessionRowOf(ctx, scope, id)
	if err != nil {
		return err
	}
	return s.closeSession(ctx, scope, id, row.StoreKey, reasonAborted)
}

// The reasons a session ends without a commit.
const (
	reasonAborted = "aborted"
	reasonExpired = "expired"
)

// closeSession ends a session that nobody committed. It first claims the session (open to closing), so a commit that comes
// after loses; then cleans the store, with no transaction held; then gives the reservation back and deletes the rows. A crash
// between the steps leaves a closing session that the expiry job finishes. key says which session of the id is meant: one begun
// later under the id is left alone.
func (s *Service) closeSession(ctx context.Context, scope tenancy.Scope, id uuid.UUID, key, reason string) error {
	var row blobdb.KernelBlobSession
	err := s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		claimed, cerr := q.ClaimSession(ctx, blobdb.ClaimSessionParams{OrgID: org, ID: id, StoreKey: key, Reason: &reason, Now: s.now()})
		if cerr != nil {
			return cerr
		}
		r, gerr := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: org, ID: id})
		if gerr != nil {
			return notFound(gerr)
		}
		if r.StoreKey != key {
			return nil // ended already: the session there now is a later one
		}
		if claimed == 0 && r.State != SessionClosing {
			return fmt.Errorf("%w: it is %s", ErrSessionClosed, r.State)
		}
		row = r
		if claimed == 0 {
			return nil
		}
		return s.record(ctx, tx, scope, event{kind: KindSessionClosing, object: id, blobKind: r.KindName, store: r.Store, size: r.Size, reason: reason})
	})
	if err != nil || row.StoreKey == "" {
		return err
	}
	if err = s.cleanStore(ctx, row); err != nil {
		return err
	}
	return s.finishClose(ctx, scope, row)
}

// cleanStore removes what an abandoned upload left at the store: the multipart upload, and the object if it was made.
func (s *Service) cleanStore(ctx context.Context, row blobdb.KernelBlobSession) error {
	spec, ok := s.cfg.Stores.get(row.Store)
	if !ok {
		return fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, row.Store)
	}
	if row.UploadToken != nil {
		if err := s.abortUpload(ctx, spec, row.StoreKey, *row.UploadToken); err != nil {
			return fmt.Errorf("aborting the upload at the store: %w", err)
		}
	}
	if err := storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.Delete(ctx, row.StoreKey) }); err != nil {
		return fmt.Errorf("deleting the object at the store: %w", err)
	}
	return nil
}

// abortUpload aborts the upload of a session that is ending. A server of a release before keys of their own for each making
// recorded, in the session of a making, the token of an upload it began under the plain key of the object: the store says the
// upload is for another object, and others answer that there is no such upload. So an upload of such a key is aborted under the
// plain one too, and its parts do not stay.
func (s *Service) abortUpload(ctx context.Context, spec StoreSpec, key, token string) error {
	abort := func(key string) error {
		return storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.AbortUpload(ctx, key, token) })
	}
	err := abort(key)
	plain := plainKey(key)
	if plain == key || (err != nil && !errors.Is(err, store.ErrOtherKey)) {
		return err
	}
	return abort(plain)
}

func (s *Service) finishClose(ctx context.Context, scope tenancy.Scope, row blobdb.KernelBlobSession) error {
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		now := s.now()
		n, err := q.FinishSession(ctx, blobdb.FinishSessionParams{OrgID: org, ID: row.ID, StoreKey: row.StoreKey, Now: &now})
		if err != nil || n == 0 {
			return err // another finished it
		}
		res := reservation{slices: row.Slices, bytes: row.SliceBytes, objects: row.SliceObjects}
		if err = s.release(ctx, q, scope, res); err != nil {
			return err
		}
		if _, err = q.DeleteSessionParts(ctx, blobdb.DeleteSessionPartsParams{OrgID: org, SessionID: row.ID, StoreKey: row.StoreKey}); err != nil {
			return err
		}
		if _, err = q.DeleteSession(ctx, blobdb.DeleteSessionParams{OrgID: org, ID: row.ID, StoreKey: row.StoreKey}); err != nil {
			return err
		}
		if err = s.scheduleRecheck(ctx, tx, scope, row); err != nil {
			return err
		}
		if err = s.scheduleFold(ctx, tx, scope); err != nil {
			return err
		}
		reason := reasonAborted
		if row.ClosedReason != nil {
			reason = *row.ClosedReason
		}
		return s.record(ctx, tx, scope, event{kind: KindSessionClosed, object: row.ID, blobKind: row.KindName, store: row.Store, size: row.Size, reason: reason})
	})
}

// endSession ends a session whatever its state, without waiting for its time: an open one is closed with the reason, a closing
// one is finished, an ended one is purged.
func (s *Service) endSession(ctx context.Context, scope tenancy.Scope, row blobdb.KernelBlobSession, reason string) error {
	switch row.State {
	case SessionOpen:
		return s.closeSession(ctx, scope, row.ID, row.StoreKey, reason)
	case SessionClosing:
		if err := s.cleanStore(ctx, row); err != nil {
			return err
		}
		return s.finishClose(ctx, scope, row)
	default:
		return s.purgeSession(ctx, scope, row)
	}
}
