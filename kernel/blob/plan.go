package blob

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The seal modes of an object (the column of the tables).
const (
	sealNone   = "none"
	sealHosted = SealHosted
	sealClient = SealClient
)

// Holds what the decisions of an upload start from.
type plan struct {
	decl     KindDecl
	pl       Placement
	spec     StoreSpec
	seal     string
	lay      layout
	partSize int64
	ttl      time.Duration
	policy   Policy
}

// CacheSource says what a cache object is a copy of: an object of the Organization, or nothing the platform keeps (the source of
// truth is outside, and the record that holds the cache object says what it is). A cache object can always be made again, so it
// is kept for a short while since it was last used.
type CacheSource struct {
	// ObjectID is the object the cache was made from, or the nil id.
	ObjectID uuid.UUID
}

func (c *CacheSource) valid() error {
	if c == nil {
		return fmt.Errorf("%w: a cache object says what it is a copy of", ErrInvalid)
	}
	return nil
}

// SessionParams says what is about to be uploaded.
type SessionParams struct {
	// Kind is a declared kind.
	Kind string
	// PlainSize is the size of the content, in bytes; it is declared up front and checked against what arrives.
	PlainSize int64
	// PartSize is the size of the parts of a multipart upload; zero means the part's default. A sealed object's parts are
	// whole numbers of chunks.
	PartSize int64
	// ContentScope is the id of the scope in which the content of this object may be found again by its digest: the repository
	// it belongs to, which Config.ContentScopes must say the uploader may write. Nil means the content is not to be found by its digest
	// at all. Two objects with the same digest in different scopes are different objects, and nothing looks across scopes or
	// Organizations (see FindByContent).
	ContentScope *uuid.UUID
	// Holder is the record that will refer to the object once it is committed, in the transaction that commits it.
	Holder Holder
	// Note, when set, is called in the transaction that makes the session, with its id, once the row is written: what it writes commits
	// with the session or not at all, and an error it returns ends the making and is the error of CreateSession (see GrowParams.Note).
	Note func(ctx context.Context, tx tenancy.Tx, id uuid.UUID) error
	// Client says the uploader seals the content itself (placement permitting), with a root key the platform never sees and keeps
	// nothing about (NewClientSealer): the commitment in the header of the sealed object says which root key sealed it.
	Client bool
	// ContentDigest, when given, is the SHA-256 of the whole plaintext content (32 bytes), which the uploader asserts. It is kept
	// sealed and recorded as asserted; for an object the control plane can read the plaintext of, it is checked against the bytes
	// (at once for an object of one part, by a job for one of several) and becomes verified. It needs a key service.
	ContentDigest []byte
	// Cache is required for a cache object and refused for any other kind.
	Cache *CacheSource
	// TTL is how long the session lives; zero means the part's default.
	TTL time.Duration
}

func (s *Service) validateParams(p *SessionParams) (KindDecl, error) {
	d, err := s.kinds.get(p.Kind)
	if err != nil {
		return d, err
	}
	if err = p.Holder.valid(); err != nil {
		return d, err
	}
	if err = checkShape(p, d); err != nil {
		return d, err
	}
	if p.Cache != nil {
		return d, p.Cache.valid()
	}
	return d, nil
}

// checkShape checks the numbers and the pairs of fields of the parameters of a session.
func checkShape(p *SessionParams, d KindDecl) error {
	switch {
	case p.PlainSize < 0:
		return fmt.Errorf("%w: the size %d is negative", ErrInvalid, p.PlainSize)
	case p.TTL < 0 || p.TTL > MaxSessionTTL:
		return fmt.Errorf("%w: the session lifetime %v is outside 0..%v", ErrInvalid, p.TTL, MaxSessionTTL)
	case p.Kind == KindCache && p.Cache == nil, p.Kind != KindCache && p.Cache != nil:
		return fmt.Errorf("%w: a cache source goes with the kind %q and only with it", ErrInvalid, KindCache)
	case checkContent(p) != nil:
		return checkContent(p)
	case p.Client && !d.Encrypted:
		return fmt.Errorf("%w: the kind %q is not encrypted, so there is nothing for the uploader to seal", ErrInvalid, p.Kind)
	}
	return nil
}

// checkContent refuses a digest that is not a SHA-256 and a scope that is the nil id.
func checkContent(p *SessionParams) error {
	switch {
	case len(p.ContentDigest) != 0 && len(p.ContentDigest) != sha256.Size:
		return fmt.Errorf("%w: the content digest is %d bytes, not %d", ErrInvalid, len(p.ContentDigest), sha256.Size)
	case p.ContentScope != nil && *p.ContentScope == uuid.Nil:
		return fmt.Errorf("%w: a content scope is the id of a repository", ErrInvalid)
	}
	return nil
}

// makePlan decides how an upload is done, from the placement and the declaration; it is the one place that decides, and it is
// the same when an upload is created and when it is checked again before the first write.
func (s *Service) makePlan(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, p *SessionParams) (plan, error) {
	d, err := s.validateParams(p)
	if err != nil {
		return plan{}, err
	}
	pl, err := placementIn(ctx, q, scope, p.Kind)
	// The look before the first write of a kind decides by the placement that write will make (settlePlacement).
	if def, ok := s.defaultPlacement(p.Kind); ok && errors.Is(err, ErrNoPlacement) {
		pl, err = def, nil
	}
	if err != nil {
		return plan{}, err
	}
	spec, ok := s.cfg.Stores.get(pl.Store)
	if !ok {
		return plan{}, fmt.Errorf("%w: the store %q of the placement is not registered", ErrForbiddenStore, pl.Store)
	}
	if err = pl.allows(spec); err != nil {
		return plan{}, err
	}
	if err = spec.usableBy(scope.Organization().ID()); err != nil {
		return plan{}, err
	}
	if err = s.usableStore(spec.ID); err != nil {
		return plan{}, err
	}
	seal, err := s.sealMode(d, pl, p)
	if err != nil {
		return plan{}, err
	}
	part := p.PartSize
	if part == 0 {
		part = s.cfg.PartSize
	}
	lay, err := newLayout(p.PlainSize, part, s.cfg.MinPartSize, seal != sealNone)
	if err != nil {
		return plan{}, err
	}
	if err = s.checkSizes(p.PlainSize, part, seal); err != nil {
		return plan{}, err
	}
	ttl := p.TTL
	if ttl == 0 {
		ttl = s.cfg.SessionTTL
	}
	return plan{decl: d, pl: pl, spec: spec, seal: seal, lay: lay, partSize: part, ttl: ttl, policy: policyOf(d, pl)}, nil
}

// sealMode says who seals. A kind that must be encrypted and has nothing to encrypt with is refused here, before anything is
// reserved or written.
func (s *Service) sealMode(d KindDecl, pl Placement, p *SessionParams) (string, error) {
	switch {
	case !d.Encrypted:
		return sealNone, nil
	case p.Client != (pl.SealMode == SealClient):
		if p.Client {
			return "", fmt.Errorf("%w: %q is sealed by the control plane", ErrSealMode, p.Kind)
		}
		return "", fmt.Errorf("%w: %q must be sealed by the uploader", ErrSealMode, p.Kind)
	case p.Client:
		return sealClient, nil
	case s.cfg.Keys == nil:
		return "", fmt.Errorf("%w: %q", ErrNoKeys, p.Kind)
	}
	return sealHosted, nil
}

// noncePrefix is the prefix of the nonces of a hosted-sealed object: a function of the object's id. The key of an object is its
// own, so a prefix that depends on the object only is enough for nonces never to repeat under one key.
func noncePrefix(object uuid.UUID) [prefixSize]byte {
	sum := sha256.Sum256(append([]byte("lw-blob-nonce-v1\x00"), object[:]...))
	var out [prefixSize]byte
	copy(out[:], sum[:prefixSize])
	return out
}

// openSealer makes the sealer of a hosted-sealed object, with the key derived from the version of the Organization's data key the
// object names. The derivation reads in a short transaction of its own when the keys are not in memory.
func (s *Service) openSealer(ctx context.Context, scope tenancy.Scope, kind string, object uuid.UUID, version *int32, lay layout) (*sealer, error) {
	if s.cfg.Keys == nil {
		return nil, ErrNoKeys
	}
	if version == nil {
		return nil, fmt.Errorf("%w: a hosted-sealed object names no key version", errBadState)
	}
	b := Binding{Org: scope.Organization().ID(), Object: object, Kind: kind}
	var k crypt.ObjectKey
	err := s.tx(ctx, scope, true, func(ctx context.Context, _ *blobdb.Queries, tx tenancy.Tx) error {
		var kerr error
		k, kerr = s.cfg.Keys.ObjectKeyOfVersion(ctx, tx, scope, uint32(max(*version, 0)), b.AAD())
		return kerr
	})
	if err != nil {
		return nil, fmt.Errorf("deriving the key of the object: %w", err)
	}
	return newSealer(k, b, lay.chunks())
}

// checkSizes refuses an object or a part above the limits: the object, the part, and (for a part the control plane seals, which
// it holds in memory) the part the control plane seals.
func (s *Service) checkSizes(plain, part int64, seal string) error {
	biggest := min(part, plain)
	switch {
	case plain > s.cfg.MaxObjectSize:
		return fmt.Errorf("%w: %d bytes are more than the %d an object may have", ErrInvalid, plain, s.cfg.MaxObjectSize)
	case biggest > s.cfg.MaxPartSize:
		return fmt.Errorf("%w: a part of %d bytes is more than the %d a part may have", ErrInvalid, part, s.cfg.MaxPartSize)
	case seal == sealHosted && biggest > s.cfg.MaxHostedPartSize:
		return fmt.Errorf("%w: a part of %d bytes is more than the %d the control plane seals; choose a smaller part size", ErrInvalid, biggest, s.cfg.MaxHostedPartSize)
	}
	return nil
}
