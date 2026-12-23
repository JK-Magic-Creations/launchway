package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// The server serves the built web application from a directory (-web-dir), read whole into memory when it starts: what it serves
// cannot change under it, no request touches the file system, and no name a request carries can reach outside the files it read.
// The headers come from one file, web/security-headers.json, which the web gates check and the release image carries unchanged.

// Limits of the web directory: the built application is a page, an icon, a handful of hashed scripts and style sheets, and one font.
const (
	maxWebFiles = 10_000
	maxWebBytes = 64 << 20
	// webWriteTime bounds the writing of one answer: a client that reads slower than this loses the connection.
	webWriteTime = 30 * time.Second
	// maxWebPath is the longest path looked at.
	maxWebPath = 1024
)

// Why the web application cannot be served. Each names the file or the rule.
var (
	errWebDir     = errors.New("server: the web directory cannot be served")
	errWebHeaders = errors.New("server: the web headers file is not usable")
)

// webPolicy is web/security-headers.json.
type webPolicy struct {
	// csp is the content security policy, its directives in the order of the file.
	csp     [][2]string
	headers map[string]string
	cache   map[string]string
}

// requiredPolicy is the content security policy the server sends, directive by directive, with its sources: every source is the
// page's own origin or nothing. The file must hold exactly these: one that drops a directive, adds one, or names another source
// refuses the start, so a file edited after the web gates ran cannot change what is sent. The order of the file is kept.
func requiredPolicy() map[string][]string {
	none, self := []string{"'none'"}, []string{"'self'"}
	return map[string][]string{
		"default-src": none, "script-src": self, "style-src": self, "style-src-attr": none, "img-src": self, "font-src": self,
		"connect-src": self, "manifest-src": none, "worker-src": none, "frame-src": none, "frame-ancestors": none,
		"form-action": none, "base-uri": none, "object-src": none, "require-trusted-types-for": {"'script'"}, "trusted-types": none,
	}
}

// loadPolicy reads and checks the headers file.
func loadPolicy(file string) (*webPolicy, error) {
	text, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errWebHeaders, err)
	}
	var raw struct {
		Comment string            `json:"comment"`
		CSP     json.RawMessage   `json:"contentSecurityPolicy"`
		Headers map[string]string `json:"headers"`
		Cache   map[string]string `json:"cache"`
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", errWebHeaders, file, err)
	}
	p := &webPolicy{headers: raw.Headers, cache: raw.Cache}
	if p.csp, err = orderedPolicy(raw.CSP); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", errWebHeaders, file, err)
	}
	if err = p.validate(); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", errWebHeaders, file, err)
	}
	return p, nil
}

// orderedPolicy reads the directives of the content security policy in the order the file gives them.
func orderedPolicy(raw json.RawMessage) ([][2]string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("contentSecurityPolicy is not an object")
	}
	var out [][2]string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, ok := tok.(string)
		if !ok {
			return nil, errors.New("contentSecurityPolicy has a key that is not text")
		}
		var sources []string
		if err = dec.Decode(&sources); err != nil {
			return nil, fmt.Errorf("the directive %s is not a list of sources: %w", name, err)
		}
		out = append(out, [2]string{name, strings.Join(sources, " ")})
	}
	return out, nil
}

func (p *webPolicy) validate() error {
	return errors.Join(p.validatePolicy(), p.validateHeaders(), p.validateCache())
}

// validatePolicy refuses a policy that is not exactly requiredPolicy: each directive once, with the same sources.
func (p *webPolicy) validatePolicy() error {
	want := requiredPolicy()
	seen := map[string]bool{}
	for _, d := range p.csp {
		if seen[d[0]] {
			return fmt.Errorf("the directive %s is given twice", d[0])
		}
		seen[d[0]] = true
		sources, ok := want[d[0]]
		if !ok {
			return fmt.Errorf("the policy has the directive %q, which the server does not send", d[0])
		}
		if !slices.Equal(strings.Fields(d[1]), sources) {
			return fmt.Errorf("the directive %s is %q, not %q", d[0], d[1], strings.Join(sources, " "))
		}
	}
	if len(seen) != len(want) {
		return fmt.Errorf("the policy has %d of the %d directives the server sends", len(seen), len(want))
	}
	return nil
}

// validateHeaders refuses a header that cannot be sent as written, one that would replace the policy, and headers without nosniff.
func (p *webPolicy) validateHeaders() error {
	want := requiredHeaders()
	for name, value := range p.headers {
		if !validToken(name) || strings.ContainsAny(value, "\r\n\x00") {
			return fmt.Errorf("the header %q cannot be sent as written", name)
		}
		if w, ok := want[http.CanonicalHeaderKey(name)]; !ok || w != value || name != http.CanonicalHeaderKey(name) {
			return fmt.Errorf("the header %s: %q is not one the server sends with the application, or not its value", name, value)
		}
	}
	if len(p.headers) != len(want) {
		return fmt.Errorf("the headers are exactly %d: %v", len(want), want)
	}
	return nil
}

// requiredHeaders are the headers the server sends with every file of the application, besides the policy, and their values. The
// file must hold exactly these: one that drops, weakens or adds a header refuses the start, so that what is served is what the
// web gates checked.
func requiredHeaders() map[string]string {
	return map[string]string{
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "no-referrer",
		"X-Frame-Options":              "DENY",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Permissions-Policy":           "camera=(), microphone=(), geolocation=(), payment=(), usb=(), publickey-credentials-get=(self), publickey-credentials-create=(self)",
		"Strict-Transport-Security":    "max-age=31536000; includeSubDomains",
	}
}

// requiredCache are the caching rules: the page is never stored, a hashed asset is kept for good, any other file is asked again.
func requiredCache() map[string]string {
	return map[string]string{"index.html": "no-store", "assets/": "public, max-age=31536000, immutable", "other": "no-cache"}
}

// validateCache refuses caching rules other than exactly the three the server applies, with their values.
func (p *webPolicy) validateCache() error {
	want := requiredCache()
	for k, v := range p.cache {
		if want[k] != v {
			return fmt.Errorf("the caching rule %q: %q is not %q", k, v, want[k])
		}
	}
	if len(p.cache) != len(want) {
		return fmt.Errorf("the caching rules are exactly %v", want)
	}
	return nil
}

func validToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// cspHeader is the Content-Security-Policy header: each directive with its sources, in the file's order.
func (p *webPolicy) cspHeader() string {
	parts := make([]string, 0, len(p.csp))
	for _, d := range p.csp {
		parts = append(parts, d[0]+" "+d[1])
	}
	return strings.Join(parts, "; ")
}

// webFile is one file of the application, as it is served.
type webFile struct {
	body, gz    []byte
	ctype, etag string
	cache       string
}

// site serves the web application.
type site struct {
	files  map[string]*webFile
	index  *webFile
	policy *webPolicy
	log    *slog.Logger
	clock  clock.Clock
}

// loadSite reads the web directory and the headers file. It refuses a directory with no index.html, one that holds anything but
// plain files and directories (a link, a device), a hidden file (its name starts with a dot), or more than the limits.
func loadSite(dir, headersFile string, log *slog.Logger, clk clock.Clock) (_ *site, err error) {
	p, err := loadPolicy(headersFile)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errWebDir, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	s := &site{files: map[string]*webFile{}, policy: p, log: log, clock: clk}
	total := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			return fmt.Errorf("%s is hidden: the web directory holds only the built application", name)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a plain file", name)
		}
		body, rerr := fs.ReadFile(root.FS(), name)
		if rerr != nil {
			return rerr
		}
		total += len(body)
		if len(s.files) >= maxWebFiles || total > maxWebBytes {
			return fmt.Errorf("the directory holds more than %d files or %d bytes", maxWebFiles, maxWebBytes)
		}
		s.files[name] = p.file(name, body)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", errWebDir, dir, err)
	}
	if s.index = s.files["index.html"]; s.index == nil {
		return nil, fmt.Errorf("%w: %s holds no index.html", errWebDir, dir)
	}
	return s, nil
}

// compressible are the types worth compressing; the others (images) are compressed already.
func compressible(ctype string) bool {
	for _, t := range []string{"text/", "application/javascript", "application/json", "image/svg+xml", "application/manifest+json"} {
		if strings.HasPrefix(ctype, t) {
			return true
		}
	}
	return false
}

// webTypes are the content types of the files of the application, fixed here so they do not depend on the machine's tables.
func webTypes() map[string]string {
	return map[string]string{
		".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
		".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".json": "application/json", ".png": "image/png",
		".ico": "image/x-icon", ".webp": "image/webp", ".woff2": "font/woff2", ".txt": "text/plain; charset=utf-8",
		".webmanifest": "application/manifest+json",
	}
}

func (p *webPolicy) file(name string, body []byte) *webFile {
	ctype, ok := webTypes()[strings.ToLower(path.Ext(name))]
	if !ok {
		ctype = "application/octet-stream"
	}
	sum := sha256.Sum256(body)
	f := &webFile{body: body, ctype: ctype, etag: `"` + base64.RawURLEncoding.EncodeToString(sum[:18]) + `"`, cache: p.cacheOf(name)}
	if compressible(ctype) && len(body) > 256 {
		var buf bytes.Buffer
		zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if err == nil {
			_, werr := zw.Write(body)
			if errors.Join(werr, zw.Close()) == nil && buf.Len() < len(body) {
				f.gz = buf.Bytes()
			}
		}
	}
	return f
}

// cacheOf is the caching rule of a file: the page is never stored, a hashed asset is kept for good, anything else is asked again.
func (p *webPolicy) cacheOf(name string) string {
	switch {
	case name == "index.html":
		return p.cache["index.html"]
	case strings.HasPrefix(name, "assets/"):
		return p.cache["assets/"]
	}
	return p.cache["other"]
}

// ServeHTTP serves one request for the web application. It is called for every path outside /v1.
func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := s.clock.Now()
	id := uuid.NewString()
	h := w.Header()
	h.Set("Content-Security-Policy", s.policy.cspHeader())
	for k, v := range s.policy.headers {
		h.Set(k, v)
	}
	h.Set("X-Request-Id", id)
	ctx, cancel := context.WithTimeout(r.Context(), webWriteTime)
	defer cancel()
	var werr error
	if dl, ok := ctx.Deadline(); ok {
		// A writer that cannot take a deadline (one a test records into) is written without one.
		if err := http.NewResponseController(w).SetWriteDeadline(dl); err != nil && !errors.Is(err, http.ErrNotSupported) {
			werr = err
		}
	}
	status, size, err := s.answer(w, r)
	attrs := []slog.Attr{slog.String("request_id", id), slog.String("method", r.Method), slog.String("path", logPath(r.URL.Path)),
		slog.Int("status", status), slog.Int("bytes", size), slog.Duration("duration", s.clock.Since(start))}
	if from, ok := api.RequestOrigin(r.Context()); ok {
		attrs = append(attrs, slog.String("client", from.Client))
		if from.Peer != from.Client {
			attrs = append(attrs, slog.String("peer", from.Peer))
		}
	}
	level := slog.LevelInfo
	if err = errors.Join(werr, err); err != nil {
		// The answer did not reach the client whole: it went away, or read too slowly.
		level, attrs = slog.LevelWarn, append(attrs, slog.Any("error", err))
	}
	s.log.LogAttrs(r.Context(), level, "web request", attrs...)
}

// logPath is the path as the log may hold it: bounded, and without anything that is not printable.
func logPath(p string) string {
	if len(p) > 200 {
		p = p[:200]
	}
	return strconv.QuoteToASCII(p)
}

// answer writes the answer and returns its status, the bytes of its body written, and why the body could not all be written.
func (s *site) answer(w http.ResponseWriter, r *http.Request) (int, int, error) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		return refuse(w, http.StatusMethodNotAllowed)
	}
	name, ok := cleanName(r.URL.Path)
	if !ok {
		return refuse(w, http.StatusNotFound)
	}
	f := s.files[name]
	if name == "" {
		f = s.index
	}
	if f == nil && navigation(r) && name != "assets" && !strings.HasPrefix(name, "assets/") && path.Ext(name) == "" {
		f = s.index
	}
	if f == nil {
		return refuse(w, http.StatusNotFound)
	}
	return f.write(w, r)
}

// cleanName is the name of the file a path asks for, or false for a path that no file of the application can have: one that is not
// in its shortest form, names a hidden file or a parent, holds a backslash or a control character, or belongs to the API.
func cleanName(p string) (string, bool) {
	if len(p) > maxWebPath || !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
		return "", false
	}
	name := p[1:]
	if name == "" {
		return "", true
	}
	if path.Clean(name) != name || name == "v1" || strings.HasPrefix(name, "v1/") {
		return "", false
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || strings.HasPrefix(seg, ".") || strings.ContainsFunc(seg, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return "", false
		}
	}
	return name, true
}

// navigation says the browser is opening a page, not fetching a file for one: only then does an unknown address get the
// application, which shows its own page for it. A script, a style sheet or an image that is missing is a 404.
func navigation(r *http.Request) bool {
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" {
		return mode == "navigate"
	}
	for _, part := range strings.Split(r.Header.Get("Accept"), ",") {
		if t, _, err := mime.ParseMediaType(strings.TrimSpace(part)); err == nil && t == "text/html" {
			return true
		}
	}
	return false
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") && strings.ReplaceAll(strings.TrimSpace(params), " ", "") != "q=0" {
			return true
		}
	}
	return false
}

func (f *webFile) write(w http.ResponseWriter, r *http.Request) (int, int, error) {
	h := w.Header()
	body, etag := f.body, f.etag
	if f.gz != nil {
		h.Set("Vary", "Accept-Encoding")
		if acceptsGzip(r) {
			body, etag = f.gz, strings.TrimSuffix(f.etag, `"`)+`-gz"`
			h.Set("Content-Encoding", "gzip")
		}
	}
	h.Set("Content-Type", f.ctype)
	h.Set("Cache-Control", f.cache)
	h.Set("ETag", etag)
	if match := r.Header.Get("If-None-Match"); match != "" && slices.Contains(strings.Split(strings.ReplaceAll(match, " ", ""), ","), etag) {
		w.WriteHeader(http.StatusNotModified)
		return http.StatusNotModified, 0, nil
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return http.StatusOK, 0, nil
	}
	n, err := io.Copy(w, bytes.NewReader(body))
	return http.StatusOK, int(n), err
}

// refuse answers an error in plain text, never stored.
func refuse(w http.ResponseWriter, status int) (int, int, error) {
	text := http.StatusText(status) + "\n"
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(len(text)))
	w.WriteHeader(status)
	n, err := io.WriteString(w, text)
	return status, n, err
}
