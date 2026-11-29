package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// viewEnv is the sign-in server with two Projects (payments holds pay-api, shop holds web), three Flights (two of
// pay-api, one of web) and these people: ada (admin everywhere, so in no Project by the binding that covers all),
// otto (operator on pay-*), vic (viewer on pay-*), dana (operator on web) and nobody.
func viewEnv(t *testing.T) (*authEnv, map[string]string) {
	t.Helper()
	p, err := auth.NewPolicy([]auth.Binding{
		{Group: "admins", Role: auth.Admin},
		{Group: "pay-ops", Role: auth.Operator, Projects: []string{"pay-*"}},
		{Group: "pay-view", Role: auth.Viewer, Projects: []string{"pay-*"}},
		{User: "dana", Role: auth.Operator, Projects: []string{"web"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := setupAuth(t, envOpts{policy: p})
	ada := e.signIn(t, "ada")
	for _, n := range []string{"payments", "shop"} {
		if r := ada.do("POST", e.srv.URL+"/api/v1/units", `{"name":"`+n+`"}`); r.status != 201 {
			t.Fatalf("%s: %d %s", n, r.status, r.body)
		}
	}
	runs := map[string]string{}
	for key, c := range map[string][2]string{"otto-pay": {"pay-api", "otto"}, "else-pay": {"pay-api", "someone-else"}, "dana-web": {"web", "dana"}} {
		r, err := e.api.Projects.StartRun(context.Background(), c[0], "main", c[1], nil)
		if err != nil {
			t.Fatal(err)
		}
		runs[key] = r.ID
	}
	// The Projects hold the Repositories (the settings are changed after the Flights started, which read the source).
	for flight, unit := range map[string]string{"pay-api": "payments", "web": "shop"} {
		if r := ada.do("PUT", e.srv.URL+"/api/v1/config/projects/"+flight, `{"unit":"`+unit+`","spec":{"repo":"/tmp/x/`+flight+`"}}`); r.status != 200 && r.status != 201 {
			t.Fatalf("%s: %d %s", flight, r.status, r.body)
		}
	}
	return e, runs
}

func runIDs(t *testing.T, b *browser, url string) ([]string, int) {
	t.Helper()
	r := b.do("GET", url, "")
	var list []struct {
		ID string `json:"id"`
	}
	if r.status == 200 {
		r.json(t, &list)
	}
	var out []string
	for _, x := range list {
		out = append(out, x.ID)
	}
	slices.Sort(out)
	return out, r.status
}

func sortedIDs(ids ...string) []string { slices.Sort(ids); return ids }

// The three viewings mean one thing each, on the server, for the Flights list.
func TestViewingRulesOnFlights(t *testing.T) {
	e, run := viewEnv(t)
	u := e.srv.URL + "/api/v1/runs?limit=50"
	ada, otto, vic, dana, nobody := e.signIn(t, "ada"), e.signIn(t, "otto"), e.signIn(t, "vic"), e.signIn(t, "dana"), e.signIn(t, "nobody")
	all3 := sortedIDs(run["otto-pay"], run["else-pay"], run["dana-web"])
	for _, c := range []struct {
		name string
		who  *browser
		q    string
		want []string
	}{
		{"everything, an administrator", ada, "&view=all", all3},
		{"everything, a person who reads pay-*", otto, "&view=all", sortedIDs(run["otto-pay"], run["else-pay"])},
		{"everything, a viewer", vic, "&view=all", sortedIDs(run["otto-pay"], run["else-pay"])},
		{"everything, nobody", nobody, "&view=all", nil},
		{"mine: the ones I started", otto, "&view=mine", sortedIDs(run["otto-pay"])},
		{"mine: another person's", dana, "&view=mine", sortedIDs(run["dana-web"])},
		{"mine: an administrator who started none", ada, "&view=mine", nil},
		{"my projects: the Project I am named on", otto, "&view=team", sortedIDs(run["otto-pay"], run["else-pay"])},
		{"my projects: a viewer named on pay-*", vic, "&view=team", sortedIDs(run["otto-pay"], run["else-pay"])},
		{"my projects: dana is named on web", dana, "&view=team", sortedIDs(run["dana-web"])},
		{"my projects: an administrator's binding covers all, so it is not a membership", ada, "&view=team", nil},
		{"my projects: nobody", nobody, "&view=team", nil},
		{"a Project", ada, "&view=all&unit=shop", sortedIDs(run["dana-web"])},
		{"a Repository", ada, "&view=all&project=pay-api", sortedIDs(run["otto-pay"], run["else-pay"])},
		{"a Repository and mine", otto, "&view=mine&project=pay-api", sortedIDs(run["otto-pay"])},
	} {
		got, status := runIDs(t, c.who, u+c.q)
		if status != 200 || !slices.Equal(got, c.want) {
			t.Errorf("%s: %d %v, want %v", c.name, status, got, c.want)
		}
	}
	// Status lists: a comma list is several statuses.
	if got, status := runIDs(t, ada, u+"&status=failed,canceled"); status != 200 || len(got) != 0 {
		t.Errorf("a status list: %d %v", status, got)
	}
}

// The viewing narrows and never widens: what a person may not read is not there under any view, and naming it
// answers as naming something that does not exist.
func TestViewingNeverWidensAndNamesDoNotLeak(t *testing.T) {
	e, run := viewEnv(t)
	vic, otto := e.signIn(t, "vic"), e.signIn(t, "otto")
	for _, ep := range []string{"/api/v1/runs", "/api/v1/deployments", "/api/v1/approvals", "/api/v1/home", "/api/v1/findings/summary", "/api/v1/runners/summary", "/api/v1/units", "/api/v1/insights"} {
		for _, view := range []string{"mine", "team", "all"} {
			r := vic.do("GET", e.srv.URL+ep+"?view="+view, "")
			if r.status != 200 {
				t.Errorf("%s view=%s: %d %s", ep, view, r.status, r.body)
				continue
			}
			if strings.Contains(string(r.body), run["dana-web"]) || (ep != "/api/v1/units" && strings.Contains(string(r.body), `"web"`)) {
				t.Errorf("%s view=%s shows something of web, which a pay-* viewer may not read: %s", ep, view, r.body)
			}
		}
	}
	// A Repository, Project, application or environment the person cannot read answers as one that is not there.
	for _, ep := range []string{"/api/v1/runs", "/api/v1/deployments", "/api/v1/approvals", "/api/v1/home", "/api/v1/findings/summary", "/api/v1/runners/summary", "/api/v1/pulls/inbox", "/api/v1/units", "/api/v1/insights"} {
		// The Flights and Launches lists have always answered an empty list for both; the others answer 404 for both.
		for _, param := range []string{"project", "unit", "application", "environment"} {
			hidden := map[string]string{"project": "web", "unit": "shop", "application": "web-app", "environment": "staging"}[param]
			absent := map[string]string{"project": "no-such-repo", "unit": "no-such-unit", "application": "no-such-app", "environment": "no-such-env"}[param]
			a, b := otto.do("GET", e.srv.URL+ep+"?"+param+"="+hidden, ""), otto.do("GET", e.srv.URL+ep+"?"+param+"="+absent, "")
			if a.status != b.status || (a.status != 404 && a.status != http.StatusServiceUnavailable && string(a.body) != string(b.body)) {
				t.Errorf("%s %s: hidden %d %s, absent %d %s", ep, param, a.status, a.body, b.status, b.body)
			}
			if a.status == 404 && !strings.EqualFold(strings.TrimSpace(string(a.body)), strings.TrimSpace(string(b.body))) {
				t.Errorf("%s %s: the 404s differ: %s | %s", ep, param, a.body, b.body)
			}
		}
	}
	if r := otto.do("GET", e.srv.URL+"/api/v1/runs?view=sideways", ""); r.status != 400 {
		t.Errorf("an unknown view: %d", r.status)
	}
	if r := otto.do("GET", e.srv.URL+"/api/v1/runs?pipeline=ci", ""); r.status != 400 {
		t.Errorf("a pipeline without a Repository: %d", r.status)
	}
}

type waitRow struct {
	engine.Approval
	MayApprove bool   `json:"may_approve"`
	MayReject  bool   `json:"may_reject"`
	ApproveWhy string `json:"approve_why"`
	WaitsOnMe  bool   `json:"waits_on_me"`
	Checked    bool   `json:"checked"`
}

// A Clearance waits on a person exactly when they may approve it, and the list and the action agree.
func TestClearancesWaitingOnMeAgreeWithTheDecision(t *testing.T) {
	e, run := viewEnv(t)
	list := func(b *browser, q string) map[string]waitRow {
		var rows []waitRow
		r := b.do("GET", e.srv.URL+"/api/v1/approvals"+q, "")
		if r.status != 200 {
			t.Fatalf("%s: %d %s", q, r.status, r.body)
		}
		r.json(t, &rows)
		out := map[string]waitRow{}
		for _, x := range rows {
			out[x.RunID] = x
		}
		return out
	}
	otto, vic, dana, ada := e.signIn(t, "otto"), e.signIn(t, "vic"), e.signIn(t, "dana"), e.signIn(t, "ada")
	// Everything: the Clearances of the Repositories I may read, each saying whether I may approve.
	all := list(otto, "?view=all")
	if len(all) != 2 || all[run["otto-pay"]].MayApprove || !all[run["otto-pay"]].MayReject || !all[run["else-pay"]].MayApprove {
		t.Fatalf("otto, everything: %+v", all)
	}
	if why := all[run["otto-pay"]].ApproveWhy; !strings.Contains(why, "started this run") {
		t.Errorf("the reason is the decision's own: %q", why)
	}
	// Mine: only what waits on me. A Clearance I may reject but not approve does not.
	if mine := list(otto, "?view=mine"); len(mine) != 1 || !mine[run["else-pay"]].WaitsOnMe {
		t.Fatalf("otto, mine: %+v", mine)
	}
	// A viewer may read them and decide none.
	if v := list(vic, "?view=all"); len(v) != 2 || v[run["else-pay"]].MayApprove || v[run["else-pay"]].MayReject || !strings.Contains(v[run["else-pay"]].ApproveWhy, "operator") {
		t.Fatalf("vic: %+v", v)
	}
	if v := list(vic, "?view=mine"); len(v) != 0 {
		t.Fatalf("vic, mine: %+v", v)
	}
	// An administrator reads all three, may decide each (the starters are other people), and Mine is all three.
	if a := list(ada, "?view=mine"); len(a) != 3 {
		t.Fatalf("ada, mine: %+v", a)
	}
	if d := list(dana, "?view=team"); len(d) != 1 || d[run["dana-web"]].MayApprove {
		t.Fatalf("dana, my projects: %+v (dana started it)", d)
	}
	// The action agrees with the list: approving is allowed exactly where the list says it is.
	for id, row := range list(otto, "?view=all") {
		code := otto.do("POST", e.srv.URL+"/api/v1/runs/"+id+"/steps/"+row.StepID+"/approve", `{}`).status
		if row.MayApprove != (code == 200) {
			t.Errorf("otto on %s: the list says may_approve=%v and the approval answered %d", id, row.MayApprove, code)
		}
	}
}

// Home's lists of Flights follow the viewing's own rule: Mine is the Flights the person started, in any Repository they may
// read, while the list of Projects under Mine is My Projects.
func TestHomeFlightsFollowTheViewing(t *testing.T) {
	e, run := viewEnv(t)
	ids := func(b *browser, q string) []string {
		var h struct {
			Running []struct {
				ID string `json:"id"`
			} `json:"running"`
		}
		r := b.do("GET", e.srv.URL+"/api/v1/home"+q, "")
		if r.status != 200 {
			t.Fatalf("%s: %d %s", q, r.status, r.body)
		}
		r.json(t, &h)
		var out []string
		for _, x := range h.Running {
			out = append(out, x.ID)
		}
		slices.Sort(out)
		return out
	}
	otto, dana, ada := e.signIn(t, "otto"), e.signIn(t, "dana"), e.signIn(t, "ada")
	for _, c := range []struct {
		who  *browser
		q    string
		want []string
	}{
		{otto, "?view=mine", sortedIDs(run["otto-pay"])},
		{dana, "?view=mine", sortedIDs(run["dana-web"])},
		{ada, "?view=mine", nil}, // an administrator who started none
		{ada, "?view=team", nil}, // and is named on no Repository
		{ada, "?view=all", sortedIDs(run["otto-pay"], run["else-pay"], run["dana-web"])},
		{otto, "?view=team&project=pay-api", sortedIDs(run["otto-pay"], run["else-pay"])},
	} {
		if got := ids(c.who, c.q); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.q, got, c.want)
		}
	}
}

// Past the cap on rows whose rights are worked out, a row says it was not checked and is never offered as something the
// person may decide; under Mine such rows are left out and counted in a header.
func TestClearancesPastTheCheckingCapAreNeverActionable(t *testing.T) {
	e, _ := viewEnv(t)
	old := decisionRowsCap
	decisionRowsCap = 1
	t.Cleanup(func() { decisionRowsCap = old })
	ada := e.signIn(t, "ada")
	var rows []waitRow
	r := ada.do("GET", e.srv.URL+"/api/v1/approvals?view=all", "")
	r.json(t, &rows)
	if len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
	checked := 0
	for _, x := range rows {
		if x.Checked == (x.ApproveWhy != "" && strings.Contains(x.ApproveWhy, "Not checked")) {
			t.Errorf("checked and not-checked disagree: %+v", x)
		}
		if x.MayApprove {
			checked++
		} else if x.ApproveWhy == "" || !strings.Contains(x.ApproveWhy, "Not checked") || x.MayReject || x.WaitsOnMe {
			t.Errorf("an unchecked row is offered or silent: %+v", x)
		}
	}
	if checked != 1 {
		t.Errorf("%d rows were checked, want exactly the cap (1)", checked)
	}
	mine := ada.do("GET", e.srv.URL+"/api/v1/approvals?view=mine", "")
	var m []waitRow
	mine.json(t, &m)
	if len(m) != 1 || mine.header.Get("X-Launchway-Unchecked") != "2" {
		t.Errorf("mine: %d rows, unchecked header %q", len(m), mine.header.Get("X-Launchway-Unchecked"))
	}
}

// "Mine" is one rule: the person started the Flight or wrote its commit (by a verified address of theirs). A Flight a bot
// started for otto's commit is otto's in Home, in the Flights list and in the Launches' rule alike; a person with the same
// display name but another address does not match it.
func TestAFlightAStartedByABotForMyCommitIsMineEverywhere(t *testing.T) {
	e, _ := viewEnv(t)
	p, err := pipeline.Parse([]byte(gatedPipeline))
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.eng.CreateRun(e.eng.LiveScope(), engine.NewRun{Project: "pay-api", Pipeline: p, Trigger: engine.Trigger{Event: "push", Branch: "main", Actor: "build-bot", Author: "otto@example.com"}, Source: engine.Source{Kind: "dir", Path: "/tmp"}})
	if err != nil {
		t.Fatal(err)
	}
	otto, vic := e.signIn(t, "otto"), e.signIn(t, "vic")
	if got, _ := runIDs(t, otto, e.srv.URL+"/api/v1/runs?view=mine"); !slices.Contains(got, r.ID) {
		t.Errorf("/runs: %v want %s", got, r.ID)
	}
	if got, _ := runIDs(t, vic, e.srv.URL+"/api/v1/runs?view=mine"); slices.Contains(got, r.ID) {
		t.Errorf("another person's /runs: %v", got)
	}
	var h struct {
		Running []struct {
			ID   string `json:"id"`
			Mine bool   `json:"mine"`
		} `json:"running"`
	}
	otto.do("GET", e.srv.URL+"/api/v1/home?view=mine", "").json(t, &h)
	found := false
	for _, x := range h.Running {
		found = found || (x.ID == r.ID && x.Mine)
	}
	if !found {
		t.Errorf("Home's Flights in the air: %+v want %s", h.Running, r.ID)
	}
	// The Launches' rule is the same fragment over the same table.
	cond, args := store.WhereRunMadeBy("id", "otto", []string{"otto@example.com"})
	if n, err := e.eng.CountRuns(cond, args); err != nil || n < 1 {
		t.Errorf("the Launch rule: %d %v", n, err)
	}
	cond, args = store.WhereRunMadeBy("id", "vic", nil)
	if n, _ := e.eng.CountRuns(cond+" AND id = ?", append(args, r.ID)); n != 0 {
		t.Errorf("another person matched the Launch rule: %d", n)
	}
	// A display name never matches, and an address nobody vouched for for this person names nobody.
	if f := (rowFilter{User: "x", Names: e.api.verifiedAddresses(&identity{User: "x", Profile: store.Profile{Name: "Otto", Email: "other@example.com"}})}); f.MadeBy("someone", "Otto") || len(f.Names) != 0 {
		t.Error("a display name or an unvouched address matched")
	}
}

// A token limited to some Repositories is never served the owner's wider answer, not even right after the owner's own call,
// and the same context spelled another way is one cache entry.
func TestHomeAnswersAreNotSharedWithALimitedToken(t *testing.T) {
	e, run := viewEnv(t)
	ada := e.signIn(t, "ada")
	base := e.srv.URL
	_, tok, r := ada.makeToken(base, `{"name":"pay only","role":"viewer","projects":["pay-*"],"expires_in_days":30}`)
	if r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	owner := ada.do("GET", base+"/api/v1/home?view=all", "")
	if !strings.Contains(string(owner.body), run["dana-web"]) {
		t.Fatalf("the owner's own answer should hold web's Flight: %s", owner.body)
	}
	cli := newBrowser(t)
	for _, q := range []string{"?view=all", "?days=30&view=all", ""} {
		got := cli.get(base+"/api/v1/home"+q, bearer(tok)...)
		if got.status != 200 || strings.Contains(string(got.body), run["dana-web"]) || strings.Contains(string(got.body), `"web"`) {
			t.Errorf("home%s with the limited token: %d %s", q, got.status, got.body)
		}
	}
	if contextKey(dashContext{Viewing: "all"}, "") != contextKey(dashContext{Viewing: "all"}, "") {
		t.Error("the key is not stable")
	}
}

// The old spellings and a filter that does not apply are refused, not ignored (ignoring them would answer wider than asked).
func TestRefusedParametersAreRefused(t *testing.T) {
	e, _ := viewEnv(t)
	otto, ada := e.signIn(t, "otto"), e.signIn(t, "ada")
	base := e.srv.URL
	for _, c := range []struct {
		method, path, body string
		who                *browser
		want               int
	}{
		{"GET", "/api/v1/insights?flight=pay-api", "", otto, 400},
		{"GET", "/api/v1/insights?squadron=payments", "", otto, 400},
		{"GET", "/api/v1/runs?flight=pay-api", "", otto, 400},
		{"PUT", "/api/v1/me/dashboard?scope=project&id=pay-api", `{"widgets":[{"id":"needs","size":"m"}]}`, otto, 400},
		{"GET", "/api/v1/me/dashboard?scope=project&id=pay-api", "", otto, 400},
		{"GET", "/api/v1/dashboard/widgets?scope=project", "", otto, 400},
		{"GET", "/api/v1/dashboards/roles/developer?scope=project", "", ada, 400},
		{"GET", "/api/v1/home?project=pay-api&pipeline=ci", "", otto, 200},
		{"GET", "/api/v1/home?pipeline=ci", "", otto, 400},
		{"GET", "/api/v1/approvals?project=pay-api&pipeline=ci", "", otto, 400},
		{"GET", "/api/v1/deployments?project=pay-api&pipeline=ci", "", otto, 400},
		{"GET", "/api/v1/insights?project=pay-api&pipeline=ci", "", otto, 400},
		{"GET", "/api/v1/runners/summary?project=pay-api&pipeline=ci", "", otto, 400},
		{"GET", "/api/v1/units?project=pay-api&pipeline=ci", "", otto, 400},
		{"GET", "/api/v1/runs?project=pay-api&pipeline=ci", "", otto, 200},
		{"GET", "/api/v1/findings/summary?project=pay-api&pipeline=ci", "", otto, 200},
		{"GET", "/api/v1/runs?attention=needs&view=mine", "", otto, 200},
		{"GET", "/api/v1/runs?attention=needs&view=sideways", "", otto, 400},
	} {
		if got := c.who.do(c.method, base+c.path, c.body).status; got != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, got, c.want)
		}
	}
	// Nothing was written by the refused PUT.
	if a := getDash(t, otto, base); a.Customized {
		t.Errorf("a refused PUT wrote the person's Home: %+v", a)
	}
	// The answer of a level has a level, not a scope; a level's PUT with no widgets keeps the arrangement, like Home's.
	put := func(body string) string {
		r := otto.do("PUT", base+"/api/v1/me/dashboard?level=project&id=pay-api", body)
		if r.status != 200 {
			t.Fatalf("%s: %d %s", body, r.status, r.body)
		}
		return string(r.body)
	}
	put(`{"widgets":[{"id":"metrics","size":"l"}]}`)
	out := put(`{"viewing":"mine","period":7}`)
	if !strings.Contains(out, `"level":"project"`) || strings.Contains(out, `"scope"`) || !strings.Contains(out, `"id":"metrics"`) || !strings.Contains(out, `"viewing":"mine"`) || !strings.Contains(out, `"period":7`) {
		t.Errorf("the level's answer: %s", out)
	}
}

// Two tokens of ONE person, one wide and one limited to pay-*, called back to back: the limited one never gets the wide one's answer.
func TestTwoTokensOfOnePersonDoNotShareAHomeAnswer(t *testing.T) {
	e, run := viewEnv(t)
	ada := e.signIn(t, "ada")
	base := e.srv.URL
	_, wide, r1 := ada.makeToken(base, `{"name":"wide","expires_in_days":30}`)
	_, narrow, r2 := ada.makeToken(base, `{"name":"narrow","role":"viewer","projects":["pay-*"],"expires_in_days":30}`)
	if r1.status != 201 || r2.status != 201 {
		t.Fatalf("%d %d", r1.status, r2.status)
	}
	cli := newBrowser(t)
	for i := 0; i < 2; i++ {
		got := cli.get(base+"/api/v1/home?view=all", bearer(wide)...)
		if !strings.Contains(string(got.body), run["dana-web"]) {
			t.Fatalf("the wide token should see web's Flight: %s", got.body)
		}
		got = cli.get(base+"/api/v1/home?view=all", bearer(narrow)...)
		if strings.Contains(string(got.body), run["dana-web"]) || strings.Contains(string(got.body), `"web"`) {
			t.Fatalf("the limited token got the wide token's answer: %s", got.body)
		}
	}
}

// An address vouched for by two people names neither, however its letters are cased: a second user presenting another user's
// address (in other case) does not get that user's commits as Mine, and the first does not lose or gain by it silently.
func TestAnAddressTwoPeopleVouchForNamesNobody(t *testing.T) {
	e, _ := viewEnv(t)
	e.signIn(t, "otto") // otto@example.com, vouched for by the provider
	otto := &identity{User: "otto", Profile: store.Profile{Email: "otto@example.com"}}
	if got := e.api.verifiedAddresses(otto); len(got) == 0 {
		t.Fatal("otto's own address should name him")
	}
	now := time.Now().UnixMilli()
	if err := e.eng.SignIn("mallory", nil, engine.Profile{Email: "OTTO@example.com", Verified: true}, "mallory-session-hash", now, now+3600_000, now-1); err != nil {
		t.Fatal(err)
	}
	viewMemos.Delete(e.api) // the memo of a few seconds would still hold otto's earlier answer
	mallory := &identity{User: "mallory", Profile: store.Profile{Email: "OTTO@example.com"}}
	if got := e.api.verifiedAddresses(mallory); len(got) != 0 {
		t.Errorf("mallory matches %v", got)
	}
	if got := e.api.verifiedAddresses(otto); len(got) != 0 {
		t.Errorf("an address two people vouch for still names otto: %v", got)
	}
	f := rowFilter{User: "mallory", Names: e.api.verifiedAddresses(mallory)}
	if f.MadeBy("someone", "otto@example.com") {
		t.Error("otto's commit is mallory's")
	}
	// A non-ASCII address names nobody.
	if got := e.api.verifiedAddresses(&identity{User: "zoe", Profile: store.Profile{Email: "ZÖE@example.com"}}); len(got) != 0 {
		t.Errorf("a non-ASCII address matched: %v", got)
	}
}

// Home narrows to one pipeline of a Repository: its Flights in the air, finished and the things they make need.
func TestHomeNarrowsToOnePipeline(t *testing.T) {
	e, run := viewEnv(t)
	otto := e.signIn(t, "otto")
	count := func(q string) int {
		var h struct {
			Running []struct{ ID string } `json:"running"`
			Needs   []struct{}            `json:"needs"`
		}
		r := otto.do("GET", e.srv.URL+"/api/v1/home"+q, "")
		if r.status != 200 {
			t.Fatalf("%s: %d %s", q, r.status, r.body)
		}
		r.json(t, &h)
		return len(h.Running)
	}
	if n := count("?project=pay-api&pipeline=default"); n != 2 {
		t.Errorf("the default pipeline's Flights: %d, want 2 (%s, %s)", n, run["otto-pay"], run["else-pay"])
	}
	if n := count("?project=pay-api&pipeline=no-such-pipeline"); n != 0 {
		t.Errorf("another pipeline: %d", n)
	}
}

// The per-caller memo of a viewing filter is never shared between callers whose rights can differ (a session and a limited token
// of the same person, two tokens), and it stays bounded.
func TestTheViewMemoIsPerCallerAndBounded(t *testing.T) {
	e, _ := viewEnv(t)
	session := &identity{User: "ada", Via: viaSession, Profile: store.Profile{Email: "ada@example.com"}}
	wide := &identity{User: "ada", Via: viaToken, tokenID: "tok_wide", Profile: store.Profile{Email: "ada@example.com"}}
	narrow := &identity{User: "ada", Via: viaToken, tokenID: "tok_narrow", scope: []string{"pay-*"}, Profile: store.Profile{Email: "ada@example.com"}}
	keys := map[string]bool{callerKey(session): true, callerKey(wide): true, callerKey(narrow): true}
	if len(keys) != 3 {
		t.Fatalf("callers share a key: %v", keys)
	}
	if callerKey(session) != callerKey(&identity{User: "ada", Via: viaSession, Profile: store.Profile{Email: "ada@example.com"}}) {
		t.Error("the same caller has two keys")
	}
	for i := 0; i < viewMemoMax*2; i++ {
		e.api.viewMemoOf(&identity{User: fmt.Sprintf("user-%d", i), Via: viaSession})
	}
	v, _ := viewMemos.Load(e.api)
	tab := v.(*memoTable)
	tab.mu.Lock()
	n := len(tab.m)
	tab.mu.Unlock()
	if n > viewMemoMax {
		t.Errorf("the memo holds %d callers, at most %d", n, viewMemoMax)
	}
}
