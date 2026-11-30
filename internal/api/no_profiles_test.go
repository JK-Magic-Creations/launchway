package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The API's address never serves a profile, with or without a token, and does not answer with the web page
// that stands in for unknown paths: the path is plainly not there.
func TestAPIAddressServesNoProfilePaths(t *testing.T) {
	eng, err := engine.Open(engine.Options{Database: testdb.New(t), LeaseTTL: time.Minute, Logger: quiet()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close() })
	ui := fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}
	h := (&Server{Engine: eng, RunnerToken: "secret", Actor: "tester", Log: quiet(), UI: ui}).Handler()
	for _, p := range []string{"/debug/pprof/", "/debug/pprof/heap", "/debug/pprof/profile?seconds=1", "/debug/pprof/trace", "/debug/pprof/cmdline", "/debug/vars"} {
		for _, auth := range []string{"", "Bearer secret"} {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			if auth != "" {
				req.Header.Set("Authorization", auth)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusNotFound {
				t.Errorf("%s (auth %q): %d, want 404", p, auth, w.Code)
			}
		}
	}
}
