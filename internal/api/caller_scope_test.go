package api

import (
	"net/http/httptest"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A runner's Organization is the one the server found its token in (the installation's own, for the shared and the
// pool tokens), never what the runner said about itself: without it every lease is refused, and with a runner's own
// word it could lease another Organization's work.
func TestCallerInfoGivesTheRunnerItsOwnOrganization(t *testing.T) {
	eng, err := engine.Open(engine.Options{Database: testdb.New(t), Logger: quiet()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close() })
	s := &Server{Engine: eng, RunnerToken: "secret", Actor: "tester", Log: quiet()}
	r := httptest.NewRequest("POST", "/api/v1/runner/lease", nil)
	for name, said := range map[string]store.Scope{"none said": {}, "its own said": eng.LiveScope()} {
		got := s.callerInfo(r, engine.RunnerInfo{ID: "x", Scope: said})
		if !got.Scope.Valid() || got.Scope != eng.LiveScope() {
			t.Errorf("%s: the shared token's runner is in %v, want the installation's %v", name, got.Scope, eng.LiveScope())
		}
	}
}
