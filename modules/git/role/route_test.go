package role

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// spellings are addresses of a real repository that are not spelled the way the server writes them.
func spellings(org, repo string) map[string]string {
	base := "/" + org + "/" + repo + ".git"
	const refs = "/info/refs?service=git-upload-pack"
	return map[string]string{
		"an encoded slash between the ids":          "/" + org + "%2F" + repo + ".git" + refs,
		"an encoded slash in lower case":            "/" + org + "%2f" + repo + ".git" + refs,
		"an encoded slash in the service path":      base + "/info%2Frefs?service=git-upload-pack",
		"an encoded backslash":                      "/" + org + "%5C" + repo + ".git" + refs,
		"an encoded backslash in lower case":        "/" + org + "%5c" + repo + ".git" + refs,
		"a backslash":                               "/" + org + "\\" + repo + ".git" + refs,
		"an encoded dot segment":                    "/" + org + "/%2e%2e/" + org + "/" + repo + ".git" + refs,
		"an encoded letter":                         base + "/info/%72efs?service=git-upload-pack",
		"an encoded UUID digit":                     "/" + org[:1] + "%" + "30" + org[2:] + "/" + repo + ".git" + refs,
		"an encoded percent":                        base + "/info%252Frefs?service=git-upload-pack",
		"a query with a semicolon":                  base + "/info/refs?service=git-upload-pack;x=y",
		"a query with a bad escape":                 base + "/info/refs?service=%zz",
		"a query with an escape that is cut":        base + "/info/refs?service=git-upload-pack&x=%",
		"a service named twice":                     base + "/info/refs?service=git-upload-pack&service=git-receive-pack",
		"a bad escape in the query of a transfer":   base + "/git-upload-pack?x=%zz",
		"a space in the path":                       base + "/info/refs%20?service=git-upload-pack",
		"a credential hidden behind a bad escape":   base + "/info/refs?service=git-upload-pack&token=%",
		"an encoded slash and a dot segment":        base + "/..%2F" + repo + ".git" + refs,
		"an encoded question mark making a service": base + "/info/refs%3Fservice=git-upload-pack",
	}
}

func TestAddressesNotSpelledTheWayTheServerWritesThemAreRefusedBeforeRouting(t *testing.T) {
	h := newHarness(t)
	h.auth.allowAll = true
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	for name, path := range spellings(org.String(), repo.String()) {
		method := http.MethodGet
		if strings.Contains(name, "transfer") {
			method = http.MethodPost
		}
		// The handler on its own...
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
		h.srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: the handler answered %d, want 400", name, rec.Code)
		}
		// ...and over a connection, as a real client would send it.
		status, _, body := h.raw(t, method, h.http.URL+path, nil, nil)
		if status != http.StatusBadRequest || !strings.Contains(body, "spelled") {
			t.Errorf("%s: the server answered %d %q, want 400 and the reason", name, status, body)
		}
	}
	if len(h.auth.asked) != 0 {
		t.Errorf("the authorizer was asked %d times about addresses that were refused for their spelling", len(h.auth.asked))
	}
	for _, p := range h.runner.processes() {
		if strings.Contains(strings.Join(p.Args, " "), "upload-pack") {
			t.Fatalf("git was run for a refused address: %v", p.Args)
		}
	}
}

// muxServer serves a handler behind a real http.ServeMux under a prefix, which cleans the path and decodes it for matching, as the
// server that mounts the Git server will.
func muxServer(t *testing.T, h http.Handler, prefix string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	if prefix == "" {
		mux.Handle("/", h)
	} else {
		mux.Handle(prefix+"/", http.StripPrefix(prefix, h))
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestTheServerBehindARealServeMuxServesGitAndRefusesTheSameSpellings(t *testing.T) {
	for _, prefix := range []string{"", "/git"} {
		h := newHarness(t)
		h.auth.allowAll = true
		org, repo := newID(t), newID(t)
		h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
		srv := muxServer(t, h.srv, prefix)
		base := srv.URL + prefix + "/" + org.String() + "/" + repo.String() + ".git"
		alice := h.client("alice")
		work := alice.workdir(base)
		alice.commit(work, "a", "a", "one")
		alice.must(work, "push", "--quiet", "origin", "main")
		alice.must(t.TempDir(), "clone", "--quiet", base, "x")
		for name, path := range spellings(org.String(), repo.String()) {
			method := http.MethodGet
			if strings.Contains(name, "transfer") {
				method = http.MethodPost
			}
			status, _, _ := h.raw(t, method, srv.URL+prefix+path, nil, nil)
			// The mux itself may answer first (a redirect to the cleaned path, or its own refusal of a bad request); what it passes
			// on is refused by the handler. None of them is served.
			if status == http.StatusOK {
				t.Errorf("prefix %q, %s: was served", prefix, name)
			}
		}
	}
}
