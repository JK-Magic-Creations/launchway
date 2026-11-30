package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/runnerauth"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Runner identities (schema 20). A person makes a join token for a pool;
// a runner exchanges it, once, for an identity: a runner ID the server
// chooses and the public half of a key the runner made and keeps. With
// that key the runner signs short assertions for short-lived access
// tokens. Everything is in the database, so any server can answer any
// request, and a revocation is seen by every server at the runner's next
// request: each one reads the identity again.

// Errors a runner sees when it authenticates.
var (
	// ErrBadJoinToken: unknown, used up, expired or revoked. Which one is
	// not said, so that guessing tokens teaches nothing.
	ErrBadJoinToken = errors.New("the join token is not valid: it is unknown, used up, expired or revoked")
	// ErrRunnerRevoked: the identity was revoked.
	ErrRunnerRevoked = errors.New("this runner's identity has been revoked")
	// ErrReplay: an assertion was used before.
	ErrReplay = errors.New("the assertion has been used before")
)

// RotateEvery is how old a runner's key may get before the server asks the
// runner to make a new one.
const RotateEvery = 30 * 24 * time.Hour

// JoinTokenSpec is what a person asks for when making a join token.
type JoinTokenSpec struct {
	Pool        string
	Labels      []string
	Description string
	MaxUses     int           // default 1
	TTL         time.Duration // default runnerauth.JoinTTL
	// Ephemeral identities are revoked when their runner leaves, as pods
	// that enrol at start should be.
	Ephemeral bool
}

// JoinToken is a join token as listed; the secret itself is shown once,
// when it is made, and never stored.
type JoinToken struct {
	ID          string   `json:"id"`
	Pool        string   `json:"pool"`
	Labels      []string `json:"labels"`
	Description string   `json:"description"`
	MaxUses     int      `json:"max_uses"`
	Uses        int      `json:"uses"`
	Ephemeral   bool     `json:"ephemeral"`
	CreatedBy   string   `json:"created_by"`
	CreatedAt   int64    `json:"created_at"`
	ExpiresAt   int64    `json:"expires_at"`
	LastUsedAt  int64    `json:"last_used_at,omitempty"`
	RevokedBy   string   `json:"revoked_by,omitempty"`
	RevokedAt   int64    `json:"revoked_at,omitempty"`
	// State is active, used (up), expired or revoked.
	State string `json:"state"`
}

// RunnerIdentity is an enrolled runner.
type RunnerIdentity struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Pool           string   `json:"pool"`
	Kind           string   `json:"kind"` // of its pool, build or deploy
	KeyFingerprint string   `json:"key_fingerprint"`
	KeyCreatedAt   int64    `json:"key_created_at"`
	JoinToken      string   `json:"join_token"` // its ID
	EnrolledBy     string   `json:"enrolled_by"`
	EnrolledAt     int64    `json:"enrolled_at"`
	Labels         []string `json:"labels"`
	Hostname       string   `json:"hostname"`
	OS             string   `json:"os"`
	Arch           string   `json:"arch"`
	Version        string   `json:"version"`
	Executor       string   `json:"executor"`
	Ephemeral      bool     `json:"ephemeral"`
	LastSeen       int64    `json:"last_seen"`
	RevokedAt      int64    `json:"revoked_at,omitempty"`
	RevokedBy      string   `json:"revoked_by,omitempty"`
	RevokeReason   string   `json:"revoke_reason,omitempty"`
	RotateAsked    int64    `json:"rotate_asked,omitempty"`
	// Scope is the Organization the runner's row was found in, set by the authority that read it. It is never read
	// from a request body, and it is not sent.
	Scope store.Scope `json:"-"`

	publicKey string
}

// RunnerAuthority is the Runners' identities of one Organization: its join tokens, enrolled runners, access tokens and used
// assertions. A runner enrolled in one Organization is known to that Organization only. The Engine's own methods of the same
// names act for the Organization the server runs on (the default one).
type RunnerAuthority struct {
	e    *Engine
	sc   store.Scope
	host string
}

// ForHost binds the authority to the host name the request came to: with several Organizations on, an assertion is
// accepted only if it was made for this host (and so for this Organization), not for another Organization's address.
func (a *RunnerAuthority) ForHost(host string) *RunnerAuthority {
	b := *a
	b.host = host
	return &b
}

// RunnerAuthorityOf is the Runners' identities of the Organization sc, a Scope from Bases() (or the one a request was
// resolved to).
func (e *Engine) RunnerAuthorityOf(sc store.Scope) *RunnerAuthority {
	return &RunnerAuthority{e: e, sc: sc}
}

// live is the authority of the Organization the server runs on.
func (e *Engine) liveAuthority() *RunnerAuthority { return e.RunnerAuthorityOf(e.scope0()) }

// identityError refuses identity calls on a build that does not know them.
func (e *Engine) identityError() error {
	if !e.knows(schemaIdentity) {
		return fmt.Errorf("%w: runner identities need schema %d", ErrNeedsNewer, schemaIdentity)
	}
	return nil
}

// CreateJoinToken makes a join token for a pool of the Organization the server runs on (see RunnerAuthority).
func (e *Engine) CreateJoinToken(spec JoinTokenSpec, actor string) (string, *JoinToken, error) {
	return e.liveAuthority().CreateJoinToken(spec, actor)
}

// CreateJoinToken makes a join token for a pool. The secret is returned
// once; only its hash is kept.
func (a *RunnerAuthority) CreateJoinToken(spec JoinTokenSpec, actor string) (string, *JoinToken, error) {
	e := a.e
	if err := e.identityError(); err != nil {
		return "", nil, err
	}
	pool, ok := e.live().pools[nonEmpty(spec.Pool, DefaultPool)]
	if !ok {
		return "", nil, fmt.Errorf("%w: there is no runner pool %q (runner_pools in the server's configuration)", ErrInvalid, spec.Pool)
	}
	if spec.MaxUses == 0 {
		spec.MaxUses = 1
	}
	if spec.TTL == 0 {
		spec.TTL = runnerauth.JoinTTL
	}
	switch {
	case spec.MaxUses < 1 || spec.MaxUses > 10000:
		return "", nil, fmt.Errorf("%w: max_uses is between 1 and 10000", ErrInvalid)
	case spec.TTL < time.Minute || spec.TTL > runnerauth.MaxJoinTTL:
		return "", nil, fmt.Errorf("%w: a join token lasts between a minute and %d days", ErrInvalid, int(runnerauth.MaxJoinTTL.Hours()/24))
	case len(spec.Description) > 200:
		return "", nil, fmt.Errorf("%w: the description is longer than 200 characters", ErrInvalid)
	}
	if err := checkLabels(spec.Labels); err != nil {
		return "", nil, err
	}
	secret := runnerauth.NewSecret(runnerauth.JoinPrefix)
	now := e.now()
	t := &JoinToken{ID: ids.New("join"), Pool: pool.Name, Labels: sortedLabels(spec.Labels), Description: spec.Description,
		MaxUses: spec.MaxUses, Ephemeral: spec.Ephemeral, CreatedBy: actor, CreatedAt: now.UnixMilli(),
		ExpiresAt: now.Add(spec.TTL).UnixMilli(), State: "active"}
	err := e.wall.runners.CreateJoinToken(a.sc, runnerauth.Hash(secret), store.JoinTokenRow{ID: t.ID, Pool: t.Pool, Labels: labelText(t.Labels), Description: t.Description,
		MaxUses: t.MaxUses, Ephemeral: t.Ephemeral, CreatedBy: actor, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt})
	if err != nil {
		return "", nil, err
	}
	return secret, t, nil
}

// JoinTokens lists the join tokens made in the last 30 days of the Organization the server runs on, newest first.
func (e *Engine) JoinTokens() ([]JoinToken, error) { return e.liveAuthority().JoinTokens() }

// JoinTokens lists the join tokens made in the last 30 days, newest first.
func (a *RunnerAuthority) JoinTokens() ([]JoinToken, error) {
	e := a.e
	if !e.knows(schemaIdentity) {
		return []JoinToken{}, nil
	}
	rows, err := e.wall.runners.JoinTokens(a.sc, e.now().Add(-30*24*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	now := e.now().UnixMilli()
	out := []JoinToken{}
	for _, r := range rows {
		t := JoinToken{ID: r.ID, Pool: r.Pool, Description: r.Description, MaxUses: r.MaxUses, Uses: r.Uses, Ephemeral: r.Ephemeral, CreatedBy: r.CreatedBy,
			CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, LastUsedAt: r.LastUsedAt, RevokedBy: r.RevokedBy, RevokedAt: r.RevokedAt, Labels: splitLabels(r.Labels)}
		switch {
		case t.RevokedAt != 0:
			t.State = "revoked"
		case t.Uses >= t.MaxUses:
			t.State = "used"
		case t.ExpiresAt <= now:
			t.State = "expired"
		default:
			t.State = "active"
		}
		out = append(out, t)
	}
	return out, nil
}

// RevokeJoinToken stops a join token of the Organization the server runs on from enrolling more runners.
func (e *Engine) RevokeJoinToken(id, actor string) (*JoinToken, error) {
	return e.liveAuthority().RevokeJoinToken(id, actor)
}

// RevokeJoinToken stops a join token from enrolling more runners. Runners
// it enrolled keep their identities.
func (a *RunnerAuthority) RevokeJoinToken(id, actor string) (*JoinToken, error) {
	e := a.e
	if err := e.identityError(); err != nil {
		return nil, err
	}
	err := e.wall.runners.RevokeJoinToken(a.sc, id, actor, e.now().UnixMilli())
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("%w: no join token %s that is not already revoked", ErrNotFound, id)
	}
	if err != nil {
		return nil, err
	}
	list, err := a.JoinTokens()
	if err != nil {
		return nil, err
	}
	for _, t := range list {
		if t.ID == id {
			return &t, nil
		}
	}
	return &JoinToken{ID: id, State: "revoked"}, nil
}

// JoinRequest is what a runner sends to enrol.
type JoinRequest struct {
	Token     string     // the join token
	PublicKey string     // runnerauth.EncodeKey
	Proof     string     // runnerauth.JoinProof
	Hostname  string     // what the runner says about itself
	Facts     RunnerInfo // name, executor, version, labels, OS, arch
}

// Join enrols a runner in the Organization the server runs on (see RunnerAuthority).
func (e *Engine) Join(req JoinRequest) (*RunnerIdentity, error) { return e.liveAuthority().Join(req) }

// Join enrols a runner: it uses up one use of the join token, and records
// an identity with a new ID and the runner's public key, in one
// transaction, so that a token is never used more often than it allows
// whichever servers the runners reach. A join token is the Organization's
// own: another Organization's token is as unknown as one that never was.
func (a *RunnerAuthority) Join(req JoinRequest) (*RunnerIdentity, error) {
	e := a.e
	if err := e.identityError(); err != nil {
		return nil, err
	}
	key, err := runnerauth.DecodeKey(req.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if !runnerauth.VerifyJoinProof(key, req.Token, req.Proof) {
		return nil, fmt.Errorf("%w: the proof does not show that the runner holds the key it registers", ErrForbidden)
	}
	if err := checkLabels(req.Facts.Labels); err != nil {
		return nil, err
	}
	f := req.Facts
	if len(f.Name) > 200 || len(req.Hostname) > 255 || len(f.Version) > 100 || len(f.OS) > 50 || len(f.Arch) > 50 || len(f.Executor) > 50 {
		return nil, fmt.Errorf("%w: a name, hostname, version, OS, architecture or executor is too long", ErrInvalid)
	}
	now := e.now().UnixMilli()
	var id *RunnerIdentity
	_, err = e.wall.runners.Enrol(a.sc, runnerauth.Hash(req.Token), now, func(t store.JoinTokenRow) (store.RunnerIdentityRow, error) {
		p, ok := e.live().pools[t.Pool]
		if !ok {
			return store.RunnerIdentityRow{}, fmt.Errorf("%w: the join token is for pool %s, which this server's configuration no longer has", ErrForbidden, t.Pool)
		}
		id = &RunnerIdentity{ID: ids.New("rnr"), Name: nonEmpty(f.Name, req.Hostname), Pool: t.Pool, Kind: p.Kind,
			KeyCreatedAt: now, JoinToken: t.ID, EnrolledBy: t.CreatedBy, EnrolledAt: now,
			Labels: sortedLabels(append(splitLabels(t.Labels), f.Labels...)), Hostname: req.Hostname, OS: f.OS, Arch: f.Arch,
			Version: f.Version, Executor: f.Executor, Ephemeral: t.Ephemeral, LastSeen: now, publicKey: req.PublicKey}
		id.KeyFingerprint = runnerauth.Fingerprint(req.PublicKey)
		return store.RunnerIdentityRow{ID: id.ID, Name: id.Name, Pool: id.Pool, PublicKey: req.PublicKey, KeyCreatedAt: now, JoinToken: t.ID, EnrolledBy: t.CreatedBy,
			EnrolledAt: now, Labels: labelText(id.Labels), Hostname: id.Hostname, OS: id.OS, Arch: id.Arch, Version: id.Version, Executor: id.Executor,
			Ephemeral: id.Ephemeral, LastSeen: now}, nil
	})
	if errors.Is(err, store.ErrJoinToken) {
		return nil, ErrBadJoinToken
	}
	if err != nil {
		return nil, err
	}
	return id, nil
}

// Info is what the server knows of an enrolled runner asking for work:
// what it says about itself, with the ID, pool and labels of its identity
// in place of anything it says about those.
func (id *RunnerIdentity) Info(said RunnerInfo) RunnerInfo {
	r := said
	r.ID, r.Kind, r.Auth = id.ID, id.Kind, AuthIdentity
	r.Pool = id.Pool
	r.Scope = id.Scope
	if id.Kind == PoolBuild && id.Pool == DefaultPool {
		r.Pool = "" // as the shared token's runners, which it serves with
	}
	r.Labels = sortedLabels(append(slices.Clone(id.Labels), validLabels(said.Labels)...))
	if r.Name == "" {
		r.Name = id.Name
	}
	return r
}

// AccessGrant is an access token given to a runner.
type AccessGrant struct {
	Token     string
	ExpiresAt int64
	Runner    *RunnerIdentity
	// Rotate asks the runner to move to a new key: a person asked, or its
	// key is older than RotateEvery.
	Rotate bool
}

// IssueAccessToken checks an assertion of a runner of the Organization the server runs on (see RunnerAuthority).
func (e *Engine) IssueAccessToken(assertion string) (*AccessGrant, error) {
	return e.liveAuthority().IssueAccessToken(assertion)
}

// IssueAccessToken checks an assertion signed by a runner's key and gives
// the runner a new access token. Each assertion is accepted once, by any
// server: its ID is kept until no clock within runnerauth.MaxSkew could
// accept it.
func (a *RunnerAuthority) IssueAccessToken(assertion string) (*AccessGrant, error) {
	e := a.e
	id, c, err := a.checkAssertion(assertion, runnerauth.AudienceToken)
	if err != nil {
		return nil, err
	}
	now := e.now()
	g := &AccessGrant{Token: runnerauth.NewSecret(runnerauth.AccessPrefix), ExpiresAt: now.Add(runnerauth.AccessTTL).UnixMilli(), Runner: id,
		Rotate: id.RotateAsked != 0 || now.Sub(time.UnixMilli(id.KeyCreatedAt)) > RotateEvery}
	err = e.wall.runners.IssueAccessToken(a.sc, c.Issuer+"/"+c.ID, runnerauth.KeepJTIUntil(c).UnixMilli(), runnerauth.Hash(g.Token), id.ID, g.ExpiresAt, now.UnixMilli())
	if errors.Is(err, store.ErrReplayed) {
		return nil, fmt.Errorf("%w: %w", ErrForbidden, ErrReplay)
	}
	if err != nil {
		return nil, err
	}
	return g, nil
}

// RotateRunnerKey moves a runner of the Organization the server runs on to a new key (see RunnerAuthority).
func (e *Engine) RotateRunnerKey(assertion, newKey, proof string) (*RunnerIdentity, error) {
	return e.liveAuthority().RotateRunnerKey(assertion, newKey, proof)
}

// RotateRunnerKey moves a runner to a new key. The assertion is signed by
// the old key and names the new one; proof is signed by the new key. The
// runner's access tokens end, so that from now on only the new key gets it
// any: it asks for a new one at once.
func (a *RunnerAuthority) RotateRunnerKey(assertion, newKey, proof string) (*RunnerIdentity, error) {
	e := a.e
	id, c, err := a.checkAssertion(assertion, runnerauth.AudienceRotate)
	if err != nil {
		return nil, err
	}
	nk, err := runnerauth.DecodeKey(newKey)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if c.NewKey != newKey {
		return nil, fmt.Errorf("%w: the assertion does not name the new key", ErrForbidden)
	}
	if !runnerauth.VerifyRotateProof(nk, assertion, proof) {
		return nil, fmt.Errorf("%w: the proof does not show that the runner holds the new key", ErrForbidden)
	}
	if newKey == id.publicKey {
		return nil, fmt.Errorf("%w: the new key is the old one", ErrInvalid)
	}
	now := e.now().UnixMilli()
	err = e.wall.runners.RotateKey(a.sc, c.Issuer+"/"+c.ID, runnerauth.KeepJTIUntil(c).UnixMilli(), id.ID, id.publicKey, newKey, now)
	switch {
	case errors.Is(err, store.ErrReplayed):
		return nil, fmt.Errorf("%w: %w", ErrForbidden, ErrReplay)
	case errors.Is(err, store.ErrConflict):
		return nil, fmt.Errorf("%w: the runner's key changed meanwhile, or it was revoked", ErrForbidden)
	case err != nil:
		return nil, err
	}
	id.publicKey, id.KeyCreatedAt, id.RotateAsked = newKey, now, 0
	id.KeyFingerprint = runnerauth.Fingerprint(newKey)
	return id, nil
}

// checkAssertion finds the runner an assertion names, in the Organization, and checks it against
// the runner's key; the store, in the transaction that acts on it,
// makes sure it is used only once.
func (a *RunnerAuthority) checkAssertion(assertion, audience string) (*RunnerIdentity, runnerauth.Claims, error) {
	e := a.e
	if err := e.identityError(); err != nil {
		return nil, runnerauth.Claims{}, err
	}
	c, err := runnerauth.Peek(assertion)
	if err != nil {
		return nil, c, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	id, err := a.RunnerIdentity(c.Issuer)
	if errors.Is(err, ErrNotFound) {
		return nil, c, fmt.Errorf("%w: no runner %s is enrolled", ErrForbidden, c.Issuer)
	}
	if err != nil {
		return nil, c, err
	}
	if id.RevokedAt != 0 {
		return nil, c, ErrRunnerRevoked
	}
	key, err := runnerauth.DecodeKey(id.publicKey)
	if err != nil {
		return nil, c, err
	}
	if c, err = runnerauth.Verify(assertion, key, audience, e.now()); err != nil {
		if errors.Is(err, runnerauth.ErrSkew) {
			return nil, c, err // the caller tells the runner the time
		}
		return nil, c, fmt.Errorf("%w: %v", ErrForbidden, err)
	}
	if a.host != "" && e.wall.registry.Multi() {
		if u, err := url.Parse(c.Audience); err != nil || !strings.EqualFold(u.Host, a.host) {
			return nil, c, fmt.Errorf("%w: the assertion is for another address", ErrForbidden)
		}
	}
	return id, c, nil
}

// RunnerByAccessToken finds the runner an access token of the Organization the server runs on belongs to.
func (e *Engine) RunnerByAccessToken(token string) (*RunnerIdentity, error) {
	return e.liveAuthority().RunnerByAccessToken(token)
}

// RunnerByAccessToken finds the runner an access token belongs to. It
// reads the database every time, so a revocation or a rotation on any
// server is seen at once. A token another Organization gave is unknown here.
func (a *RunnerAuthority) RunnerByAccessToken(token string) (*RunnerIdentity, error) {
	e := a.e
	if !e.knows(schemaIdentity) {
		return nil, ErrNotFound
	}
	runner, err := e.wall.runners.RunnerOfAccessToken(a.sc, runnerauth.Hash(token), e.now().UnixMilli())
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	id, err := a.RunnerIdentity(runner)
	if err != nil {
		return nil, err
	}
	if id.RevokedAt != 0 {
		return nil, ErrRunnerRevoked
	}
	return id, nil
}

func (e *Engine) identityOf(r store.RunnerIdentityRow) *RunnerIdentity {
	id := RunnerIdentity{ID: r.ID, Name: r.Name, Pool: r.Pool, publicKey: r.PublicKey, KeyCreatedAt: r.KeyCreatedAt, JoinToken: r.JoinToken, EnrolledBy: r.EnrolledBy,
		EnrolledAt: r.EnrolledAt, Labels: splitLabels(r.Labels), Hostname: r.Hostname, OS: r.OS, Arch: r.Arch, Version: r.Version, Executor: r.Executor,
		Ephemeral: r.Ephemeral, LastSeen: r.LastSeen, RevokedAt: r.RevokedAt, RevokedBy: r.RevokedBy, RevokeReason: r.RevokeReason, RotateAsked: r.RotateAsked}
	id.KeyFingerprint = runnerauth.Fingerprint(id.publicKey)
	id.Kind = PoolBuild
	if p, ok := e.live().pools[id.Pool]; ok {
		id.Kind = p.Kind
	}
	return &id
}

// RunnerIdentity reads an enrolled runner.
func (a *RunnerAuthority) RunnerIdentity(runnerID string) (*RunnerIdentity, error) {
	if err := a.e.identityError(); err != nil {
		return nil, err
	}
	r, err := a.e.wall.runners.Identity(a.sc, runnerID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("%w: runner %s", ErrNotFound, runnerID)
	}
	if err != nil {
		return nil, err
	}
	id := a.e.identityOf(r)
	id.Scope = a.sc
	return id, nil
}

// RunnerIdentities lists enrolled runners, those revoked in the last 30
// days included.
func (a *RunnerAuthority) RunnerIdentities() ([]*RunnerIdentity, error) {
	if !a.e.knows(schemaIdentity) {
		return nil, nil
	}
	rows, err := a.e.wall.runners.Identities(a.sc, a.e.now().Add(-30*24*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	var out []*RunnerIdentity
	for _, r := range rows {
		out = append(out, a.e.identityOf(r))
	}
	return out, nil
}

// RunnerIdentity reads an enrolled runner of the Organization the server runs on.
func (e *Engine) RunnerIdentity(runnerID string) (*RunnerIdentity, error) {
	return e.liveAuthority().RunnerIdentity(runnerID)
}

// RunnerIdentities lists the enrolled runners of the Organization the server runs on.
func (e *Engine) RunnerIdentities() ([]*RunnerIdentity, error) {
	return e.liveAuthority().RunnerIdentities()
}

// identityUsable refuses a runner whose identity has been revoked (of the Organization the server runs on).
func (e *Engine) identityUsable(runnerID string) error {
	revoked, err := e.wall.runners.RevokedAt(e.scope0(), runnerID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return fmt.Errorf("%w: no runner %s is enrolled", ErrForbidden, runnerID)
	case err != nil:
		return err
	case revoked != 0:
		return ErrRunnerRevoked
	}
	return nil
}

// AskRotation asks a runner of the Organization the server runs on to move to a new key.
func (e *Engine) AskRotation(runnerID string) (*RunnerIdentity, error) {
	return e.liveAuthority().AskRotation(runnerID)
}

// AskRotation asks a runner to move to a new key. Its access tokens end,
// so it asks for a new one at its next request, and the answer tells it to
// rotate.
func (a *RunnerAuthority) AskRotation(runnerID string) (*RunnerIdentity, error) {
	if err := a.e.identityError(); err != nil {
		return nil, err
	}
	err := a.e.wall.runners.AskRotation(a.sc, runnerID, a.e.now().UnixMilli())
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("%w: no enrolled runner %s that is not revoked", ErrNotFound, runnerID)
	}
	if err != nil {
		return nil, err
	}
	return a.RunnerIdentity(runnerID)
}

// RevokeRunner revokes an identity of the Organization the server runs on (see RunnerAuthority).
func (e *Engine) RevokeRunner(runnerID, actor, reason string) (int, error) {
	return e.liveAuthority().RevokeRunner(runnerID, actor, reason)
}

// RevokeRunner revokes an identity: its access tokens end at once, and
// every server refuses its next request. The steps it holds are taken from
// it and queued again as new attempts, so that whatever it still sends
// about them is refused, and the runs it held may go to other runners at
// once. It returns how many steps were taken back. The runs and leases are the
// Organization the server runs on's until the run engine moves (stage S2): another
// Organization's runner holds none.
func (a *RunnerAuthority) RevokeRunner(runnerID, actor, reason string) (int, error) {
	e := a.e
	if err := e.identityError(); err != nil {
		return 0, err
	}
	err := e.wall.runners.RevokeIdentity(a.sc, runnerID, actor, reason, e.now().UnixMilli())
	if errors.Is(err, store.ErrNotFound) {
		return 0, fmt.Errorf("%w: no enrolled runner %s that is not already revoked", ErrNotFound, runnerID)
	}
	if err != nil {
		return 0, err
	}
	if a.sc != e.scope0() {
		return 0, nil
	}
	unlock := e.writeLock()
	tx, err := e.beginFor(e.scope0())
	if err != nil {
		unlock()
		return 0, err
	}
	t, err := e.rosterIn(tx, a.sc)
	if err == nil {
		e.roster.forget(e.rosterKey(a.sc, runnerID))
		err = t.Forget(runnerID)
	}
	if err == nil {
		err = e.notifyOthers(tx, note{Kind: noteWake})
	}
	if err == nil {
		err = tx.Commit()
	} else {
		tx.Rollback()
	}
	unlock()
	if err != nil {
		return 0, err
	}
	n, err := e.takeLeasesFrom(runnerID, "the runner was revoked")
	e.notify()
	return n, err
}

// takeLeasesFrom ends every lease a runner holds, and queues the steps
// again as lost.
func (e *Engine) takeLeasesFrom(runnerID, reason string) (int, error) {
	rows, err := e.db.Query(`SELECT id, run_id, step_id FROM leases WHERE runner = ?`, runnerID)
	if err != nil {
		return 0, err
	}
	type held struct{ id, run, step string }
	var list []held
	for rows.Next() {
		var h held
		if err := rows.Scan(&h.id, &h.run, &h.step); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, h)
	}
	rows.Close()
	n := 0
	for _, h := range list {
		err := e.withRun(e.scope0(), h.run, func(c *cmd) error {
			res, err := c.tx.Exec(`DELETE FROM leases WHERE id = ?`, h.id)
			if err != nil {
				return err
			}
			if k, _ := res.RowsAffected(); k == 0 {
				return nil // it ended meanwhile
			}
			if s := c.st.Steps[h.step]; s != nil && s.LeaseID == h.id && s.Status.Active() {
				c.lose(h.step, reason)
				c.advance()
				n++
			}
			return nil
		})
		if err != nil && !errors.Is(err, ErrNeedsNewer) && !errors.Is(err, ErrNotFound) {
			return n, err
		}
	}
	return n, nil
}

// LeaseHolder says which runner holds a lease, the target of its step
// (deploy work), and whether that runner is an enrolled identity.
func (e *Engine) LeaseHolder(leaseID string) (runner, target, runID string, enrolled bool, err error) {
	q := `SELECT l.runner, '', l.run_id, 0 FROM leases l WHERE l.id = ?`
	switch {
	case e.knows(schemaIdentity), e.knows(schemaDeploy):
		q = `SELECT l.runner, COALESCE(s.target, ''), l.run_id, 0 FROM leases l
			LEFT JOIN steps s ON s.run_id = l.run_id AND s.step_id = l.step_id WHERE l.id = ?`
	}
	var enr int
	err = e.db.QueryRow(q, leaseID).Scan(&runner, &target, &runID, &enr)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", false, ErrLeaseLost
	}
	if err == nil && e.knows(schemaIdentity) {
		// Leases are the Organization the server runs on's (stage S2), and so are the runners that hold them.
		enrolled, err = e.wall.runners.IsEnrolled(e.scope0(), runner)
	}
	return runner, target, runID, enrolled, err
}

// pruneIdentities forgets assertion IDs and access tokens that can no
// longer be used, in every Organization.
func (e *Engine) pruneIdentities() {
	if !e.knows(schemaIdentity) {
		return
	}
	now := e.now().UnixMilli()
	if err := e.wall.registry.ForEachBase(context.Background(), func(sc store.Scope) error {
		return e.wall.runners.Prune(sc, now)
	}); err != nil {
		e.log.Error("forgetting old runner credentials", "err", err)
	}
}

// checkLabels checks runner labels.
func checkLabels(labels []string) error {
	if len(labels) > pipeline.MaxRunnerLabels*2 {
		return fmt.Errorf("%w: at most %d labels", ErrInvalid, pipeline.MaxRunnerLabels*2)
	}
	for _, l := range labels {
		if !pipeline.ValidLabel(l) {
			return fmt.Errorf("%w: %q is not a label: use lower-case letters, digits, '.', '_' and '-'", ErrInvalid, l)
		}
	}
	return nil
}

func sortedLabels(l []string) []string {
	s := slices.Clone(l)
	slices.Sort(s)
	s = slices.Compact(s)
	if s == nil {
		s = []string{}
	}
	return s
}

func splitLabels(s string) []string {
	if f := strings.Fields(s); f != nil {
		return f
	}
	return []string{}
}

// encodeAccept writes what a runner's accept: section allows, for the
// runners table.
func encodeAccept(r RunnerInfo) string {
	if r.Accept.Empty() {
		return ""
	}
	b, _ := json.Marshal(r.Accept)
	if len(b) > 8192 {
		return ""
	}
	return string(b)
}

// RunInfosFor is RunInfos for an enrolled runner: only runs of projects
// its pool serves, so that a runner learns nothing of other projects' runs.
func (e *Engine) RunInfosFor(r RunnerInfo, list []string) ([]RunInfo, error) {
	all, err := e.RunInfos(list)
	if err != nil || len(all) == 0 {
		return all, err
	}
	pool, ok := e.live().pools[runnerPoolName(r)]
	if !ok {
		return []RunInfo{}, nil
	}
	out := all[:0]
	for _, ri := range all {
		var project, event string
		if err := e.db.QueryRow(`SELECT project, event FROM runs WHERE id = ?`, ri.ID).Scan(&project, &event); err != nil {
			continue
		}
		if pool.Kind == PoolDeploy || e.poolServes(pool, project, event) == "" {
			out = append(out, ri)
		}
	}
	return out, nil
}

// IsEnrolled reports whether a runner ID belongs to an enrolled runner of the Organization the server runs on. A
// database error is returned, not read as "not enrolled": callers use this to
// refuse impersonation and must fail closed.
func (e *Engine) IsEnrolled(runnerID string) (bool, error) {
	return e.liveAuthority().IsEnrolled(runnerID)
}

// IsEnrolled is Engine.IsEnrolled for the Organization of the authority.
func (a *RunnerAuthority) IsEnrolled(runnerID string) (bool, error) {
	if !a.e.knows(schemaIdentity) {
		return false, nil
	}
	return a.e.wall.runners.IsEnrolled(a.sc, runnerID)
}

// KnowsIdentities reports whether this build enrols runners.
func (e *Engine) KnowsIdentities() bool { return e.knows(schemaIdentity) }

// unlinkPullRuns removes, in every Organization, the links from pull requests to a Flight that has been pruned. A run
// belongs to no Organization yet (stage S2), so the walk is how its removal reaches rows that are each Organization's own.
func (e *Engine) unlinkPullRuns(runID string) {
	if err := e.wall.registry.ForEachBase(context.Background(), func(sc store.Scope) error {
		return e.wall.pulls.UnlinkPullRun(sc, runID)
	}); err != nil {
		e.log.Error("removing the links from pull requests to a pruned Flight", "run", runID, "err", err)
	}
}

// eachBase walks the Organizations, each with the Scope of its own. It is the one place in the engine's background work
// that obtains scopes this way (internal/archtest lists the files that may call ForEachBase); the pruners and the roster
// sweeps call it, so that no job acts on behalf of an Organization it was not handed.
func (e *Engine) eachBase(ctx context.Context, fn func(sc store.Scope) error) error {
	if !e.knows(schemaWall) {
		return fn(e.scope0()) // a database below the schema that made Organizations has the one
	}
	return e.wall.registry.ForEachBase(ctx, fn)
}
