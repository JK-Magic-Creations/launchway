package deploy

import (
	"strings"
	"testing"
)

// shopApp is a two-source application as the cluster shows it: the chart pinned in its spec, the GitOps repository
// on a branch; compared and applied are what its status says.
func shopApp(pin string, compared, applied []any) map[string]any {
	st := map[string]any{
		"sync":   map[string]any{"status": "Synced", "revisions": compared},
		"health": map[string]any{"status": "Healthy"},
	}
	if applied != nil {
		st["operationState"] = map[string]any{"phase": "Succeeded", "syncResult": map[string]any{"revisions": applied}}
	}
	return map[string]any{
		"spec": map[string]any{"sources": []any{
			map[string]any{"repoURL": "https://charts.example", "chart": "shop", "targetRevision": pin},
			map[string]any{"repoURL": "https://git.example/gitops.git", "targetRevision": "main"}}},
		"status": st}
}

func verdictFor(kind string, app map[string]any) Verdict {
	spec := Spec{Kind: kind, Commit: "c0ffee", Health: "application", Windows: "wait"}
	st := ReduceApplication(app, spec, "https://git.example/gitops.git", func(string) (bool, error) { return true, nil })
	return Evaluate(spec, Snapshot{App: st})
}

// A comparison at the old chart pin with the new values, Synced and Healthy, is a mixed state: not a pass. The
// launch passes once the comparison is at the pin the application asks for.
func TestSyncedAtTheWrongChartPinIsNotAPass(t *testing.T) {
	for _, kind := range []string{"deploy", "rollback"} { // a rollback's intended pin is the old one, which the spec shows after the pin revert
		v := verdictFor(kind, shopApp("2.0.0", []any{"1.0.0", "newvalues"}, nil))
		if v.Outcome != Continue || !strings.Contains(v.Detail, "waiting for a comparison at the intended chart pin") {
			t.Fatalf("%s: %+v", kind, v)
		}
		if v := verdictFor(kind, shopApp("2.0.0", []any{"2.0.0", "newvalues"}, nil)); v.Outcome != Succeeded {
			t.Fatalf("%s: %+v", kind, v)
		}
	}
	// the rollback: the spec is back at the old pin, the comparison still at the new one
	if v := verdictFor("rollback", shopApp("1.0.0", []any{"2.0.0", "v"}, nil)); v.Outcome != Continue {
		t.Fatalf("%+v", v)
	}
	if v := verdictFor("rollback", shopApp("1.0.0", []any{"1.0.0", "v"}, nil)); v.Outcome != Succeeded {
		t.Fatalf("%+v", v)
	}
}

// Sources that name no single revision (a version range, a branch), a source not compared yet, and an application
// with one source behave as before.
func TestNoPinnedSourceBehavesAsBefore(t *testing.T) {
	for _, pin := range []string{"1.*", "~1.0.0", "main"} {
		if v := verdictFor("deploy", shopApp(pin, []any{"1.4.2", "v"}, nil)); v.Outcome != Succeeded {
			t.Fatalf("%s: %+v", pin, v)
		}
	}
	if v := verdictFor("deploy", shopApp("2.0.0", []any{"", "v"}, nil)); v.Outcome != Succeeded {
		t.Fatalf("%+v", v)
	}
	one := map[string]any{"spec": map[string]any{"source": map[string]any{"repoURL": "https://git.example/gitops.git", "targetRevision": "main"}},
		"status": map[string]any{"sync": map[string]any{"status": "Synced", "revision": "v"}, "health": map[string]any{"status": "Healthy"}}}
	if v := verdictFor("deploy", one); v.Outcome != Succeeded {
		t.Fatalf("%+v", v)
	}
}

// The chart pin changed while the deployment was watched: the verdict is a failure, not a wait that never ends.
func TestAChangedPinFailsTheDeployment(t *testing.T) {
	spec := Spec{Kind: "deploy", Commit: "c0ffee", Health: "application", Windows: "wait"}
	app := &App{Found: true, Sync: "Synced", Health: "Healthy", Contains: b(true), PinChanged: []string{"source 0 (shop) is at \"1.0.0\", the deployment wants \"2.0.0\""}}
	v := Evaluate(spec, Snapshot{App: app})
	if v.Outcome != Failed || !strings.Contains(v.Detail, "chart pin was changed") || !strings.Contains(v.Detail, "wants \"2.0.0\"") {
		t.Fatalf("%+v", v)
	}
	app.PinChanged = nil
	if v := Evaluate(spec, Snapshot{App: app}); v.Outcome != Succeeded {
		t.Fatalf("%+v", v)
	}
}

// Comparison revisions belong to the sources the comparison used, which can be in another order than the spec's.
func TestComparedRevisionsAreMatchedBySource(t *testing.T) {
	app := shopApp("2.0.0", []any{"v", "2.0.0"}, nil) // the comparison lists the GitOps source first
	st := app["status"].(map[string]any)["sync"].(map[string]any)
	st["comparedTo"] = map[string]any{"sources": []any{
		map[string]any{"repoURL": "https://git.example/gitops.git", "targetRevision": "main"},
		map[string]any{"repoURL": "https://charts.example", "chart": "shop", "targetRevision": "2.0.0"}}}
	if v := verdictFor("deploy", app); v.Outcome != Succeeded {
		t.Fatalf("%+v", v)
	}
}
