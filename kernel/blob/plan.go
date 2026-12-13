package blob

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/google/uuid"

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

// CacheSource says where the content of a cache object comes from: an object of the Organization, or a note that names an outside
// source of truth. Exactly one is set.
type CacheSource struct {
	ObjectID uuid.UUID
	Note     string
}

func (c *CacheSource) valid() error {
	if c == nil {
		return fmt.Errorf("%w: a cache object needs the reference to its source of truth", ErrInvalid)
	}
	if (c.ObjectID == uuid.Nil) == (c.Note == "") || len(c.Note) > 200 {
		return fmt.Errorf("%w: a cache source is one object id or one note of at most 200 characters", ErrInvalid)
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
	// ContentScope is the scope in which the content of this object may be found again by its digest (a project, say); empty means
	// the content is not to be found by its digest at all. Two objects with the same digest in different scopes are different
	// objects, and nothing looks across scopes or Organizations (see FindByContent).
	ContentScope string
	// Holder is the record that will refer to the object once it is committed, in the transaction that commits it.
	Holder Holder
	// Client says the uploader seals the content itself (placement permitting) and gives the envelope of the key it used.
	Client bool
	// Envelope is the opaque wrapped key of a client-sealed object, at most MaxEnvelope bytes.
	Envelope []byte
	// ContentDigest, when given, is the SHA-256 of the whole plaintext content (32 bytes), which the uploader asserts. It is
	// recorded as asserted; for an object of one part that the control plane can see the plaintext of, it is checked against the
	// bytes and becomes verified.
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
	case len(p.Envelope) > MaxEnvelope:
		return fmt.Errorf("%w: the envelope is %d bytes, more than %d", ErrInvalid, len(p.Envelope), MaxEnvelope)
	case p.Client && len(p.Envelope) == 0, !p.Client && len(p.Envelope) != 0:
		return fmt.Errorf("%w: an envelope goes with a client-sealed upload and only with it", ErrInvalid)
	case p.Client && !d.Encrypted:
		return fmt.Errorf("%w: the kind %q is not encrypted, so there is nothing for the uploader to seal", ErrInvalid, p.Kind)
	}
	return nil
}

// checkContent refuses a digest that is not a SHA-256, and a scope that is too long or has no digest to go with.
func checkContent(p *SessionParams) error {
	switch {
	case len(p.ContentDigest) != 0 && len(p.ContentDigest) != sha256.Size:
		return fmt.Errorf("%w: the content digest is %d bytes, not %d", ErrInvalid, len(p.ContentDigest), sha256.Size)
	case len(p.ContentScope) > maxContentScope, p.ContentScope != "" && len(p.ContentDigest) == 0:
		return fmt.Errorf("%w: a content scope is 1-%d characters and goes with a content digest", ErrInvalid, maxContentScope)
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
	case s.cfg.Sealer == nil:
		return "", fmt.Errorf("%w: %q", ErrNoSealer, p.Kind)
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

// openSealer makes the sealer of a hosted-sealed object: the envelope is the id of the key of the Organization that sealed it.
func (s *Service) openSealer(ctx context.Context, org uuid.UUID, kind string, object uuid.UUID, envelope []byte, lay layout) (*sealer, error) {
	if s.cfg.Sealer == nil {
		return nil, ErrNoSealer
	}
	key, _, err := s.cfg.Sealer.OrganizationKey(ctx, org, string(envelope))
	if err != nil {
		return nil, fmt.Errorf("getting the key of the Organization: %w", err)
	}
	defer clear(key)
	return newSealer(key, Binding{Org: org, Object: object, Kind: kind}, lay.chunks())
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
