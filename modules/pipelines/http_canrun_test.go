package pipelines_test

import (
	"context"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// reading is an Authorizer that reads the database for each question, as the identity part does while its memory of the rights is not
// trusted: it needs a connection of its own.
type reading struct {
	roles
	scope tenancy.Scope
}

func (r reading) Authorize(ctx context.Context, req api.AuthzRequest) error {
	err := wall.InOrg(ctx, r.scope, tenancy.Options{ReadOnly: true}, func(context.Context, tenancy.Tx) error { return nil })
	if err != nil {
		return err
	}
	return r.roles.Authorize(ctx, req)
}

// Whether the caller may run a pipeline is asked before the unit of the request opens: asked inside it, the question would wait for a
// second connection while the request holds the first, and a pool that is full of such requests answers none of them.
func TestAPipelineIsReadAndWrittenWhenThePoolHasOneConnection(t *testing.T) {
	s := newFlightServerOn(t, pipelines.Module{}, wall.Pool{MaxConns: 1, AcquireTimeout: 2 * time.Second},
		func(scope tenancy.Scope) api.UnitAuthorizer { return reading{roles: flightRoles, scope: scope} })
	made, header := s.send(t, "owner", "POST", "/pipelines", `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git"}`)
	if made.status != 201 || !shownRun(t, made.body) {
		t.Fatalf("the creation: %d %v", made.status, made.body)
	}
	for _, path := range []string{"/pipelines/payments", "/pipelines"} {
		if got, _ := s.send(t, "owner", "GET", path, ""); got.status != 200 {
			t.Errorf("GET %s: %d %v", path, got.status, got.body)
		}
	}
	etag := func(h string) []string { return []string{"If-Match", h} }
	changed, header := s.sendWith(t, "owner", "PATCH", "/pipelines/payments", `{"default_branch":"trunk"}`, etag(header.Get("ETag"))...)
	if changed.status != 200 || !shownRun(t, changed.body) {
		t.Fatalf("the change: %d %v", changed.status, changed.body)
	}
	archived, header := s.sendWith(t, "owner", "POST", "/pipelines/payments/archive", "", etag(header.Get("ETag"))...)
	if archived.status != 200 || shownRun(t, archived.body) {
		t.Fatalf("the archive: %d %v", archived.status, archived.body)
	}
	if back, _ := s.sendWith(t, "owner", "POST", "/pipelines/payments/unarchive", "", etag(header.Get("ETag"))...); back.status != 200 || !shownRun(t, back.body) {
		t.Errorf("the unarchive: %d %v", back.status, back.body)
	}
}

// What a pipeline says of a caller is what the start would decide: a token may start as a session may, by the permission its caller
// holds, and nothing is started in an Organization that is not active.
func TestAPipelineSaysItCannotBeRunWhenTheStartWouldBeRefusedWhateverTheCallerHolds(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	canRun := func(token string) [2]bool {
		one, _ := s.send(t, token, "GET", "/pipelines/payments", "")
		listed, _ := s.send(t, token, "GET", "/pipelines", "")
		if one.status != 200 || listed.status != 200 || len(items(listed.body)) != 1 {
			t.Fatalf("%s: %d %v, %d %v", token, one.status, one.body, listed.status, listed.body)
		}
		return [2]bool{shownRun(t, one.body), shownRun(t, asMap(items(listed.body)[0]))}
	}
	if got := canRun("apitoken"); got != [2]bool{true, true} {
		t.Errorf("a token whose caller holds the right to run is shown %v", got)
	}
	if got := canRun("apitoken-maintainer"); got != [2]bool{false, false} {
		t.Errorf("a token whose caller does not hold the right to run is shown %v", got)
	}
	if got := canRun("owner"); got != [2]bool{true, true} {
		t.Errorf("the owner with a session is shown %v", got)
	}
	if _, err := s.cell.Suspend(t.Context(), s.scope.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if got := canRun("owner"); got != [2]bool{false, false} {
		t.Errorf("the owner of a suspended Organization is shown %v", got)
	}
}

// A definition is read after the unit of the request has ended: a reading that needs a connection of its own finds one, which it would
// not while the request held the only one of the pool.
func TestADefinitionIsCheckedOutsideTheUnitOfTheRequest(t *testing.T) {
	var scope tenancy.Scope
	mod := pipelines.ModuleWithCheck(func(ctx context.Context, definition, path, name string) (pipelines.Checked, error) {
		if err := wall.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, func(context.Context, tenancy.Tx) error { return nil }); err != nil {
			return pipelines.Checked{}, err
		}
		return pipelines.Check(ctx, definition, path, name)
	})
	s := newFlightServerOn(t, mod, wall.Pool{MaxConns: 1, AcquireTimeout: 2 * time.Second}, func(of tenancy.Scope) api.UnitAuthorizer {
		scope = of
		return flightRoles
	})
	got, _ := s.send(t, "owner", "POST", "/pipelines/validate", `{"definition":"steps:\n  build:\n    run: make\n"}`)
	if got.status != 200 || got.body["valid"] == nil {
		t.Errorf("the check: %d %v", got.status, got.body)
	}
}

// shownRun is what a pipeline's answer says of can.run, which every live pipeline says.
func shownRun(t *testing.T, body map[string]any) bool {
	t.Helper()
	run, said := asMap(body["can"])["run"].(bool)
	if !said {
		t.Fatalf("the pipeline does not say whether it can be run: %v", body)
	}
	return run
}
