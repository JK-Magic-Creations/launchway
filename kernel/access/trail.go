package access

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// The kinds of the entries the identity part writes in the installation's trail. Every entry names its actor (the operator, or
// the system for the host's commands and for callers not yet known) and holds operational facts only (ids, purposes, counts,
// algorithms), never a code, a secret, a challenge, a key, a user handle or a credential id.
const (
	KindCodeIssued      = "access.host_code.issued"
	KindCodeAccepted    = "access.host_code.accepted"
	KindCodeRefused     = "access.host_code.refused"
	KindCodeUsed        = "access.host_code.used"
	KindOperatorCreated = "access.operator.created"
	KindPasskeyAdded    = "access.passkey.added"
	KindPasskeyRemoved  = "access.passkey.removed"
	KindSignedIn        = "access.sign_in.succeeded"
	KindSignInRefused   = "access.sign_in.refused"
	KindRefusalsCounted = "access.sign_in.refusals_counted"
	KindSessionStarted  = "access.session.started"
	KindSessionEnded    = "access.session.ended"
	KindSessionRevoked  = "access.session.revoked"
	KindSteppedUp       = "access.session.stepped_up"
	KindKeyMade         = "access.directory_key.made"
	KindKeysRewrapped   = "access.directory_key.rewrapped"
	KindRewrapStarted   = "access.directory_key.rewrap_started"
	KindOwnersShown     = "access.owners.listed"
	KindPeopleRemoved   = "access.people.removed"
	KindHostTokenIssued = "access.host_token.issued"
	KindHostOwnerAsked  = "access.host_owner.asked"
)

// Kinds are every kind the identity part writes.
func Kinds() []string {
	return append([]string{
		KindCodeIssued, KindCodeAccepted, KindCodeRefused, KindCodeUsed, KindOperatorCreated, KindPasskeyAdded, KindPasskeyRemoved,
		KindSignedIn, KindSignInRefused, KindRefusalsCounted, KindSessionStarted, KindSessionEnded, KindSessionRevoked, KindSteppedUp,
		KindKeyMade, KindKeysRewrapped, KindRewrapStarted, KindOwnersShown, KindPeopleRemoved, KindHostTokenIssued, KindHostOwnerAsked,
	}, roleKinds()...)
}

// The bound on the refusals recorded one by one: in each window, the first refusalsEach are each an entry; the rest are counted,
// and the count is one entry when the window ends. Anyone can make a ceremony fail, so one by one they would let anyone fill
// the trail; counted, a flood costs one entry a minute for each server.
const (
	refusalWindow = time.Minute
	refusalsEach  = 20
)

// refusals records the refusals of ceremonies within the bound.
type refusals struct {
	mu      sync.Mutex
	start   time.Time
	each    int
	counted int64
}

// refuse records the refusal of a step of a ceremony: an entry of its own while the window allows, else a count.
func (s *Service) refuse(ctx context.Context, step string) {
	now := s.clock.Now()
	r := &s.refused
	r.mu.Lock()
	if now.Sub(r.start) >= refusalWindow || now.Before(r.start) {
		s.flushLocked(ctx, now)
	}
	own := r.each < refusalsEach
	if own {
		r.each++
	} else {
		r.counted++
	}
	r.mu.Unlock()
	if !own {
		return
	}
	facts := map[string]any{"step": step}
	if network := refusedFrom(api.RequestAddress(ctx)); network != "" {
		facts["network"] = network
	}
	s.record(ctx, directory.Entry{Kind: KindSignInRefused, Facts: facts})
}

// FlushRefusals writes the count of the window of refused ceremonies when it has ended. Run calls it once a minute.
func (s *Service) FlushRefusals(ctx context.Context) { s.flushRefusals(ctx) }

// flushRefusals writes the count of the window when it has ended.
func (s *Service) flushRefusals(ctx context.Context) {
	now := s.clock.Now()
	s.refused.mu.Lock()
	defer s.refused.mu.Unlock()
	if now.Sub(s.refused.start) >= refusalWindow || now.Before(s.refused.start) {
		s.flushLocked(ctx, now)
	}
}

// flushLocked writes the count of the window that ends (if any refusal was counted) and starts a new one.
func (s *Service) flushLocked(ctx context.Context, now time.Time) {
	r := &s.refused
	if r.counted > 0 {
		s.record(ctx, directory.Entry{Kind: KindRefusalsCounted, Facts: map[string]any{"count": r.counted, "window_seconds": int64(refusalWindow / time.Second)}})
	}
	r.start, r.each, r.counted = now, 0, 0
}

// record writes one entry on its own. A failure is logged: the refusal it records has already been answered.
func (s *Service) record(ctx context.Context, e directory.Entry) {
	err := s.door.Write(ctx, func(context.Context, tenancy.Tx) ([]directory.Entry, error) { return []directory.Entry{e}, nil })
	if err != nil {
		s.log.ErrorContext(ctx, "access: an entry of the trail could not be written", "kind", e.Kind, "error", err)
	}
}

// refusedFrom is the network a refused request came from, as the trail keeps it: the /24 of an IPv4 address and the /48 of an
// IPv6 one, enough to see where attempts come from without keeping a person's address for good. The server's log has the address.
func refusedFrom(address string) string {
	addr, err := netip.ParseAddr(address)
	if err != nil {
		network, perr := netip.ParsePrefix(address)
		if perr != nil {
			return ""
		}
		addr = network.Addr()
	}
	bits := 48
	if addr.Is4() {
		bits = 24
	}
	network, err := addr.Prefix(bits)
	if err != nil {
		return ""
	}
	return network.String()
}
