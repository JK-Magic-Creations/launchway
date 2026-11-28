package api

import (
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/source"
)

const lookupPipeline = `
pipeline: app
inputs:
  cluster:
    type: choice
    options_from: { source: lookup, with: { step: clusters } }
  team: { type: string }
  note: { type: string }
steps:
  clusters:
    kind: lookup
    image: alpine
    reads: [team]
    run: 'echo options=[\"a\"] >> "$LAUNCHWAY_OUTPUTS"'
  gate: {kind: approval, message: "Ship it?"}
`

func lookupEnv(t *testing.T) *authEnv {
	t.Helper()
	dir := t.TempDir()
	return setupAuth(t, envOpts{projects: []source.Project{
		{Name: "pay-look", URL: gitRepo(t, filepath.Join(dir, "look"), lookupPipeline), Poll: time.Hour},
	}})
}

// lookupRuns counts the Sorties that make option lists.
func lookupRuns(t *testing.T, e *authEnv) int {
	t.Helper()
	runs, err := e.eng.ListRuns(engine.RunFilter{Project: "pay-look", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range runs {
		if r.Event == pipeline.EventLookup {
			n++
		}
	}
	return n
}

func TestLookupNeedsTheOperatorRoleAndStartsOnlyWhatItReads(t *testing.T) {
	e := lookupEnv(t)
	otto, vic := e.signIn(t, "otto"), e.signIn(t, "vic")
	url := e.srv.URL + "/api/v1/projects/pay-look/inputs/resolve"

	// A person who may only read does not make code run, and is told why.
	r := vic.do(http.MethodPost, url, `{"ref":"main","inputs":{"team":"x"}}`)
	if r.status != 200 || !strings.Contains(string(r.body), "operator role") {
		t.Fatalf("a reader's resolve: %d %s", r.status, r.body)
	}
	if n := lookupRuns(t, e); n != 0 {
		t.Fatalf("a reader started %d lookups", n)
	}
	// A reader's refusal does not trip the source for an operator.
	for range 4 {
		vic.do(http.MethodPost, url, `{"ref":"main","inputs":{"team":"x"}}`)
	}

	// An operator's resolve starts one; typing in a field the step does not read starts none; the same answers share one.
	var st pipeline.FormState
	r = otto.do(http.MethodPost, url, `{"ref":"main","inputs":{"team":"x"}}`)
	r.json(t, &st)
	if st.Fields[0].Options == nil || st.Fields[0].Options.Status != pipeline.OptionsPreparing {
		t.Fatalf("operator's resolve: %s", r.body)
	}
	for _, note := range []string{"a", "ab", "abc"} {
		otto.do(http.MethodPost, url, `{"ref":"main","inputs":{"team":"x","note":"`+note+`"}}`)
	}
	if n := lookupRuns(t, e); n != 1 {
		t.Fatalf("%d lookups for one set of answers", n)
	}
	// Validating and starting never make a new list.
	r = otto.do(http.MethodPost, e.srv.URL+"/api/v1/projects/pay-look/inputs/validate", `{"ref":"main","inputs":{"team":"y","cluster":"a"}}`)
	if !strings.Contains(string(r.body), `"valid":false`) || lookupRuns(t, e) != 1 {
		t.Fatalf("validate: %s, %d lookups", r.body, lookupRuns(t, e))
	}
}

func TestLookupLimitsAreForOneFlightAndOnePerson(t *testing.T) {
	e := lookupEnv(t)
	otto := e.signIn(t, "otto")
	url := e.srv.URL + "/api/v1/projects/pay-look/inputs/resolve"
	for i, team := range []string{"a", "b", "c", "d"} {
		if i > 0 {
			time.Sleep(lookupEvery + 50*time.Millisecond) // a person starts one a second at most
		}
		otto.do(http.MethodPost, url, `{"ref":"main","inputs":{"team":"`+team+`"}}`)
	}
	if n := lookupRuns(t, e); n != maxLookupsPerPerson {
		t.Fatalf("one person has %d lookups open, the limit is %d", n, maxLookupsPerPerson)
	}
}

func TestLookupTableIsSweptAndOneCallStarts(t *testing.T) {
	f := &formsState{lookups: map[string]*lookupRun{}, lastStart: map[string]time.Time{}}
	now := time.Now()
	f.lookups["old"] = &lookupRun{started: now.Add(-lookupKeptFor - time.Second), scope: "p", user: "u"}
	f.lookups["done"] = &lookupRun{started: now, scope: "p", user: "u", done: true}
	f.lookups["open"] = &lookupRun{started: now, scope: "p", user: "u"}
	f.lookups["other"] = &lookupRun{started: now, scope: "q", user: "u"}
	f.sweep(now)
	if _, ok := f.lookups["old"]; ok {
		t.Fatal("an old lookup is kept")
	}
	if flight, person := f.open(now, "p", "u"); flight != 1 || person != 1 {
		t.Fatalf("open lookups of p: %d, of u: %d (a finished one and another Repository's do not count)", flight, person)
	}
}

func TestOnlyOneOfManyCallsStartsTheLookup(t *testing.T) {
	e := lookupEnv(t)
	otto := e.signIn(t, "otto")
	url := e.srv.URL + "/api/v1/projects/pay-look/inputs/resolve"
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			otto.do(http.MethodPost, url, `{"ref":"main","inputs":{"team":"x"}}`)
		}()
	}
	wg.Wait()
	if n := lookupRuns(t, e); n != 1 {
		t.Fatalf("%d lookups from six calls at once", n)
	}
}

func TestLookupSortieHasNoSecretsAndSendsNothing(t *testing.T) {
	e := lookupEnv(t)
	otto := e.signIn(t, "otto")
	otto.do(http.MethodPost, e.srv.URL+"/api/v1/projects/pay-look/inputs/resolve", `{"ref":"main","inputs":{"team":"x"}}`)
	runs, _ := e.eng.ListRuns(engine.RunFilter{Project: "pay-look", Limit: 10})
	for _, r := range runs {
		if r.Event != pipeline.EventLookup {
			continue
		}
		d, err := e.eng.GetRun(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if d.Graph.Step("clusters").Secrets != nil || len(d.Graph.Inputs) != 3 {
			t.Fatalf("the lookup Flight: %+v", d.Graph.Steps)
		}
		for _, in := range d.Graph.Inputs {
			if in.From != "" || in.Default != nil {
				t.Fatalf("input %s carries a variable or a default", in.Name)
			}
		}
		return
	}
	t.Fatal("no lookup Flight")
}
