package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// TestPathsOutsideTheAPIGoToTheWebHandlerAndNoAPIPathDoes: the web application has every path but /v1 and what is under it.
func TestPathsOutsideTheAPIGoToTheWebHandlerAndNoAPIPathDoes(t *testing.T) {
	cfg := baseConfig()
	cfg.Web = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	srv, err := api.NewServer(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for target, web := range map[string]bool{
		"/": true, "/index.html": true, "/assets/a.js": true, "/v1x": true, "/v10/health": true,
		"/v1": false, "/v1/": false, "/v1/health": false, "/v1/unknown": false,
	} {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://server.test"+target, nil))
		if (w.Code == http.StatusTeapot) != web {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
}

// TestWithoutAWebHandlerEveryPathIsTheAPIs: a server with no web application answers paths outside /v1 as an unknown route.
func TestWithoutAWebHandlerEveryPathIsTheAPIs(t *testing.T) {
	srv, err := api.NewServer(t.Context(), baseConfig())
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://server.test/", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("%d", w.Code)
	}
}
