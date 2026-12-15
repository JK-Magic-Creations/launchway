package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// formerBuild is the rule of a build that declared a setting, gone.limit, which the server under test does not.
type formerBuild struct{}

func (formerBuild) CheckSetting(string, string, string) (string, error) { return "5", nil }

func (formerBuild) Declares(module, name string) bool { return module == "gone" && name == "limit" }

// A value an Organization was given for a setting the build no longer declares is named when the server starts (a warning, and it
// serves) and by -check (the check passes), and the operator clears it: nothing is named after that.
func TestTheStartAndTheCheckNameTheValuesOfSettingsTheBuildNoLongerDeclares(t *testing.T) {
	s := newSetup(t)
	cell, org := seedOrganization(t, s, formerBuild{})
	if err := cell.SetModuleSetting(t.Context(), org, "gone", "limit", "5"); err != nil {
		t.Fatal(err)
	}
	want := org.ID().String() + " gone.limit"
	out, err := startWith(t, s, "-check")
	if err != nil || !strings.Contains(out, "settings: 1 values left over from settings this build does not declare, to clear: "+want) {
		t.Fatalf("the check of a database with a value left over: %v\n%s", err, out)
	}
	logs := &logLines{told: make(chan struct{}, 1)}
	ctx, stop := context.WithCancel(t.Context())
	r := launchLogging(ctx, t, s, wiring{}, stop, logs)
	r.stop()
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
	if n := logs.warned("settings", want); n != 1 {
		t.Errorf("%d warnings name the value left over, want 1: %v", n, logs.lines)
	}
	if err = cell.ClearModuleSetting(t.Context(), org, "gone", "limit"); err != nil {
		t.Fatal(err)
	}
	out, err = startWith(t, s, "-check")
	if err != nil || !strings.Contains(out, "settings: no value left over") {
		t.Errorf("the check after the clear: %v\n%s", err, out)
	}
}

// The search for the values left over is advisory and bounded by a time: when it runs out the server still starts, with a warning that
// says the search is incomplete, and -check prints that the scan is incomplete and passes.
func TestASearchForLeftOverValuesThatRunsOutOfTimeIsReportedAndTheServerStarts(t *testing.T) {
	s := newSetup(t)
	cell, org := seedOrganization(t, s, formerBuild{})
	if err := cell.SetModuleSetting(t.Context(), org, "gone", "limit", "5"); err != nil {
		t.Fatal(err)
	}
	a, err := configure(append(append([]string{}, s.args...), "-check"))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = serve(t.Context(), t.Context(), slog.New(slog.DiscardHandler), a, wiring{leftoverBudget: time.Nanosecond}, &out); err != nil {
		t.Errorf("the check of a search that ran out of time: %v", err)
	}
	if !strings.Contains(out.String(), "settings: scan incomplete (") || !strings.Contains(out.String(), "ok schema") {
		t.Errorf("the check does not say the scan is incomplete, and the rest passed:\n%s", out.String())
	}
	logs := &logLines{told: make(chan struct{}, 1)}
	ctx, stop := context.WithCancel(t.Context())
	r := launchLogging(ctx, t, s, wiring{leftoverBudget: time.Nanosecond}, stop, logs)
	r.stop()
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
	if n := logs.warned("msg", "the search for values left over from settings this build does not declare is incomplete; the server starts"); n != 1 {
		t.Errorf("%d warnings say the search is incomplete, want 1: %v", n, logs.lines)
	}
}

// warned counts the lines at the level of a warning whose attribute key holds text.
func (l *logLines) warned(key, text string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, line := range l.lines {
		if got, ok := line[key].(string); ok && line["level"] == slog.LevelWarn.String() && strings.Contains(got, text) {
			n++
		}
	}
	return n
}
