package registry

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The protocol's address and the longest a request that moves a blob may go on.
const (
	prefix       = "/v2"
	byteDuration = 6 * time.Hour
	// routeBlobBytes is the most a blob's request may carry: the largest a setting can allow. Each request is held to the setting.
	routeBlobBytes = 1 << 40
	// routeManifestBytes is the most a manifest's request may carry, the largest its setting can allow.
	routeManifestBytes = 4 << 20
)

// The names of the routes.
const (
	routeVersion        = "version"
	routeUploadStart    = "uploads.start"
	routeUpload         = "uploads.upload"
	routeBlob           = "blobs.read"
	routeManifestRead   = "manifests.read"
	routeManifestPush   = "manifests.push"
	routeManifestDelete = "manifests.delete"
	routeTags           = "tags.list"
)

// The patterns of the addresses. The repository's name takes as many segments as it has; the words after it are read from the end.
const (
	uploadsPattern  = "{org}/{name...}/blobs/uploads/"
	uploadPattern   = "{org}/{name...}/blobs/uploads/{id}"
	blobPattern     = "{org}/{name...}/blobs/{digest}"
	manifestPattern = "{org}/{name...}/manifests/{reference}"
	tagsPattern     = "{org}/{name...}/tags/list"
)

// decl is the module's protocol door. A route that changes something asks to read at the door and to write in its unit, so a caller
// who may read a repository is told a write is denied, and one who may not is told nothing of it.
func (h *registry) decl() api.ProtocolDecl {
	push, remove := []string{PermissionPush}, []string{PermissionDelete}
	return api.ProtocolDecl{Prefix: prefix, Transfers: true, Handle: h.serve, Refuse: refuse, Routes: []api.ProtocolRoute{
		{Name: routeVersion, Pattern: "", Methods: []string{http.MethodGet}, Anonymous: true},
		{Name: routeUploadStart, Pattern: uploadsPattern, Methods: []string{http.MethodPost}, Permission: PermissionRead, Permissions: push, MaxBody: routeBlobBytes, MaxDuration: byteDuration},
		{Name: routeUpload, Pattern: uploadPattern, Methods: []string{http.MethodGet, http.MethodPatch, http.MethodPut, http.MethodDelete}, Permission: PermissionRead, Permissions: push, MaxBody: routeBlobBytes, MaxDuration: byteDuration},
		{Name: routeBlob, Pattern: blobPattern, Methods: []string{http.MethodGet}, Permission: PermissionRead, MaxDuration: byteDuration},
		{Name: routeManifestRead, Pattern: manifestPattern, Methods: []string{http.MethodGet}, Permission: PermissionRead},
		{Name: routeManifestPush, Pattern: manifestPattern, Methods: []string{http.MethodPut}, Permission: PermissionRead, Permissions: push, MaxBody: routeManifestBytes},
		{Name: routeManifestDelete, Pattern: manifestPattern, Methods: []string{http.MethodDelete}, Permission: PermissionRead, Permissions: remove},
		{Name: routeTags, Pattern: tagsPattern, Methods: []string{http.MethodGet}, Permission: PermissionRead},
	}}
}

func (h *registry) serve(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
	common(w.Header())
	if call.Route() == routeVersion {
		version(w, r, call)
		return
	}
	q := &request{registry: h, w: w, r: r, call: call, name: call.Param("name")}
	var err error
	switch call.Route() {
	case routeUploadStart:
		err = q.startUpload()
	case routeUpload:
		err = q.upload()
	case routeBlob:
		err = q.readBlob()
	case routeManifestRead:
		err = q.readManifest()
	case routeManifestPush:
		err = q.pushManifest()
	case routeManifestDelete:
		err = q.deleteManifest()
	case routeTags:
		err = q.listTags()
	}
	if err != nil {
		q.fail(err)
	}
}

// version answers the check every client starts with: a caller who sent no credential is asked for one, so a login with a wrong
// password fails.
func version(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
	if call.Anonymous() {
		refuse(w, r, api.ProtocolRefusal{Kind: api.RefusedUnauthenticated, Status: http.StatusUnauthorized, Anonymous: true})
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

// still refuses a caller who no longer holds the permissions. The door asked when the request arrived, and a body may take long:
// someone removed meanwhile, or a token revoked, makes nothing lasting. It is asked after the body has been read and just before the
// unit that makes the change.
func (q *request) still(permissions ...string) error {
	for _, permission := range permissions {
		ok, err := q.call.Reask(q.r.Context(), permission)
		if err == nil && !ok {
			return api.ErrDenied
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// request is one request of the protocol about a repository.
type request struct {
	*registry
	w    http.ResponseWriter
	r    *http.Request
	call *api.ProtocolCall
	name string
}

func (q *request) read(fn func(ctx context.Context, u *work.Unit) error) error {
	return q.call.Read(q.r.Context(), fn)
}

// write runs fn in a unit that may change things, for a caller who holds the permission.
func (q *request) write(permission string, fn func(ctx context.Context, u *work.Unit) error) error {
	return q.call.Write(q.r.Context(), permission, fn)
}

// must refuses a caller who does not hold the permission, before anything of a body is read.
func (q *request) must(permission string) error {
	ok, err := q.call.Allowed(q.r.Context(), permission)
	if err == nil && !ok {
		return api.ErrDenied
	}
	return err
}

// address is the address of something of the repository.
func (q *request) address(rest string) string {
	return prefix + "/" + q.call.Param("org") + "/" + q.name + "/" + rest
}

// full is the repository's name as a client writes it: the Organization and the path under it.
func (q *request) full() string { return q.call.Param("org") + "/" + q.name }

// problem is a refusal in the protocol's words.
type problem struct {
	status        int
	code, message string
}

func (p problem) Error() string { return "registry: " + p.code + ": " + p.message }

func refused(status int, code, message string) error {
	return problem{status: status, code: code, message: message}
}

// The protocol's codes.
const (
	codeBlobUnknown     = "BLOB_UNKNOWN"
	codeUploadInvalid   = "BLOB_UPLOAD_INVALID"
	codeUploadUnknown   = "BLOB_UPLOAD_UNKNOWN"
	codeDigestInvalid   = "DIGEST_INVALID"
	codeManifestMissing = "MANIFEST_BLOB_UNKNOWN"
	codeManifestInvalid = "MANIFEST_INVALID"
	codeManifestUnknown = "MANIFEST_UNKNOWN"
	codeNameInvalid     = "NAME_INVALID"
	codeNameUnknown     = "NAME_UNKNOWN"
	codeSizeInvalid     = "SIZE_INVALID"
	codeUnauthorized    = "UNAUTHORIZED"
	codeDenied          = "DENIED"
	codeUnsupported     = "UNSUPPORTED"
	codeTooMany         = "TOOMANYREQUESTS"
	codeUnknown         = "UNKNOWN"
)

// The refusals said in more than one place. Each is a value: errors.Is finds it.
func errNameUnknown() problem {
	return problem{http.StatusNotFound, codeNameUnknown, "the repository is not known"}
}

func errBlobUnknown() problem {
	return problem{http.StatusNotFound, codeBlobUnknown, "the repository holds no such blob"}
}

func errUploadUnknown() problem {
	return problem{http.StatusNotFound, codeUploadUnknown, "there is no such upload"}
}

func errNoManifest() problem {
	return problem{http.StatusNotFound, codeManifestUnknown, "the repository holds no such manifest"}
}

func errNamedByIndex() problem {
	return problem{http.StatusForbidden, codeDenied, "an index of the repository names this manifest: delete the index first"}
}

// fail answers an error: a refusal in its own words, a failure of blob storage in the protocol's, and anything else as the door does,
// which tells the client nothing of it.
func (q *request) fail(err error) {
	var p problem
	switch {
	case errors.As(err, &p):
	// Before the failures of blob storage: a caller refused during a body is also a body that was cut.
	case errors.Is(err, api.ErrDenied):
		p = problem{http.StatusForbidden, codeDenied, "you may not do this here"}
	case errors.Is(err, blob.ErrTooLarge):
		p = problem{http.StatusRequestEntityTooLarge, codeSizeInvalid, "the blob is larger than a blob may be"}
	case errors.Is(err, blob.ErrIntegrity):
		p = problem{http.StatusBadRequest, codeDigestInvalid, "the bytes are not the digest given for them"}
	case errors.Is(err, blob.ErrTruncated):
		p = problem{http.StatusBadRequest, codeUploadInvalid, "the body ended before its end"}
	case errors.Is(err, blob.ErrNotGrowing), errors.Is(err, blob.ErrNotFound):
		p = errUploadUnknown()
	case errors.Is(err, blob.ErrQuotaExceeded):
		p = problem{http.StatusForbidden, codeDenied, "the Organization's storage quota is used up"}
	case errors.Is(err, blob.ErrBusy), errors.Is(err, blob.ErrTooManyUploads):
		q.w.Header().Set("Retry-After", "5")
		p = problem{http.StatusTooManyRequests, codeTooMany, "try again shortly"}
	default:
		q.call.Fail(q.w, q.r, err)
		return
	}
	writeError(q.w, p)
}

// refuse answers a refusal of the door in the protocol's words.
func refuse(w http.ResponseWriter, _ *http.Request, ref api.ProtocolRefusal) {
	common(w.Header())
	p := problem{status: ref.Status, code: codeUnknown, message: "the request could not be served"}
	switch {
	case ref.Kind == api.RefusedUnauthenticated, ref.Kind == api.RefusedNotFound && ref.Anonymous:
		w.Header().Set("WWW-Authenticate", `Basic realm="Launchway registry", charset="UTF-8"`)
		p = problem{http.StatusUnauthorized, codeUnauthorized, "sign in with an access token as the password"}
	case ref.Kind == api.RefusedNotFound:
		p = errNameUnknown()
	case ref.Kind == api.RefusedForbidden:
		p.code, p.message = codeDenied, "the request is not allowed"
	case ref.Kind == api.RefusedMethod:
		w.Header().Set("Allow", strings.Join(ref.Allow, ", "))
		p.code, p.message = codeUnsupported, "the method is not served here"
	case ref.Kind == api.RefusedTooLarge:
		p.code, p.message = codeSizeInvalid, "the body is too large"
	case ref.Kind == api.RefusedRateLimited:
		p.code, p.message = codeTooMany, "too many requests"
	}
	if ref.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((ref.RetryAfter+time.Second-1)/time.Second)))
	}
	writeError(w, p)
}

// common sets the headers every answer of the protocol carries.
func common(h http.Header) {
	h.Set("Docker-Distribution-API-Version", "registry/2.0")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
}

// detail is one error of the protocol's answer.
type detail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, p problem) {
	writeJSON(w, p.status, struct {
		Errors []detail `json:"errors"`
	}{[]detail{{Code: p.code, Message: p.message}}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		slog.Error("registry: could not write an answer", slog.Any("error", err))
		status, body = http.StatusInternalServerError, nil
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	send(w, body)
}

// send writes a body. A client that has gone is nobody to tell.
func send(w http.ResponseWriter, body []byte) {
	if _, err := w.Write(body); err != nil {
		slog.Debug("registry: an answer was not read", slog.Any("error", err))
	}
}
