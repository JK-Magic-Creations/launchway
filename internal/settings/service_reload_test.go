package settings

import (
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/config"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// When the stored configuration cannot be read as one consistent set (it kept changing), the reload applies nothing: the
// configuration in effect and the revision it is at stay, and the next poll reads again and applies the change.
func TestReloadKeepsTheConfigurationWhenTheStoredOneCannotBeReadConsistently(t *testing.T) {
	eng := openEngine(t, testdb.New(t))
	s := New(eng, bootOIDC(t, t.TempDir(), true), quietLog())
	applied := 0
	if err := s.Load(func(*config.Config, *Layout) error { applied++; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(s.Engine().LiveScope(), "ada", []Change{change("project", "web", `{"repo":"https://git.example.com/web.git"}`)}); err != nil {
		t.Fatal(err)
	}
	cur, rev, before := s.cur, s.rev, applied

	// Another server stores a change; this one's reads of it fail as the churn error.
	if _, _, err := eng.WriteConfig(eng.LiveScope(), rev, "ada", []engine.ConfigWrite{{Kind: "project", Name: "api", Action: engine.ConfigUpdate, Spec: []byte(`{"repo":"https://git.example.com/api.git"}`), IfVersion: -1}}, nil); err != nil {
		t.Fatal(err)
	}
	s.snapshot = func(store.Scope) (int64, []engine.ConfigObject, error) { return 0, nil, store.ErrConfigChurn }
	if err := s.Refresh(); !errors.Is(err, store.ErrConfigChurn) {
		t.Fatalf("Refresh: %v", err)
	}
	if applied != before || s.cur != cur || s.rev != rev {
		t.Fatalf("the failed read changed what is in effect: applied %d->%d, revision %d->%d", before, applied, rev, s.rev)
	}

	s.snapshot = nil
	if err := s.Refresh(); err != nil || applied != before+1 || s.rev != rev+1 || len(s.cur.Projects) != 2 {
		t.Fatalf("the next poll: %v, applied %d, revision %d, %d projects", err, applied-before, s.rev, len(s.cur.Projects))
	}
}
