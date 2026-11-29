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

// Two Git sources from one repository (a chart path pinned to a commit, a values reference on a branch) are two
// sources: the comparison in the spec's order is not off pin.
func TestSourcesOfOneRepositoryAreNotConfused(t *testing.T) {
	const repo = "https://git.example/gitops.git"
	pin := strings.Repeat("ab", 20)
	app := map[string]any{
		"spec": map[string]any{"sources": []any{
			map[string]any{"repoURL": repo, "path": "chart", "targetRevision": pin},
			map[string]any{"repoURL": repo, "ref": "values", "targetRevision": "main"},
			map[string]any{"repoURL": "https://other.example/x.git", "targetRevision": "main"}}},
		"status": map[string]any{
			"sync": map[string]any{"status": "Synced", "revisions": []any{pin, "v", "w"},
				"comparedTo": map[string]any{"sources": []any{
					map[string]any{"repoURL": repo, "path": "chart", "targetRevision": pin},
					map[string]any{"repoURL": repo, "ref": "values", "targetRevision": "main"},
					map[string]any{"repoURL": "https://other.example/x.git", "targetRevision": "main"}}}},
			"health": map[string]any{"status": "Healthy"}}}
	spec := Spec{Kind: "deploy", Commit: "c0ffee", Health: "application", Windows: "wait"}
	st := ReduceApplication(app, spec, "https://other.example/x.git", func(string) (bool, error) { return true, nil })
	if len(st.ComparedOffPin) != 0 || Evaluate(spec, Snapshot{App: st}).Outcome != Succeeded {
		t.Fatalf("%v %+v", st.ComparedOffPin, Evaluate(spec, Snapshot{App: st}))
	}
	// A comparison at another commit of the chart path is off pin, and it is the chart path that is named.
	app["status"].(map[string]any)["sync"].(map[string]any)["revisions"] = []any{strings.Repeat("cd", 20), "v", "w"}
	st = ReduceApplication(app, spec, "https://other.example/x.git", func(string) (bool, error) { return true, nil })
	if len(st.ComparedOffPin) != 1 || !strings.HasPrefix(st.ComparedOffPin[0], "source 0 ") {
		t.Fatalf("%v", st.ComparedOffPin)
	}
	// A comparison that lists no source for the spec's pinned one is not judged.
	app["status"].(map[string]any)["sync"].(map[string]any)["comparedTo"] = map[string]any{"sources": []any{
		map[string]any{"repoURL": repo, "path": "elsewhere", "targetRevision": pin}}}
	app["status"].(map[string]any)["sync"].(map[string]any)["revisions"] = []any{strings.Repeat("cd", 20)}
	if st = ReduceApplication(app, spec, "https://other.example/x.git", func(string) (bool, error) { return true, nil }); len(st.ComparedOffPin) != 0 {
		t.Fatalf("%v", st.ComparedOffPin)
	}
}

// An application with no source list is never judged off pin.
func TestNoSourcesIsNotOffPin(t *testing.T) {
	if got := comparedOffPin(map[string]any{}, []any{"1.0.0"}, nil, 0); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	if got := comparedOffPin(nil, nil, nil, -1); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}
