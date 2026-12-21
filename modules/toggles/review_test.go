package toggles_test

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Archiving a toggle at the moment a state is kept that names it as a prerequisite in a production-like environment never lets both
// through: either the archive waits for the state and is refused, or the state finds the toggle archived and is refused.
func TestAnArchiveAndAStateThatNamesTheToggleAreNeverBothKept(t *testing.T) {
	s := newServer(t)
	const rounds = 16
	for i := range rounds {
		needed, needing := fmt.Sprintf("needed-%d", i), fmt.Sprintf("needing-%d", i)
		s.make(t, needed, "", "boolean", "")
		s.make(t, needing, "", "boolean", "")
		stateTag := s.status(t, 200, "read the state", "GET", "/toggles/"+needing+"/environments/production", "").etag
		toggleTag := s.status(t, 200, "read the toggle", "GET", "/toggles/"+needed, "").etag
		var codes [2]int
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			codes[0] = s.callAs(t, "owner", "acme", "PUT", "/toggles/"+needing+"/environments/production/protected", stateOn(needed), "If-Match", stateTag).status
		}()
		go func() {
			defer wg.Done()
			<-start
			codes[1] = s.callAs(t, "owner", "acme", "POST", "/toggles/"+needed+"/archive", "{}", "If-Match", toggleTag).status
		}()
		close(start)
		wg.Wait()
		if !(codes[0] == 200 && codes[1] == 422) && !(codes[0] == 422 && codes[1] == 200) {
			t.Errorf("round %d: the state change answered %d and the archive %d, want exactly one kept", i, codes[0], codes[1])
		}
		archived := yes(s.status(t, 200, "read the toggle", "GET", "/toggles/"+needed, "").body["archived"])
		named := yes(s.status(t, 200, "read the state", "GET", "/toggles/"+needing+"/environments/production", "").body["on"])
		if archived && named {
			t.Errorf("round %d: the toggle is archived and a live toggle names it as a prerequisite in production", i)
		}
	}
}

// Changes of states of toggles that name each other's toggles (one names the toggle the other is changing) wait for the environment's lock
// and for nothing else: they all finish inside the test's own time limit, and each is kept.
func TestChangesOfStatesThatNameEachOthersTogglesDoNotDeadlock(t *testing.T) {
	s := newServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	const rounds = 20
	for i := range rounds {
		a, b, c := fmt.Sprintf("first-%d", i), fmt.Sprintf("second-%d", i), fmt.Sprintf("third-%d", i)
		for _, key := range []string{a, b, c} {
			s.make(t, key, "", "boolean", "")
		}
		tags := map[string]string{}
		for _, key := range []string{a, b} {
			tags[key] = s.status(t, 200, "read "+key, "GET", "/toggles/"+key+"/environments/dev", "").etag
		}
		codes := make(chan [2]any, 2)
		start := make(chan struct{})
		for _, change := range []struct{ key, names string }{{a, b}, {b, c}} {
			go func() {
				<-start
				codes <- [2]any{change.key, s.callAs(t, "owner", "acme", "PUT", "/toggles/"+change.key+"/environments/dev", stateOn(change.names), "If-Match", tags[change.key]).status}
			}()
		}
		close(start)
		for range 2 {
			select {
			case got := <-codes:
				if got[1] != 200 {
					t.Errorf("round %d: the change of %v answered %v, want 200", i, got[0], got[1])
				}
			case <-ctx.Done():
				t.Fatalf("round %d: the changes did not finish: %v", i, ctx.Err())
			}
		}
	}
}

// deleteProject deletes the Project of acme in the name of the owner.
func (s *server) deleteProject(t *testing.T, id uuid.UUID) {
	t.Helper()
	ctx := actortest.User(t.Context(), owner, uuid.New())
	err := s.rec.InOrg(ctx, s.acme, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := s.places.Delete(ctx, tx, s.acme, id, false, func(projects.Project) error { return nil })
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The toggles of a Project that was deleted are not served, read or changed: every operation of the Project answers not found, though the
// rows stay (the Organization's list across its Projects still shows them until the Project's deletion sweeps them, which is not built).
func TestTheTogglesOfADeletedProjectAreNotLive(t *testing.T) {
	s := newServer(t)
	gone := s.project(t, "payments")
	in := gone.String() + "@"
	s.status(t, 201, "a toggle", "POST", in+"/toggles", `{"key":"checkout-redesign","type":"boolean"}`)
	s.status(t, 201, "an archived one", "POST", in+"/toggles", `{"key":"old-idea","type":"boolean"}`)
	s.status(t, 200, "archive it", "POST", in+"/toggles/old-idea/archive", "{}", "If-Match", s.status(t, 200, "read", "GET", in+"/toggles/old-idea", "").etag)
	tag := s.status(t, 200, "read the toggle", "GET", in+"/toggles/checkout-redesign", "").etag
	state := s.status(t, 200, "read the state", "GET", in+"/toggles/checkout-redesign/environments/dev", "").etag
	if got := s.status(t, 200, "it serves while the Project is there", "POST", in+"/environments/dev/evaluate", `{"key":"checkout-redesign"}`); text(got.body, "reason") != "off" {
		t.Errorf("an evaluation in a live Project: %v", got.body)
	}

	s.deleteProject(t, gone)
	s.status(t, 404, "create", "POST", in+"/toggles", `{"key":"another","type":"boolean"}`)
	s.status(t, 404, "read", "GET", in+"/toggles/checkout-redesign", "")
	s.status(t, 404, "list", "GET", in+"/toggles", "")
	s.status(t, 404, "change the description", "PATCH", in+"/toggles/checkout-redesign", `{"description":"x"}`, "If-Match", tag)
	s.status(t, 404, "archive", "POST", in+"/toggles/checkout-redesign/archive", "{}", "If-Match", tag)
	s.status(t, 404, "remove", "DELETE", in+"/toggles/old-idea", "", "If-Match", tag)
	s.status(t, 404, "read a state", "GET", in+"/toggles/checkout-redesign/environments/dev", "")
	s.status(t, 404, "set a state", "PUT", in+"/toggles/checkout-redesign/environments/dev", stateOn(), "If-Match", state)
	s.status(t, 404, "evaluate", "POST", in+"/environments/dev/evaluate", `{"key":"checkout-redesign"}`)
	if got := s.status(t, 200, "the list across the Projects", "GET", "all@/toggles?archived=true", ""); len(listed(got.body)) != 2 {
		t.Errorf("the rows of the deleted Project stay until a sweep: %v", got.body)
	}
	if f := s.facts("toggles.state_changed"); len(f) != 0 {
		t.Errorf("a refused change is no entry: %v", f)
	}
}

// A Project that is archived is frozen: its toggles are read and evaluated as before, and every write is refused as the creation of a toggle is.
func TestTheTogglesOfAnArchivedProjectAreReadAndEvaluatedButNotChanged(t *testing.T) {
	s := newServer(t)
	frozen := s.project(t, "payments")
	in := frozen.String() + "@"
	s.status(t, 201, "a toggle", "POST", in+"/toggles", `{"key":"checkout-redesign","type":"boolean"}`)
	s.status(t, 201, "an archived one", "POST", in+"/toggles", `{"key":"old-idea","type":"boolean"}`)
	oldTag := s.status(t, 200, "read", "GET", in+"/toggles/old-idea", "").etag
	archivedTag := s.status(t, 200, "archive it", "POST", in+"/toggles/old-idea/archive", "{}", "If-Match", oldTag).etag
	tag := s.status(t, 200, "read the toggle", "GET", in+"/toggles/checkout-redesign", "").etag
	set := s.status(t, 200, "on before the freeze", "PUT", in+"/toggles/checkout-redesign/environments/dev", stateOn(), "If-Match",
		s.status(t, 200, "read the state", "GET", in+"/toggles/checkout-redesign/environments/dev", "").etag)

	s.archiveProject(t, frozen)
	s.status(t, 200, "read", "GET", in+"/toggles/checkout-redesign", "")
	s.status(t, 200, "list", "GET", in+"/toggles", "")
	s.status(t, 200, "read a state", "GET", in+"/toggles/checkout-redesign/environments/dev", "")
	if got := s.status(t, 200, "evaluate", "POST", in+"/environments/dev/evaluate", `{"key":"checkout-redesign","context":[{"name":"key","value":"u"}]}`); !yes(got.body["value"]) {
		t.Errorf("a frozen Project still serves what was set: %v", got.body)
	}
	s.status(t, 409, "create", "POST", in+"/toggles", `{"key":"another","type":"boolean"}`)
	s.status(t, 409, "change the description", "PATCH", in+"/toggles/checkout-redesign", `{"description":"x"}`, "If-Match", tag)
	s.status(t, 409, "archive", "POST", in+"/toggles/checkout-redesign/archive", "{}", "If-Match", tag)
	s.status(t, 409, "remove an archived toggle", "DELETE", in+"/toggles/old-idea", "", "If-Match", archivedTag)
	s.status(t, 409, "set a state", "PUT", in+"/toggles/checkout-redesign/environments/dev", stateOff, "If-Match", set.etag)
	if got := s.status(t, 200, "unchanged", "GET", in+"/toggles/checkout-redesign/environments/dev", ""); !yes(got.body["on"]) {
		t.Errorf("a refused change was kept: %v", got.body)
	}
}

// A prerequisite names a toggle of the same Project: one that only another Project holds is a missing prerequisite.
func TestAPrerequisiteNamingAToggleOfAnotherProjectIsRefused(t *testing.T) {
	s := newServer(t)
	payments := s.project(t, "payments")
	s.status(t, 201, "a toggle only the other Project holds", "POST", payments.String()+"@/toggles", `{"key":"beta-only","type":"boolean"}`)
	s.make(t, "checkout-redesign", "", "boolean", "")
	got := s.put(t, "owner", 422, "name it as a prerequisite", "checkout-redesign", "dev", "", stateOn("beta-only"))
	if detail := text(got.body, "detail"); detail == "" {
		t.Errorf("the refusal says why: %v", got.body)
	}
	if read := s.status(t, 200, "read", "GET", "/toggles/checkout-redesign/environments/dev", ""); yes(read.body["stored"]) {
		t.Errorf("the refused state was kept: %v", read.body)
	}
	s.make(t, "beta-only", "", "boolean", "")
	s.put(t, "owner", 200, "the same key in this Project", "checkout-redesign", "dev", "", stateOn("beta-only"))
}

// The check of an archive asks the delivery module once for each environment, not once for each state that names the toggle, and an
// environment that is not production-like holds nothing.
func TestTheArchiveCheckAsksForEachEnvironmentOnce(t *testing.T) {
	s := newServer(t)
	s.make(t, "needed", "", "boolean", "")
	for i := range 3 {
		key := fmt.Sprintf("needing-%d", i)
		s.make(t, key, "", "boolean", "")
		s.put(t, "owner", 200, "names it in dev", key, "dev", "", stateOn("needed"))
		s.put(t, "owner", 200, "names it in staging", key, "staging", "", stateOn("needed"))
	}
	tag := s.status(t, 200, "read", "GET", "/toggles/needed", "").etag
	before := s.finds.Load()
	s.status(t, 200, "archive a toggle six states name, in two environments", "POST", "/toggles/needed/archive", "{}", "If-Match", tag)
	if asked := s.finds.Load() - before; asked != 2 {
		t.Errorf("the delivery module was asked %d times, want 2: once for dev and once for staging", asked)
	}
}

// A cursor of a list is a position of the list's own shape: one that decodes to another number of parts answers invalid_cursor, and never
// starts again at the first page.
func TestAListCursorOfAnotherShapeIsRefused(t *testing.T) {
	s := newServer(t)
	s.make(t, "checkout-redesign", "", "boolean", "")
	s.make(t, "dark-mode", "", "boolean", "")
	codec, err := api.NewCursorCodec(clock.NewFake(time.Date(2026, 1, 7, 12, 0, 0, 0, time.UTC)), []byte("kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk"))
	if err != nil {
		t.Fatal(err)
	}
	org := s.acme.Organization().ID().String()
	cursor := func(operation, path string, position ...string) string {
		t.Helper()
		token, cerr := codec.Encode(api.CursorScope{Operation: operation, Organization: org, Path: path, Sort: "key"}, position)
		if cerr != nil {
			t.Fatal(cerr)
		}
		return url.QueryEscape(token)
	}
	across, project := "organization=acme", "organization=acme&project="+s.defaultProject("acme").String()
	s.status(t, 200, "a cursor of the shape of the list across the Projects", "GET", "all@/toggles?cursor="+cursor("togglesListToggles", across, "a", s.defaultProject("acme").String()), "")
	s.status(t, 200, "a cursor of the shape of the list of a Project", "GET", "/toggles?cursor="+cursor("togglesListProjectToggles", project, "a"), "")
	for _, bad := range []struct {
		what, path, operation, scope string
		position                     []string
	}{
		{"one element for the list across the Projects", "all@/toggles", "togglesListToggles", across, []string{"a"}},
		{"a second element that is not a Project", "all@/toggles", "togglesListToggles", across, []string{"a", "not-a-uuid"}},
		{"two elements for the list of a Project", "/toggles", "togglesListProjectToggles", project, []string{"a", "b"}},
		{"no element for the list of a Project", "/toggles", "togglesListProjectToggles", project, []string{}},
	} {
		s.status(t, 400, bad.what, "GET", bad.path+"?cursor="+cursor(bad.operation, bad.scope, bad.position...), "")
	}
}

// An evaluation takes no Idempotency-Key: the contract can only declare it, so the module refuses it, and nothing is stored under it.
func TestAnEvaluationRefusesAnIdempotencyKey(t *testing.T) {
	s := newServer(t)
	s.make(t, "checkout-redesign", "", "boolean", "")
	body := `{"key":"checkout-redesign","context":[{"name":"key","value":"u"}]}`
	key := uuid.NewString()
	for range 2 {
		if got := s.status(t, 422, "an evaluation with a key", "POST", "/environments/dev/evaluate", body, "Idempotency-Key", key); text(got.body, "detail") == "" {
			t.Errorf("the refusal says why: %v", got.body)
		}
	}
	s.put(t, "owner", 200, "on", "checkout-redesign", "dev", "", stateOn())
	if got := s.status(t, 200, "an evaluation with no key sees the state now", "POST", "/environments/dev/evaluate", body); !yes(got.body["value"]) {
		t.Errorf("the answer: %v", got.body)
	}
}
