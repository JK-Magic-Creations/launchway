package s3

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// request is one S3 operation.
type request struct {
	body        io.Reader // a streamed body of a declared size, with payloadHash its digest
	header      http.Header
	op          string // for errors, e.g. "upload part 3"
	method      string
	key         string // without the prefix; "" for the bucket itself
	query       string // built with sigv4.EncodeQuery
	payloadHash string
	bytes       []byte // a small body that is in memory (the completion document)
	size        int64
	// errorIn200 marks CompleteMultipartUpload, which can fail after answering 200 OK, with an <Error> document as the body.
	errorIn200 bool
	// stream returns a successful answer with its body unread (GetObject).
	stream bool
	// creds are what the request was signed with, kept out of every message.
	creds sigv4.Credentials
}

// answer is what a successful request got: the status and headers, and either the small body read in full, or, for a streamed
// read, the body unread (the caller closes it).
type answer struct {
	header http.Header
	stream io.ReadCloser
	body   []byte
	length int64
	status int
}

// do sends r once and returns the successful answer. The body of a successful answer is read (up to maxXMLAnswer) and closed,
// unless r.stream is set. A failure is an *Error when the store answered, and an error that is store.ErrTemporary when it did
// not.
func (s *Store) do(ctx context.Context, r request) (*answer, error) {
	signer, err := s.signer(ctx)
	if err != nil {
		return nil, fmt.Errorf("s3 %s: %w", r.op, err)
	}
	r.creds = signer.Creds
	req, err := s.newRequest(ctx, r, signer)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(ctx, req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL names the upload and is long; the endpoint is named instead
		}
		if cause := ctx.Err(); cause != nil {
			return nil, fmt.Errorf("s3 %s: %w", r.op, cause)
		}
		return nil, fmt.Errorf("s3 %s: no answer from %s: %w: %w", r.op, s.host, store.ErrTemporary, redactedError{err, r.secrets()})
	}
	if resp.StatusCode/100 == 2 {
		if r.stream {
			return &answer{status: resp.StatusCode, header: resp.Header, length: resp.ContentLength, stream: resp.Body}, nil
		}
		return s.readAnswer(r, resp)
	}
	body, rerr := readLimited(resp.Body)
	if rerr != nil {
		body = nil // an unreadable error document: the status names the error
	}
	return nil, errors.Join(s.newError(r, resp, body), resp.Body.Close())
}

// readAnswer reads and closes the body of a successful answer.
func (s *Store) readAnswer(r request, resp *http.Response) (*answer, error) {
	body, err := readLimited(resp.Body)
	err = errors.Join(err, resp.Body.Close())
	if err != nil {
		return nil, fmt.Errorf("s3 %s: reading the answer: %w: %w", r.op, store.ErrTemporary, redactedError{err, r.secrets()})
	}
	if r.errorIn200 && isErrorDocument(body) {
		return nil, s.newError(r, resp, body)
	}
	return &answer{status: resp.StatusCode, header: resp.Header, length: resp.ContentLength, body: body}, nil
}

// newRequest builds and signs the request.
func (s *Store) newRequest(ctx context.Context, r request, signer sigv4.Signer) (*http.Request, error) {
	u, err := s.objectURL(r.key, r.query)
	if err != nil {
		return nil, fmt.Errorf("s3 %s: %w", r.op, err)
	}
	var body io.Reader = http.NoBody
	payloadHash := sigv4.EmptySHA256
	switch {
	case r.bytes != nil:
		body, payloadHash = bytes.NewReader(r.bytes), sigv4.HexSHA256(r.bytes)
	case r.body != nil:
		body, payloadHash = r.body, r.payloadHash
		if r.size == 0 {
			body = http.NoBody // a body of known length zero, not a chunked one
		}
	}
	req, err := http.NewRequestWithContext(ctx, r.method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("s3 %s: building the request: %w", r.op, err)
	}
	switch {
	case r.bytes != nil:
		req.ContentLength = int64(len(r.bytes))
	case r.body != nil:
		req.ContentLength = r.size
	}
	for name, vs := range r.header {
		req.Header[name] = append([]string(nil), vs...)
	}
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	signer.Sign(req, payloadHash, s.clock.Now())
	req.Header.Set("User-Agent", "launchway-blob")
	return req, nil
}

// objectURL is the address of a key (or of the bucket, for an empty key) in the store's addressing style.
func (s *Store) objectURL(key, query string) (*url.URL, error) {
	host, escaped, full := s.host, "", ""
	if key != "" {
		full = s.prefix + key
	}
	if s.pathStyle {
		escaped = "/" + sigv4.URIEncode(s.bucket, false)
		if full != "" {
			escaped += "/" + sigv4.URIEncode(full, false)
		}
	} else {
		host = s.bucket + "." + s.host
		escaped = "/" + sigv4.URIEncode(full, false)
	}
	unescaped, err := url.PathUnescape(escaped)
	if err != nil {
		return nil, fmt.Errorf("building the request path: %w", err)
	}
	return &url.URL{Scheme: s.scheme, Host: host, Path: unescaped, RawPath: escaped, RawQuery: query}, nil
}

// secrets are the values that must never appear in a message.
func (r request) secrets() []string {
	return []string{r.creds.SecretAccessKey, r.creds.SessionToken, r.creds.AccessKeyID}
}

// redactedError is an error whose text has the secrets taken out, should a store or a proxy ever echo them back.
type redactedError struct {
	err     error
	secrets []string
}

func (e redactedError) Error() string { return redact(e.err.Error(), e.secrets) }
func (e redactedError) Unwrap() error { return e.err }

func redact(msg string, secrets []string) string {
	for _, secret := range secrets {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "[redacted]")
		}
	}
	return msg
}

// Error is an error answer from the object store. Code is S3's error code, such as AccessDenied, NoSuchBucket,
// SignatureDoesNotMatch, InvalidPart or EntityTooSmall.
type Error struct {
	Op         string // what was being done, e.g. "upload part 3"
	Key        string // the object key, prefix included
	Code       string
	Message    string
	RequestID  string
	StatusCode int
}

// Error describes the answer.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("s3 " + e.Op)
	if e.Key != "" {
		b.WriteString(" " + e.Key)
	}
	b.WriteString(": " + e.Code)
	if e.Message != "" {
		b.WriteString(": " + e.Message)
	}
	b.WriteString(" (HTTP " + strconv.Itoa(e.StatusCode))
	if e.RequestID != "" {
		b.WriteString(", request ID " + e.RequestID)
	}
	b.WriteString(")")
	return b.String()
}

// Is makes errors.Is match the store's errors: a missing object or upload, a temporary failure, a digest or size the store
// refused, a part that is too small.
func (e *Error) Is(target error) bool {
	switch target {
	case store.ErrNotFound:
		return e.Code == "NoSuchKey" || e.Code == "NoSuchUpload" || e.Code == "NotFound"
	case store.ErrExists:
		return e.Code == "PreconditionFailed" || e.StatusCode == http.StatusPreconditionFailed
	case store.ErrTemporary:
		return retryableStatus(e.StatusCode) || retryableCode(e.Code)
	case store.ErrDigestMismatch:
		return e.Code == "XAmzContentSHA256Mismatch" || e.Code == "BadDigest"
	case store.ErrSizeMismatch:
		return e.Code == "IncompleteBody" || e.Code == "MissingContentLength"
	case store.ErrPartTooSmall:
		return e.Code == "EntityTooSmall"
	}
	return false
}

// newError reads an S3 error document. Only the code, the message and the request ID are kept; other fields (a
// SignatureDoesNotMatch answer includes the string to sign and the access key ID) are dropped.
func (s *Store) newError(r request, resp *http.Response, body []byte) *Error {
	var doc struct {
		Code      string `xml:"Code"`
		Message   string `xml:"Message"`
		RequestID string `xml:"RequestId"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		doc.Code, doc.Message, doc.RequestID = "", "", "" // not an error document: it is named by its status below
	}
	secrets := r.secrets()
	e := &Error{
		Op:         r.op,
		Key:        s.prefix + r.key,
		StatusCode: resp.StatusCode,
		Code:       redact(oneLine(doc.Code, 64), secrets),
		Message:    redact(oneLine(doc.Message, 300), secrets),
		RequestID:  oneLine(doc.RequestID, 100),
	}
	if e.RequestID == "" {
		e.RequestID = oneLine(resp.Header.Get("X-Amz-Request-Id"), 100)
	}
	if r.key == "" {
		e.Key = ""
	}
	if e.Code == "" {
		// HEAD answers have no body; name the status instead.
		if resp.StatusCode == http.StatusNotFound && r.method == http.MethodHead {
			e.Code = "NotFound"
		} else {
			e.Code = strings.ReplaceAll(http.StatusText(resp.StatusCode), " ", "")
			if e.Code == "" {
				e.Code = "HTTP" + strconv.Itoa(resp.StatusCode)
			}
		}
	}
	return e
}

// oneLine shortens s to at most n bytes on one line.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n] + "..."
	}
	return s
}

func retryableStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func retryableCode(code string) bool {
	switch code {
	case "SlowDown", "InternalError", "ServiceUnavailable":
		return true
	}
	return false
}

// isErrorDocument reports whether an XML body is an <Error> document.
func isErrorDocument(body []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(body))
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se.Name.Local == "Error"
		}
	}
}

// decodeXML reads an answer document into v.
func decodeXML(body []byte, v any) error {
	if err := xml.Unmarshal(body, v); err != nil {
		return fmt.Errorf("reading an XML answer: %w", err)
	}
	return nil
}

// readLimited reads an XML answer of at most maxXMLAnswer bytes.
func readLimited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxXMLAnswer+1))
	if err != nil {
		return nil, fmt.Errorf("reading the answer: %w", err)
	}
	if len(b) > maxXMLAnswer {
		return nil, fmt.Errorf("the answer is longer than %d bytes", maxXMLAnswer)
	}
	return b, nil
}
