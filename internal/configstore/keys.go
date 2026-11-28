package configstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/toggles"
)

// Application keys. A key belongs to one application in one environment of one
// Repository and can do one thing: read, over OFREP or the flagd sync, the
// toggles of the Repository and the live settings of the application. It
// cannot change anything.
//
//	lwc_<id>_<secret>   a server key (the application's own secret). The secret is 256 bits of randomness; only the SHA-256
//	                    hash of the whole key is kept, so a key is shown once,
//	                    when it is made, and cannot be read back.
//
// Rotating makes a new key and lets the old one work for an overlap (a day
// unless said), so that no deployment is caught between them.

// The kinds of key.
const (
	KindServer = "server"
	KindClient = "client"
)

const (
	keyPrefix      = "lwc_" // a server key: a secret of the application, which reads its toggles and live settings
	clientPrefix   = "lwp_" // a client key: public by nature, which sees only client-visible toggles and no setting
	maxKeysPerApp  = 20
	defaultOverlap = 24 * time.Hour
	maxOverlap     = 30 * 24 * time.Hour
)

// ErrBadKey is returned for a key that is unknown, revoked or expired; the
// caller must not say which.
var ErrBadKey = errors.New("the key is not valid")

// KeyInfo is what a key lets its holder read, and what is known about it.
type KeyInfo struct {
	ID          string `json:"id"`
	Project     string `json:"project"`
	Service     string `json:"service"`
	Environment string `json:"environment"`
	// Kind is server or client.
	Kind       string `json:"kind"`
	Name       string `json:"name,omitempty"`
	Prefix     string `json:"prefix"`
	CreatedAt  int64  `json:"created_at"`
	CreatedBy  string `json:"created_by,omitempty"`
	ExpiresAt  int64  `json:"expires_at,omitempty"`
	RevokedAt  int64  `json:"revoked_at,omitempty"`
	RotatedTo  string `json:"rotated_to,omitempty"`
	LastUsedAt int64  `json:"last_used_at,omitempty"`
}

func infoOf(k store.AppConfigKey) KeyInfo {
	return KeyInfo{ID: k.ID, Project: k.Project, Service: k.Service, Environment: k.Environment, Kind: k.Kind, Name: k.Name, Prefix: k.Prefix, CreatedAt: k.CreatedAt,
		CreatedBy: k.CreatedBy, ExpiresAt: k.ExpiresAt, RevokedAt: k.RevokedAt, RotatedTo: k.RotatedTo, LastUsedAt: k.LastUsedAt}
}

func hashKey(full string) string {
	sum := sha256.Sum256([]byte(full))
	return hex.EncodeToString(sum[:])
}

func newKeyText(kind string) (id, full string) {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	id = hex.EncodeToString(b)
	sec := make([]byte, 32)
	_, _ = rand.Read(sec)
	pre := keyPrefix
	if kind == KindClient {
		pre = clientPrefix
	}
	return id, pre + id + "_" + base64.RawURLEncoding.EncodeToString(sec)
}

// NewKey makes a key for an application in an environment. The key's text is
// returned once.
func (s *Service) NewKey(ctx context.Context, who Actor, p Place, name, kind string) (string, *KeyInfo, error) {
	if kind == "" {
		kind = KindServer
	}
	if kind != KindServer && kind != KindClient {
		return "", nil, invalid("kind is server or client")
	}
	if err := p.check(true); err != nil {
		return "", nil, err
	}
	if len(name) > 100 {
		return "", nil, invalid("a name is at most 100 characters")
	}
	ks, err := s.d.Store.Keys(s.sc(), p.Project, p.Service, p.Environment)
	if err != nil {
		return "", nil, err
	}
	live := 0
	for _, k := range ks {
		if k.RevokedAt == 0 {
			live++
		}
	}
	if live >= maxKeysPerApp {
		return "", nil, conflict("an application has at most %d keys in an environment: revoke ones that are not used", maxKeysPerApp)
	}
	id, full := newKeyText(kind)
	k := store.AppConfigKey{ID: id, Project: p.Project, Service: p.Service, Environment: p.Environment, Kind: kind, Name: name, Prefix: full[:len(keyPrefix)+6] + "…",
		SecretHash: hashKey(full), CreatedAt: s.now(), CreatedBy: who.User}
	if err := s.d.Store.PutKey(s.sc(), k); err != nil {
		return "", nil, err
	}
	info := infoOf(k)
	return full, &info, nil
}

// Keys lists the keys of an application's environment ("" for all of them).
func (s *Service) Keys(ctx context.Context, p Place) ([]KeyInfo, error) {
	if err := p.check(false); err != nil {
		return nil, err
	}
	ks, err := s.d.Store.Keys(s.sc(), p.Project, p.Service, p.Environment)
	if err != nil {
		return nil, err
	}
	out := make([]KeyInfo, 0, len(ks))
	for _, k := range ks {
		out = append(out, infoOf(k))
	}
	return out, nil
}

// RotateKey makes a new key like the old one and lets the old one work for an
// overlap.
func (s *Service) RotateKey(ctx context.Context, who Actor, p Place, id string, overlap time.Duration) (string, *KeyInfo, error) {
	old, err := s.d.Store.Key(s.sc(), id)
	if err != nil || old.Project != p.Project || old.Service != p.Service || old.RevokedAt != 0 {
		return "", nil, notFound("no such key")
	}
	if overlap <= 0 {
		overlap = defaultOverlap
	}
	if overlap > maxOverlap {
		return "", nil, invalid("an overlap is at most %s", maxOverlap)
	}
	full, info, err := s.NewKey(ctx, who, Place{Project: old.Project, Service: old.Service, Environment: old.Environment}, old.Name, old.Kind)
	if err != nil {
		return "", nil, err
	}
	if err := s.d.Store.EndKey(s.sc(), id, 0, s.d.Now().Add(overlap).UnixMilli(), info.ID); err != nil {
		return "", nil, err
	}
	return full, info, nil
}

// RevokeKey stops a key working at once.
func (s *Service) RevokeKey(ctx context.Context, who Actor, p Place, id string) error {
	k, err := s.d.Store.Key(s.sc(), id)
	if err != nil || k.Project != p.Project || k.Service != p.Service {
		return notFound("no such key")
	}
	return s.d.Store.EndKey(s.sc(), id, s.now(), k.ExpiresAt, k.RotatedTo)
}

// Authenticate checks a key's text. The same error is returned whatever is
// wrong with it. A key of another Base is not found, because the lookup is in
// this Service's Base.
func (s *Service) Authenticate(ctx context.Context, token string) (*KeyInfo, error) {
	token = strings.TrimSpace(token)
	var rest string
	switch {
	case strings.HasPrefix(token, keyPrefix):
		rest = strings.TrimPrefix(token, keyPrefix)
	case strings.HasPrefix(token, clientPrefix):
		rest = strings.TrimPrefix(token, clientPrefix)
	default:
		return nil, ErrBadKey
	}
	id, _, ok := strings.Cut(rest, "_")
	if !ok || len(id) != 12 {
		return nil, ErrBadKey
	}
	k, err := s.d.Store.Key(s.sc(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrBadKey
		}
		return nil, err
	}
	if (k.Kind == KindClient) != strings.HasPrefix(token, clientPrefix) {
		return nil, ErrBadKey
	}
	want, got := []byte(k.SecretHash), []byte(hashKey(token))
	now := s.now()
	if subtle.ConstantTimeCompare(want, got) != 1 || k.RevokedAt != 0 || (k.ExpiresAt != 0 && k.ExpiresAt <= now) {
		return nil, ErrBadKey
	}
	if now-k.LastUsedAt > 60_000 {
		_ = s.d.Store.TouchKey(s.sc(), id, now)
	}
	info := infoOf(*k)
	return &info, nil
}

// ---- the OpenFeature side ----

// ToggleSource builds the toggle ruleset of a Repository's environment.
type ToggleSource interface {
	Build(ctx context.Context, project, env string) (*toggles.Ruleset, error)
}

// LiveKeyPrefix is put before the name of a live setting to make its flag key,
// so that a setting and a toggle never share a key.
const LiveKeyPrefix = "config."

// Ruleset is what an application reads: the toggles of its Repository in the
// environment, and its live settings as value flags (key "config.<name>"). The
// zone narrows which layer of a setting wins.
func (s *Service) Ruleset(ctx context.Context, project, service, env, zone string) (*toggles.Ruleset, error) {
	rs := &toggles.Ruleset{Schema: toggles.SchemaVersion, Environment: env, Toggles: map[string]toggles.Flag{}}
	if s.d.Toggles != nil {
		built, err := s.d.Toggles.Build(ctx, project, env)
		if err != nil {
			return nil, err
		}
		// Copied: the builder may hand out a snapshot others share.
		cp := *built
		cp.Toggles = make(map[string]toggles.Flag, len(built.Toggles)+8)
		for k, f := range built.Toggles {
			cp.Toggles[k] = f
		}
		rs = &cp
	}
	vs, err := s.Effective(ctx, Place{Project: project, Service: service, Environment: env, Zone: zone})
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		if v.Mode != "live" || !v.Set {
			continue
		}
		key := LiveKeyPrefix + v.Name
		rs.Toggles[key] = toggles.Flag{Key: key, Type: flagType(string(v.Type)), Kind: toggles.KindOperations, Salt: key,
			State: toggles.State{On: true, OffValue: v.Value, Fallthrough: toggles.Serve{Value: v.Value}}}
	}
	return rs, nil
}

func flagType(t string) toggles.ValueType {
	switch t {
	case "number":
		return toggles.Number
	case "bool":
		return toggles.Boolean
	case "json":
		return toggles.JSON
	}
	return toggles.String
}

// ClientRuleset is what a client key reads: the Repository's toggles in the
// environment, for the caller to limit to those marked client-visible, and no
// setting of the application.
func (s *Service) ClientRuleset(ctx context.Context, project, env string) (*toggles.Ruleset, error) {
	if s.d.Toggles == nil {
		return &toggles.Ruleset{Schema: toggles.SchemaVersion, Environment: env, Toggles: map[string]toggles.Flag{}}, nil
	}
	return s.d.Toggles.Build(ctx, project, env)
}
