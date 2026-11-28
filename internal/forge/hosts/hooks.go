package hosts

// Webhooks Launchway makes on the outside host itself. With a connection's own credential (its service account),
// Launchway makes the repository webhook when a Flight is attached, asks the host for a test delivery, treats the
// first signed delivery as the proof that the hook works, changes its secret on a schedule, and removes it when no
// Flight uses the repository any more. Each hook has its own secret, sealed in the database; the address Launchway
// gives the host names the hook (?hook=ID), which is not a secret, so a delivery is checked against that hook's
// secret alone. Where a hook cannot be made (no public address, no API for it on this host kind, the token may not
// administer hooks, no root key to seal the secret) the Flight stays on polling, and the status says why. Polling
// is the fallback and never stops being the source of truth: a webhook is a hint that makes it quick.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/ids"
	engstore "github.com/jk-magic-creations/launchway/internal/store"
)

// States of a hook.
const (
	HookActive  = "active"  // a signed delivery has arrived
	HookWaiting = "waiting" // made on the host, nothing has arrived yet
	HookPolling = "polling" // not made: Reason says why, and the Flight is polled
	HookOrphan  = "orphan"  // the Flight is gone and the host still has the hook
	HookNone    = "none"    // never tried
)

// DefaultRekeyEvery is how often a hook's secret is changed.
const DefaultRekeyEvery = 90 * 24 * time.Hour

// retryPolling is how long a repository that could not get a hook is left before it is tried again.
const retryPolling = 6 * time.Hour

// HookStatus is what a repository's webhook is doing, for the API, the command line, the tools and the pages.
type HookStatus struct {
	// State is one of the States above.
	State string `json:"state"`
	// Mode says how Launchway hears of changes now: "webhook" or "polling".
	Mode   string `json:"mode"`
	Reason string `json:"reason,omitempty"`
	// Connection and Repository name where it is.
	Connection string   `json:"connection,omitempty"`
	Repository string   `json:"repository,omitempty"`
	Events     []string `json:"events,omitempty"`
	// Times are Unix ms; 0 means not yet.
	CreatedAt  int64 `json:"created_at,omitempty"`
	VerifiedAt int64 `json:"verified_at,omitempty"`
	RekeyedAt  int64 `json:"rekeyed_at,omitempty"`
	CheckedAt  int64 `json:"checked_at,omitempty"`
}

func statusOf(connection string, h engstore.HookRow) HookStatus {
	st := HookStatus{State: h.State, Mode: "polling", Reason: h.Reason, Connection: connection, Repository: h.Repository,
		CreatedAt: h.CreatedAt, VerifiedAt: h.VerifiedAt, RekeyedAt: h.RekeyedAt, CheckedAt: h.CheckedAt}
	if h.Events != "" {
		st.Events = strings.Split(h.Events, ",")
	}
	switch h.State {
	case HookActive:
		st.Mode = "webhook"
	case HookWaiting:
		st.Reason = "the webhook is made on the host and no delivery has arrived yet; Launchway polls until one does"
	}
	return st
}

// SetHookSealer gives the service what seals the hooks' secrets. Without one (or without a root key) no hook is made.
func (s *Service) SetHookSealer(h engstore.HookSealer) { s.hookSeal = h }

// HookSupport says whether a provider's host has an API for repository webhooks, and if not, why.
func HookSupport(p forge.Provider) (bool, string) {
	if _, ok := p.(forge.HookAdmin); ok {
		return true, ""
	}
	switch p.Kind() {
	case forge.KindCodeCommit:
		return false, "AWS CodeCommit sends changes through its own notification service (EventBridge or SNS), not a repository webhook; Launchway polls"
	case forge.KindPlain:
		return false, "a plain Git address has no API to make a webhook on; Launchway polls"
	}
	return false, "this host kind has no webhook administration in Launchway; Launchway polls"
}

type sealEnabler interface{ Enabled() bool }

func (s *Service) sealingOn() bool {
	if s.hookSeal == nil {
		return false
	}
	if e, ok := s.hookSeal.(sealEnabler); ok {
		return e.Enabled()
	}
	return true
}

func newHookSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Service) hookAddress(connection, hookID string) string {
	base := strings.TrimSuffix(s.PublicURL, "/")
	return base + "/api/v1/outside-hosts/" + url.PathEscape(connection) + "/webhook?hook=" + url.QueryEscape(hookID)
}

func joinEvents(evs []forge.HookEvent) string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = string(e)
	}
	return strings.Join(out, ",")
}

// polling records that a repository is followed by polling, and why.
func (s *Service) polling(ctx context.Context, c forge.Connection, repo string, old *engstore.HookRow, reason string) (HookStatus, error) {
	h := engstore.HookRow{ID: ids.New("hok"), ConnectionID: c.ID, Repository: repo, State: HookPolling, Reason: reason, CreatedAt: msOf(s.now()), CheckedAt: msOf(s.now())}
	if old != nil {
		// What is known of the hook on the host is kept: a failed look must not forget a hook that exists there, or it
		// could never be removed.
		h = *old
		h.State, h.Reason, h.Fails, h.CheckedAt = HookPolling, reason, old.Fails+1, msOf(s.now())
	}
	if err := s.st.Rows().PutHook(ctx, s.st.Scope(ctx), s.hookSeal, h, nil); err != nil {
		return HookStatus{}, err
	}
	return statusOf(c.Name, h), nil
}

func msOf(t time.Time) int64 { return t.UnixMilli() }

// EnsureHook makes the webhook of a repository of a connection (once: calling it again re-checks and repairs it) and
// returns its status. A refusal by the host is a status, not an error: the repository stays on polling with the
// host's own words as the reason. An error is returned only when Launchway's own database fails.
func (s *Service) EnsureHook(ctx context.Context, connection, repoPath string) (HookStatus, error) {
	p, c, err := s.Provider(ctx, connection)
	if err != nil {
		return HookStatus{}, err
	}
	old, have, err := s.st.Rows().HookOf(s.st.Scope(ctx), c.ID, repoPath)
	if err != nil {
		return HookStatus{}, err
	}
	var oldp *engstore.HookRow
	if have {
		oldp = &old
	}
	why := ""
	adm, can := p.(forge.HookAdmin)
	switch {
	case !can:
		_, why = HookSupport(p)
	case strings.TrimSpace(s.PublicURL) == "":
		why = "Launchway does not know the address the host should call (forge.public_url is not set), so it cannot make a webhook; it polls"
	case !s.sealingOn():
		why = "this server has no encryption root key, so it cannot keep a webhook secret; it polls"
	}
	if why != "" {
		return s.polling(ctx, c, repoPath, oldp, why)
	}
	repo, err := p.Repositories().Get(ctx, repoPath)
	if err != nil {
		return s.polling(ctx, c, repoPath, oldp, "the host would not show the repository to the connection's token: "+err.Error())
	}
	secret, err := newHookSecret()
	if err != nil {
		return HookStatus{}, err
	}
	id := ids.New("hok")
	if have {
		id = old.ID
	}
	ref, err := adm.CreateHook(ctx, repo, forge.HookSpec{URL: s.hookAddress(c.Name, id), Secret: secret, Events: forge.HookEvents})
	if err != nil {
		return s.polling(ctx, c, repoPath, oldp, "the host would not make the webhook: "+err.Error()+". Give the token permission to administer webhooks on the repository; Launchway polls until then")
	}
	now := msOf(s.now())
	h := engstore.HookRow{ID: id, ConnectionID: c.ID, Repository: repoPath, State: HookWaiting, HostHookID: ref.ID, HostExtra: ref.Extra,
		Events: joinEvents(forge.HookEvents), CreatedAt: now, RekeyedAt: now, CheckedAt: now}
	if have {
		h.CreatedAt = old.CreatedAt
	}
	if err := s.st.Rows().PutHook(ctx, s.st.Scope(ctx), s.hookSeal, h, &engstore.HookSecrets{Current: secret}); err != nil {
		_ = adm.DeleteHook(ctx, repo, ref) // the secret is not kept, so the hook could never be proved
		return HookStatus{}, err
	}
	// The ping is how the hook is proved at once; a host with none is proved by its first delivery.
	if err := adm.PingHook(ctx, repo, ref); err != nil && !errors.Is(err, forge.ErrNoPing) {
		h.Reason = "the test delivery could not be asked for: " + err.Error()
		return statusOf(c.Name, h), nil
	}
	if cur, ok, err := s.st.Rows().HookOf(s.st.Scope(ctx), c.ID, repoPath); err == nil && ok {
		h = cur
	}
	return statusOf(c.Name, h), nil
}

// RemoveHook removes the webhook of a repository from the host and forgets it. When the host cannot be reached or
// refuses, the row stays as an orphan with the reason, and Reconcile tries again.
func (s *Service) RemoveHook(ctx context.Context, connID, repoPath string) error {
	h, ok, err := s.st.Rows().HookOf(s.st.Scope(ctx), connID, repoPath)
	if err != nil || !ok {
		return err
	}
	if h.HostHookID != "" {
		if err := s.deleteOnHost(ctx, connID, h); err != nil {
			h.State, h.Reason, h.Fails, h.CheckedAt = HookOrphan, "the webhook could not be removed from the host: "+err.Error(), h.Fails+1, msOf(s.now())
			return s.st.Rows().PutHook(ctx, s.st.Scope(ctx), s.hookSeal, h, nil)
		}
	}
	return s.st.Rows().DeleteHook(s.st.Scope(ctx), h.ID)
}

func (s *Service) deleteOnHost(ctx context.Context, connID string, h engstore.HookRow) error {
	c, err := s.st.Connection(ctx, connID)
	if err != nil {
		if errors.Is(err, forge.ErrNotFound) {
			return nil // the connection is gone, and with it the means to remove anything
		}
		return err
	}
	p, err := s.newProvider(c)
	if err != nil {
		return err
	}
	adm, ok := p.(forge.HookAdmin)
	if !ok {
		return nil
	}
	repo, err := p.Repositories().Get(ctx, h.Repository)
	if err != nil {
		if errors.Is(err, forge.ErrNotFound) || isGone(err) {
			return nil // the repository is gone from the host, and its hooks with it
		}
		return err
	}
	return adm.DeleteHook(ctx, repo, forge.HookRef{ID: h.HostHookID, Extra: h.HostExtra})
}

// isGone says the host answered that the repository does not exist (the providers word it "the host answered 404").
func isGone(err error) bool {
	return err != nil && strings.Contains(err.Error(), "the host answered 404")
}

// removeBackoff is how long an orphan waits before removal is tried again: the retry time, doubled for each failure,
// at most a week.
func removeBackoff(fails int) time.Duration {
	d := retryPolling
	for i := 0; i < fails && d < 7*24*time.Hour; i++ {
		d *= 2
	}
	return min(d, 7*24*time.Hour)
}

// previousSecretFor is how long the secret before a re-key is still accepted: the host is changed first and this
// database second, so a delivery in flight is signed with either.
const previousSecretFor = 10 * time.Minute

// RekeyHook changes the secret of a hook, on the host first and then here. The old secret is accepted for a few
// minutes more, so a delivery in flight is not refused; polling covers anything else.
func (s *Service) RekeyHook(ctx context.Context, connection, repoPath string) (HookStatus, error) {
	p, c, err := s.Provider(ctx, connection)
	if err != nil {
		return HookStatus{}, err
	}
	h, ok, err := s.st.Rows().HookOf(s.st.Scope(ctx), c.ID, repoPath)
	if err != nil {
		return HookStatus{}, err
	}
	adm, can := p.(forge.HookAdmin)
	if !ok || h.HostHookID == "" || !can || !s.sealingOn() {
		return s.EnsureHook(ctx, connection, repoPath)
	}
	old, err := s.st.Rows().HookSecretsOf(ctx, s.st.Scope(ctx), s.hookSeal, h.ID)
	if err != nil {
		return HookStatus{}, err
	}
	repo, err := p.Repositories().Get(ctx, repoPath)
	if err != nil {
		return HookStatus{}, err
	}
	secret, err := newHookSecret()
	if err != nil {
		return HookStatus{}, err
	}
	// The new secret is kept first, with the old one beside it, so that a crash between the host and the database
	// leaves deliveries accepted with whichever the host now uses.
	now := msOf(s.now())
	sec := &engstore.HookSecrets{Current: secret, Previous: old.Current, PreviousUntil: now + previousSecretFor.Milliseconds()}
	if err := s.st.Rows().PutHook(ctx, s.st.Scope(ctx), s.hookSeal, h, sec); err != nil {
		return HookStatus{}, err
	}
	ref, err := adm.UpdateHook(ctx, repo, forge.HookRef{ID: h.HostHookID, Extra: h.HostExtra}, forge.HookSpec{URL: s.hookAddress(c.Name, h.ID), Secret: secret, Events: forge.HookEvents})
	if err != nil {
		// The host kept the old secret: put it back as the current one.
		_ = s.st.Rows().PutHook(ctx, s.st.Scope(ctx), s.hookSeal, h, &engstore.HookSecrets{Current: old.Current})
		h.Fails, h.CheckedAt, h.Reason = h.Fails+1, now, "the secret could not be changed on the host: "+err.Error()
		_ = s.st.Rows().PutHook(ctx, s.st.Scope(ctx), s.hookSeal, h, nil)
		return statusOf(c.Name, h), nil
	}
	h.HostHookID, h.HostExtra = ref.ID, ref.Extra
	h.RekeyedAt, h.CheckedAt, h.Reason, h.Fails = now, now, "", 0
	if err := s.st.Rows().PutHook(ctx, s.st.Scope(ctx), s.hookSeal, h, nil); err != nil {
		return HookStatus{}, err
	}
	return statusOf(c.Name, h), nil
}

// HookOfFlight is the status of the webhook of a Flight's repository.
func (s *Service) HookOfFlight(ctx context.Context, project string) (HookStatus, error) {
	f, err := s.Flight(ctx, project)
	if err != nil {
		return HookStatus{}, err
	}
	h, ok, err := s.st.Rows().HookOf(s.st.Scope(ctx), f.connID, f.Repository)
	if err != nil {
		return HookStatus{}, err
	}
	if !ok {
		return HookStatus{State: HookNone, Mode: "polling", Connection: f.Connection, Repository: f.Repository, Reason: "no webhook has been made for this repository yet; Launchway polls"}, nil
	}
	return statusOf(f.Connection, h), nil
}

// Hooks lists the webhooks of a connection, one for each repository.
func (s *Service) Hooks(ctx context.Context, connection string) ([]HookStatus, error) {
	c, err := s.conn(ctx, connection)
	if err != nil {
		return nil, err
	}
	rows, err := s.st.Rows().HooksOfConnection(s.st.Scope(ctx), c.ID)
	if err != nil {
		return nil, err
	}
	out := []HookStatus{}
	for _, h := range rows {
		out = append(out, statusOf(c.Name, h))
	}
	return out, nil
}

// SetupFlightHook (re)makes the webhook of a Flight's repository now.
func (s *Service) SetupFlightHook(ctx context.Context, project string, rekey bool) (HookStatus, error) {
	f, err := s.Flight(ctx, project)
	if err != nil {
		return HookStatus{}, err
	}
	if rekey {
		return s.RekeyHook(ctx, f.Connection, f.Repository)
	}
	return s.EnsureHook(ctx, f.Connection, f.Repository)
}

// hostCallBudget is how many hooks are made, re-keyed or removed on one connection in one scheduled look: a host
// that has thousands of repositories is not hit with thousands of calls at once, and the rest wait for the next look.
const hostCallBudget = 25

// jitter returns a short random wait before a call to a host, so that servers that look at the same time do not call
// together.
func (s *Service) jitter(ctx context.Context) {
	if s.Jitter <= 0 {
		return
	}
	var b [1]byte
	_, _ = rand.Read(b[:])
	select {
	case <-ctx.Done():
	case <-time.After(time.Duration(int64(b[0])) * s.Jitter / 255):
	}
}

// ReconcileHooks is the scheduled look after every hook: it makes the hook of a Flight's repository that has none (a
// connection made before this existed, or a repository that could not get one and may now), changes the secret of
// those older than rekeyEvery, and removes the hooks of repositories no Flight uses. One failure does not stop the
// look: the others are done and the first error is returned with how many were changed. Each connection gets a budget
// of host calls for one look.
func (s *Service) ReconcileHooks(ctx context.Context, rekeyEvery time.Duration) (int, error) {
	if rekeyEvery <= 0 {
		rekeyEvery = DefaultRekeyEvery
	}
	conns, err := s.st.Connections(ctx)
	if err != nil {
		return 0, err
	}
	changed := 0
	var first error
	note := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	want := map[string]bool{} // connID|repo of every attached Flight
	budget := map[string]int{}
	spend := func(connID string) bool {
		if budget[connID] >= hostCallBudget {
			return false
		}
		budget[connID]++
		s.jitter(ctx)
		return true
	}
	for _, c := range conns {
		if !c.Enabled || !isOurs(c) {
			continue
		}
		rows, err := s.fl.OutsideFlightsOfConnection(c.ID)
		if err != nil {
			note(err)
			continue
		}
		repos := map[string]bool{}
		for _, r := range rows {
			repos[r.Repository] = true
		}
		names := make([]string, 0, len(repos))
		for r := range repos {
			names = append(names, r)
		}
		sort.Strings(names)
		for _, r := range names {
			want[c.ID+"|"+r] = true
			h, ok, err := s.st.Rows().HookOf(s.st.Scope(ctx), c.ID, r)
			if err != nil {
				note(err)
				continue
			}
			age := s.now().Sub(time.UnixMilli(h.CheckedAt))
			live := h.State == HookActive || h.State == HookWaiting
			switch {
			case !ok, h.State == HookPolling && age >= retryPolling, h.State == HookOrphan:
				if !spend(c.ID) {
					continue
				}
				if _, err := s.EnsureHook(ctx, c.Name, r); err != nil {
					note(err)
					continue
				}
				changed++
			case live && h.HostHookID != "" && s.now().Sub(time.UnixMilli(h.RekeyedAt)) >= rekeyEvery:
				if !spend(c.ID) {
					continue
				}
				if _, err := s.RekeyHook(ctx, c.Name, r); err != nil {
					note(err)
					continue
				}
				changed++
			}
		}
	}
	all, err := s.st.Rows().AllHooks(s.st.Scope(ctx))
	if err != nil {
		note(err)
		return changed, first
	}
	for _, h := range all {
		if want[h.ConnectionID+"|"+h.Repository] {
			continue
		}
		// An orphan whose removal failed waits longer after each failure.
		if h.State == HookOrphan && s.now().Sub(time.UnixMilli(h.CheckedAt)) < removeBackoff(h.Fails) {
			continue
		}
		if !spend(h.ConnectionID) {
			continue
		}
		if err := s.RemoveHook(ctx, h.ConnectionID, h.Repository); err != nil {
			note(err)
			continue
		}
		changed++
	}
	return changed, first
}

// hookSecrets opens the secrets a delivery to a hook may be signed with: the current one, and the one before it for a
// few minutes after a re-key. It checks the hook belongs to the connection.
func (s *Service) hookSecrets(ctx context.Context, connID, hookID string) (engstore.HookRow, []string, error) {
	h, ok, err := s.st.Rows().HookByID(s.st.Scope(ctx), hookID)
	if err != nil {
		return h, nil, err
	}
	if !ok || h.ConnectionID != connID || !h.HasSecret || s.hookSeal == nil {
		return h, nil, fmt.Errorf("%w: no such webhook", forge.ErrNotFound)
	}
	sec, err := s.st.Rows().HookSecretsOf(ctx, s.st.Scope(ctx), s.hookSeal, hookID)
	if err != nil {
		return h, nil, err
	}
	out := []string{sec.Current}
	if sec.Previous != "" && msOf(s.now()) < sec.PreviousUntil {
		out = append(out, sec.Previous)
	}
	return h, out, nil
}
