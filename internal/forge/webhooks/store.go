package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/ids"
	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// DB is the database the hooks live in. It must host the Git hosting rows and say which Organization a context is for
// (the engine's Database does).
type DB interface {
	ForgeRows() *istore.Forge
	ScopeOf(ctx context.Context) istore.Scope
}

// ErrNotFound is a hook or delivery that does not exist.
var ErrNotFound = errors.New("no such webhook")

// Sealer keeps secrets sealed at rest, each bound to the row it belongs to and to the Organization that owns it
// (internal/sealing's Webhooks box does, for repo_webhooks.secret_sealed and .url). org is store.BindingOrg of the
// Organization: "" for the default one, so what was sealed before Organizations existed still opens. Sealing refuses,
// saying how to create a root key, when the server has none.
type Sealer interface {
	SealIn(ctx context.Context, org, row string, plain []byte) (string, error)
	OpenIn(ctx context.Context, org, row, stored string) ([]byte, error)
	// SealURLIn and OpenURLIn do the same for the hook's address, a separate column with its own binding.
	SealURLIn(ctx context.Context, org, row string, plain []byte) (string, error)
	OpenURLIn(ctx context.Context, org, row, stored string) ([]byte, error)
	// Enabled says whether new values can be sealed (the server has a root
	// key). The address of a hook is sealed when it is, and kept as it was
	// given when it is not: a hook needs an address, so having no root key
	// must not stop one being added, and the first start with a key seals it.
	Enabled() bool
}

type store struct {
	rows  *istore.Forge
	scope func(ctx context.Context) istore.Scope
	seal  Sealer
	now   func() time.Time
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}
func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v).UTC()
}

func (s *store) sc(ctx context.Context) istore.Scope { return s.scope(ctx) }

func hookOf(r istore.RepoHookRow) (Hook, string) {
	h := Hook{ID: r.ID, RepoID: r.RepoID, Owner: r.Owner, Name: r.Name, URL: r.URL, Failures: r.Failures, DisabledReason: r.DisabledReason, CreatedBy: r.CreatedBy}
	_ = json.Unmarshal([]byte(r.Events), &h.Events)
	if h.Events == nil {
		h.Events = []string{}
	}
	h.Active, h.HasSecret = r.Active, r.SecretSealed != ""
	h.DisabledAt, h.CreatedAt = fromMS(r.DisabledAt), fromMS(r.CreatedAt)
	h.Scope = ScopeOwner
	if h.RepoID != "" {
		h.Scope = ScopeRepository
	}
	return h, r.SecretSealed
}

// openURL turns the stored address of a scanned hook back into the address.
func (s *store) openURL(ctx context.Context, h *Hook) error {
	b, err := s.seal.OpenURLIn(ctx, istore.BindingOrg(s.sc(ctx)), h.ID, h.URL)
	if err != nil {
		return fmt.Errorf("the address of webhook %s could not be opened with this server's key: %w", h.ID, err)
	}
	h.URL = string(b)
	return nil
}

// openSecret opens a hook's stored secret.
func (s *store) openSecret(ctx context.Context, id, sealed string) ([]byte, error) {
	return s.seal.OpenIn(ctx, istore.BindingOrg(s.sc(ctx)), id, sealed)
}

func (s *store) insertHook(ctx context.Context, h Hook, secret string) (Hook, error) {
	h.ID = ids.New("hok")
	h.CreatedAt = s.now().UTC()
	ev, _ := json.Marshal(h.Events)
	row, err := s.rows.AddHook(ctx, s.sc(ctx), s.seal, istore.RepoHookRow{ID: h.ID, RepoID: h.RepoID, Owner: h.Owner, Name: h.Name, URL: h.URL, Events: string(ev),
		Active: h.Active, CreatedAt: ms(h.CreatedAt), CreatedBy: h.CreatedBy}, secret)
	h.HasSecret = row.SecretSealed != ""
	return h, err
}

func notFound(err error) error {
	if errors.Is(err, istore.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

func (s *store) hook(ctx context.Context, id string) (Hook, string, error) {
	r, err := s.rows.Hook(s.sc(ctx), id)
	if err != nil {
		return Hook{}, "", notFound(err)
	}
	h, sealed := hookOf(r)
	return h, sealed, s.openURL(ctx, &h)
}

func (s *store) hooksOf(ctx context.Context, rows []istore.RepoHookRow, err error) ([]Hook, error) {
	if err != nil {
		return nil, err
	}
	out := []Hook{}
	for _, r := range rows {
		h, _ := hookOf(r)
		if err := s.openURL(ctx, &h); err != nil {
			h.URL = "" // one hook whose address cannot be opened must not hide the others; it says so when used
		}
		out = append(out, h)
	}
	return out, nil
}

func (s *store) forRepository(ctx context.Context, repoID string) ([]Hook, error) {
	r, err := s.rows.HooksOfRepository(s.sc(ctx), repoID)
	return s.hooksOf(ctx, r, err)
}

func (s *store) forOwner(ctx context.Context, owner string) ([]Hook, error) {
	r, err := s.rows.HooksOfOwner(s.sc(ctx), owner)
	return s.hooksOf(ctx, r, err)
}

func (s *store) activeFor(ctx context.Context, repoID, owner string) ([]Hook, error) {
	r, err := s.rows.ActiveHooksFor(s.sc(ctx), repoID, owner)
	return s.hooksOf(ctx, r, err)
}

func (s *store) saveHook(ctx context.Context, h Hook, newSecret *string) error {
	ev, _ := json.Marshal(h.Events)
	return notFound(s.rows.SaveHook(ctx, s.sc(ctx), s.seal, istore.RepoHookRow{ID: h.ID, Name: h.Name, URL: h.URL, Events: string(ev), Active: h.Active, Failures: h.Failures,
		DisabledReason: h.DisabledReason, DisabledAt: ms(h.DisabledAt)}, newSecret))
}

func (s *store) deleteHook(ctx context.Context, id string) error {
	return notFound(s.rows.DeleteRepoHook(s.sc(ctx), id))
}

func deliveryOf(r istore.DeliveryRow) Delivery {
	return Delivery{ID: r.ID, HookID: r.HookID, Event: r.Event, Payload: json.RawMessage(r.Payload), CreatedAt: fromMS(r.CreatedAt), Test: r.Test, State: r.State,
		Attempts: r.Attempts, NextAttempt: fromMS(r.NextAttempt), Status: r.Status, DurationMS: r.DurationMS, Error: r.Error, Response: r.Response, RedeliveryOf: r.RedeliveryOf}
}

func (s *store) insertDelivery(ctx context.Context, d Delivery) (Delivery, error) {
	if d.ID == "" {
		d.ID = ids.New("dlv")
	}
	d.CreatedAt = s.now().UTC()
	d.State = Pending
	if d.NextAttempt.IsZero() {
		d.NextAttempt = d.CreatedAt
	}
	err := s.rows.AddDelivery(s.sc(ctx), istore.DeliveryRow{ID: d.ID, HookID: d.HookID, Event: d.Event, Payload: string(d.Payload), CreatedAt: ms(d.CreatedAt),
		Test: d.Test, State: d.State, NextAttempt: ms(d.NextAttempt), RedeliveryOf: d.RedeliveryOf})
	return d, err
}

func (s *store) delivery(ctx context.Context, id string) (Delivery, error) {
	r, err := s.rows.Delivery(s.sc(ctx), id)
	if err != nil {
		return Delivery{}, notFound(err)
	}
	return deliveryOf(r), nil
}

func (s *store) deliveries(ctx context.Context, hookID string, limit int) ([]Delivery, error) {
	rows, err := s.rows.DeliveriesOf(s.sc(ctx), hookID, limit)
	if err != nil {
		return nil, err
	}
	out := []Delivery{}
	for _, r := range rows {
		out = append(out, deliveryOf(r))
	}
	return out, nil
}

// due returns the IDs of deliveries waiting for an attempt, in the Organization the context is for.
func (s *store) due(ctx context.Context, now time.Time, limit int) ([]string, error) {
	return s.rows.DueDeliveries(s.sc(ctx), Pending, ms(now), limit)
}

// claim takes a delivery for a minute; only one server wins.
func (s *store) claim(ctx context.Context, id string, now time.Time) (bool, error) {
	return s.rows.ClaimDelivery(s.sc(ctx), id, Pending, ms(now.Add(time.Minute)), ms(now))
}

func (s *store) recordAttempt(ctx context.Context, d Delivery) error {
	return s.rows.RecordDeliveryAttempt(s.sc(ctx), istore.DeliveryRow{ID: d.ID, State: d.State, Attempts: d.Attempts, NextAttempt: ms(d.NextAttempt),
		Status: d.Status, DurationMS: d.DurationMS, Error: d.Error, Response: d.Response})
}

// prune keeps the newest keep deliveries of a hook.
func (s *store) prune(ctx context.Context, hookID string, keep int) {
	_ = s.rows.PruneRepoDeliveries(s.sc(ctx), hookID, Pending, keep)
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func (s *store) hookFailures(ctx context.Context, id string, delta int, reset bool) (int, error) {
	return s.rows.HookFailures(s.sc(ctx), id, delta, reset)
}
