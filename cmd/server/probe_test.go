package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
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

// A required index of the trails lost while the server runs is logged as an error at each reading of the catalogue, naming it, for
// as long as it is lost: an alert on errors fires and keeps firing, while the server stays ready.
func TestALostIndexOfTheTrailsIsAnErrorAtEachReading(t *testing.T) {
	pacer := wait.NewFakePacer()
	logs := &logLines{told: make(chan struct{}, 1)}
	s := prepared(t)
	ctx, stop := context.WithCancel(t.Context())
	r := launchLogging(ctx, t, s, wiring{pacer: pacer}, stop, logs)
	for pacer.Beats() == 0 {
		runtime.Gosched()
	}
	testlib.DropIndex(t, s.url, "kernel."+records.InstallationTimeIndex)
	for reading := 1; reading <= 3; reading++ {
		pacer.Advance(records.SearchCheckEvery)
		for logs.lost(records.InstallationTimeIndex) < reading {
			select {
			case <-logs.told:
			case <-t.Context().Done():
				t.Fatalf("reading %d logged no error naming the lost index", reading)
			}
		}
	}
	r.stop()
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
	if n := logs.lost(records.InstallationTimeIndex); n != 3 {
		t.Errorf("%d errors naming the lost index for three readings", n)
	}
}

// logLines keeps the lines of the server's log, and tells each new one on told (a tick nobody is ready for is dropped).
type logLines struct {
	mu    sync.Mutex
	lines []map[string]any
	told  chan struct{}
}

func (l *logLines) Write(p []byte) (int, error) {
	var line map[string]any
	if err := json.Unmarshal(p, &line); err != nil {
		return 0, err
	}
	l.mu.Lock()
	l.lines = append(l.lines, line)
	l.mu.Unlock()
	select {
	case l.told <- struct{}{}:
	default:
	}
	return len(p), nil
}

// lost counts the lines at the level of an error that name the index among those lost.
func (l *logLines) lost(index string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, line := range l.lines {
		names, ok := line["indexes"].([]any)
		if ok && line["level"] == slog.LevelError.String() && slices.Contains(names, any(index)) {
			n++
		}
	}
	return n
}

// whole says whether the probe's answer of a server that is ready holds every part: the checks, the schema, the ledger's months
// and the indexes of the trails, none of them lost.
func whole(a probeAnswer) bool {
	return a.Status == "ready" && len(a.Checks) > 0 && len(a.Schema.Versions) > 0 && a.Horizon != nil && a.Horizon.Table != "" &&
		!a.Horizon.End.IsZero() && a.TrailIndexes != nil && len(a.TrailIndexes) == 0
}
