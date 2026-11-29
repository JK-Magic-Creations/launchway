package secrets

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// countingStore answers every key and counts how often it was asked.
type countingStore struct{ gets int }

func (s *countingStore) Get(context.Context, string, string) (string, error) {
	s.gets++
	return "value-of-the-store", nil
}

var migrateRef = pipeline.SecretRef{Store: "shop-db", Key: "migrate-url"}

func limitedResolver(branches, events []string) (*Resolver, *countingStore) {
	st := &countingStore{}
	r := NewResolver()
	r.AddLimited("shop-db", st, nil, nil, branches, events)
	return r, st
}

func TestAStoreLimitedByBranchAndEventAnswersOnlyThoseRuns(t *testing.T) {
	r, st := limitedResolver([]string{"main"}, []string{"push", "manual"})
	for _, c := range []struct {
		name    string
		o       Origin
		allowed bool
		reason  string
	}{
		{"main by push", Origin{"main", "push"}, true, ""},
		{"main by hand", Origin{"main", "manual"}, true, ""},
		{"a feature branch", Origin{"feature/x", "push"}, false, "branch"},
		{"a branch whose name starts like main", Origin{"main-fix", "push"}, false, "branch"},
		{"a pull request, even one from a fork whose branch is called main", Origin{"main", "pull_request"}, false, "event"},
		{"a pull request with no branch", Origin{"", "pull_request"}, false, "no branch"},
		{"a schedule", Origin{"main", "schedule"}, false, "event"},
		{"a draft", Origin{"main", "draft"}, false, "event"},
		{"no branch", Origin{"", "push"}, false, "no branch"},
		{"no event", Origin{"main", ""}, false, "no branch or no event"},
		{"nothing", Origin{}, false, "no branch or no event"},
	} {
		before := st.gets
		v, err := r.LookupFrom(ctx, "shop", c.o, migrateRef)
		if c.allowed {
			if err != nil || v == "" || st.gets != before+1 {
				t.Errorf("%s: %q %v (asked the store %d times)", c.name, v, err, st.gets-before)
			}
			continue
		}
		if err == nil || v != "" || st.gets != before {
			t.Errorf("%s: allowed, or the store was asked: %q %v", c.name, v, err)
			continue
		}
		wantNotFound(t, err, c.reason)
		if strings.Contains(err.Error(), "value-of-the-store") {
			t.Errorf("%s: the message has a value: %v", c.name, err)
		}
	}
}

func TestALookupWithNoRunBehindItIsRefusedByALimitedStore(t *testing.T) {
	r, st := limitedResolver([]string{"main"}, nil)
	_, err := r.Lookup(ctx, "shop", migrateRef)
	wantNotFound(t, err, "no branch or no event")
	if st.gets != 0 {
		t.Error("the store was asked")
	}
}

// Setting one list still needs both values to be there, and the other list does not limit.
func TestOneListSetStillNeedsBothValues(t *testing.T) {
	r, st := limitedResolver(nil, []string{"push"})
	if _, err := r.LookupFrom(ctx, "shop", Origin{"", "push"}, migrateRef); err == nil {
		t.Error("a run with no branch was answered by a store limited by event")
	}
	if _, err := r.LookupFrom(ctx, "shop", Origin{"any/branch", "push"}, migrateRef); err != nil {
		t.Errorf("events only: %v", err)
	}
	if _, err := r.LookupFrom(ctx, "shop", Origin{"any/branch", "manual"}, migrateRef); err == nil {
		t.Error("an event that is not listed was answered")
	}
	if st.gets != 1 {
		t.Errorf("the store was asked %d times", st.gets)
	}
}

// A store with no limits answers as before, from any run and with no origin.
func TestAStoreWithNoBranchOrEventLimitIsUnchanged(t *testing.T) {
	r, st := limitedResolver(nil, nil)
	for _, o := range []Origin{{}, {"feature/x", "pull_request"}, {"main", "push"}} {
		if _, err := r.LookupFrom(ctx, "shop", o, migrateRef); err != nil {
			t.Errorf("%+v: %v", o, err)
		}
	}
	if _, err := r.Lookup(ctx, "shop", migrateRef); err != nil || st.gets != 4 {
		t.Errorf("%v, %d", err, st.gets)
	}
}

// A refusal is decided again for every lookup: it is not remembered for the store, the key or the project,
// and an answer is not either.
func TestARefusedLookupIsNeverRememberedAcrossLeases(t *testing.T) {
	r, st := limitedResolver([]string{"main"}, []string{"push"})
	feature, main := Origin{"feature/x", "push"}, Origin{"main", "push"}
	steps := []struct {
		o    Origin
		ok   bool
		gets int
	}{
		{feature, false, 0}, {main, true, 1}, {feature, false, 1}, {main, true, 2}, {Origin{"main", "pull_request"}, false, 2}, {main, true, 3},
	}
	for i, s := range steps {
		_, err := r.LookupFrom(ctx, "shop", s.o, migrateRef)
		if (err == nil) != s.ok || st.gets != s.gets {
			t.Fatalf("lookup %d (%+v): err %v, store asked %d times, want ok=%v and %d", i, s.o, err, st.gets, s.ok, s.gets)
		}
	}
}

func TestStoreLimitsAreReadAndCheckedFromTheConfiguration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "migrate-url"), []byte("postgresql://u:pw@h/d"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "stores.yaml")
	body := "shop-db:\n  type: file\n  dir: " + dir + "\n  branches: [main, \"release/*\"]\n  events: [push]\n  projects: [shop]\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Open(c)
	if err != nil {
		t.Fatal(err)
	}
	for o, ok := range map[Origin]bool{{"main", "push"}: true, {"release/1.2", "push"}: true, {"feature/x", "push"}: false, {"main", "pull_request"}: false} {
		if _, err := r.LookupFrom(ctx, "shop", o, migrateRef); (err == nil) != ok {
			t.Errorf("%+v: %v", o, err)
		}
	}
	for _, c := range []struct {
		cfg  StoreConfig
		want string
	}{
		{StoreConfig{Type: "env", Events: []string{"pushes"}}, "not allowed"},
		{StoreConfig{Type: "env", Events: []string{"tag"}}, "not allowed"},
		{StoreConfig{Type: "env", Branches: []string{""}}, "empty pattern"},
		{StoreConfig{Type: "env", Branches: []string{"[a"}}, "not a valid pattern"},
	} {
		_, err := Open(Config{"shop-db": c.cfg})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.cfg, err, c.want)
		}
	}
}

// Until the server marks runs that carry code or inputs that were never on the branch, a limited store may
// list only push, must list it, and must say which Repositories may read it.
func TestALimitedStoreMayListOnlyPushAndNeedsProjects(t *testing.T) {
	ok := StoreConfig{Type: "env", Projects: []string{"shop"}, Branches: []string{"main"}, Events: []string{"push"}}
	if _, err := Open(Config{"shop-db": ok}); err != nil {
		t.Fatalf("the allowed form: %v", err)
	}
	for _, ev := range []string{"manual", "webhook", "schedule", "pull_request", "draft", "tag", "pushes", "lookup"} {
		c := ok
		c.Events = []string{"push", ev}
		if _, err := Open(Config{"shop-db": c}); err == nil || !strings.Contains(err.Error(), ev) || !strings.Contains(err.Error(), "never on the branch") {
			t.Errorf("events with %s: %v", ev, err)
		}
		c.Events = []string{ev}
		if _, err := Open(Config{"shop-db": c}); err == nil {
			t.Errorf("events [%s] alone was accepted", ev)
		}
	}
	noEvents := ok
	noEvents.Events = nil
	if _, err := Open(Config{"shop-db": noEvents}); err == nil || !strings.Contains(err.Error(), "events") {
		t.Errorf("branches without events: %v", err)
	}
	noProjects := ok
	noProjects.Projects = nil
	if _, err := Open(Config{"shop-db": noProjects}); err == nil || !strings.Contains(err.Error(), "projects") {
		t.Errorf("limits without projects: %v", err)
	}
	onlyEvents := StoreConfig{Type: "env", Projects: []string{"shop"}, Events: []string{"push"}}
	if _, err := Open(Config{"shop-db": onlyEvents}); err == nil || !strings.Contains(err.Error(), "branches") {
		t.Errorf("events without branches: %v", err)
	}
	unlimited := StoreConfig{Type: "env"}
	if _, err := Open(Config{"shop-db": unlimited}); err != nil {
		t.Errorf("an unlimited store with no projects: %v", err)
	}
}

func TestLimitedSaysWhichStoresAreLimited(t *testing.T) {
	r := NewResolver()
	r.AddLimited("by-branch", &countingStore{}, nil, nil, []string{"main"}, nil)
	r.AddLimited("by-event", &countingStore{}, nil, nil, nil, []string{"push"})
	r.Add("open", &countingStore{}, nil, nil)
	for name, want := range map[string]bool{"by-branch": true, "by-event": true, "open": false, "absent": false} {
		if got := r.Limited(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
