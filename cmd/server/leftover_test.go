package main

import (
	"context"
	"log/slog"
	"strings"
	"testing"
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
