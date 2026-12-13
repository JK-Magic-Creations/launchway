package access

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ErrBusy means the server could not check the session now (the feed is not fresh and every place to read the database is taken).
// The API answers it 503 with Retry-After: 1.
var ErrBusy = errors.New("access: the session could not be checked now")

// Authenticate is the API's Authenticator: a request is an operator's only through a valid session cookie. A request whose
// method can change something must also come from the installation's own pages: its Origin is the installation's origin and it
// carries the CSRF header (with the SameSite=Strict cookie, the three defences against a request forged by another site). Any
// refusal is api.ErrUnauthenticated, the same whatever the reason.
func (s *Service) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	id, secret, ok := s.credential(ctx, r, api.CredentialOperator, SessionCookie)
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	e, err := s.session(ctx, id)
	switch {
	case errors.Is(err, errSessionGone):
		// The same comparison as for a session that exists, against a verifier no session has.
		sameVerifier(verifier(purposeSession, secret), s.dummyVerifier)
		return api.Principal{}, api.ErrUnauthenticated
	case err != nil:
		return api.Principal{}, err
	}
	if !sameVerifier(verifier(purposeSession, secret), e.verifier) {
		return api.Principal{}, api.ErrUnauthenticated
	}
	now := s.clock.Now()
	if !now.Before(e.expiresAt) {
		return api.Principal{}, api.ErrUnauthenticated
	}
	if now.Sub(e.lastSeen) >= SessionIdle {
		// The memory may be behind another server: the database's last request decides.
		s.cache.dropSessionQuiet(id)
		if e, err = s.session(ctx, id); err != nil || now.Sub(e.lastSeen) >= SessionIdle {
			if err != nil && !errors.Is(err, errSessionGone) {
				return api.Principal{}, err
			}
			return api.Principal{}, api.ErrUnauthenticated
		}
	}
	if s.cache.seen(id, now) {
		s.storeSeen(ctx, id, now)
	}
	return api.Principal{ID: e.operator, Kind: entry.ActorOperator, Via: entry.ViaSession, TokenRef: id, AuthTime: e.authAt}, nil
}

// credential reads the session token of a route that accepts the kind of credential given, from its one cookie: a route that
// accepts another kind reads nothing, and a request that changes something must come from the installation's pages.
func (s *Service) credential(ctx context.Context, r *http.Request, kind, name string) (uuid.UUID, []byte, bool) {
	if api.Credential(ctx) != kind {
		return uuid.Nil, nil, false
	}
	cookie, ok := oneCookie(r, name)
	if !ok || !safeMethod(r.Method) && !s.sameOrigin(r) {
		return uuid.Nil, nil, false
	}
	return parseToken(cookie)
}

// session finds a session: in memory while it is trusted and young, else in the database through the capped reads.
func (s *Service) session(ctx context.Context, id uuid.UUID) (cached, error) {
	if e, ok := s.cache.get(id); ok {
		return e, nil
	}
	release, ok := s.fallback.take(ctx)
	if !ok {
		return cached{}, ErrBusy
	}
	defer release()
	epoch := s.cache.begin()
	readAt := s.clock.Now()
	var e cached
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := accessdb.New(tx)
		horizon, err := q.FeedHorizon(ctx)
		if err != nil {
			return err
		}
		row, err := q.GetSession(ctx, id)
		if tenancy.IsNoRows(err) || err == nil && (row.EndedAt != nil || row.OperatorState != "active") {
			// The same work with the directory's key as for a session that exists, and the same answer when the key service
			// cannot be reached: neither the time taken nor the answer tells whether an id is a session's.
			if _, serr := s.seal(ctx, tx, s.cols.session, id, s.dummyVerifier); serr != nil {
				return serr
			}
			return errSessionGone
		}
		if err != nil {
			return err
		}
		plain, err := s.open(ctx, tx, s.cols.session, row.ID, row.VerifierSealed)
		if err != nil {
			return err
		}
		e = cached{operator: row.OperatorID, verifier: plain, authAt: row.AuthenticatedAt, expiresAt: row.ExpiresAt, lastSeen: row.LastSeenAt, lastStored: row.LastSeenAt, readAt: readAt, readXmin: horizon.Xmin}
		return nil
	})
	if err != nil {
		return cached{}, err
	}
	s.cache.put(id, e, epoch)
	return e, nil
}

// storeSeen tells the database the session was used, so the idle time is judged the same on every server. A failure is logged:
// the request was allowed, and the next one tries again.
func (s *Service) storeSeen(ctx context.Context, id uuid.UUID, now time.Time) {
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		return accessdb.New(tx).SeeSession(ctx, accessdb.SeeSessionParams{ID: id, Now: now})
	})
	if err != nil {
		s.log.WarnContext(ctx, "access: the time a session was used could not be stored", "error", err)
	}
}

// sameOrigin says a request that changes something came from the installation's pages.
func (s *Service) sameOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) != 1 || origins[0] != s.rp.Origin {
		return false
	}
	if site := r.Header.Values("Sec-Fetch-Site"); len(site) > 1 || len(site) == 1 && site[0] != "same-origin" {
		return false
	}
	marks := r.Header.Values(CSRFHeader)
	return len(marks) == 1 && marks[0] == "1"
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// oneCookie returns the value of the cookie when the request carries it exactly once, not empty.
func oneCookie(r *http.Request, name string) (string, bool) {
	var found []string
	for _, c := range r.CookiesNamed(name) {
		found = append(found, c.Value)
	}
	if len(found) != 1 || found[0] == "" {
		return "", false
	}
	return found[0], true
}

// Authorize is the API's Authorizer for an installation whose only callers are operators: an operator signed in with a session
// may call the routes that are not inside an Organization; nothing else is allowed. The routes of an Organization wait for the
// Organization's own members and roles.
func (*Service) Authorize(_ context.Context, req api.AuthzRequest) error {
	p := req.Principal
	if !p.Operator() || p.Via != entry.ViaSession || p.TokenRef == uuid.Nil || !req.Organization.IsZero() {
		return api.ErrDenied
	}
	return nil
}
