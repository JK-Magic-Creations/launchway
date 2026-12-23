package s3

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// Presign makes a URL that allows exactly one operation on exactly one key: a write is bound to the declared length and to
// the SHA-256 of the bytes (the signed headers are the content length and the payload hash, which the object store checks),
// a read to the whole object (a range is a header the holder may add). It lives for req.Expires, at most the longest S3
// accepts. No URL is made for a bucket or a prefix, so none can list.
func (s *Store) Presign(ctx context.Context, req store.PresignRequest) (store.Presigned, error) {
	if err := store.ValidateKey(req.Key); err != nil {
		return store.Presigned{}, err
	}
	if req.Expires <= 0 || req.Expires > sigv4.MaxPresignExpiry {
		return store.Presigned{}, errors.New("a signed URL lives for more than nothing and at most seven days")
	}
	method, query, err := presignShape(req)
	if err != nil {
		return store.Presigned{}, err
	}
	u, err := s.objectURL(req.Key, query)
	if err != nil {
		return store.Presigned{}, err
	}
	hr := &http.Request{Method: method, URL: u, Header: http.Header{}} // only signed, never sent
	payload, headers := "UNSIGNED-PAYLOAD", map[string]string{}
	if req.Op != store.GetObject {
		if cerr := store.CheckDeclared(req.Size, req.SHA256); cerr != nil {
			return store.Presigned{}, cerr
		}
		payload = req.SHA256
		hr.Header.Set("Content-Length", strconv.FormatInt(req.Size, 10))
		hr.Header.Set("X-Amz-Content-Sha256", req.SHA256)
		// The checksum header makes the object store keep the digest of the part, which ListParts then reports, so a part is
		// confirmed by the digest it was declared with. The content type is signed too: the client cannot choose it.
		sum, derr := hex.DecodeString(req.SHA256)
		if derr != nil {
			return store.Presigned{}, derr
		}
		checksum := base64.StdEncoding.EncodeToString(sum)
		hr.Header.Set("X-Amz-Checksum-Sha256", checksum)
		hr.Header.Set("Content-Type", "application/octet-stream")
		headers["X-Amz-Checksum-Sha256"] = checksum
		headers["Content-Type"] = "application/octet-stream"
		headers["Content-Length"] = strconv.FormatInt(req.Size, 10)
		headers["X-Amz-Content-Sha256"] = req.SHA256
	}
	signer, err := s.signer(ctx)
	if err != nil {
		return store.Presigned{}, err
	}
	// A URL is good no longer than the keys that signed it, and says so.
	if ends := signer.Creds.Expires; !ends.IsZero() && ends.Sub(req.At) < req.Expires {
		if req.Expires = ends.Sub(req.At).Truncate(time.Second); req.Expires <= 0 {
			return store.Presigned{}, fmt.Errorf("the object store's credentials have ended: %w", store.ErrTemporary)
		}
	}
	signer.Presign(hr, payload, req.At, req.Expires)
	return store.Presigned{Method: method, URL: hr.URL.String(), Headers: headers, ExpiresAt: req.At.Add(req.Expires)}, nil
}

// presignShape is the method and the query string of an operation: the closed set a signed URL can allow.
func presignShape(req store.PresignRequest) (method, query string, err error) {
	switch req.Op {
	case store.PutObject:
		return http.MethodPut, "", nil
	case store.PutPart:
		if perr := store.CheckPartNumber(req.Part); perr != nil {
			return "", "", perr
		}
		if uerr := checkUploadArgs(req.Key, req.UploadID); uerr != nil {
			return "", "", uerr
		}
		return http.MethodPut, sigv4.EncodeQuery("partNumber", strconv.Itoa(req.Part), "uploadId", req.UploadID), nil
	case store.GetObject:
		// A read is served as a download of opaque bytes whatever the content, so a browser never renders it.
		return http.MethodGet, sigv4.EncodeQuery("response-content-disposition", "attachment", "response-content-type", "application/octet-stream"), nil
	}
	return "", "", errors.New("a signed URL allows writing an object, writing a part or reading an object, and nothing else")
}
