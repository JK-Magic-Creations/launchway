package toggles_test

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles"
)

// A rule that an earlier build stored with a version that is no longer one keeps its state from being saved as it is, never from
// being switched off, and the operator's report names it.
func TestAStoredRuleWithAVersionThatIsNoLongerOneNeverKeepsAToggleOn(t *testing.T) {
	s := newServer(t)
	s.make(t, "payments-kill", "kill", "boolean", "false")
	path := "/toggles/payments-kill/environments/dev"
	body := func(on bool, version string) string {
		state := `"off_value":false,"fallthrough":{"value":true},"rules":[{"id":"old","clauses":[{"attribute":"app","op":"semver_gte","values":["` + version + `"]}],"serve":{"value":false}}]}`
		if on {
			return `{"on":true,` + state
		}
		return `{"on":false,` + state
	}
	resting := s.status(t, 200, "at rest", "GET", path, "")
	s.status(t, 200, "on with a version", "PUT", path, body(true, "1.0.0-1"), "If-Match", resting.etag)
	// The API refuses the version now, so it is written as an earlier build left it.
	script, err := os.ReadFile("testdata/old_version.sql")
	if err != nil {
		t.Fatal(err)
	}
	testlib.Seed(t, s.url, s.acme.Organization().ID(), string(script))
	stored := s.status(t, 200, "read back", "GET", path, "")
	s.status(t, 422, "a change that leaves it on", "PUT", path, `{"on":true,"off_value":false,"fallthrough":{"value":false},"rules":[{"id":"old","clauses":[{"attribute":"app","op":"semver_gte","values":["1.0.0-01"]}],"serve":{"value":false}}]}`, "If-Match", stored.etag)

	var named []string
	if err := wall.InOrg(t.Context(), s.acme, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		named, err = toggles.UnreadVersions(ctx, tx, s.acme.Organization().ID(), 10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(named, []string{"payments-kill in dev"}) {
		t.Errorf("the report names %v", named)
	}

	off := s.status(t, 200, "switched off", "PUT", path, body(false, "1.0.0-01"), "If-Match", stored.etag)
	if !no(off.body["on"]) {
		t.Errorf("switched off: %v", off.body)
	}
	s.status(t, 422, "switched on again with the old rule", "PUT", path, body(true, "1.0.0-01"), "If-Match", off.etag)
}
