// Package sigv4 signs requests with AWS Signature Version 4, as described in
// "Create a signed AWS API request" in the IAM user guide and in "Signature
// Calculations for the Authorization Header" and "Authenticating Requests:
// Using Query Parameters" in the S3 API reference. It signs a request with
// an Authorization header (Sign) and makes a short-lived URL that carries
// its own signature (Presign). It uses the standard library only (no cloud
// SDK), and the time is always passed in so a test can hold it still.
package sigv4

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// Algorithm is the signing algorithm named in every Authorization header and string to sign.
	Algorithm = "AWS4-HMAC-SHA256"
	// DateFormat is the layout of X-Amz-Date.
	DateFormat = "20060102T150405Z"
	// EmptySHA256 is the hex SHA-256 of no bytes.
	EmptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// Credentials are an access key pair and, for temporary credentials, the session token and when they end. Printed or logged they
// say nothing of their values.
type Credentials struct {
	AccessKeyID, SecretAccessKey, SessionToken string
	// Expires is when temporary credentials end; zero for a saved key.
	Expires time.Time
}

const redacted = "[AWS credentials]"

// String says that these are credentials and nothing of them.
func (Credentials) String() string { return redacted }

// GoString is String, for %#v.
func (Credentials) GoString() string { return redacted }

// LogValue is String, for a structured log.
func (Credentials) LogValue() slog.Value { return slog.StringValue(redacted) }

// Signer signs requests for one service in one region.
type Signer struct {
	Creds   Credentials
	Region  string
	Service string // "s3"
}

// Signature is the pieces of one signing, kept for tests.
type Signature struct {
	CanonicalRequest string
	StringToSign     string
	SignedHeaders    string
	Signature        string
}

// Sign adds X-Amz-Date (and X-Amz-Security-Token for temporary credentials)
// to req and then its Authorization header. payloadHash is the hex SHA-256
// of the body; for S3 the caller also sends it as X-Amz-Content-Sha256.
// Every header already in req.Header is signed, along with Host; headers the
// transport adds later (User-Agent, Content-Length, Accept-Encoding) are not.
func (s Signer) Sign(req *http.Request, payloadHash string, at time.Time) Signature {
	now := at.UTC()
	amzDate := now.Format(DateFormat)
	req.Header.Set("X-Amz-Date", amzDate)
	if s.Creds.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", s.Creds.SessionToken)
	}
	req.Header.Del("Authorization")

	headers, signed := canonicalHeaders(req, false)
	canonical := strings.Join([]string{
		req.Method,
		canonicalURI(req.URL),
		CanonicalQuery(req.URL.RawQuery),
		headers,
		signed,
		payloadHash,
	}, "\n")

	day := now.Format("20060102")
	scope := day + "/" + s.Region + "/" + s.Service + "/aws4_request"
	toSign := Algorithm + "\n" + amzDate + "\n" + scope + "\n" + HexSHA256([]byte(canonical))

	sig := Signing(s.Creds.SecretAccessKey, day, s.Region, s.Service, toSign)

	req.Header.Set("Authorization", Algorithm+" Credential="+s.Creds.AccessKeyID+"/"+scope+
		", SignedHeaders="+signed+", Signature="+sig)
	return Signature{CanonicalRequest: canonical, StringToSign: toSign, SignedHeaders: signed, Signature: sig}
}

// canonicalHeaders returns the canonical header block (each "name:value\n",
// sorted by lower-case name) and the signed header list.
func canonicalHeaders(req *http.Request, withLength bool) (string, string) {
	vals := map[string][]string{}
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	vals["host"] = []string{host}
	for name, vs := range req.Header {
		lname := strings.ToLower(name)
		switch lname {
		case "authorization", "user-agent", "accept-encoding", "host":
			continue
		case "content-length":
			if !withLength {
				continue
			}
		}
		for _, v := range vs {
			vals[lname] = append(vals[lname], trimHeaderValue(v))
		}
	}
	names := make([]string, 0, len(vals))
	for n := range vals {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		b.WriteString(n)
		b.WriteByte(':')
		b.WriteString(strings.Join(vals[n], ","))
		b.WriteByte('\n')
	}
	return b.String(), strings.Join(names, ";")
}

// trimHeaderValue trims a header value and collapses runs of spaces, as
// SigV4 requires.
func trimHeaderValue(v string) string {
	return strings.Join(strings.Fields(v), " ")
}

// canonicalURI is the request path as sent, which the S3 client builds
// already URI-encoded once (S3 does not encode it a second time).
func canonicalURI(u *url.URL) string {
	p := u.EscapedPath()
	if p == "" {
		return "/"
	}
	return p
}

// CanonicalQuery sorts the query parameters by name, then value, and
// encodes both per SigV4 (a parameter without a value gets "=").
func CanonicalQuery(raw string) string {
	if raw == "" {
		return ""
	}
	type kv struct{ k, v string }
	var params []kv
	for _, part := range strings.Split(raw, "&") {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		if uk, err := url.QueryUnescape(k); err == nil {
			k = uk
		}
		if uv, err := url.QueryUnescape(v); err == nil {
			v = uv
		}
		params = append(params, kv{URIEncode(k, true), URIEncode(v, true)})
	}
	sort.Slice(params, func(i, j int) bool {
		if params[i].k != params[j].k {
			return params[i].k < params[j].k
		}
		return params[i].v < params[j].v
	})
	out := make([]string, len(params))
	for i, p := range params {
		out[i] = p.k + "=" + p.v
	}
	return strings.Join(out, "&")
}

// URIEncode encodes s per SigV4: the unreserved characters A-Z a-z 0-9
// '-' '.' '_' '~' are kept, everything else becomes %XX in upper-case hex.
// '/' is kept unless encodeSlash is set.
func URIEncode(s string, encodeSlash bool) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9',
			c == '-', c == '.', c == '_', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}

// EncodeQuery builds a query string from name/value pairs with the SigV4
// encoding, so what is sent is exactly what is signed.
func EncodeQuery(pairs ...string) string {
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, URIEncode(pairs[i], true)+"="+URIEncode(pairs[i+1], true))
	}
	return strings.Join(parts, "&")
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

// HexSHA256 is the SHA-256 of b in lower-case hex.
func HexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Signing derives the signing key for the day (YYYYMMDD), region and service
// from the secret access key and signs the string to sign with it: the last
// step of Signature Version 4, in hex.
func Signing(secret, day, region, service, stringToSign string) string {
	key := hmacSHA256([]byte("AWS4"+secret), day)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, service)
	key = hmacSHA256(key, "aws4_request")
	return hex.EncodeToString(hmacSHA256(key, stringToSign))
}

// Scope is the credential scope: day/region/service/aws4_request.
func Scope(day, region, service string) string {
	return day + "/" + region + "/" + service + "/aws4_request"
}

// MaxPresignExpiry is the longest a presigned URL may live: seven days, the most S3 accepts.
const MaxPresignExpiry = 7 * 24 * time.Hour

// Presign turns req into a request authorised by its query string: the algorithm, the credential, the date, the
// lifetime, the signed header names and the signature are added to the URL, so whoever holds the URL can send the request
// (with the headers that were signed, and no others that matter) until it expires. The headers in req.Header (and Host) are
// the signed ones; add nothing to req.Header that the holder of the URL will not send. payloadHash is the hex SHA-256 the
// body must have, or "UNSIGNED-PAYLOAD" when the body is not bound.
func (s Signer) Presign(req *http.Request, payloadHash string, at time.Time, expires time.Duration) Signature {
	now := at.UTC()
	amzDate := now.Format(DateFormat)
	day := now.Format("20060102")
	scope := Scope(day, s.Region, s.Service)
	req.Header.Del("Authorization")

	headers, signed := canonicalHeaders(req, true)
	q := req.URL.Query()
	q.Set("X-Amz-Algorithm", Algorithm)
	q.Set("X-Amz-Credential", s.Creds.AccessKeyID+"/"+scope)
	q.Set("X-Amz-Date", amzDate)
	q.Set("X-Amz-Expires", strconv.FormatInt(int64(expires/time.Second), 10))
	q.Set("X-Amz-SignedHeaders", signed)
	if s.Creds.SessionToken != "" {
		q.Set("X-Amz-Security-Token", s.Creds.SessionToken)
	}
	q.Del("X-Amz-Signature")
	req.URL.RawQuery = q.Encode()

	canonical := strings.Join([]string{
		req.Method,
		canonicalURI(req.URL),
		CanonicalQuery(req.URL.RawQuery),
		headers,
		signed,
		payloadHash,
	}, "\n")
	toSign := Algorithm + "\n" + amzDate + "\n" + scope + "\n" + HexSHA256([]byte(canonical))
	sig := Signing(s.Creds.SecretAccessKey, day, s.Region, s.Service, toSign)
	req.URL.RawQuery = CanonicalQuery(req.URL.RawQuery) + "&X-Amz-Signature=" + sig
	return Signature{CanonicalRequest: canonical, StringToSign: toSign, SignedHeaders: signed, Signature: sig}
}
