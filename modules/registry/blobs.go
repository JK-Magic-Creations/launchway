package registry

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/oci"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// readBlob serves a blob of the repository, whole or one range of it. A digest the repository does not hold is unknown, whoever
// else holds it.
func (q *request) readBlob() error {
	digest := q.call.Param("digest")
	if _, ok := oci.ParseDigest(digest); !ok {
		return refused(http.StatusBadRequest, codeDigestInvalid, "a digest is sha256: and 64 hexadecimal digits")
	}
	var read blob.Read
	var size int64
	err := q.read(func(ctx context.Context, u *work.Unit) error {
		repo, err := find(ctx, u, q.name)
		if err != nil {
			return err
		}
		row, err := q.linked(ctx, u, repo, digest)
		if err != nil {
			return err
		}
		size = *row.Size
		read, err = q.blobs.Read(ctx, u, *row.ObjectID)
		// One set apart cannot be served: a client that is told the blob is not there sends it again, which repairs it.
		if module.IsQuarantined(err) {
			return errBlobUnknown()
		}
		return err
	})
	if err != nil {
		return err
	}
	start, length, partial, err := oci.Range(q.r.Header.Get("Range"), size)
	if err != nil {
		q.w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(size, 10))
		return refused(http.StatusRequestedRangeNotSatisfiable, codeSizeInvalid, "the range is past the blob's end")
	}
	h := q.w.Header()
	h.Set("Accept-Ranges", "bytes")
	status := http.StatusOK
	if partial {
		status = http.StatusPartialContent
		h.Set("Content-Range", "bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(start+length-1, 10)+"/"+strconv.FormatInt(size, 10))
	}
	return q.serveContent(read, "application/octet-stream", digest, start, length, status)
}

// readable says whether an object can be read: false for one that was set apart or is gone, which what refers to it is then
// not to be said to hold.
func (h *registry) readable(ctx context.Context, u *work.Unit, object *uuid.UUID) (bool, error) {
	if object == nil {
		return false, nil
	}
	_, err := h.blobs.Read(ctx, u, *object)
	if module.IsQuarantined(err) || errors.Is(err, blob.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// linked is the repository's link to the blob of a digest; errBlobUnknown when it holds none.
func (h *registry) linked(ctx context.Context, u *work.Unit, repo uuid.UUID, digest string) (registrydb.GetLinkRow, error) {
	candidates, err := h.candidates(ctx, u, linksTable, digest)
	if err != nil {
		return registrydb.GetLinkRow{}, err
	}
	row, err := registrydb.New(u.Tx()).GetLink(ctx, registrydb.GetLinkParams{OrgID: u.Organization(), RepositoryID: repo, DigestBidx: candidates})
	if tenancy.IsNoRows(err) || (err == nil && (row.ObjectID == nil || row.Size == nil)) {
		return row, errBlobUnknown()
	}
	return row, err
}

// serveContent answers with length bytes of an object from start. The object is opened before the answer begins, so a failure to
// open it is still answered; a failure after that ends the answer short of its length, which the client sees as cut.
func (q *request) serveContent(read blob.Read, mediaType, digest string, start, length int64, status int) (err error) {
	var body io.ReadCloser
	if q.r.Method == http.MethodGet {
		if body, _, err = read.Open(q.r.Context(), start, length); err != nil {
			return errors.Join(errors.New("registry: the content cannot be opened"), err)
		}
		defer func() {
			if cerr := body.Close(); cerr != nil {
				q.log.WarnContext(q.r.Context(), "registry: a reader did not close", "request_id", q.call.RequestID(), "error", cerr)
			}
		}()
	}
	h := q.w.Header()
	h.Set("Content-Type", mediaType)
	h.Set("Content-Length", strconv.FormatInt(length, 10))
	h.Set("Docker-Content-Digest", digest)
	q.w.WriteHeader(status)
	if body != nil {
		if _, cerr := io.Copy(q.w, body); cerr != nil {
			q.log.WarnContext(q.r.Context(), "registry: a content was not sent whole", "request_id", q.call.RequestID(), "error", cerr)
		}
	}
	return nil
}
