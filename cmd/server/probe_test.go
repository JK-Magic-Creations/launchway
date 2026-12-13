package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestTheProbePortTellsTheChecksTheSchemaAndTheLedgersMonths(t *testing.T) {
	addr := make(chan string, 1)
	s := prepared(t, "-probe-listen", "127.0.0.1:0")
	ctx, stop := context.WithCancel(t.Context())
	r := launch(ctx, t, s, wiring{probe: func(a string) { addr <- a }}, stop)
	probe := "http://" + <-addr
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, probe+"/ready", nil)
	if err != nil {
		t.Fatal(err)
	}
	a, body := probeGet(t, r, req)
	if a.Status != "ready" || len(a.Checks) == 0 || len(a.Schema.Versions) == 0 || a.Horizon == nil || a.Horizon.Table == "" || a.Horizon.End.IsZero() {
		t.Errorf("the probe's answer leaves something out: %s", body)
	}
	for _, c := range a.Checks {
		if !c.OK {
			t.Errorf("the check %s failed", c.Name)
		}
	}
	// The public readiness check says only the status.
	code, public, _ := r.call(http.MethodGet, "/v1/ready", "", "")
	if code != http.StatusOK || strings.Contains(public, "horizon") || strings.Contains(public, "schema") {
		t.Errorf("/v1/ready: %d %s", code, public)
	}
	r.stop()
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
}

// probeGet sends req to the probe port and reads its answer, which must be 200.
func probeGet(t *testing.T, r *running, req *http.Request) (probeAnswer, []byte) {
	t.Helper()
	res, err := r.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	var a probeAnswer
	if err = json.Unmarshal(body, &a); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("%d %s %v", res.StatusCode, body, err)
	}
	return a, body
}
