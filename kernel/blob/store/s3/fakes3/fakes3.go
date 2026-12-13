// Package fakes3 is a small in-memory S3 server for tests, as an http.Handler. It checks every request's signature the way S3
// does (recomputing it from what arrived, for a request signed with a header and for one signed in its query string), the
// signed payload hash against the body, the signed content length, the expiry of a presigned URL, and implements the
// operations the s3 store uses, including EntityTooSmall and InvalidPart when a multipart upload is completed, paged listing of
// parts and ranged reads. It is itself tested against the signing rules (fakes3_test.go), so a store that passes against it has
// been held to them.
package fakes3

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// Config says who the fake is.
type Config struct {
	Clock       clock.Clock
	Bucket      string
	Credentials sigv4.Credentials
	// IgnoreRange makes the fake answer a ranged read with the whole object, as a few stores do.
	IgnoreRange bool
	// IgnoreConditional makes the fake overwrite an object on a completion that says If-None-Match: *, as a store that does not
	// know conditional writes would.
	IgnoreConditional bool
}

// Server is the fake. Its methods may be called while it serves.
type Server struct {
	cfg     Config
	objects map[string][]byte
	written map[string]time.Time
	uploads map[string]*upload
	hook    func(w http.ResponseWriter, r *http.Request) bool
	errs    []error
	emu     sync.Mutex // guards errs
	mu      sync.Mutex
	nextID  int
	reqs    int
	// versioning is the bucket's versioning state: "" (never turned on), "Enabled" or "Suspended".
	versioning string
}

type upload struct {
	parts map[int][]byte
	sums  map[int]string // the base64 SHA-256 the client asked to have kept, by part
	key   string
	// alg is the checksum algorithm the upload was created with ("SHA256" or none). As in the real service, a part checksum is
	// accepted, kept and listed only for an upload created with one, and such an upload is completed only with each part's checksum.
	alg   string
	begun time.Time
}

// New returns a fake with no objects.
func New(cfg Config) *Server {
	return &Server{cfg: cfg, objects: map[string][]byte{}, written: map[string]time.Time{}, uploads: map[string]*upload{}}
}

// SetVersioning sets the bucket's versioning state as the service reports it: "" (never turned on), "Enabled" or "Suspended". The
// fake keeps no old versions; it only answers what the bucket says.
func (s *Server) SetVersioning(status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.versioning = status
}

// SetHook installs a function that sees every correctly signed request first and may answer it instead (return true).
func (s *Server) SetHook(h func(w http.ResponseWriter, r *http.Request) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hook = h
}

// Requests is how many requests the server has seen.
func (s *Server) Requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reqs
}

// Objects returns a copy of the keys and sizes of the objects held.
func (s *Server) Objects() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]int, len(s.objects))
	for k, v := range s.objects {
		out[k] = len(v)
	}
	return out
}

// Object returns a copy of the bytes of an object.
func (s *Server) Object(key string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.objects[key]
	return append([]byte(nil), b...), ok
}

// Corrupt flips a bit of a stored object, for a test of what reading does with damage.
func (s *Server) Corrupt(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.objects[key]
	if ok && len(b) > 0 {
		b[len(b)/2] ^= 1
	}
	return ok
}

// OpenUploads is how many multipart uploads are in progress.
func (s *Server) OpenUploads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.uploads)
}

// WriteErrors are the errors the fake met writing its answers (a client that went away); a test may look at them.
func (s *Server) WriteErrors() []error {
	s.emu.Lock()
	defer s.emu.Unlock()
	return append([]error(nil), s.errs...)
}

// say writes an answer body and keeps the error, if any.
func (s *Server) say(w io.Writer, b []byte) {
	if _, err := w.Write(b); err != nil {
		s.emu.Lock()
		s.errs = append(s.errs, err)
		s.emu.Unlock()
	}
}

type errorDocument struct {
	XMLName   xml.Name `xml:"Error"`
	Code      string   `xml:"Code"`
	Message   string   `xml:"Message"`
	RequestID string   `xml:"RequestId"`
}

func (s *Server) xmlError(w http.ResponseWriter, status int, code, msg string) {
	b, err := xml.Marshal(errorDocument{Code: code, Message: msg, RequestID: "REQ123"})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	s.say(w, b)
}

// ServeHTTP checks the signature and answers.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	s.mu.Lock()
	s.reqs++
	hook := s.hook
	s.mu.Unlock()
	if err != nil {
		s.xmlError(w, http.StatusBadRequest, "IncompleteBody", "could not read the body")
		return
	}
	w.Header().Set("Date", s.cfg.Clock.Now().UTC().Format(http.TimeFormat))
	if status, code, msg := s.authorise(r, body); code != "" {
		s.xmlError(w, status, code, msg)
		return
	}
	if hook != nil && hook(w, r) {
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/"+s.cfg.Bucket)
	if !ok {
		s.xmlError(w, http.StatusNotFound, "NoSuchBucket", "The specified bucket does not exist")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.route(w, r, strings.TrimPrefix(rest, "/"), body)
}

func (s *Server) route(w http.ResponseWriter, r *http.Request, key string, body []byte) {
	q := r.URL.Query()
	switch {
	case key == "" && r.Method == http.MethodHead:
		w.WriteHeader(http.StatusOK)
	case key == "" && r.Method == http.MethodGet && q.Get("list-type") == "2":
		s.list(w, q)
	case key == "" && r.Method == http.MethodGet && q.Has("uploads"):
		s.listUploads(w, q)
	case key == "" && r.Method == http.MethodGet && q.Has("versioning"):
		s.reply(w, versioningConfiguration{Status: s.versioning}) // route runs with s.mu held
	case q.Has("uploads") || q.Has("uploadId"):
		s.routeUpload(w, r, key, body)
	default:
		s.routeObject(w, r, key, body)
	}
}

// routeUpload serves the requests of a multipart upload.
func (s *Server) routeUpload(w http.ResponseWriter, r *http.Request, key string, body []byte) {
	q := r.URL.Query()
	id := q.Get("uploadId")
	switch {
	case r.Method == http.MethodPost && q.Has("uploads"):
		s.create(w, r, key)
	case r.Method == http.MethodPut && id != "":
		s.putPart(w, r, id, key, q.Get("partNumber"), body)
	case r.Method == http.MethodGet && id != "":
		s.listParts(w, id, key, q.Get("part-number-marker"), q.Get("max-parts"))
	case r.Method == http.MethodPost && id != "":
		s.complete(w, r, id, key, body)
	case r.Method == http.MethodDelete && id != "":
		s.abort(w, id)
	default:
		s.routeObject(w, r, key, body)
	}
}

// routeObject serves the requests of a whole object.
func (s *Server) routeObject(w http.ResponseWriter, r *http.Request, key string, body []byte) {
	switch r.Method {
	case http.MethodPut:
		s.objects[key] = body
		s.written[key] = s.cfg.Clock.Now()
		w.Header().Set("ETag", `"`+etag(body)+`"`)
	case http.MethodGet, http.MethodHead:
		s.get(w, r, key)
	case http.MethodDelete:
		delete(s.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		s.xmlError(w, http.StatusBadRequest, "NotImplemented", r.Method+" "+r.URL.RawQuery)
	}
}

func (s *Server) create(w http.ResponseWriter, r *http.Request, key string) {
	alg := strings.ToUpper(r.Header.Get("X-Amz-Checksum-Algorithm"))
	if alg != "" && alg != "SHA256" {
		s.xmlError(w, http.StatusBadRequest, "InvalidRequest", "Checksum algorithm provided is unsupported.")
		return
	}
	s.nextID++
	id := fmt.Sprintf("up/%d+x=y", s.nextID) // an ID with characters that need escaping in a query string
	s.uploads[id] = &upload{key: key, parts: map[int][]byte{}, sums: map[int]string{}, alg: alg, begun: s.cfg.Clock.Now()}
	doc := struct {
		XMLName  xml.Name `xml:"InitiateMultipartUploadResult"`
		Bucket   string   `xml:"Bucket"`
		UploadID string   `xml:"UploadId"`
	}{Bucket: s.cfg.Bucket, UploadID: id}
	s.reply(w, doc)
}

// reply writes a document as the answer.
// versioningConfiguration is the answer to GetBucketVersioning; a bucket whose versioning was never turned on has no status.
type versioningConfiguration struct {
	XMLName xml.Name `xml:"VersioningConfiguration"`
	Status  string   `xml:"Status,omitempty"`
}

func (s *Server) reply(w http.ResponseWriter, doc any) {
	b, err := xml.Marshal(doc)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	s.say(w, b)
}

func (s *Server) lookup(w http.ResponseWriter, id, key string) *upload {
	up := s.uploads[id]
	if up == nil || up.key != key {
		s.xmlError(w, http.StatusNotFound, "NoSuchUpload", "The specified upload does not exist.")
		return nil
	}
	return up
}

func (s *Server) putPart(w http.ResponseWriter, r *http.Request, id, key, number string, body []byte) {
	up := s.lookup(w, id, key)
	if up == nil {
		return
	}
	n, err := strconv.Atoi(number)
	if err != nil || n < 1 || n > store.MaxPartNumber {
		s.xmlError(w, http.StatusBadRequest, "InvalidArgument", "Part number must be an integer between 1 and 10000")
		return
	}
	if want := r.Header.Get("X-Amz-Checksum-Sha256"); want != "" {
		if up.alg == "" {
			s.xmlError(w, http.StatusBadRequest, "InvalidRequest", "Checksum Type mismatch occurred, expected checksum Type: null, actual checksum Type: sha256")
			return
		}
		sum := sha256.Sum256(body)
		if want != base64.StdEncoding.EncodeToString(sum[:]) {
			s.xmlError(w, http.StatusBadRequest, "BadDigest", "The SHA256 you specified did not match the calculated checksum.")
			return
		}
		up.sums[n] = want
	}
	up.parts[n] = body
	w.Header().Set("ETag", `"`+etag(body)+`"`)
}

func (s *Server) listParts(w http.ResponseWriter, id, key, marker, maxParts string) {
	up := s.lookup(w, id, key)
	if up == nil {
		return
	}
	after, err := strconv.Atoi(marker)
	if err != nil {
		after = 0
	}
	limit, err := strconv.Atoi(maxParts)
	if err != nil || limit < 1 || limit > 1000 {
		limit = 1000
	}
	var numbers []int
	for n := range up.parts {
		if n > after {
			numbers = append(numbers, n)
		}
	}
	sort.Ints(numbers)
	truncated := len(numbers) > limit
	if truncated {
		numbers = numbers[:limit]
	}
	type listedPart struct {
		Number int    `xml:"PartNumber"`
		ETag   string `xml:"ETag"`
		Size   int    `xml:"Size"`
		Sum    string `xml:"ChecksumSHA256,omitempty"`
	}
	doc := struct {
		XMLName   xml.Name     `xml:"ListPartsResult"`
		Next      int          `xml:"NextPartNumberMarker,omitempty"`
		Parts     []listedPart `xml:"Part"`
		Truncated bool         `xml:"IsTruncated"`
	}{Truncated: truncated}
	for _, n := range numbers {
		doc.Parts = append(doc.Parts, listedPart{Number: n, ETag: `"` + etag(up.parts[n]) + `"`, Size: len(up.parts[n]), Sum: up.sums[n]}) // only an upload created with an algorithm has sums, so none is listed for another
	}
	if truncated {
		doc.Next = numbers[len(numbers)-1]
	}
	s.reply(w, doc)
}

func (s *Server) complete(w http.ResponseWriter, r *http.Request, id, key string, body []byte) {
	up := s.lookup(w, id, key)
	if up == nil {
		return
	}
	if _, exists := s.objects[key]; exists && r.Header.Get("If-None-Match") == "*" && !s.cfg.IgnoreConditional {
		s.xmlError(w, http.StatusPreconditionFailed, "PreconditionFailed", "At least one of the pre-conditions you specified did not hold")
		return
	}
	var doc struct {
		Parts []completedPart `xml:"Part"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil || len(doc.Parts) == 0 {
		s.xmlError(w, http.StatusBadRequest, "MalformedXML", "bad completion document")
		return
	}
	whole, ok := s.assemble(w, up, doc.Parts)
	if !ok {
		return
	}
	s.objects[key] = whole
	s.written[key] = s.cfg.Clock.Now()
	delete(s.uploads, id)
	s.reply(w, struct {
		XMLName xml.Name `xml:"CompleteMultipartUploadResult"`
		ETag    string   `xml:"ETag"`
	}{ETag: fmt.Sprintf(`"x-%d"`, len(doc.Parts))})
}

func (s *Server) abort(w http.ResponseWriter, id string) {
	if s.uploads[id] == nil {
		s.xmlError(w, http.StatusNotFound, "NoSuchUpload", "The specified upload does not exist.")
		return
	}
	delete(s.uploads, id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, key string) {
	data, ok := s.objects[key]
	if !ok {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		s.xmlError(w, http.StatusNotFound, "NoSuchKey", "The specified key does not exist.")
		return
	}
	status := http.StatusOK
	if rg := r.Header.Get("Range"); rg != "" && !s.cfg.IgnoreRange {
		from, to, ok := parseRange(rg, int64(len(data)))
		if !ok {
			s.xmlError(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange", "The requested range is not satisfiable")
			return
		}
		data, status = data[from:to], http.StatusPartialContent
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	if r.Method == http.MethodGet {
		s.say(w, data)
	}
}

func parseRange(h string, size int64) (from, to int64, ok bool) {
	spec, ok1 := strings.CutPrefix(h, "bytes=")
	a, b, ok2 := strings.Cut(spec, "-")
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	from, err := strconv.ParseInt(a, 10, 64)
	if err != nil || from >= size {
		return 0, 0, false
	}
	to = size
	if b != "" {
		end, err := strconv.ParseInt(b, 10, 64)
		if err != nil || end < from {
			return 0, 0, false
		}
		to = min(end+1, size)
	}
	return from, to, true
}

// etag is what the fake calls the ETag of some bytes: opaque to the store, as the ETag of an object store is.
func etag(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// authorise recomputes the signature from what arrived and returns what is wrong, if anything.
func (s *Server) authorise(r *http.Request, body []byte) (status int, code, msg string) {
	if r.URL.Query().Has("X-Amz-Signature") {
		return s.authorisePresigned(r, body)
	}
	return s.authoriseHeader(r, body)
}

func (*Server) checkBody(r *http.Request, body []byte) (code, msg string) {
	declared := r.Header.Get("X-Amz-Content-Sha256")
	if declared != "" && declared != "UNSIGNED-PAYLOAD" {
		sum := sha256.Sum256(body)
		if declared != hex.EncodeToString(sum[:]) {
			return "XAmzContentSHA256Mismatch", "The provided 'x-amz-content-sha256' header does not match what was computed."
		}
	}
	if cl := r.Header.Get("Content-Length"); cl != "" && cl != strconv.Itoa(len(body)) {
		return "IncompleteBody", "You did not provide the number of bytes specified by the Content-Length HTTP header."
	}
	return "", ""
}

func (s *Server) authoriseHeader(r *http.Request, body []byte) (int, string, string) {
	m := parseAuthorization(r.Header.Get("Authorization"))
	if m == nil {
		return http.StatusForbidden, "AccessDenied", "missing or malformed Authorization header"
	}
	if m.key != s.cfg.Credentials.AccessKeyID {
		return http.StatusForbidden, "InvalidAccessKeyId", "unknown access key"
	}
	if code, msg := s.checkBody(r, body); code != "" {
		return http.StatusBadRequest, code, msg
	}
	when, err := time.Parse(sigv4.DateFormat, r.Header.Get("X-Amz-Date"))
	if err != nil || when.Format("20060102") != m.day {
		return http.StatusForbidden, "AccessDenied", "bad X-Amz-Date"
	}
	if d := s.cfg.Clock.Now().Sub(when); d > 15*time.Minute || d < -15*time.Minute {
		return http.StatusForbidden, "RequestTimeTooSkewed", "The difference between the request time and the current time is too large."
	}
	for _, need := range []string{"host", "x-amz-date", "x-amz-content-sha256"} {
		if !contains(m.signed, need) {
			return http.StatusForbidden, "AccessDenied", "SignedHeaders lacks " + need
		}
	}
	payload := r.Header.Get("X-Amz-Content-Sha256")
	clone := s.clone(r, m.signed)
	sg := sigv4.Signer{Creds: s.creds(r.Header.Get("X-Amz-Security-Token")), Region: m.region, Service: "s3"}.Sign(clone, payload, when)
	if sg.Signature != m.signature || sg.SignedHeaders != strings.Join(m.signed, ";") {
		return http.StatusForbidden, "SignatureDoesNotMatch", "The request signature we calculated does not match the signature you provided."
	}
	return 0, "", ""
}

func (s *Server) authorisePresigned(r *http.Request, body []byte) (int, string, string) {
	q := r.URL.Query()
	cred := strings.Split(q.Get("X-Amz-Credential"), "/")
	if q.Get("X-Amz-Algorithm") != sigv4.Algorithm || len(cred) != 5 || cred[0] != s.cfg.Credentials.AccessKeyID {
		return http.StatusForbidden, "AccessDenied", "bad credential"
	}
	when, err := time.Parse(sigv4.DateFormat, q.Get("X-Amz-Date"))
	secs, err2 := strconv.Atoi(q.Get("X-Amz-Expires"))
	if err != nil || err2 != nil || secs < 1 || time.Duration(secs)*time.Second > sigv4.MaxPresignExpiry {
		return http.StatusForbidden, "AccessDenied", "bad date or expiry"
	}
	now := s.cfg.Clock.Now()
	if now.Before(when.Add(-15*time.Minute)) || now.After(when.Add(time.Duration(secs)*time.Second)) {
		return http.StatusForbidden, "AccessDenied", "Request has expired"
	}
	if code, msg := s.checkBody(r, body); code != "" {
		return http.StatusBadRequest, code, msg
	}
	signed := strings.Split(q.Get("X-Amz-SignedHeaders"), ";")
	payload := "UNSIGNED-PAYLOAD"
	if contains(signed, "x-amz-content-sha256") {
		payload = r.Header.Get("X-Amz-Content-Sha256")
	}
	clone := s.clone(r, signed)
	for _, name := range []string{"X-Amz-Algorithm", "X-Amz-Credential", "X-Amz-Date", "X-Amz-Expires", "X-Amz-SignedHeaders", "X-Amz-Signature", "X-Amz-Security-Token"} {
		qq := clone.URL.Query()
		qq.Del(name)
		clone.URL.RawQuery = qq.Encode()
	}
	sg := sigv4.Signer{Creds: s.creds(q.Get("X-Amz-Security-Token")), Region: cred[2], Service: "s3"}.
		Presign(clone, payload, when, time.Duration(secs)*time.Second)
	if sg.Signature != q.Get("X-Amz-Signature") || sg.SignedHeaders != strings.Join(signed, ";") {
		return http.StatusForbidden, "SignatureDoesNotMatch", "The request signature we calculated does not match the signature you provided."
	}
	return 0, "", ""
}

func (s *Server) creds(token string) sigv4.Credentials {
	c := s.cfg.Credentials
	c.SessionToken = token
	return c
}

// clone rebuilds the request as it was signed: the same address, and only the signed headers.
func (*Server) clone(r *http.Request, signed []string) *http.Request {
	u := *r.URL
	u.Scheme, u.Host = "http", r.Host
	c := &http.Request{Method: r.Method, URL: &u, Header: http.Header{}, Host: r.Host}
	for _, h := range signed {
		if h != "host" && h != "x-amz-date" {
			c.Header[http.CanonicalHeaderKey(h)] = r.Header.Values(h)
		}
	}
	return c
}

type authorization struct {
	key, day, region, signature string
	signed                      []string
}

func parseAuthorization(h string) *authorization {
	rest, ok := strings.CutPrefix(h, sigv4.Algorithm+" ")
	if !ok {
		return nil
	}
	fields := map[string]string{}
	for _, part := range strings.Split(rest, ", ") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return nil
		}
		fields[k] = v
	}
	cred := strings.Split(fields["Credential"], "/")
	if len(cred) != 5 || cred[3] != "s3" || cred[4] != "aws4_request" || fields["Signature"] == "" || fields["SignedHeaders"] == "" {
		return nil
	}
	return &authorization{key: cred[0], day: cred[1], region: cred[2], signature: fields["Signature"], signed: strings.Split(fields["SignedHeaders"], ";")}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// list answers ListObjectsV2 in key order, one page.
func (s *Server) list(w http.ResponseWriter, q url.Values) {
	var keys []string
	for k := range s.objects {
		if strings.HasPrefix(k, q.Get("prefix")) && k > q.Get("start-after") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if n, err := strconv.Atoi(q.Get("max-keys")); err == nil && len(keys) > n {
		keys = keys[:n]
	}
	type content struct {
		Key  string `xml:"Key"`
		Size int    `xml:"Size"`
		At   string `xml:"LastModified"`
	}
	doc := struct {
		XMLName  xml.Name  `xml:"ListBucketResult"`
		Contents []content `xml:"Contents"`
	}{}
	for _, k := range keys {
		doc.Contents = append(doc.Contents, content{Key: k, Size: len(s.objects[k]), At: s.written[k].UTC().Format(time.RFC3339)})
	}
	s.reply(w, doc)
}

// listUploads is ListMultipartUploads: the uploads in progress under a prefix, in the order of their keys and then their IDs, a page
// at a time after the markers.
func (s *Server) listUploads(w http.ResponseWriter, q url.Values) {
	limit, err := strconv.Atoi(q.Get("max-uploads"))
	if err != nil || limit < 1 || limit > 1000 {
		limit = 1000
	}
	type entry struct{ key, id string }
	var all []entry
	for id, up := range s.uploads {
		if strings.HasPrefix(up.key, q.Get("prefix")) {
			all = append(all, entry{up.key, id})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].key != all[j].key {
			return all[i].key < all[j].key
		}
		return all[i].id < all[j].id
	})
	km, im := q.Get("key-marker"), q.Get("upload-id-marker")
	var page []entry
	for _, e := range all {
		if km != "" && (e.key < km || e.key == km && (im == "" || e.id <= im)) {
			continue
		}
		page = append(page, e)
	}
	truncated := len(page) > limit
	if truncated {
		page = page[:limit]
	}
	type listed struct {
		Key       string `xml:"Key"`
		UploadID  string `xml:"UploadId"`
		Initiated string `xml:"Initiated"`
	}
	doc := struct {
		XMLName   xml.Name `xml:"ListMultipartUploadsResult"`
		Truncated bool     `xml:"IsTruncated"`
		Uploads   []listed `xml:"Upload"`
	}{Truncated: truncated}
	for _, e := range page {
		doc.Uploads = append(doc.Uploads, listed{Key: e.key, UploadID: e.id, Initiated: s.uploads[e.id].begun.UTC().Format(time.RFC3339)})
	}
	s.reply(w, doc)
}

// checksumRefused is the answer S3 gives to a completion whose checksums do not fit the way the upload was created.
func (s *Server) checksumRefused(w http.ResponseWriter, alg string, part int) {
	s.xmlError(w, http.StatusBadRequest, "InvalidRequest", fmt.Sprintf("The upload was created using a %s checksum. The complete request must include the checksum for each part. It was missing for part %d in the request.", strings.ToLower(alg), part))
}

// completedPart is a part as a completion names it.
type completedPart struct {
	ETag           string
	PartNumber     int
	ChecksumSHA256 string
}

// assemble checks the parts a completion names against the upload, as S3 does, and joins them; it has answered the request when it
// says false.
func (s *Server) assemble(w http.ResponseWriter, up *upload, parts []completedPart) ([]byte, bool) {
	var whole []byte
	for i, p := range parts {
		data, ok := up.parts[p.PartNumber]
		switch {
		case !ok || `"`+etag(data)+`"` != p.ETag:
			s.xmlError(w, http.StatusBadRequest, "InvalidPart", "One or more of the specified parts could not be found.")
			return nil, false
		case up.alg != "" && p.ChecksumSHA256 != up.sums[p.PartNumber] || up.alg == "" && p.ChecksumSHA256 != "":
			s.checksumRefused(w, up.alg, p.PartNumber)
			return nil, false
		case i < len(parts)-1 && len(data) < store.MinPartSize:
			s.xmlError(w, http.StatusBadRequest, "EntityTooSmall", "Your proposed upload is smaller than the minimum allowed object size.")
			return nil, false
		}
		whole = append(whole, data...)
	}
	return whole, true
}
