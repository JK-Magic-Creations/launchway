package access

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ErrBusy means the server could not check the session now (the feed is not fresh and every place to read the database is taken).
// The API answers it 503 with Retry-After: 1.
var ErrBusy = errors.New("access: the session could not be checked now")

// Signer is the API's RequestSigner: the Station, or replica of a role server, whose signature the request carries. Nothing is
// verified.
func (*Service) Signer(r *http.Request) (string, bool) {
	token, ok := stationAssertion(r)
	if !ok {
		return "", false
	}
	_, _, signer, err := stationkey.Peek(token)
	if err != nil {
		return "", false
	}
	return signer.String(), true
}

// Authenticate is the API's Authenticator. A route accepts one kind of credential, which the contract declares: an operator's
// route reads only the operator's session cookie (SessionCookie), a person's route only the person's (PersonCookie), and a
// request is the caller's only through a valid one. A request whose method can change something must also come from the
// installation's own pages: its Origin is the installation's origin and it carries the CSRF header (with the SameSite=Strict
// cookie, the three defences against a request forged by another site). Any refusal is api.ErrUnauthenticated, the same whatever
// the reason and whichever cookies were sent. A request with an Authorization header (not a Station's, which signs its own) is a
// program's: it is served only on a route that accepts a bearer token, and only with that header alone (authenticateBearer).
func (s *Service) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	if who, signed, err := s.authenticateSigned(ctx, r); signed {
		return who, err
	}
	if len(r.Header.Values("Authorization")) != 0 {
		return s.authenticateBearer(ctx, r)
	}
	person := api.Credential(ctx) == api.CredentialPerson
	name := SessionCookie
	if person {
		name = PersonCookie
	}
	id, secret, ok := s.credential(ctx, r, api.Credential(ctx), name)
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	e, now, err := s.liveSession(ctx, id, secret, person)
	if err != nil {
		return api.Principal{}, err
	}
	if s.cache.seen(id, now) {
		s.storeSeen(ctx, id, now, person)
	}
	if person {
		// The ledger and every decision name the member, never the person: the person's id would tie the member to their others.
		return api.Principal{ID: e.member, Kind: entry.ActorPerson, Via: entry.ViaSession, TokenRef: id, Organization: e.org.String(), AuthTime: e.authAt, Provider: e.provider}, nil
	}
	return api.Principal{ID: e.operator, Kind: entry.ActorOperator, Via: entry.ViaSession, TokenRef: id, AuthTime: e.authAt}, nil
}

// RecheckCredential is the API's CredentialRechecker: it looks the session a caller came with up again. The grant of a token is read again by
// the Authorizer (authorizeToken), and the machines' credentials are signed for one request.
func (s *Service) RecheckCredential(ctx context.Context, who api.Principal) error {
	if who.Via != entry.ViaSession || who.Kind != entry.ActorPerson && who.Kind != entry.ActorOperator {
		return nil
	}
	person := who.Kind == entry.ActorPerson
	e, err := s.session(ctx, who.TokenRef, person)
	if err == nil {
		_, _, err = s.unended(ctx, who.TokenRef, e, person)
	}
	if errors.Is(err, errSessionGone) {
		return api.ErrUnauthenticated
	}
	return err
}

// liveSession finds the session the cookie names, compares the secret as it does for a session that is not there, and refuses one
// that has ended or sat idle too long (the memory may be behind another server: the database's last request decides). It returns
// the time it was judged at.
func (s *Service) liveSession(ctx context.Context, id uuid.UUID, secret []byte, person bool) (cached, time.Time, error) {
	e, err := s.session(ctx, id, person)
	switch {
	case errors.Is(err, errSessionGone):
		// The same comparison as for a session that exists, against a verifier no session has.
		sameVerifier(verifier(purposeSession, secret), s.dummyVerifier)
		return cached{}, time.Time{}, api.ErrUnauthenticated
	case err != nil:
		return cached{}, time.Time{}, err
	}
	if !sameVerifier(verifier(purposeSession, secret), e.verifier) {
		return cached{}, time.Time{}, api.ErrUnauthenticated
	}
	return s.unended(ctx, id, e, person)
}

// unended refuses a session that has expired or sat idle too long, and returns it with the time it was judged at.
func (s *Service) unended(ctx context.Context, id uuid.UUID, e cached, person bool) (cached, time.Time, error) {
	now := s.clock.Now()
	if !now.Before(e.expiresAt) {
		return cached{}, time.Time{}, api.ErrUnauthenticated
	}
	if now.Sub(e.lastSeen) >= SessionIdle {
		s.cache.dropSessionQuiet(id)
		var err error
		if e, err = s.session(ctx, id, person); err != nil || now.Sub(e.lastSeen) >= SessionIdle {
			if err != nil && !errors.Is(err, errSessionGone) {
				return cached{}, time.Time{}, err
			}
			return cached{}, time.Time{}, api.ErrUnauthenticated
		}
	}
	return e, now, nil
}

// credential reads the session token of a route that accepts the kind of credential given, from its one cookie: a route that
// accepts another kind (or none) reads nothing, and a request that changes something must come from the installation's pages.
func (s *Service) credential(ctx context.Context, r *http.Request, kind, name string) (uuid.UUID, []byte, bool) {
	if kind != api.CredentialOperator && kind != api.CredentialPerson || api.Credential(ctx) != kind {
		return uuid.Nil, nil, false
	}
	cookie, ok := oneCookie(r, name)
	if !ok || !safeMethod(r.Method) && !s.sameOrigin(r) {
		return uuid.Nil, nil, false
	}
	return parseToken(cookie)
}

// session finds a session of an operator, or of a person: in memory while it is trusted and young, else in the database through
// the capped reads. A session of the other kind is not found.
func (s *Service) session(ctx context.Context, id uuid.UUID, person bool) (cached, error) {
	if e, ok := s.cache.get(id); ok {
		if e.person != person {
			return cached{}, errSessionGone
		}
		return e, nil
	}
	release, ok := s.fallback.take(ctx, id)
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
		if person {
			e, err = s.readPersonSession(ctx, tx, id)
			e.readAt, e.readXmin = readAt, horizon.Xmin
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
	s.fallback.good(id)
	s.cache.put(id, e, epoch)
	return e, nil
}

// readPersonSession reads a person's session in the caller's read, with the same work for one that does not exist.
func (s *Service) readPersonSession(ctx context.Context, tx tenancy.Tx, id uuid.UUID) (cached, error) {
	row, err := accessdb.New(tx).GetPersonSession(ctx, id)
	if tenancy.IsNoRows(err) || err == nil && (row.EndedAt != nil || row.PersonState != "active") {
		if _, serr := s.seal(ctx, tx, s.cols.personSession, id, s.dummyVerifier); serr != nil {
			return cached{}, serr
		}
		return cached{}, errSessionGone
	}
	if err != nil {
		return cached{}, err
	}
	plain, err := s.open(ctx, tx, s.cols.personSession, row.ID, row.VerifierSealed)
	if err != nil {
		return cached{}, err
	}
	var provider uuid.UUID
	if row.ProvedBy != provedByPasskey {
		provider = valueOf(row.ConnectionID)
	}
	return cached{
		operator: row.PersonID, person: true, org: row.OrganizationID, member: row.MemberID, provider: provider, verifier: plain, authAt: row.AuthenticatedAt,
		expiresAt: row.ExpiresAt, lastSeen: row.LastSeenAt, lastStored: row.LastSeenAt,
	}, nil
}

// storeSeen tells the database the session was used, so the idle time is judged the same on every server. A failure is logged:
// the request was allowed, and the next one tries again.
func (s *Service) storeSeen(ctx context.Context, id uuid.UUID, now time.Time, person bool) {
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		if person {
			return accessdb.New(tx).SeePersonSession(ctx, accessdb.SeePersonSessionParams{ID: id, Now: now})
		}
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

// operatorOf is the operator whose session the token is, valid now, or the zero id: it reads, changes nothing and tells nothing.
func (s *Service) operatorOf(ctx context.Context, token string) uuid.UUID {
	id, secret, ok := parseToken(token)
	if !ok {
		return uuid.Nil
	}
	e, err := s.session(ctx, id, false)
	if err != nil || !sameVerifier(verifier(purposeSession, secret), e.verifier) {
		return uuid.Nil
	}
	if now := s.clock.Now(); !now.Before(e.expiresAt) || now.Sub(e.lastSeen) >= SessionIdle {
		return uuid.Nil
	}
	return e.operator
}

// CredentialCookies are the cookies a request's credential may be in: the API tells callers apart by them and no other.
func (*Service) CredentialCookies() []string {
	return []string{SessionCookie, PersonCookie}
}
