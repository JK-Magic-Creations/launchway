package api

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/runner"
)

// An enrolled Runner of an Organization other than the default one is served as that Organization's, whatever it said about
// itself: the Scope its identity carries is the one its token was found in.
func TestCallerInfoGivesAnEnrolledRunnerItsOwnOrganization(t *testing.T) {
	e := newWallEnv(t)
	_, secret := e.joinTokenOf(t, "bravo")
	hc := e.runnerHTTP("bravo")
	if _, err := runner.Join(t.Context(), hc, e.runnerURL("bravo"), secret, filepath.Join(t.TempDir(), "b"), "bravo",
		runner.JoinFacts{Name: "bravo", OS: "linux", Arch: "amd64", Version: "t", Executor: "host"}); err != nil {
		t.Fatal(err)
	}
	list, err := e.eng.RunnerAuthorityOf(e.scope["bravo"]).RunnerIdentities()
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	id, err := e.eng.RunnerAuthorityOf(e.scope["bravo"]).RunnerIdentity(list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/v1/runner/lease", nil)
	r = r.WithContext(context.WithValue(r.Context(), runnerIdentityKey{}, id))
	for name, said := range map[string]engine.RunnerInfo{"none said": {ID: "x"}, "the default said": {ID: "x", Scope: e.eng.LiveScope()}} {
		got := e.api.callerInfo(r, said)
		if got.Scope != e.scope["bravo"] || got.Scope == e.eng.LiveScope() {
			t.Errorf("%s: the enrolled runner of bravo is in %v, want %v", name, got.Scope, e.scope["bravo"])
		}
	}
}
