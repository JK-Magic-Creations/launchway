package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/auth"
)

func init() { testPeople["lena"] = []string{"pay-leads"} }

// leadsEnv is the sign-in server where lena leads pay-api (the admin role on it, and on nothing else).
func leadsEnv(t *testing.T) *authEnv {
	t.Helper()
	p, err := auth.NewPolicy([]auth.Binding{
		{Group: "admins", Role: auth.Admin},
		{Group: "pay-ops", Role: auth.Operator, Projects: []string{"pay-*"}},
		{Group: "pay-view", Role: auth.Viewer, Projects: []string{"pay-*"}},
		{Group: "pay-leads", Role: auth.Admin, Projects: []string{"pay-api"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return setupAuth(t, envOpts{policy: p})
}

type dashAnswer struct {
	Layout     DashboardLayout `json:"layout"`
	Customized bool            `json:"customized"`
	Following  *struct {
		Project string `json:"project"`
		Name    string `json:"name"`
	} `json:"following"`
	Shared []SharedLayout `json:"shared"`
}

func getDash(t *testing.T, b *browser, base string) dashAnswer {
	t.Helper()
	var a dashAnswer
	r := b.do("GET", base+"/api/v1/me/dashboard", "")
	if r.status != 200 {
		t.Fatalf("GET /me/dashboard: %d %s", r.status, r.body)
	}
	r.json(t, &a)
	return a
}

func widgetIDs(l DashboardLayout) string {
	var out []string
	for _, w := range l.Widgets {
		out = append(out, w.ID)
	}
	return strings.Join(out, ",")
}

func TestASharedLayoutIsAdoptedOrFollowed(t *testing.T) {
	e := leadsEnv(t)
	base := e.srv.URL
	lena, vic, otto, nobody := e.signIn(t, "lena"), e.signIn(t, "vic"), e.signIn(t, "otto"), e.signIn(t, "nobody")
	share := func(who *browser, project, body string) int {
		return who.do("PUT", base+"/api/v1/projects/"+project+"/dashboard", body).status
	}

	// Only the lead of a Project shares with it.
	if got := share(vic, "pay-api", `{"layout":{"widgets":[{"id":"needs","size":"m"}]}}`); got != 403 {
		t.Errorf("a viewer sharing: %d", got)
	}
	if got := share(otto, "pay-api", `{"layout":{"widgets":[{"id":"needs","size":"m"}]}}`); got != 403 {
		t.Errorf("an operator sharing: %d", got)
	}
	if got := share(lena, "web", `{"layout":{"widgets":[{"id":"needs","size":"m"}]}}`); got != 403 && got != 404 {
		t.Errorf("a lead of another Project sharing here: %d", got)
	}
	if got := share(lena, "pay-api", `{"name":"Pay team","layout":{"widgets":[{"id":"nope","size":"m"}]}}`); got != 400 {
		t.Errorf("an invalid layout: %d", got)
	}
	if got := share(lena, "pay-api", `{"name":"Pay team","layout":{"widgets":[{"id":"clearances","size":"s"},{"id":"finished","size":"m","scope":"team"}]}}`); got != 200 {
		t.Fatalf("lena sharing: %d", got)
	}

	// Members who can read the Project see the offer; others do not, and cannot take it.
	if a := getDash(t, vic, base); len(a.Shared) != 1 || a.Shared[0].Project != "pay-api" || a.Shared[0].Name != "Pay team" || a.Shared[0].By != "lena" {
		t.Errorf("vic's offers: %+v", a.Shared)
	}
	if a := getDash(t, nobody, base); len(a.Shared) != 0 {
		t.Errorf("a person who cannot read the Project was offered its layout: %+v", a.Shared)
	}
	if r := nobody.do("POST", base+"/api/v1/me/dashboard/shared", `{"project":"pay-api","mode":"adopt"}`); r.status != 404 {
		t.Errorf("adopting what you cannot see: %d", r.status)
	}
	if r := vic.do("POST", base+"/api/v1/me/dashboard/shared", `{"project":"pay-api","mode":"borrow"}`); r.status != 400 {
		t.Errorf("an unknown mode: %d", r.status)
	}

	// Adopting copies: later changes of the lead do not reach the copy.
	if r := vic.do("POST", base+"/api/v1/me/dashboard/shared", `{"project":"pay-api","mode":"adopt"}`); r.status != 200 {
		t.Fatalf("adopt: %d %s", r.status, r.body)
	}
	if a := getDash(t, vic, base); !a.Customized || a.Following != nil || widgetIDs(a.Layout) != "clearances,finished" {
		t.Errorf("after adopting: %+v", a)
	}

	// Following is kept in sync, until the person arranges their own.
	if r := otto.do("POST", base+"/api/v1/me/dashboard/shared", `{"project":"pay-api","mode":"follow"}`); r.status != 200 {
		t.Fatalf("follow: %d %s", r.status, r.body)
	}
	if a := getDash(t, otto, base); a.Customized || a.Following == nil || a.Following.Project != "pay-api" || widgetIDs(a.Layout) != "clearances,finished" {
		t.Errorf("following: %+v", a)
	}
	if got := share(lena, "pay-api", `{"name":"Pay team","layout":{"widgets":[{"id":"queue","size":"s"}]}}`); got != 200 {
		t.Fatalf("lena changing the shared layout: %d", got)
	}
	if a := getDash(t, otto, base); widgetIDs(a.Layout) != "queue" || a.Following == nil {
		t.Errorf("a follower did not get the change: %+v", a)
	}
	// Choosing only a viewing or a period does not stop following: the shared layout stays, with the new choice laid on it.
	if r := otto.do("PUT", base+"/api/v1/me/dashboard", `{"viewing":"mine","period":90}`); r.status != 200 {
		t.Fatalf("a viewing alone: %d %s", r.status, r.body)
	}
	if a := getDash(t, otto, base); a.Customized || a.Following == nil || widgetIDs(a.Layout) != "queue" || a.Layout.Viewing != "mine" || a.Layout.Period != 90 {
		t.Errorf("a follower who chose a viewing: %+v", a)
	}
	if a := getDash(t, vic, base); widgetIDs(a.Layout) != "clearances,finished" {
		t.Errorf("an adopter's copy changed: %+v", a)
	}
	if r := otto.do("PUT", base+"/api/v1/me/dashboard", `{"widgets":[{"id":"needs","size":"m"}]}`); r.status != 200 {
		t.Fatalf("customizing: %d", r.status)
	}
	if got := share(lena, "pay-api", `{"name":"Pay team","layout":{"widgets":[{"id":"setup","size":"s"}]}}`); got != 200 {
		t.Fatal(got)
	}
	if a := getDash(t, otto, base); a.Following != nil || widgetIDs(a.Layout) != "needs" || !a.Customized {
		t.Errorf("after customizing, a follower keeps their own: %+v", a)
	}

	// Stopping to follow keeps what the person sees.
	if r := vic.do("POST", base+"/api/v1/me/dashboard/shared", `{"project":"pay-api","mode":"follow"}`); r.status != 200 {
		t.Fatal(r.status)
	}
	if r := vic.do("DELETE", base+"/api/v1/me/dashboard/shared", ""); r.status != 200 {
		t.Fatal(r.status)
	}
	if a := getDash(t, vic, base); a.Following != nil || !a.Customized || widgetIDs(a.Layout) != "setup" {
		t.Errorf("after unfollowing: %+v", a)
	}

	// Taking the share away takes the offer away, and a follower falls back to the role's default.
	if r := otto.do("POST", base+"/api/v1/me/dashboard/shared", `{"project":"pay-api","mode":"follow"}`); r.status != 200 {
		t.Fatal(r.status)
	}
	if r := vic.do("DELETE", base+"/api/v1/projects/pay-api/dashboard", ""); r.status != 403 {
		t.Errorf("a viewer unsharing: %d", r.status)
	}
	if r := lena.do("DELETE", base+"/api/v1/projects/pay-api/dashboard", ""); r.status != 200 {
		t.Fatalf("unsharing: %d", r.status)
	}
	var a dashAnswer
	json.Unmarshal(otto.do("GET", base+"/api/v1/me/dashboard", "").body, &a)
	if a.Following != nil || len(a.Shared) != 0 {
		t.Errorf("after unsharing: %+v", a)
	}
}
