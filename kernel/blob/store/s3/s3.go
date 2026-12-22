// Package s3 is a blob store on any S3-compatible object store (AWS S3, MinIO, Ceph and others), over HTTP with Signature
// Version 4 written in kernel/blob/sigv4: no cloud SDK. Multipart upload state lives in the object store, so any server can
// take any part. It makes presigned URLs for one object or one part, bound to the exact size and SHA-256 of the bytes, and
// writes bound to a digest are checked by the object store itself, because the digest is the signed payload hash.
//
// A request is made once. A failure the object store says is temporary (a busy or slow store, a network error) is reported as
// store.ErrTemporary and never retried here: the caller is a request, which answers the client, or a job, which the queue
// tries again with its back-off.
package s3

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// Config says where an S3-compatible object store is and how to reach it. Credentials are values handed in by whoever wires
// the store; nothing here reads the environment.
type Config struct {
	// Endpoint is a scheme and a host, e.g. https://s3.eu-west-1.amazonaws.com or http://minio:9000. Required.
	Endpoint string
	// Region is the signing region; default us-east-1.
	Region string
	// Bucket must exist. Required.
	Bucket string
	// Prefix is put before every key (and may be empty).
	Prefix string
	// VirtualHosted makes requests to bucket.host instead of host/bucket.
	VirtualHosted bool
	Credentials   Credentials
	// Source, when set, gives the credentials to sign with in place of Credentials: those of the machine's or the pod's role, which
	// end and are asked for again (kernel/awsauth).
	Source func(context.Context) (Credentials, error)
	// Client makes the requests; it carries the timeout and the rules about where a request may go.
	Client *httpclient.Client
	// Clock is the time of the signatures.
	Clock clock.Clock
}

// Credentials sign requests to the object store. SessionToken is only set for temporary credentials.
type Credentials struct{ AccessKeyID, SecretAccessKey, SessionToken string }

// DefaultRegion is the region used when the configuration names none.
const DefaultRegion = "us-east-1"

// maxXMLAnswer bounds the XML answers the client reads.
const maxXMLAnswer = 1 << 20

// maxListPages bounds the pages of ListParts: a thousand parts a page, MaxPartNumber parts at most.
const maxListPages = store.MaxPartNumber/1000 + 1

// Store is a bucket of an S3-compatible object store.
type Store struct {
	client    *httpclient.Client
	clock     clock.Clock
	scheme    string
	host      string // the endpoint's host[:port]
	bucket    string
	prefix    string // "" or ending in exactly one '/'
	region    string
	source    func(context.Context) (Credentials, error)
	pathStyle bool
}

// New checks the configuration and returns a store. It does not contact the endpoint; Check does.
func New(cfg Config) (*Store, error) {
	u, err := checkEndpoint(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	if berr := checkBucketName(cfg.Bucket); berr != nil {
		return nil, berr
	}
	region, err := checkRegion(cfg.Region)
	if err != nil {
		return nil, err
	}
	prefix := strings.Trim(cfg.Prefix, "/")
	if prefix != "" {
		if perr := store.ValidateKey(prefix); perr != nil {
			return nil, fmt.Errorf("the S3 prefix is not usable: %w", perr)
		}
		prefix += "/"
	}
	source := cfg.Source
	if source == nil {
		if cfg.Credentials.AccessKeyID == "" || cfg.Credentials.SecretAccessKey == "" {
			return nil, errors.New("the S3 store needs an access key ID and a secret access key")
		}
		fixed := cfg.Credentials
		source = func(context.Context) (Credentials, error) { return fixed, nil }
	}
	if cfg.Client == nil || cfg.Clock == nil {
		return nil, errors.New("the S3 store needs an HTTP client and a clock")
	}
	return &Store{
		client: cfg.Client, clock: cfg.Clock, scheme: u.Scheme, host: u.Host, bucket: cfg.Bucket, prefix: prefix,
		pathStyle: !cfg.VirtualHosted,
		region:    region, source: source,
	}, nil
}

func checkRegion(region string) (string, error) {
	if region == "" {
		return DefaultRegion, nil
	}
	if strings.ContainsFunc(region, isNotRegionByte) {
		return "", errors.New("the S3 region may only have lower-case letters, digits and '-'")
	}
	return region, nil
}

func isNotRegionByte(r rune) bool {
	ok := 'a' <= r && r <= 'z' || '0' <= r && r <= '9' || r == '-'
	return !ok
}

func checkEndpoint(endpoint string) (*url.URL, error) {
	if endpoint == "" {
		return nil, errors.New("the S3 store needs an endpoint, for example https://s3.eu-west-1.amazonaws.com")
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, errors.New("the S3 endpoint is not a URL")
	}
	switch {
	case u.Scheme != "http" && u.Scheme != "https":
		return nil, errors.New("the S3 endpoint must start with https:// or http://")
	case u.Hostname() == "":
		return nil, errors.New("the S3 endpoint has no host")
	case u.User != nil:
		return nil, errors.New("the S3 endpoint must not contain credentials")
	case u.Path != "" && u.Path != "/", u.RawQuery != "", u.Fragment != "":
		return nil, errors.New("the S3 endpoint must be only a scheme and a host, without a path or query")
	}
	return u, nil
}

// checkBucketName applies S3's bucket naming rules: 3 to 63 lower-case letters, digits, '.' and '-', starting and ending with a
// letter or digit.
func checkBucketName(b string) error {
	if b == "" {
		return errors.New("the S3 store needs a bucket")
	}
	ok := len(b) >= 3 && len(b) <= 63
	for i := 0; ok && i < len(b); i++ {
		c := b[i]
		alnum := 'a' <= c && c <= 'z' || '0' <= c && c <= '9'
		ok = alnum || (c == '.' || c == '-') && i > 0 && i < len(b)-1
	}
	if !ok || strings.Contains(b, "..") {
		return errors.New("not a valid S3 bucket name (3 to 63 lower-case letters, digits, '.' and '-', starting and ending with a letter or digit)")
	}
	return nil
}

// signer signs with the current credentials.
func (s *Store) signer(ctx context.Context) (sigv4.Signer, error) {
	c, err := s.source(ctx)
	if err != nil {
		return sigv4.Signer{}, fmt.Errorf("the object store's credentials: %w: %w", store.ErrTemporary, err)
	}
	return sigv4.Signer{Creds: sigv4.Credentials{AccessKeyID: c.AccessKeyID, SecretAccessKey: c.SecretAccessKey, SessionToken: c.SessionToken},
		Region: s.region, Service: "s3"}, nil
}

// Kind returns "s3".
func (*Store) Kind() string { return "s3" }

// Check refuses a bucket that keeps versions, and writes, reads back and deletes a small probe object.
func (s *Store) Check(ctx context.Context) error {
	if err := s.checkUnversioned(ctx); err != nil {
		return err
	}
	id, err := store.RandomHex(16)
	if err != nil {
		return err
	}
	key := store.ProbePrefix + id
	data := "store check " + key + "\n"
	sum := sha256.Sum256([]byte(data))
	if perr := s.Put(ctx, key, strings.NewReader(data), int64(len(data)), hex.EncodeToString(sum[:])); perr != nil {
		return fmt.Errorf("writing the probe object: %w", perr)
	}
	r, err := s.Open(ctx, key, 0, -1)
	if err != nil {
		return errors.Join(fmt.Errorf("reading back the probe object: %w", err), s.Delete(ctx, key))
	}
	got, err := io.ReadAll(io.LimitReader(r, int64(len(data))+1))
	err = errors.Join(err, r.Close())
	if err == nil && string(got) != data {
		err = errors.New("the probe object read back with different content")
	}
	if err != nil {
		return errors.Join(fmt.Errorf("checking the probe object: %w", err), s.Delete(ctx, key))
	}
	return s.Delete(ctx, key)
}

// checkUnversioned refuses a bucket whose versioning is on or suspended (GetBucketVersioning): there a delete only adds a marker and
// keeps the bytes as an older version, so neither the removal of an object nor the erasure of an Organization would remove them.
// Object lock can only be turned on with versioning, so a bucket that locks objects is refused too. Deleting every version is not
// built: such a bucket cannot be used.
func (s *Store) checkUnversioned(ctx context.Context) error {
	a, err := s.do(ctx, request{op: "get bucket versioning", method: http.MethodGet, query: sigv4.EncodeQuery("versioning", "")})
	if err != nil {
		return fmt.Errorf("asking whether the bucket keeps versions: %w", err)
	}
	var res struct {
		Status string `xml:"Status"`
	}
	if derr := decodeXML(a.body, &res); derr != nil {
		return errors.New("s3 get bucket versioning: the answer is not a versioning configuration")
	}
	if res.Status != "" {
		return fmt.Errorf("%w: the versioning of the bucket is %q (it must never have been turned on)", store.ErrKeepsDeleted, oneLine(res.Status, 32))
	}
	return nil
}

// Put writes a whole object in one request whose signed payload hash is the declared digest, so the object store refuses
// bytes that are not those.
func (s *Store) Put(ctx context.Context, key string, body io.Reader, size int64, sha256hex string) error {
	if cerr := checkWrite(key, size, sha256hex); cerr != nil {
		return cerr
	}
	h := http.Header{}
	h.Set("Content-Type", "application/octet-stream")
	_, err := s.do(ctx, request{op: "put object", method: http.MethodPut, key: key, body: store.Verifying(body, size, sha256hex),
		size: size, payloadHash: sha256hex, header: h})
	return err
}

func checkWrite(key string, size int64, sha256hex string) error {
	if err := store.ValidateKey(key); err != nil {
		return err
	}
	return store.CheckDeclared(size, sha256hex)
}

// CreateUpload starts a multipart upload (CreateMultipartUpload).
func (s *Store) CreateUpload(ctx context.Context, key string) (string, error) {
	if err := store.ValidateKey(key); err != nil {
		return "", err
	}
	h := http.Header{}
	h.Set("Content-Type", "application/octet-stream")
	// The checksum algorithm is chosen here, once: a store keeps the checksum of a part, and reports it when parts are listed, only
	// for an upload that was created with one.
	h.Set("X-Amz-Checksum-Algorithm", "SHA256")
	a, err := s.do(ctx, request{op: "create upload", method: http.MethodPost, key: key, query: sigv4.EncodeQuery("uploads", ""), header: h})
	if err != nil {
		return "", err
	}
	var res struct {
		UploadID string `xml:"UploadId"`
	}
	if derr := decodeXML(a.body, &res); derr != nil || res.UploadID == "" {
		return "", errors.New("s3 create upload: the answer has no upload ID")
	}
	return res.UploadID, nil
}

// UploadPart stores part n (UploadPart), checked by the object store against the declared digest. The ETag is returned
// without quotes.
func (s *Store) UploadPart(ctx context.Context, key, uploadID string, n int, body io.Reader, size int64, sha256hex string) (string, error) {
	if err := checkUploadArgs(key, uploadID); err != nil {
		return "", err
	}
	if err := store.CheckPartNumber(n); err != nil {
		return "", err
	}
	if err := store.CheckDeclared(size, sha256hex); err != nil {
		return "", err
	}
	a, err := s.do(ctx, request{
		op: "upload part " + strconv.Itoa(n), method: http.MethodPut, key: key,
		query: sigv4.EncodeQuery("partNumber", strconv.Itoa(n), "uploadId", uploadID),
		body:  store.Verifying(body, size, sha256hex), size: size, payloadHash: sha256hex, header: checksumHeader(sha256hex),
	})
	if err != nil {
		return "", err
	}
	etag := strings.Trim(a.header.Get("ETag"), `"`)
	if etag == "" {
		return "", fmt.Errorf("s3 upload part %d: the answer has no ETag", n)
	}
	return etag, nil
}

// ListParts lists the parts of an upload (ListParts), a page of a thousand at a time.
func (s *Store) ListParts(ctx context.Context, key, uploadID string) ([]store.Part, error) {
	if err := checkUploadArgs(key, uploadID); err != nil {
		return nil, err
	}
	var parts []store.Part
	marker := "0"
	for page := 0; page < maxListPages; page++ {
		a, err := s.do(ctx, request{op: "list parts", method: http.MethodGet, key: key,
			query: sigv4.EncodeQuery("max-parts", "1000", "part-number-marker", marker, "uploadId", uploadID)})
		if err != nil {
			return nil, err
		}
		var res struct {
			Truncated bool   `xml:"IsTruncated"`
			Next      string `xml:"NextPartNumberMarker"`
			Parts     []struct {
				Number int    `xml:"PartNumber"`
				ETag   string `xml:"ETag"`
				Size   int64  `xml:"Size"`
				Sum    string `xml:"ChecksumSHA256"`
			} `xml:"Part"`
		}
		if derr := decodeXML(a.body, &res); derr != nil {
			return nil, errors.New("s3 list parts: the answer is not a list of parts")
		}
		for _, p := range res.Parts {
			parts = append(parts, store.Part{Number: p.Number, ETag: strings.Trim(p.ETag, `"`), Size: p.Size, SHA256: checksumHex(p.Sum)})
		}
		if !res.Truncated {
			return parts, nil
		}
		marker = res.Next
	}
	return nil, errors.New("s3 list parts: more pages than an upload can have")
}

// CompleteUpload joins the parts into the object (CompleteMultipartUpload). If the object store no longer knows the upload
// but the object exists, an earlier attempt completed it, and this one succeeds too.
func (s *Store) CompleteUpload(ctx context.Context, key, uploadID string, parts []store.Part) error {
	if err := checkUploadArgs(key, uploadID); err != nil {
		return err
	}
	if err := store.CheckParts(parts); err != nil {
		return err
	}
	parts, err := s.withChecksums(ctx, key, uploadID, parts)
	if err != nil {
		return err
	}
	type xmlPart struct {
		PartNumber     int    `xml:"PartNumber"`
		ETag           string `xml:"ETag"`
		ChecksumSHA256 string `xml:"ChecksumSHA256,omitempty"`
	}
	doc := struct {
		XMLName xml.Name  `xml:"http://s3.amazonaws.com/doc/2006-03-01/ CompleteMultipartUpload"`
		Parts   []xmlPart `xml:"Part"`
	}{}
	for _, p := range parts {
		doc.Parts = append(doc.Parts, xmlPart{PartNumber: p.Number, ETag: `"` + strings.Trim(p.ETag, `"`) + `"`, ChecksumSHA256: checksumBase64(p.SHA256)})
	}
	body, err := xml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("s3 complete upload: %w", err)
	}
	h := http.Header{}
	h.Set("Content-Type", "application/xml")
	h.Set("If-None-Match", "*") // create only: a key that already holds an object is never replaced
	_, err = s.do(ctx, request{op: "complete upload", method: http.MethodPost, key: key, query: sigv4.EncodeQuery("uploadId", uploadID),
		bytes: body, header: h, errorIn200: true})
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrExists) {
		return s.completedEarlier(ctx, key, uploadID, err)
	}
	return err
}

// withChecksums gives every part the checksum the store holds for it when the caller did not name one: an upload created with a
// checksum algorithm is completed only with the checksum of each part, and the store lists them.
func (s *Store) withChecksums(ctx context.Context, key, uploadID string, parts []store.Part) ([]store.Part, error) {
	missing := false
	for _, p := range parts {
		missing = missing || p.SHA256 == ""
	}
	if !missing {
		return parts, nil
	}
	listed, err := s.ListParts(ctx, key, uploadID)
	if errors.Is(err, store.ErrNotFound) {
		return parts, nil // the upload is gone: the completion says so (or finds that an earlier one made the object)
	}
	if err != nil {
		return nil, err
	}
	sums := map[int]string{}
	for _, l := range listed {
		sums[l.Number] = l.SHA256
	}
	out := append([]store.Part(nil), parts...)
	for i := range out {
		if out[i].SHA256 == "" {
			out[i].SHA256 = sums[out[i].Number]
		}
	}
	return out, nil
}

// completedEarlier decides what a refused or unknown completion means: if the object is there and the upload is gone, an earlier
// attempt of this upload completed it, which is success; if the upload is still open, the object was made by something else and
// this upload did not land, which is the refusal it was.
func (s *Store) completedEarlier(ctx context.Context, key, uploadID string, refusal error) error {
	if _, serr := s.Stat(ctx, key); serr != nil {
		return refusal
	}
	if _, lerr := s.ListParts(ctx, key, uploadID); errors.Is(lerr, store.ErrNotFound) {
		return nil
	}
	return refusal
}

// AbortUpload removes an upload and its parts (AbortMultipartUpload). An unknown upload is not an error.
func (s *Store) AbortUpload(ctx context.Context, key, uploadID string) error {
	if err := checkUploadArgs(key, uploadID); err != nil {
		return err
	}
	_, err := s.do(ctx, request{op: "abort upload", method: http.MethodDelete, key: key, query: sigv4.EncodeQuery("uploadId", uploadID)})
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// Open reads length bytes of an object from offset (length < 0: to the end) with a ranged GetObject. The body streams from
// the store, so ctx must stay alive until the reader is closed.
func (s *Store) Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	if err := store.ValidateKey(key); err != nil {
		return nil, err
	}
	if offset < 0 {
		return nil, fmt.Errorf("cannot read from negative offset %d", offset)
	}
	if length == 0 {
		if _, err := s.Stat(ctx, key); err != nil {
			return nil, err
		}
		return store.EmptyReader{}, nil
	}
	h := http.Header{}
	ranged := offset > 0 || length > 0
	if ranged {
		r := "bytes=" + strconv.FormatInt(offset, 10) + "-"
		if length > 0 {
			r += strconv.FormatInt(offset+length-1, 10)
		}
		h.Set("Range", r)
	}
	a, err := s.do(ctx, request{op: "get object", method: http.MethodGet, key: key, header: h, stream: true})
	var se *Error
	if errors.As(err, &se) && se.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		return store.EmptyReader{}, nil // the offset is at or past the end
	}
	if err != nil {
		return nil, err
	}
	if a.status == http.StatusOK && ranged {
		return skipTo(a.stream, offset, length)
	}
	return a.stream, nil
}

// skipTo handles a store that ignored the range and sent the whole object: it skips to the offset and stops after length bytes.
func skipTo(body io.ReadCloser, offset, length int64) (io.ReadCloser, error) {
	if _, err := io.CopyN(io.Discard, body, offset); err != nil && !errors.Is(err, io.EOF) {
		return nil, errors.Join(fmt.Errorf("s3 get object: skipping to the offset: %w", err), body.Close())
	}
	if length > 0 {
		return struct {
			io.Reader
			io.Closer
		}{io.LimitReader(body, length), body}, nil
	}
	return body, nil
}

// Stat returns the size of an object (HeadObject).
func (s *Store) Stat(ctx context.Context, key string) (int64, error) {
	if err := store.ValidateKey(key); err != nil {
		return 0, err
	}
	a, err := s.do(ctx, request{op: "stat object", method: http.MethodHead, key: key})
	if err != nil {
		return 0, err
	}
	if a.length < 0 {
		return 0, errors.New("s3 stat object: the answer has no Content-Length")
	}
	return a.length, nil
}

// Delete removes an object (DeleteObject). A missing object is not an error.
func (s *Store) Delete(ctx context.Context, key string) error {
	if err := store.ValidateKey(key); err != nil {
		return err
	}
	_, err := s.do(ctx, request{op: "delete object", method: http.MethodDelete, key: key})
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// checkUploadArgs checks a key and an upload ID given back by a caller. S3 upload IDs are opaque, so only their length and
// characters are checked.
func checkUploadArgs(key, uploadID string) error {
	if err := store.ValidateKey(key); err != nil {
		return err
	}
	if uploadID == "" || len(uploadID) > 1024 {
		return errors.New("not an S3 upload ID")
	}
	for i := 0; i < len(uploadID); i++ {
		if c := uploadID[i]; c <= ' ' || c >= 0x7f {
			return errors.New("not an S3 upload ID")
		}
	}
	return nil
}

var (
	_ store.Store     = (*Store)(nil)
	_ store.Presigner = (*Store)(nil)
)

// checksumHex turns the base64 SHA-256 an object store reports into lower-case hex; anything else is no digest.
func checksumHex(b64 string) string {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) != sha256.Size {
		return ""
	}
	return hex.EncodeToString(raw)
}

// checksumHeader asks the object store to keep the SHA-256 of what it receives (the digest is the declared one, so the store
// refuses other bytes and reports this one back when the parts are listed).
// checksumBase64 is the checksum as the API writes it (base64 of the raw digest), or empty for a digest that is not 64 hex digits.
func checksumBase64(sha256hex string) string {
	raw, err := hex.DecodeString(sha256hex)
	if err != nil || len(raw) != sha256.Size {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func checksumHeader(sha256hex string) http.Header {
	h := http.Header{}
	if raw, err := hex.DecodeString(sha256hex); err == nil {
		h.Set("X-Amz-Checksum-Sha256", base64.StdEncoding.EncodeToString(raw))
	}
	return h
}

var (
	_ store.Lister       = (*Store)(nil)
	_ store.UploadLister = (*Store)(nil)
	_ store.Clocked      = (*Store)(nil)
)

// ServerTime is the time the object store gives in the Date header of its answer to a request for the bucket.
func (s *Store) ServerTime(ctx context.Context) (time.Time, error) {
	a, err := s.do(ctx, request{op: "head bucket", method: http.MethodHead})
	if err != nil {
		return time.Time{}, err
	}
	at, perr := http.ParseTime(a.header.Get("Date"))
	if perr != nil {
		return time.Time{}, fmt.Errorf("s3 head bucket: the answer has no usable Date header: %w", perr)
	}
	return at, nil
}

// List lists the objects whose keys start with prefix, in key order, after a key, at most limit of them (ListObjectsV2, one page).
func (s *Store) List(ctx context.Context, prefix, after string, limit int) ([]store.Entry, error) {
	if limit < 1 || limit > 1000 {
		return nil, fmt.Errorf("a page of %d objects is not 1..1000", limit)
	}
	q := []string{"list-type", "2", "max-keys", strconv.Itoa(limit), "prefix", s.prefix + prefix}
	if after != "" {
		q = append(q, "start-after", s.prefix+after)
	}
	a, err := s.do(ctx, request{op: "list objects", method: http.MethodGet, query: sigv4.EncodeQuery(q...)})
	if err != nil {
		return nil, err
	}
	var res struct {
		Contents []struct {
			Key  string `xml:"Key"`
			Size int64  `xml:"Size"`
			At   string `xml:"LastModified"`
		} `xml:"Contents"`
	}
	if derr := decodeXML(a.body, &res); derr != nil {
		return nil, errors.New("s3 list objects: the answer is not a list of objects")
	}
	out := make([]store.Entry, 0, len(res.Contents))
	for _, c := range res.Contents {
		at, perr := time.Parse(time.RFC3339, c.At)
		if perr != nil {
			return nil, fmt.Errorf("s3 list objects: the time %q of %q: %w", c.At, c.Key, perr)
		}
		out = append(out, store.Entry{Key: strings.TrimPrefix(c.Key, s.prefix), Size: c.Size, ModTime: at})
	}
	return out, nil
}

// ListUploads lists the multipart uploads in progress under the prefix (ListMultipartUploads), a page at a time.
func (s *Store) ListUploads(ctx context.Context, prefix, afterKey, afterID string, limit int) ([]store.Upload, error) {
	if limit < 1 || limit > 1000 {
		return nil, fmt.Errorf("a page of %d uploads is not 1..1000", limit)
	}
	q := []string{"uploads", "", "max-uploads", strconv.Itoa(limit), "prefix", s.prefix + prefix}
	if afterKey != "" {
		q = append(q, "key-marker", s.prefix+afterKey)
		if afterID != "" {
			q = append(q, "upload-id-marker", afterID)
		}
	}
	a, err := s.do(ctx, request{op: "list uploads", method: http.MethodGet, query: sigv4.EncodeQuery(q...)})
	if err != nil {
		return nil, err
	}
	var res struct {
		Uploads []struct {
			Key       string `xml:"Key"`
			UploadID  string `xml:"UploadId"`
			Initiated string `xml:"Initiated"`
		} `xml:"Upload"`
	}
	if derr := decodeXML(a.body, &res); derr != nil {
		return nil, errors.New("s3 list uploads: the answer is not a list of uploads")
	}
	out := make([]store.Upload, 0, len(res.Uploads))
	for _, u := range res.Uploads {
		at, perr := time.Parse(time.RFC3339, u.Initiated)
		if perr != nil {
			return nil, fmt.Errorf("s3 list uploads: the time %q of %q: %w", u.Initiated, u.Key, perr)
		}
		out = append(out, store.Upload{Key: strings.TrimPrefix(u.Key, s.prefix), ID: u.UploadID, Initiated: at})
	}
	return out, nil
}
