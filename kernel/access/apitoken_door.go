package access

// API tokens at the door: a request that carries "Authorization: Bearer <token>" is the token holder's, on the routes whose contract
// says they accept a bearer token (x-launchway-bearer) and nowhere else. The one header is the whole credential: a request that also
// carries a session cookie is refused, so that a program never acts as two callers at once and a browser's cookie is never taken for
// a token's holder. No Origin or CSRF header is needed: they defend a cookie, which the browser sends by itself, and a token is sent
// only by the program that holds it.

import (
	"context"
	"errors"
	"net/http"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// bearerText is the token in an Authorization header of the form "Bearer <token>": the scheme in any case (RFC 7235),
// one space, and a token of letters, digits and underscores, which is all the alphabet of a token and its prefix.
func bearerText(header string) (string, bool) {
	text, ok := cutScheme(header, "Bearer")
	if !ok || text == "" {
		return "", false
	}
	for i := range len(text) {
		c := text[i]
		if c != '_' && (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			return "", false
		}
	}
	return text, true
}

// authenticateBearer is the check of a request that carries an Authorization header on a route that is not a Station's. Every
// refusal is api.ErrUnauthenticated, the same whatever the reason: a cookie of the route's kind beside it, a header that is not one
// bearer token, a text that is no token, or a token that is not good. The one other answer is for a good token on a person's route
// that does not accept a bearer token: api.ErrNeedsSignIn, which says no more about the token than a route that accepts it would.
func (s *Service) authenticateBearer(ctx context.Context, r *http.Request) (api.Principal, error) {
	if api.Credential(ctx) != api.CredentialPerson {
		// An operator's route takes a bearer token only once the host can issue one; until then it takes none.
		return api.Principal{}, api.ErrUnauthenticated
	}
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 || len(r.CookiesNamed(SessionCookie)) != 0 || len(r.CookiesNamed(PersonCookie)) != 0 {
		return api.Principal{}, api.ErrUnauthenticated
	}
	text, ok := bearerText(headers[0])
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	if !api.Bearer(ctx) && api.DelegationBearer(ctx) {
		who, err := s.tokenCaller(ctx, text)
		who.NeedsDelegation = err == nil
		return who, err
	}
	if !api.Bearer(ctx) {
		// Only the check of the token: no use of it is noted, since the request is served nothing.
		switch _, err := s.verifyToken(ctx, text); {
		case errors.Is(err, errTokenRefused):
			return api.Principal{}, api.ErrUnauthenticated
		case err != nil:
			return api.Principal{}, err
		}
		return api.Principal{}, api.ErrNeedsSignIn
	}
	return s.tokenCaller(ctx, text)
}

// tokenCaller is the caller a token's text names: the holder, by the token, in the Organization the token belongs to. Every refusal
// is api.ErrUnauthenticated, whatever the reason, and the text is neither logged nor kept.
func (s *Service) tokenCaller(ctx context.Context, text string) (api.Principal, error) {
	e, err := s.verifyToken(ctx, text)
	switch {
	case errors.Is(err, errTokenRefused):
		return api.Principal{}, api.ErrUnauthenticated
	case err != nil:
		return api.Principal{}, err
	}
	kind := entry.ActorPerson
	if e.holder.Kind == HolderService {
		kind = entry.ActorService
		if e.account == "agent" {
			kind = entry.ActorAgent
		}
	}
	s.uses.note(e, kind, api.RequestAddress(ctx), s.clock.Now())
	// The ledger and every decision name the holder and the token, never the text. The principal carries no grant: the Authorizer
	// reads the grant and the holder's role again at each request, so a change of either takes effect at once.
	return api.Principal{ID: e.holder.ID, Kind: kind, Via: entry.ViaToken, TokenRef: e.id, Organization: e.org.String()}, nil
}
