package role

import (
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// msgSpelling answers an address that is not spelled the way the server writes addresses.
const msgSpelling = "The address is not spelled the way the server writes it: it holds an escaped or malformed part. Use the address of the repository as it is shown, without changing any character."

// parse reads the address and the method. It returns a status and a message when the request is not one the server serves, and
// says nothing of any repository.
//
// An address is made only of two canonical UUIDs, ".git" and the names of a service, none of which needs escaping, so the escaped
// form of the path is required to hold no escape at all: an escaped separator (%2F, %5C) or an escaped letter would read as one
// thing to the server and another to a front end that decodes it differently, and neither is ever written by a Git client.
// A query that does not parse is refused and not read as far as it goes.
func parse(r *http.Request) (request, int, string) {
	if raw := r.URL.EscapedPath(); strings.ContainsAny(raw, "%\\") || strings.Contains(r.URL.Path, "\\") {
		return request{}, http.StatusBadRequest, msgSpelling
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return request{}, http.StatusBadRequest, msgSpelling
	}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 3)
	if len(parts) != 3 || !strings.HasSuffix(parts[1], ".git") {
		return request{}, http.StatusNotFound, msgNotFound
	}
	org, okOrg := canonicalID(parts[0])
	repo, okRepo := canonicalID(strings.TrimSuffix(parts[1], ".git"))
	if !okOrg || !okRepo {
		return request{}, http.StatusNotFound, msgNotFound
	}
	req := request{org: org, repo: repo}
	if hasCredential(query) {
		return req, http.StatusBadRequest, "A credential in the address is refused, because addresses are written to logs and shell history. Give Git the credential through a credential helper, or send it in an Authorization header."
	}
	service, advertise, status, msg := route(r.Method, parts[2], query)
	req.service, req.advertise = service, advertise
	return req, status, msg
}

// hasCredential says the query holds a name that carries a credential.
func hasCredential(query url.Values) bool {
	for k := range query {
		switch strings.ToLower(k) {
		case "token", "access_token", "private_token", "password", "api_key":
			return true
		}
	}
	return false
}

const msgDumb = "This server speaks the smart HTTP protocol only, and a client that asks for the plain \"dumb\" protocol, one file of the repository at a time, is refused. Update your Git client."

// route says which service a method and the rest of the path ask for. The service it returns is always one of the two constants,
// never text of the request.
func route(method, tail string, query url.Values) (service string, advertise bool, status int, msg string) {
	switch {
	case tail == "info/refs" && method == http.MethodGet:
		if len(query["service"]) > 1 {
			return "", true, http.StatusBadRequest, msgSpelling
		}
		switch query.Get("service") {
		case uploadPack:
			return uploadPack, true, 0, ""
		case receivePack:
			return receivePack, true, 0, ""
		}
		return "", true, http.StatusForbidden, msgDumb
	case tail == uploadPack && method == http.MethodPost:
		return uploadPack, false, 0, ""
	case tail == receivePack && method == http.MethodPost:
		return receivePack, false, 0, ""
	case tail == uploadPack || tail == receivePack || tail == "info/refs":
		return "", false, http.StatusMethodNotAllowed, "This address answers GET for the list of refs and POST for the transfer."
	case method == http.MethodGet:
		return "", false, http.StatusForbidden, msgDumb
	}
	return "", false, http.StatusNotFound, msgNotFound
}

// canonicalID reads a UUID in the one form the server writes: lower case, with dashes.
func canonicalID(s string) (uuid.UUID, bool) {
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil || id.String() != s {
		return uuid.Nil, false
	}
	return id, true
}

// checkBody checks the headers of a transfer request, before anything is read.
func checkBody(r *http.Request, req request, limit int64) (int, string) {
	want := "application/x-" + req.service + "-request"
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != want {
		return http.StatusUnsupportedMediaType, "The request is not a " + req.service + " request: its content type should be " + want + ". Use a Git client."
	}
	switch strings.ToLower(r.Header.Get("Content-Encoding")) {
	case "", "gzip":
	default:
		return http.StatusUnsupportedMediaType, "The request body uses an encoding the server does not read. Git sends it plain or gzip."
	}
	if r.ContentLength > limit {
		return http.StatusRequestEntityTooLarge, tooLargeMessage(req, limit)
	}
	return 0, ""
}

func tooLargeMessage(req request, limit int64) string {
	if req.service == receivePack {
		return fmt.Sprintf("This push is larger than the %s a single push may be on this server, and nothing was changed. Push less at a time: push a branch in steps (git push origin <older-commit>:refs/heads/<branch> and then the rest), or remove large files from the history. The administrator can raise the push size limit.", sizeText(limit))
	}
	return fmt.Sprintf("The fetch request is larger than the %s this server reads for the list of what a client wants. Ask for fewer refs at a time, or fetch with a depth or a filter (git fetch --depth 1, git clone --filter=blob:none).", sizeText(limit))
}
