package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
)

const (
	stepNothingRepeats = "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n"
	stepThatIsRepeated = "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make, retry: {times: 1, on: [infrastructure]}}\n"
)

// holdSilent is hold with the renewal that tells the Station how long it keeps the step.
func (w *stepWorld) holdSilent(st *program) access.StationLease {
	w.t.Helper()
	w.hold(st)
	return w.renewed(st)
}

func (w *stepWorld) renewed(st *program) (lease access.StationLease) {
	w.t.Helper()
	status, body := st.do(w.r, "PUT", "/v1/organizations/acme/station-items/"+w.item.String()+"/lease", map[string]int64{"fence": w.fence})
	check(w.t, status, body, 200, "renew")
	if err := json.Unmarshal(body, &lease); err != nil {
		w.t.Fatal(err)
	}
	return lease
}

// result reports the step as the Station does.
func (w *stepWorld) result(st *program, outcome, code string) (int, []byte) {
	w.t.Helper()
	in := map[string]any{"fence": w.fence, "outcome": outcome, "code": code}
	if outcome == stations.OutcomeSucceeded {
		in["image_digest"], in["exit_code"] = "sha256:"+strings.Repeat("0a", 32), 0
	}
	return st.do(w.r, "PUT", "/v1/organizations/acme/flight-work/"+w.item.String()+"/step-result", in)
}

// drops is the Station's word that it works on an item, or on anything, no more.
func (w *stepWorld) drops(st *program, body any) (int, string) {
	w.t.Helper()
	status, answer := st.do(w.r, "PUT", "/v1/organizations/acme/station-losses", body)
	return status, strings.TrimSpace(string(answer))
}

func (w *stepWorld) flightText(part string) string {
	w.t.Helper()
	_, text, _ := w.r.call("GET", "/v1/organizations/acme/flights/"+w.flight.ID+part, viewer, "")
	return strings.ReplaceAll(text, " ", "")
}

// The server is away for three minutes and starts again. It calls nothing lost: the step that nothing repeats is still the Station's, shows
// since when the Station is silent, and its late report counts.
func TestAServerThatWasAwayTakesTheLateReportOfAStep(t *testing.T) {
	w := planStep(t, stepNothingRepeats)
	if lease := w.holdSilent(w.st); lease.LeaseSeconds != 1800 {
		t.Fatalf("the Station keeps the step for %d seconds, want 30 minutes", lease.LeaseSeconds)
	}
	second := w.another()
	w.r.stop()
	<-w.r.done
	w.clk.Advance(3 * time.Minute)
	w.r = startOn(t, w.setup, w.wire)
	if status, claimed := second.claim(w.r, "?wait=0"); status != 200 || len(claimed) != 0 {
		t.Fatalf("another Station is handed %+v (%d)", claimed, status)
	}
	if steps := w.flightText("/steps"); !strings.Contains(steps, `"status":"running"`) || !strings.Contains(steps, `"station_silent_since":"2026-12-12T`) || !strings.Contains(steps, `"may_run_until":"2026-12-12T`) {
		t.Errorf("the step: %s", steps)
	}
	status, body := w.result(w.st, stations.OutcomeSucceeded, "ok")
	check(t, status, body, 200, "the late report")
	if f := w.flightText(""); !strings.Contains(f, `"status":"succeeded"`) {
		t.Errorf("the Flight: %s", f)
	}
}

// A Station that ended a step by itself, or that started again, says so, and the next attempt of a repeated step begins at once instead of
// at the end of the lease. The word is for what the Station holds, and one with half of a name is refused.
func TestAStationsWordLetsTheNextAttemptBegin(t *testing.T) {
	for name, all := range map[string]bool{"one item": false, "everything": true} {
		t.Run(name, func(t *testing.T) {
			w := planStep(t, stepThatIsRepeated)
			if lease := w.holdSilent(w.st); lease.LeaseSeconds != 90 {
				t.Fatalf("the Station keeps a step that is repeated for %d seconds, want 90", lease.LeaseSeconds)
			}
			ends := w.clk.Now().Add(stations.Defaults().Lease)
			second := w.another()
			for what, c := range map[string]struct {
				by     *program
				body   map[string]any
				status int
				answer string
			}{
				"another Station": {second, map[string]any{"item": w.item, "fence": w.fence}, 200, `{"items":0}`},
				"another fence":   {w.st, map[string]any{"item": w.item, "fence": w.fence + 1}, 200, `{"items":0}`},
				"another item":    {w.st, map[string]any{"item": uuid.New(), "fence": 1}, 200, `{"items":0}`},
				"no fence":        {w.st, map[string]any{"item": w.item}, 422, ""},
				"no item":         {w.st, map[string]any{"fence": 1}, 422, ""},
			} {
				if status, answer := w.drops(c.by, c.body); status != c.status || c.answer != "" && answer != c.answer {
					t.Errorf("%s: %d %s, want %d %s", what, status, answer, c.status, c.answer)
				}
			}
			body := map[string]any{"item": w.item, "fence": w.fence}
			if all {
				body = map[string]any{}
			}
			if status, answer := w.drops(w.st, body); status != 200 || answer != `{"items":1}` {
				t.Fatalf("the word: %d %s", status, answer)
			}
			eventually(t, "the second attempt", func() bool {
				w.clk.Advance(100 * time.Millisecond)
				status, claimed := second.claim(w.r, "?wait=0")
				return status == 200 && len(claimed) == 1 && claimed[0].Kind == "pipelines.step"
			})
			if !w.clk.Now().Before(ends) {
				t.Errorf("the second attempt began %s after the first one's lease ended, want before", w.clk.Now().Sub(ends))
			}
		})
	}
}

// A cancel with force ends a Flight whose Station does not answer, for whoever may cancel; before the first cancel it is refused.
func TestACancelWithForceEndsAFlightWhoseStationIsSilent(t *testing.T) {
	w := planStep(t, stepNothingRepeats)
	w.holdSilent(w.st)
	w.clk.Advance(5 * time.Minute)
	cancel := func(who, key, body string) (int, string) {
		status, text, _ := w.r.call("POST", "/v1/organizations/acme/flights/"+w.flight.ID+"/cancel", who, body, "Idempotency-Key", key)
		return status, strings.ReplaceAll(text, " ", "")
	}
	if status, text := cancel(developer, "force-key-0001", `{"force":true}`); status != 409 {
		t.Errorf("force without a cancel: %d %s", status, text)
	}
	if status, text := cancel(developer, "force-key-0002", `{}`); status != 200 || !strings.Contains(text, `"stopping":true`) {
		t.Fatalf("the cancel: %d %s", status, text)
	}
	if status, text := cancel(developer, "force-key-0003", `{"force":true,"reason":"gone"}`); status != 422 {
		t.Errorf("force with a reason: %d %s", status, text)
	}
	if status, text := cancel(viewer, "force-key-0004", `{"force":true}`); status != 404 {
		t.Errorf("force by a person who only reads: %d %s", status, text)
	}
	if status, text := cancel(developer, "force-key-0005", `{"force":true}`); status != 200 || !strings.Contains(text, `"status":"canceled"`) {
		t.Fatalf("force: %d %s", status, text)
	}
	if steps := w.flightText("/steps"); !strings.Contains(steps, `"cause":"station_silent"`) || !strings.Contains(steps, `"may_run_until"`) {
		t.Errorf("the step: %s", steps)
	}
	if status, body := w.result(w.st, stations.OutcomeSucceeded, "ok"); status != 409 {
		t.Errorf("a late report: %d %s, want 409", status, body)
	}
}
