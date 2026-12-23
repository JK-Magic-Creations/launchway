package registry

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/oci"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// upload is an upload of a blob as a request holds it.
type upload struct {
	content uuid.UUID
	token   int64
	blob    blob.Upload
}

// startUpload begins an upload, takes a whole one when the request names its digest, or mounts a blob of a repository the caller
// may read.
func (q *request) startUpload() error {
	if err := q.must(PermissionPush); err != nil {
		return err
	}
	query := q.r.URL.Query()
	var digest []byte
	if d := query.Get("digest"); d != "" {
		sum, ok := oci.ParseDigest(d)
		if !ok {
			return refused(http.StatusBadRequest, codeDigestInvalid, "a digest is sha256: and 64 hexadecimal digits")
		}
		digest = sum
	}
	if mounted, err := q.mount(query.Get("mount"), query.Get("from")); err != nil || mounted {
		return err
	}
	up, err := q.begin(KindBlob)
	if err != nil {
		return err
	}
	if digest != nil {
		return q.complete(up, digest)
	}
	q.uploadStatus(up.content, 0, http.StatusAccepted)
	return nil
}

// begin makes a repository's content and the object of blob storage it will hold, ready to be written.
func (q *request) begin(kind string) (upload, error) {
	var up upload
	var start blob.UploadStart
	var repo uuid.UUID
	var err error
	if up.content, err = newID(); err != nil {
		return up, err
	}
	err = q.write(PermissionPush, func(ctx context.Context, u *work.Unit) (err error) {
		if repo, err = q.ensure(ctx, u, q.name); err != nil {
			return err
		}
		contentKind := "blob"
		if kind == KindManifest {
			contentKind = "manifest"
		}
		if kind == KindBlob {
			if err = q.roomToUpload(ctx, u); err != nil {
				return err
			}
		}
		if err = registrydb.New(u.Tx()).InsertContent(ctx, registrydb.InsertContentParams{OrgID: u.Organization(), ID: up.content, RepositoryID: repo,
			Kind: contentKind, StartedByKind: string(u.Actor().Kind), StartedBy: u.Actor().Ref, Now: u.Now()}); err != nil {
			return err
		}
		if err = q.collectLater(ctx, u); err != nil {
			return err
		}
		start, err = q.blobs.StartUpload(ctx, u, kind, up.content)
		return err
	})
	if err != nil {
		return up, err
	}
	object, lease, err := start.Create(q.r.Context())
	if err != nil {
		return up, errors.Join(err, q.forget(up.content))
	}
	up.blob, up.token = object, lease.Token
	err = q.write(PermissionPush, func(ctx context.Context, u *work.Unit) (err error) {
		_, err = registrydb.New(u.Tx()).SetContentObject(ctx, registrydb.SetContentObjectParams{OrgID: u.Organization(), ID: up.content, ObjectID: object.ID(), LeaseToken: lease.Token, Now: u.Now()})
		return err
	})
	return up, err
}

// openUploadsPerCaller is how many uploads one caller has under way at once, so that one cannot take all the room the
// Organization has for them.
const openUploadsPerCaller = 100

// roomToUpload refuses a caller who has as many uploads under way as one may have.
func (*request) roomToUpload(ctx context.Context, u *work.Unit) error {
	n, err := registrydb.New(u.Tx()).CountOpenUploads(ctx, registrydb.CountOpenUploadsParams{OrgID: u.Organization(), StartedBy: u.Actor().Ref})
	if err != nil || n < openUploadsPerCaller {
		return err
	}
	return refused(http.StatusTooManyRequests, codeTooMany, "you have as many uploads under way as one may have: finish or cancel some")
}

// open is the upload the address names, resumed to be written.
func (q *request) open() (upload, error) {
	up := upload{}
	id, err := uuid.Parse(q.call.Param("id"))
	if err != nil {
		return up, errUploadUnknown()
	}
	up.content = id
	// A request that only asks how far an upload is changes nothing, and may not.
	unit := q.read
	if q.r.Method != http.MethodGet && q.r.Method != http.MethodHead {
		unit = func(fn func(context.Context, *work.Unit) error) error { return q.write(PermissionPush, fn) }
	}
	err = unit(func(ctx context.Context, u *work.Unit) (err error) {
		repo, err := find(ctx, u, q.name)
		if err != nil {
			return err
		}
		row, err := registrydb.New(u.Tx()).GetUpload(ctx, registrydb.GetUploadParams{OrgID: u.Organization(), RepositoryID: repo, ID: id})
		// An upload is continued by whoever started it, and by nobody else: to another there is none.
		if tenancy.IsNoRows(err) || (err == nil && (row.ObjectID == nil || row.StartedBy != u.Actor().Ref)) {
			return errUploadUnknown()
		}
		if err != nil {
			return err
		}
		up.token = row.LeaseToken
		up.blob, err = q.blobs.Upload(ctx, u, *row.ObjectID)
		return err
	})
	return up, err
}

// upload serves an upload under way: how far it has come, the next part, the end of it, or giving it up.
func (q *request) upload() error {
	if err := q.must(PermissionPush); err != nil {
		return err
	}
	up, err := q.open()
	if err != nil {
		return err
	}
	switch q.r.Method {
	case http.MethodPatch:
		return q.part(up)
	case http.MethodPut:
		digest, ok := oci.ParseDigest(q.r.URL.Query().Get("digest"))
		if !ok {
			return refused(http.StatusBadRequest, codeDigestInvalid, "the digest of the upload is needed: sha256: and 64 hexadecimal digits")
		}
		// The last part may say where it starts too; one that says another place changes nothing.
		if !startsAt(q.r.Header.Get("Content-Range"), up.blob.State.Size) {
			return q.misplaced(up.content, up.blob.State.Size)
		}
		return q.complete(up, digest)
	case http.MethodDelete:
		if err = up.blob.Abandon(q.r.Context(), up.token); err != nil {
			return err
		}
		if err = q.forget(up.content); err != nil {
			return err
		}
		q.w.WriteHeader(http.StatusNoContent)
		return nil
	}
	q.uploadStatus(up.content, up.blob.State.Size, http.StatusNoContent)
	return nil
}

// forget removes the record of a content nothing refers to.
func (q *request) forget(content uuid.UUID) error {
	return q.write(PermissionPush, func(ctx context.Context, u *work.Unit) (err error) {
		_, err = registrydb.New(u.Tx()).DeleteContent(ctx, registrydb.DeleteContentParams{OrgID: u.Organization(), ID: content})
		return err
	})
}

// uploadStatus says where an upload is and how much it holds.
func (q *request) uploadStatus(content uuid.UUID, held int64, status int) {
	h := q.w.Header()
	h.Set("Location", q.address("blobs/uploads/"+content.String()))
	h.Set("Docker-Upload-UUID", content.String())
	h.Set("Range", "0-"+strconv.FormatInt(max(held-1, 0), 10))
	h.Set("Content-Length", "0")
	q.w.WriteHeader(status)
}

// stream appends the request's body to the upload at the offset, and says how much the upload holds then.
func (q *request) stream(up upload, offset int64) (int64, error) {
	var most int64
	if err := q.read(func(ctx context.Context, u *work.Unit) (err error) {
		most, err = q.settings.Int(ctx, u, SettingMaxBlobBytes)
		return err
	}); err != nil {
		return offset, err
	}
	got, err := up.blob.Stream(q.r.Context(), blob.StreamParams{Token: up.token, Offset: offset, Body: &askedBody{q: q, body: q.r.Body}, Max: most,
		Segment: partSize(most)})
	if errors.Is(err, blob.ErrNotAtEnd) || errors.Is(err, blob.ErrFenced) {
		var at *blob.OffsetError
		if errors.As(err, &at) {
			got.Received = at.Received
		}
		return got.Received, q.misplaced(up.content, got.Received)
	}
	return got.Received, err
}

// A part of an upload is held in memory for as long as its sender takes, so it is small: the slow senders the door lets in
// together hold less than the memory for uploads.
const (
	smallestPart = 1 << 20
	partsOfABlob = 50000
)

// partSize is the size of the parts a blob of at most most bytes is taken in: enough to stay within the parts an object may have.
func partSize(most int64) int64 { return max(smallestPart, most/partsOfABlob) }

// askedBody is a request's body that asks again, every so many bytes, whether the caller may still push: a body may take hours.
type askedBody struct {
	q     *request
	body  io.Reader
	since int
}

func (b *askedBody) Read(p []byte) (int, error) {
	if b.since >= smallestPart {
		if err := b.q.still(PermissionPush); err != nil {
			return 0, err
		}
		b.since = 0
	}
	n, err := b.body.Read(p[:min(len(p), smallestPart)])
	b.since += n
	return n, err
}

// startsAt says whether a part that says where it starts (Content-Range) starts where the upload ends; one that says nothing does.
func startsAt(sent string, offset int64) bool {
	if sent == "" {
		return true
	}
	from, _, ok := strings.Cut(strings.TrimPrefix(sent, "bytes "), "-")
	start, err := strconv.ParseInt(from, 10, 64)
	return ok && err == nil && start == offset
}

// misplaced answers a part sent to another place than the upload's end, with the place.
func (q *request) misplaced(content uuid.UUID, held int64) error {
	q.w.Header().Set("Location", q.address("blobs/uploads/"+content.String()))
	q.w.Header().Set("Docker-Upload-UUID", content.String())
	q.w.Header().Set("Range", "0-"+strconv.FormatInt(max(held-1, 0), 10))
	return refused(http.StatusRequestedRangeNotSatisfiable, codeUploadInvalid, "the part does not start where the upload ends")
}

// part takes the next part of an upload. A Content-Range, when sent, says where it starts.
func (q *request) part(up upload) error {
	offset := up.blob.State.Size
	if !startsAt(q.r.Header.Get("Content-Range"), offset) {
		return q.misplaced(up.content, offset)
	}
	held, err := q.stream(up, offset)
	if err != nil {
		return err
	}
	if err = q.write(PermissionPush, func(ctx context.Context, u *work.Unit) (err error) {
		_, err = registrydb.New(u.Tx()).TouchUpload(ctx, registrydb.TouchUploadParams{OrgID: u.Organization(), ID: up.content, Now: u.Now()})
		return err
	}); err != nil {
		return err
	}
	q.uploadStatus(up.content, held, http.StatusAccepted)
	return nil
}

// commit takes what the request's body still holds and ends the upload under its digest: its size.
func (q *request) commit(up upload, body io.Reader, digest []byte) (int64, error) {
	held := up.blob.State.Size
	if body != nil {
		var err error
		if held, err = q.stream(up, held); err != nil {
			return 0, err
		}
	}
	if _, err := up.blob.Commit(q.r.Context(), up.token, held, digest); err != nil {
		if errors.Is(err, blob.ErrIntegrity) {
			return 0, errors.Join(err, q.forget(up.content))
		}
		return 0, err
	}
	return held, nil
}

// complete ends an upload of a blob and links it in the repository.
func (q *request) complete(up upload, digest []byte) error {
	size, err := q.commit(up, q.r.Body, digest)
	if err != nil {
		return err
	}
	name := oci.Digest(digest)
	if err = q.still(PermissionPush); err != nil {
		return err
	}
	if err = q.write(PermissionPush, func(ctx context.Context, u *work.Unit) (err error) {
		repo, err := find(ctx, u, q.name)
		if err != nil {
			return err
		}
		done, err := registrydb.New(u.Tx()).CompleteContent(ctx, registrydb.CompleteContentParams{OrgID: u.Organization(), ID: up.content, Size: size, Now: u.Now()})
		if err != nil {
			return err
		}
		// An Owner ended the upload, or the collection let one left for a whole day go.
		if done == 0 {
			return errUploadUnknown()
		}
		return q.link(ctx, u, repo, up.content, name)
	}); err != nil {
		return err
	}
	q.stored("blobs/"+name, name)
	return nil
}

// link puts the blob of a content into the repository under its digest.
func (h *registry) link(ctx context.Context, u *work.Unit, repo, content uuid.UUID, digest string) error {
	id, err := newID()
	if err != nil {
		return err
	}
	sealed, err := h.seal(ctx, u, linksTable, id, digest)
	if err != nil {
		return err
	}
	index, err := h.index(ctx, u, linksTable, digest)
	if err != nil {
		return err
	}
	db := registrydb.New(u.Tx())
	candidates, err := h.candidates(ctx, u, linksTable, digest)
	if err != nil {
		return err
	}
	// A blob sent again takes the place of one that can no longer be read.
	there, err := db.HasLink(ctx, registrydb.HasLinkParams{OrgID: u.Organization(), RepositoryID: repo, DigestBidx: candidates})
	switch {
	case tenancy.IsNoRows(err):
	case err != nil:
		return err
	default:
		ok, rerr := h.readable(ctx, u, there.ObjectID)
		if rerr != nil {
			return rerr
		}
		if !ok {
			_, err = db.RepointLink(ctx, registrydb.RepointLinkParams{OrgID: u.Organization(), ID: there.ID, ContentID: content, Now: u.Now()})
			return err
		}
	}
	_, err = db.PutLink(ctx, registrydb.PutLinkParams{OrgID: u.Organization(), ID: id, RepositoryID: repo, ContentID: content,
		DigestSealed: sealed, DigestBidx: index, Now: u.Now()})
	return err
}

// stored answers that something is now held at an address under its digest.
func (q *request) stored(rest, digest string) {
	h := q.w.Header()
	h.Set("Location", q.address(rest))
	h.Set("Docker-Content-Digest", digest)
	h.Set("Content-Length", "0")
	q.w.WriteHeader(http.StatusCreated)
}

// mount links the blob of digest from another repository into this one, for a caller who may read it. Anything that keeps it from
// being mounted (another Organization's name, a repository or a blob that is not there, no permission to read) is no error: the
// client is given an ordinary upload, the same whatever the reason.
func (q *request) mount(digest, from string) (bool, error) {
	source, inOrg := strings.CutPrefix(from, q.call.Param("org")+"/")
	if _, ok := oci.ParseDigest(digest); !ok || !inOrg || !oci.ValidName(source) {
		return false, nil
	}
	if may, err := q.call.Allowed(q.r.Context(), PermissionRead); err != nil || !may {
		return false, err
	}
	if err := q.still(PermissionRead, PermissionPush); err != nil {
		return false, err
	}
	mounted := false
	err := q.write(PermissionPush, func(ctx context.Context, u *work.Unit) (err error) {
		mounted, err = q.mountIn(ctx, u, source, digest)
		return err
	})
	if err != nil || !mounted {
		return false, err
	}
	q.stored("blobs/"+digest, digest)
	return true, nil
}

// mountIn links the blob of the source repository into this one in the unit, and says whether there was one to link.
func (q *request) mountIn(ctx context.Context, u *work.Unit, source, digest string) (bool, error) {
	from, err := find(ctx, u, source)
	if errors.Is(err, errNameUnknown()) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	candidates, err := q.candidates(ctx, u, linksTable, digest)
	if err != nil {
		return false, err
	}
	// The source's link is held until this unit ends, so its content cannot be let go before the new link is there.
	held, err := registrydb.New(u.Tx()).ShareLink(ctx, registrydb.ShareLinkParams{OrgID: u.Organization(), RepositoryID: from, DigestBidx: candidates})
	if tenancy.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if ok, rerr := q.readable(ctx, u, held.ObjectID); rerr != nil || !ok {
		return false, rerr
	}
	repo, err := q.ensure(ctx, u, q.name)
	if err != nil {
		return false, err
	}
	return true, q.link(ctx, u, repo, held.ContentID, digest)
}
