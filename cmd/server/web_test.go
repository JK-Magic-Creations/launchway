package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// testWebDir is a small stand-in for the built web application, shaped as the build makes it: index.html, an icon and hashed assets.
func testWebDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(testlib.Root(t), "cmd", "server", "testdata", "web")
}

// headersFile is the repository's headers file, the one the release image carries.
func headersFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(testlib.Root(t), "web", "security-headers.json")
}

func testSite(t *testing.T) *site {
	t.Helper()
	s, err := loadSite(testWebDir(t), headersFile(t), slog.New(slog.DiscardHandler), testClock())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// headerSpec is web/security-headers.json as the browser gate reads it.
type headerSpec struct {
	CSP     map[string][]string `json:"contentSecurityPolicy"`
	Headers map[string]string   `json:"headers"`
	Cache   map[string]string   `json:"cache"`
}

func readSpec(t *testing.T) headerSpec {
	t.Helper()
	var spec headerSpec
	if err := json.Unmarshal(repoFile(t, "web/security-headers.json"), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

// parseCSP splits a Content-Security-Policy header into its directives.
func parseCSP(t *testing.T, header string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, d := range strings.Split(header, ";") {
		f := strings.Fields(d)
		if len(f) == 0 {
			continue
		}
		if _, dup := out[f[0]]; dup {
			t.Fatalf("the policy has %s twice", f[0])
		}
		out[f[0]] = f[1:]
	}
	return out
}

// assertSpecHeaders fails unless the answer carries exactly the headers of the file: every header with its value, the policy
// directive by directive, and the caching rule the file gives the kind of file.
func assertSpecHeaders(t *testing.T, h http.Header, cacheKey string) {
	t.Helper()
	spec := readSpec(t)
	for name, want := range spec.Headers {
		if got := h.Values(name); len(got) != 1 || got[0] != want {
			t.Errorf("%s: %q, the file says %q", name, got, want)
		}
	}
	got := parseCSP(t, h.Get("Content-Security-Policy"))
	if len(got) != len(spec.CSP) {
		t.Errorf("the policy has %d directives, the file %d", len(got), len(spec.CSP))
	}
	for name, want := range spec.CSP {
		if strings.Join(got[name], " ") != strings.Join(want, " ") {
			t.Errorf("the directive %s: %q, the file says %q", name, got[name], want)
		}
	}
	if cacheKey != "" && h.Get("Cache-Control") != spec.Cache[cacheKey] {
		t.Errorf("Cache-Control %q, the file says %q for %s", h.Get("Cache-Control"), spec.Cache[cacheKey], cacheKey)
	}
	if h.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("no nosniff")
	}
}

func get(t *testing.T, h http.Handler, method, target string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, "http://server.test/", nil)
	r.URL.Path, r.RequestURI = target, target
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestTheWebApplicationIsServedWithExactlyTheHeadersOfTheFile(t *testing.T) {
	s := testSite(t)
	for target, cacheKey := range map[string]string{"/": "index.html", "/index.html": "index.html", "/assets/index-T3stH4sh.js": "assets/", "/assets/title-T3stF0nt.woff2": "assets/", "/icon.svg": "other"} {
		w := get(t, s, http.MethodGet, target, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", target, w.Code)
		}
		assertSpecHeaders(t, w.Header(), cacheKey)
	}
}

func TestThePageIsNeverStoredAndHashedAssetsAreKeptForGood(t *testing.T) {
	spec := readSpec(t)
	if spec.Cache["index.html"] != "no-store" {
		t.Errorf("the page's rule is %q", spec.Cache["index.html"])
	}
	if !strings.Contains(spec.Cache["assets/"], "immutable") {
		t.Errorf("the assets' rule is %q", spec.Cache["assets/"])
	}
}

func TestEachFileHasAFixedContentType(t *testing.T) {
	s := testSite(t)
	for target, want := range map[string]string{
		"/":                            "text/html; charset=utf-8",
		"/assets/index-T3stH4sh.js":    "text/javascript; charset=utf-8",
		"/assets/index-T3stC5ss.css":   "text/css; charset=utf-8",
		"/assets/title-T3stF0nt.woff2": "font/woff2",
		"/icon.svg":                    "image/svg+xml",
	} {
		if got := get(t, s, http.MethodGet, target, nil).Header().Get("Content-Type"); got != want {
			t.Errorf("%s: %q", target, got)
		}
	}
}

func TestOnlyANavigationFallsBackToThePage(t *testing.T) {
	s := testSite(t)
	page := map[string]string{"Accept": "text/html,application/xhtml+xml;q=0.9", "Sec-Fetch-Mode": "navigate"}
	script := map[string]string{"Accept": "*/*", "Sec-Fetch-Mode": "cors"}
	cases := []struct {
		target string
		header map[string]string
		want   int
	}{
		{"/organizations/acme", page, http.StatusOK},
		{"/organizations/acme", map[string]string{"Accept": "text/html"}, http.StatusOK},
		{"/organizations/acme", script, http.StatusNotFound},
		{"/organizations/acme", nil, http.StatusNotFound},
		{"/assets/missing-0000.js", page, http.StatusNotFound},
		{"/assets/missing", page, http.StatusNotFound},
		{"/missing.js", page, http.StatusNotFound},
		{"/v1", page, http.StatusNotFound},
		{"/v1/unknown", page, http.StatusNotFound},
		{"/organizations/acme", map[string]string{"Accept": "text/html", "Sec-Fetch-Mode": "no-cors"}, http.StatusNotFound},
	}
	for _, c := range cases {
		w := get(t, s, http.MethodGet, c.target, c.header)
		if w.Code != c.want {
			t.Errorf("%s %v: %d", c.target, c.header, w.Code)
		}
		if w.Code == http.StatusOK && !bytes.Equal(w.Body.Bytes(), s.index.body) {
			t.Errorf("%s: the fallback is not the page", c.target)
		}
		if w.Code != http.StatusOK {
			assertSpecHeaders(t, w.Header(), "")
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s: a refusal may be stored", c.target)
			}
		}
	}
}

func TestNoPathReachesOutsideTheApplication(t *testing.T) {
	s := testSite(t)
	page := map[string]string{"Sec-Fetch-Mode": "navigate"}
	for _, target := range []string{
		"/../serve.go", "/assets/../../serve.go", "/assets/../index.html", "/./index.html", "//index.html", "/assets//index-T3stH4sh.js",
		"/assets/", "/assets", "/.hidden", "/assets/.x", "/assets\\..\\index.html", "/index.html\x00", "/%2e%2e/serve.go",
		"/" + strings.Repeat("a/", 600),
	} {
		w := get(t, s, http.MethodGet, target, page)
		if w.Code != http.StatusNotFound {
			t.Errorf("%q: %d", target, w.Code)
		}
	}
}

func TestTheDirectoryIsNeverListedAndOnlyItsPlainFilesAreRead(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", "<!doctype html>")
	log := slog.New(slog.DiscardHandler)
	if _, err := loadSite(dir, headersFile(t), log, testClock()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/", filepath.Join(dir, "root")); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSite(dir, headersFile(t), log, testClock()); !errors.Is(err, errWebDir) {
		t.Errorf("a link: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "root")); err != nil {
		t.Fatal(err)
	}
	write(".env", "secret")
	if _, err := loadSite(dir, headersFile(t), log, testClock()); !errors.Is(err, errWebDir) {
		t.Errorf("a hidden file: %v", err)
	}
	if _, err := loadSite(t.TempDir(), headersFile(t), log, testClock()); !errors.Is(err, errWebDir) {
		t.Errorf("no index: %v", err)
	}
	if _, err := loadSite(filepath.Join(dir, "missing"), headersFile(t), log, testClock()); !errors.Is(err, errWebDir) {
		t.Errorf("no directory: %v", err)
	}
}

func TestOnlyGetAndHeadAreAnswered(t *testing.T) {
	s := testSite(t)
	w := get(t, s, http.MethodPost, "/", nil)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: %d %q", w.Code, w.Header().Get("Allow"))
	}
	h := get(t, s, http.MethodHead, "/", nil)
	if h.Code != http.StatusOK || h.Body.Len() != 0 || h.Header().Get("Content-Length") == "" {
		t.Errorf("HEAD: %d %d", h.Code, h.Body.Len())
	}
}

func TestTextIsCompressedForAClientThatAsksAndTheTagDiffers(t *testing.T) {
	s := testSite(t)
	plain := get(t, s, http.MethodGet, "/", nil)
	zipped := get(t, s, http.MethodGet, "/", map[string]string{"Accept-Encoding": "br, gzip"})
	refused := get(t, s, http.MethodGet, "/", map[string]string{"Accept-Encoding": "gzip;q=0"})
	if zipped.Header().Get("Content-Encoding") != "gzip" || plain.Header().Get("Content-Encoding") != "" || refused.Header().Get("Content-Encoding") != "" {
		t.Fatalf("encodings: %q %q %q", zipped.Header().Get("Content-Encoding"), plain.Header().Get("Content-Encoding"), refused.Header().Get("Content-Encoding"))
	}
	if zipped.Header().Get("Vary") != "Accept-Encoding" || zipped.Header().Get("ETag") == plain.Header().Get("ETag") {
		t.Error("the compressed answer is not told apart")
	}
	zr, err := gzip.NewReader(zipped.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(zr)
	if err != nil || !bytes.Equal(body, plain.Body.Bytes()) {
		t.Errorf("the compressed page is not the page: %v", err)
	}
}

func TestAnUnchangedFileIsNotSentAgain(t *testing.T) {
	s := testSite(t)
	first := get(t, s, http.MethodGet, "/assets/index-T3stH4sh.js", nil)
	again := get(t, s, http.MethodGet, "/assets/index-T3stH4sh.js", map[string]string{"If-None-Match": first.Header().Get("ETag")})
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("%d %d", again.Code, again.Body.Len())
	}
	assertSpecHeaders(t, again.Header(), "assets/")
}

// policyFile is web/security-headers.json as a test changes it.
type policyFile struct {
	Comment string              `json:"comment"`
	CSP     map[string][]string `json:"contentSecurityPolicy"`
	Headers map[string]string   `json:"headers"`
	Cache   map[string]string   `json:"cache"`
	Extra   *bool               `json:"extra,omitempty"`
}

func TestAHeadersFileThatLoosensThePolicyIsRefused(t *testing.T) {
	yes := true
	cases := map[string]func(p *policyFile){
		"an outside script":    func(p *policyFile) { p.CSP["script-src"] = []string{"'self'", "https://cdn.test"} },
		"inline script":        func(p *policyFile) { p.CSP["script-src"] = []string{"'unsafe-inline'"} },
		"script as a source":   func(p *policyFile) { p.CSP["script-src"] = []string{"'script'"} },
		"no default-src":       func(p *policyFile) { delete(p.CSP, "default-src") },
		"an open default":      func(p *policyFile) { p.CSP["default-src"] = []string{"'self'"} },
		"no nosniff":           func(p *policyFile) { delete(p.Headers, "X-Content-Type-Options") },
		"a header split":       func(p *policyFile) { p.Headers["X-Test"] = "a\r\nSet-Cookie: b" },
		"a policy as header":   func(p *policyFile) { p.Headers["content-security-policy"] = "default-src *" },
		"no rule for assets":   func(p *policyFile) { delete(p.Cache, "assets/") },
		"an unknown key":       func(p *policyFile) { p.Extra = &yes },
		"an unknown cache key": func(p *policyFile) { p.Cache["x"] = "no-store" },
		"no HSTS":              func(p *policyFile) { delete(p.Headers, "Strict-Transport-Security") },
		"framing allowed":      func(p *policyFile) { p.Headers["X-Frame-Options"] = "SAMEORIGIN" },
		"an added header":      func(p *policyFile) { p.Headers["Access-Control-Allow-Origin"] = "*" },
		"a header in lower case": func(p *policyFile) {
			delete(p.Headers, "Referrer-Policy")
			p.Headers["referrer-policy"] = "no-referrer"
		},
		"no form-action":            func(p *policyFile) { delete(p.CSP, "form-action") },
		"no trusted types":          func(p *policyFile) { delete(p.CSP, "trusted-types") },
		"no trusted types required": func(p *policyFile) { delete(p.CSP, "require-trusted-types-for") },
		"a none loosened to self":   func(p *policyFile) { p.CSP["frame-src"] = []string{"'self'"} },
		"an outside font":           func(p *policyFile) { p.CSP["font-src"] = []string{"'self'", "https://fonts.test"} },
		"a font in the page":        func(p *policyFile) { p.CSP["font-src"] = []string{"'self'", "data:"} },
		"no font-src":               func(p *policyFile) { delete(p.CSP, "font-src") },
		"a directive added":         func(p *policyFile) { p.CSP["media-src"] = []string{"'none'"} },
		"a source added":            func(p *policyFile) { p.CSP["img-src"] = []string{"'self'", "'none'"} },
		"a page kept":               func(p *policyFile) { p.Cache["index.html"] = "public, max-age=600" },
		"assets asked again":        func(p *policyFile) { p.Cache["assets/"] = "no-cache" },
	}
	for name, change := range cases {
		var p policyFile
		if err := json.Unmarshal(repoFile(t, "web/security-headers.json"), &p); err != nil {
			t.Fatal(err)
		}
		change(&p)
		text, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "headers.json")
		if err = os.WriteFile(file, text, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err = loadPolicy(file); !errors.Is(err, errWebHeaders) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// testClock is a clock that does not move: the web part reads it only to log how long a request took.
func testClock() clock.Clock { return clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)) }
