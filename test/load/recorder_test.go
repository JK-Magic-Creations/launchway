package load

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecorderCountsRoutesAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/runner/v1/finish":
			w.WriteHeader(http.StatusInternalServerError)
		case "/api/runner/v1/heartbeat":
			w.WriteHeader(http.StatusGone)
		case "/api/runner/v1/lease":
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()
	rec := NewRecorder(http.DefaultTransport)
	hc := &http.Client{Transport: rec}
	for _, p := range []string{"/api/runner/v1/finish", "/api/runner/v1/heartbeat", "/api/runner/v1/lease", "/api/runner/v1/lease"} {
		resp, err := hc.Post(srv.URL+p, "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/anything", nil)
	req.Header.Set(routeHeader, "named")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	routes, total, errs := rec.Routes()
	if total != 5 || errs != 1 {
		t.Fatalf("total %d, errors %d", total, errs)
	}
	if routes["v1/lease"].Count != 2 || routes["v1/lease"].Latency.Count != 0 {
		t.Fatalf("a long poll is counted but not timed: %+v", routes["v1/lease"])
	}
	if routes["v1/heartbeat"].Errors != 0 || routes["v1/finish"].Errors != 1 || routes["named"].Count != 1 {
		t.Fatalf("%+v", routes)
	}
	if names := RouteNames(routes); names[0] != "v1/lease" {
		t.Fatalf("%v", names)
	}
}
