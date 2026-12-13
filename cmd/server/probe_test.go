package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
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
	if !whole(a) {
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

// An index of the trails lost while the server runs is named on the probe port from the next reading of the catalogue, and its
// reads are refused; the server stays ready, as every server of the cell would otherwise go unready at once.
func TestTheProbePortNamesAnIndexOfTheTrailsLostWhileTheServerRuns(t *testing.T) {
	addr := make(chan string, 1)
	pacer := wait.NewFakePacer()
	s := prepared(t, "-probe-listen", "127.0.0.1:0")
	ctx, stop := context.WithCancel(t.Context())
	r := launch(ctx, t, s, wiring{probe: func(a string) { addr <- a }, pacer: pacer}, stop)
	probe := "http://" + <-addr
	for pacer.Beats() == 0 {
		runtime.Gosched()
	}
	testlib.DropIndex(t, s.url, "kernel."+records.InstallationTimeIndex)
	var a probeAnswer
	for i := 0; len(a.TrailIndexes) == 0; i++ {
		if i == 500 {
			t.Fatalf("the probe never named the lost index: %+v", a)
		}
		pacer.Advance(records.SearchCheckEvery)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, probe+"/ready", nil)
		if err != nil {
			t.Fatal(err)
		}
		a, _ = probeGet(t, r, req) // each answer gives the watch's reading the time it takes
	}
	if a.Status != "ready" || !slices.Equal(a.TrailIndexes, []string{records.InstallationTimeIndex}) {
		t.Errorf("the probe's answer: %+v", a)
	}
	r.stop()
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
}

// whole says whether the probe's answer of a server that is ready holds every part: the checks, the schema, the ledger's months
// and the indexes of the trails, none of them lost.
func whole(a probeAnswer) bool {
	return a.Status == "ready" && len(a.Checks) > 0 && len(a.Schema.Versions) > 0 && a.Horizon != nil && a.Horizon.Table != "" &&
		!a.Horizon.End.IsZero() && a.TrailIndexes != nil && len(a.TrailIndexes) == 0
}
