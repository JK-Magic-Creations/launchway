package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// A person sees the changes of the Repositories they may read, and a change they may not read is not there.
func TestChangeRecordsOverHTTP(t *testing.T) {
	e := setupAuth(t, envOpts{})
	ada, vic, nobody := e.signIn(t, "ada"), e.signIn(t, "vic"), e.signIn(t, "nobody")
	cs, sc := e.api.Engine.Changes(), e.api.Engine.InventoryScope()
	for _, c := range []store.Change{
		{ID: "chg_pay", Project: "payments", Repository: "pay-api", Environment: "production", Version: "1.2.0", State: store.ChangeImplementing, Receipt: true, Starter: "ada", Why: "Fix rounding", CreatedAt: 20},
		{ID: "chg_web", Project: "storefront", Repository: "web", Environment: "production", Version: "9.0.0", State: store.ChangeClosedSuccess, CreatedAt: 10},
		{ID: "chg_link", Project: "payments", ExternalID: "CHG0042", State: store.ChangeRecorded, Source: store.ChangeSourceLink, CreatedAt: 5},
	} {
		if _, err := cs.Insert(sc, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := cs.AddEvent(sc, "chg_pay", store.ChangeEvent{At: 21, Kind: "opened", Actor: "ada", Detail: "Launch pay-api 1.2.0 to production"}); err != nil {
		t.Fatal(err)
	}
	ids := func(b *browser, query string) []string {
		t.Helper()
		r := b.do("GET", e.srv.URL+"/api/v1/changes"+query, "")
		if r.status != 200 {
			t.Fatalf("list %s: %d %s", query, r.status, r.body)
		}
		var list []store.Change
		if err := json.Unmarshal(r.body, &list); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range list {
			out = append(out, c.ID)
		}
		return out
	}
	same := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	same(ids(ada, ""), "chg_pay", "chg_web", "chg_link") // an administrator sees everything, newest first
	same(ids(ada, "?open=1"), "chg_pay")
	same(ids(ada, "?repository=web"), "chg_web")
	same(ids(ada, "?project=payments"), "chg_pay", "chg_link")
	same(ids(vic, ""), "chg_pay") // a viewer on pay-* sees pay-api's change, not web's, and no link
	same(ids(vic, "?repository=web"))
	same(ids(nobody, ""))

	r := ada.do("GET", e.srv.URL+"/api/v1/changes/chg_pay", "")
	var one struct {
		Change store.Change        `json:"change"`
		Events []store.ChangeEvent `json:"events"`
	}
	if err := json.Unmarshal(r.body, &one); err != nil || r.status != 200 || one.Change.Why != "Fix rounding" || !one.Change.Receipt || len(one.Events) != 1 || one.Events[0].Kind != "opened" {
		t.Fatalf("one change: %d %s", r.status, r.body)
	}
	if r := vic.do("GET", e.srv.URL+"/api/v1/changes/chg_pay", ""); r.status != 200 {
		t.Fatalf("a viewer could not read a change of a Repository they read: %d", r.status)
	}
	// Not allowed answers as not found: the same as a change that is nowhere.
	for _, id := range []string{"chg_web", "chg_link", "chg_nowhere"} {
		got := vic.do("GET", e.srv.URL+"/api/v1/changes/"+id, "")
		control := vic.do("GET", e.srv.URL+"/api/v1/changes/chg_x", "")
		if got.status != 404 || strings.ReplaceAll(string(got.body), id, "chg_x") != string(control.body) {
			t.Fatalf("%s: %d %s (a change that is nowhere answers %d %s)", id, got.status, got.body, control.status, control.body)
		}
	}
}
