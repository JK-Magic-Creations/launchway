package access

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// maxTransportHeader is the longest Authorization header a transport reads: a token is 98 characters, and a user name before it
// in a Basic credential is of no use, so a header past this is no credential.
const maxTransportHeader = 512

// AuthenticateTransport is the credential check of a raw transport such as the Git door, which reads only the Authorization header.
// A token is the credential in either of the forms a Git client sends: "Bearer <token>", or "Basic" with any user name and the
// token as the password, which is what a client sends after the transport asks it to sign in. No header is the anonymous caller
// (the zero principal). Every other header, a token that is not good, and a token of any kind that is not for the person or the
// service that sends it are api.ErrUnauthenticated, which the transport takes for the anonymous caller too, so a wrong credential
// learns nothing a missing one does not. The principal is the one a bearer token is on a route: the holder, by the token, in the
// token's Organization; what it may do is the token's grant within its holder's rights as they are at the request.
func (s *Service) AuthenticateTransport(ctx context.Context, authorization string) (api.Principal, error) {
	if authorization == "" {
		return api.Principal{}, nil
	}
	text, ok := transportToken(authorization)
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	if stations.IsReadCredential(text) {
		return s.itemCaller(ctx, text)
	}
	return s.tokenCaller(ctx, text)
}

// transportToken is the token an Authorization header of a transport carries, in either of its two forms.
func transportToken(header string) (string, bool) {
	if len(header) > maxTransportHeader {
		return "", false
	}
	if text, ok := bearerText(header); ok {
		return text, true
	}
	encoded, ok := cutScheme(header, "Basic")
	if !ok {
		return "", false
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", false
	}
	_, password, found := strings.Cut(string(decoded), ":")
	if !found {
		return "", false
	}
	return bearerText("Bearer " + password)
}

// cutScheme is what follows a scheme and one space in a header, the scheme in either case.
func cutScheme(header, scheme string) (string, bool) {
	if len(header) <= len(scheme)+1 || !strings.EqualFold(header[:len(scheme)], scheme) || header[len(scheme)] != ' ' {
		return "", false
	}
	return header[len(scheme)+1:], true
}
