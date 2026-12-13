package blob

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The modes of a Grant.
const (
	// ModeDirect: the client moves the bytes to or from the store with the URL.
	ModeDirect = "direct"
	// ModeProxy: the bytes go through the control plane (UploadPart, Open), because the store cannot sign or the bytes are
	// sealed with a key only the control plane can use.
	ModeProxy = "proxy"
)

// Grant says how a client moves the bytes of one part or one object.
type Grant struct {
	Mode string
	// Method, URL and Header are set in ModeDirect: the client sends the request as it is. The URL is a secret until it
	// expires; it is not logged or audited.
	Method string
	URL    string
	Header map[string]string
	// ExpiresAt is when a direct URL stops working.
	ExpiresAt time.Time
}

func (s *Service) grantTTL(ttl time.Duration, until time.Time) (time.Duration, error) {
	if ttl < 0 || ttl > MaxGrantTTL {
		return 0, fmt.Errorf("%w: a URL lives 0..%v", ErrInvalid, MaxGrantTTL)
	}
	if ttl == 0 {
		ttl = s.cfg.GrantTTL
	}
	if left := until.Sub(s.now()); !until.IsZero() && left < ttl {
		ttl = left
	}
	if ttl < time.Second {
		return 0, fmt.Errorf("%w: the session is about to end", ErrSessionClosed)
	}
	return ttl, nil
}

// IssueUpload says how part n of an upload is sent. The URL of a direct grant is good for one request: this part, with exactly
// the size the layout fixes and the SHA-256 given (the digest of the stored bytes of the part: of its plaintext for an unsealed
// upload, of the sealed part for a client-sealed one), and for a short time; the store refuses anything else. An upload sealed by
// the control plane, or to a store that cannot sign, gets a proxy grant. Issuing is audited in the same transaction, and
// records the part as waiting for ConfirmPart.
func (s *Service) IssueUpload(ctx context.Context, scope tenancy.Scope, id uuid.UUID, n int, sha256hex string, ttl time.Duration) (Grant, error) {
	row, spec, lay, err := s.openSession(ctx, scope, id)
	if err != nil {
		return Grant{}, err
	}
	if err = checkPartNumber(lay, n); err != nil {
		return Grant{}, err
	}
	if row.SealMode == sealHosted || !spec.signs() {
		if !spec.carries() {
			return Grant{}, fmt.Errorf("%w: %q cannot sign and cannot carry bytes", ErrNeedsDirect, spec.ID)
		}
		return Grant{Mode: ModeProxy}, nil
	}
	if err = store.CheckDeclared(lay.partStored(n), sha256hex); err != nil {
		return Grant{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	life, err := s.grantTTL(ttl, row.ExpiresAt)
	if err != nil {
		return Grant{}, err
	}
	req, err := uploadRequest(row, lay, n, sha256hex, life, s.now())
	if err != nil {
		return Grant{}, err
	}
	signer, err := spec.presigner()
	if err != nil {
		return Grant{}, err
	}
	signed, err := signer.Presign(req)
	if err != nil {
		return Grant{}, fmt.Errorf("signing the URL: %w", err)
	}
	if err = s.claimPart(ctx, scope, id, n, lay.partStored(n), sha256hex); err != nil {
		return Grant{}, err
	}
	err = s.tx(ctx, scope, false, func(ctx context.Context, _ *blobdb.Queries, tx tenancy.Tx) error {
		return s.audit(ctx, tx, scope.Organization().ID(), AuditEvent{Action: ActionURLIssued, Kind: row.KindName, SessionID: id, ObjectID: id, Store: row.Store, Size: lay.partStored(n),
			Detail: fmt.Sprintf("upload part %d, valid %v", n, life)})
	})
	if err != nil {
		return Grant{}, err
	}
	return grantOf(signed), nil
}

// uploadRequest is what the store is asked to sign for part n: one part of the upload the store has started. Every upload is one
// at the store, even of a single part, so a URL stops working when the upload is completed or aborted and can never write the key
// of an object that has been committed.
func uploadRequest(row blobdb.KernelBlobSession, lay layout, n int, sha256hex string, life time.Duration, at time.Time) (store.PresignRequest, error) {
	req := store.PresignRequest{Op: store.PutPart, Key: row.StoreKey, Size: lay.partStored(n), SHA256: sha256hex, Expires: life, At: at}
	if row.UploadToken == nil {
		return req, fmt.Errorf("%w: the upload has not been started at the store", ErrBusy)
	}
	req.UploadID, req.Part = *row.UploadToken, n
	return req, nil
}

func grantOf(p store.Presigned) Grant {
	return Grant{Mode: ModeDirect, Method: p.Method, URL: p.URL, Header: p.Headers, ExpiresAt: p.ExpiresAt}
}

// IssueDownload says how an object is read. A direct URL reads this object, whole, and for a short time; it grants nothing else
// (no listing, no other key). An object sealed by the control plane, or in a store that cannot sign, gets a proxy grant: read
// it with Open.
func (s *Service) IssueDownload(ctx context.Context, scope tenancy.Scope, id uuid.UUID, ttl time.Duration) (Grant, error) {
	life, err := s.grantTTL(ttl, time.Time{})
	if err != nil {
		return Grant{}, err
	}
	var out Grant
	err = s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		r, gerr := s.readable(ctx, q, scope.Organization().ID(), id)
		if gerr != nil {
			return gerr
		}
		spec, ok := s.cfg.Stores.get(r.Store)
		if !ok {
			return fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, r.Store)
		}
		if r.SealMode == sealHosted || !spec.signs() {
			if !spec.carries() {
				return fmt.Errorf("%w: %q cannot sign and cannot carry bytes", ErrNeedsDirect, spec.ID)
			}
			out = Grant{Mode: ModeProxy}
			return nil
		}
		signer, gerr := spec.presigner()
		if gerr != nil {
			return gerr
		}
		signed, serr := signer.Presign(store.PresignRequest{Op: store.GetObject, Key: r.StoreKey, Size: r.Size, Expires: life, At: s.now()})
		if serr != nil {
			return fmt.Errorf("signing the URL: %w", serr)
		}
		out = grantOf(signed)
		return s.audit(ctx, tx, scope.Organization().ID(), AuditEvent{Action: ActionURLIssued, Kind: r.KindName, ObjectID: id, Store: r.Store, Size: r.Size, Detail: fmt.Sprintf("download, valid %v", life)})
	})
	return out, err
}
