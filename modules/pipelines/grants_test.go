package pipelines_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// grant grants a secret reference to a repository or a pipeline of the first Organization, as a person.
func (w *flightWorld) grant(t *testing.T, store, key, field, kind string, target uuid.UUID) (pipelines.Grant, error) {
	t.Helper()
	var g pipelines.Grant
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (e error) {
		g, e = w.records.CreateGrant(ctx, u, pipelines.NewGrant{Store: store, Key: key, Field: field, TargetKind: kind, TargetID: target})
		return e
	})
	return g, err
}

func (w *flightWorld) mustGrant(t *testing.T, store, key, kind string, target uuid.UUID) pipelines.Grant {
	t.Helper()
	g, err := w.grant(t, store, key, "", kind, target)
	if err != nil {
		t.Fatalf("grant %s/%s: %v", store, key, err)
	}
	return g
}

// A grant is valid when its secret reference is: a key that is exact or ends in /* and holds no other star, a target that is a
// repository or a pipeline; and it needs a target that exists. A grant made twice is refused, and the Organization holds a limited number.
func TestAGrantIsHeldToTheRulesOfASecretReferenceAndAnExistingTarget(t *testing.T) {
	w := newFlightWorld(t)
	made := w.pipeline(t, w.a, "p")
	repo := w.repository("tools")
	for name, c := range map[string]struct {
		store, key, field, kind string
		target                  uuid.UUID
		want                    error
	}{
		"an exact key":                 {"vault", "apps/git/robot", "", pipelines.GrantToPipeline, made.ID, nil},
		"a prefix":                     {"vault", "apps/payments/*", "", pipelines.GrantToRepository, repo, nil},
		"a field":                      {"vault", "apps/x", "token", pipelines.GrantToPipeline, made.ID, nil},
		"a star that is not a prefix":  {"vault", "apps/*/robot", "", pipelines.GrantToPipeline, made.ID, pipelines.ErrInvalid},
		"a star with no slash":         {"vault", "apps*", "", pipelines.GrantToPipeline, made.ID, pipelines.ErrInvalid},
		"a bare star":                  {"vault", "*", "", pipelines.GrantToPipeline, made.ID, pipelines.ErrInvalid},
		"a store that is not one":      {"Vault!", "k", "", pipelines.GrantToPipeline, made.ID, pipelines.ErrInvalid},
		"a project, not yet":           {"vault", "k", "", "project", made.ID, pipelines.ErrInvalid},
		"no target":                    {"vault", "k", "", pipelines.GrantToPipeline, uuid.Nil, pipelines.ErrInvalid},
		"a pipeline that is not there": {"vault", "k", "", pipelines.GrantToPipeline, uuid.New(), pipelines.ErrNotFound},
		"a repository that is not":     {"vault", "k", "", pipelines.GrantToRepository, uuid.New(), pipelines.ErrNoRepository},
	} {
		_, err := w.grant(t, c.store, c.key, c.field, c.kind, c.target)
		if c.want == nil && err != nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.grant(t, "vault", "apps/git/robot", "", pipelines.GrantToPipeline, made.ID); !errors.Is(err, pipelines.ErrGrantTaken) {
		t.Errorf("the same grant twice: %v", err)
	}
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxSecretGrants, "3"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.grant(t, "vault", "other", "", pipelines.GrantToPipeline, made.ID); !errors.Is(err, pipelines.ErrGrantLimit) {
		t.Errorf("a grant past the limit: %v", err)
	}
}

// Grants are listed in pages, taken away, and recorded: the entries name the reference and never hold a value.
func TestGrantsAreListedRevokedAndRecordedWithoutAValue(t *testing.T) {
	w := newFlightWorld(t)
	made := w.pipeline(t, w.a, "p")
	first := w.mustGrant(t, "vault", "apps/one", pipelines.GrantToPipeline, made.ID)
	w.mustGrant(t, "vault", "apps/two", pipelines.GrantToPipeline, made.ID)
	var page []pipelines.Grant
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (e error) {
		page, e = w.records.ListGrants(ctx, u, uuid.Nil, 1)
		return e
	}); err != nil || len(page) != 1 || page[0].ID != first.ID {
		t.Fatalf("the first page: %+v %v", page, err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.records.RevokeGrant(ctx, u, first.ID) }); err != nil {
		t.Fatal(err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.records.RevokeGrant(ctx, u, first.ID) }); !errors.Is(err, pipelines.ErrGrantNotFound) {
		t.Errorf("a grant taken away twice: %v", err)
	}
	granted, revoked := w.entriesOf(pipelines.KindSecretGranted), w.entriesOf(pipelines.KindSecretRevoked)
	if len(granted) != 2 || len(revoked) != 1 || !strings.Contains(string(revoked[0].Facts), "apps/one") {
		t.Errorf("the entries: %d granted, %d revoked: %v", len(granted), len(revoked), revoked)
	}
}

// What a grant covers: the store, the key (exact, or under a prefix), and the field when it names one.
func TestWhatAGrantCovers(t *testing.T) {
	w := newFlightWorld(t)
	made := w.pipeline(t, w.a, "p")
	for name, c := range map[string]struct {
		key, field       string
		store, ref, rfld string
		covered          bool
	}{
		"the exact key":       {"apps/x", "", "vault", "apps/x", "", true},
		"another key":         {"apps/x", "", "vault", "apps/y", "", false},
		"under the prefix":    {"apps/*", "", "vault", "apps/deep/key", "", true},
		"outside the prefix":  {"apps/*", "", "vault", "app/key", "", false},
		"the prefix itself":   {"apps/*", "", "vault", "apps", "", false},
		"another store":       {"apps/x", "", "other", "apps/x", "", false},
		"the field named":     {"apps/x", "token", "vault", "apps/x", "token", true},
		"another field":       {"apps/x", "token", "vault", "apps/x", "user", false},
		"any field when none": {"apps/x", "", "vault", "apps/x", "user", true},
	} {
		g, err := w.grant(t, "vault", c.key, c.field, pipelines.GrantToPipeline, made.ID)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		ref := pipelines.SecretRef{Store: c.store, Key: c.ref, Field: c.rfld}
		if got := pipelines.GrantCovers(g, ref); got != c.covered {
			t.Errorf("%s: covered %v, want %v", name, got, c.covered)
		}
		if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.records.RevokeGrant(ctx, u, g.ID) }); err != nil {
			t.Fatal(err)
		}
	}
}

// A step is given a secret only when a grant covers it for its pipeline (a grant to the pipeline or to its repository) and the ref allows
// it; with no grant it is given none, told which and how to make the grant, and the trail says so; a grant taken away takes the secret
// away from the steps read after.
func TestAStepIsGivenASecretOnlyWhenAGrantCoversIt(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {}}\nsteps:\n  deploy: {run: make, secrets: {TOKEN: {store: vault, key: apps/pay/robot, field: token}, OTHER: {store: vault, key: apps/other/x}}}\n"
	type setup func(t *testing.T, w *flightWorld, pipeline pipelines.Pipeline, repo uuid.UUID)
	for name, c := range map[string]struct {
		grant     setup
		given     int
		why       string
		ref       string
		hintAbout string
	}{
		"no grant": {func(*testing.T, *flightWorld, pipelines.Pipeline, uuid.UUID) {}, 0, pipelines.WithheldNoGrant, "refs/heads/main", "vault/apps/other/x"},
		"a grant to the repository covers one": {func(t *testing.T, w *flightWorld, _ pipelines.Pipeline, repo uuid.UUID) {
			w.mustGrant(t, "vault", "apps/pay/*", pipelines.GrantToRepository, repo)
		}, 1, pipelines.WithheldNoGrant, "refs/heads/main", "vault/apps/other/x"},
		"a grant to the pipeline covers both": {func(t *testing.T, w *flightWorld, p pipelines.Pipeline, _ uuid.UUID) {
			w.mustGrant(t, "vault", "apps/*", pipelines.GrantToPipeline, p.ID)
		}, 2, "", "refs/heads/main", ""},
		"a grant does not lift the ref rule": {func(t *testing.T, w *flightWorld, p pipelines.Pipeline, _ uuid.UUID) {
			w.mustGrant(t, "vault", "apps/*", pipelines.GrantToPipeline, p.ID)
		}, 0, pipelines.WithheldRef, "refs/heads/feature", "vault/apps/pay/robot"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			repo := w.repository("repo")
			made := w.linked(t, "p", repo)
			c.grant(t, w, made, repo)
			if err := w.onPush(t, push(t, uuid.New(), repo, c.ref, pushA, pushB, nil, false)); err != nil {
				t.Fatal(err)
			}
			item, fence := w.fix.ClaimQueued(t, w.station)
			r := readResult(fence, source)
			r.Commit, r.RefKind = pushB, pipelines.RefCommit
			if _, err := w.report(t, item, r); err != nil {
				t.Fatal(err)
			}
			h := w.take(t)
			if len(h.work.Secrets) != c.given || h.work.SecretsWithheld != c.why {
				t.Fatalf("secrets %v withheld %q, want %d and %q", h.work.Secrets, h.work.SecretsWithheld, c.given, c.why)
			}
			if c.why == pipelines.WithheldNoGrant && (!strings.Contains(h.work.GrantHint, c.hintAbout) || !strings.Contains(h.work.GrantHint, "secret-grants") || len(h.work.Withheld) != 2-c.given) {
				t.Errorf("the hint %q, withheld %v", h.work.GrantHint, h.work.Withheld)
			}
			if c.why != "" && len(w.entriesOf(pipelines.KindSecretWithheld)) != 1 {
				t.Errorf("the trail does not say what was withheld: %v", w.entriesOf(pipelines.KindSecretWithheld))
			}
			if c.why == "" && len(w.entriesOf(pipelines.KindSecretWithheld)) != 0 {
				t.Error("the trail says secrets were withheld from a step that was given them")
			}
		})
	}
}

// The routes of grants: made, listed and taken away by a member who holds secrets.grant, and refused to one who does not; the answer holds
// the name of the secret and no value, and a grant to a pipeline that is not there is not found.
func TestTheGrantRoutesAnswerAsTheContractNamesAndAreRefusedWithoutThePermission(t *testing.T) {
	s := newServer(t)
	made := s.call(t, "POST", "", `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git"}`, "Idempotency-Key", "make-key-1")
	if made.status != 201 {
		t.Fatalf("make the pipeline: %d %v", made.status, made.body)
	}
	id := fmt.Sprint(made.body["id"])
	grant := func(token, key, target string) answer {
		return s.rawAs(t, token, "POST", "/secret-grants", fmt.Sprintf(`{"store":"vault","key":%q,"target":{"kind":"pipeline","id":%q}}`, key, target), "Idempotency-Key", "grant-key-"+strings.NewReplacer("/", "-", "*", "star").Replace(key)+"-"+target[:8])
	}
	if got := grant("maintainer", "apps/x", id); got.status != 404 {
		t.Errorf("a member without secrets.grant made a grant: %d (inside an Organization a refusal is not found)", got.status)
	}
	created := grant("owner", "apps/x", id)
	if created.status != 201 || created.body["key"] != "apps/x" {
		t.Fatalf("the grant: %d %v", created.status, created.body)
	}
	if got := grant("owner", "apps/y", uuid.NewString()); got.status != 404 {
		t.Errorf("a grant to a pipeline that is not there: %d", got.status)
	}
	if got := s.rawAs(t, "maintainer", "GET", "/secret-grants", ""); got.status != 404 {
		t.Errorf("a member without secrets.grant listed the grants: %d", got.status)
	}
	listed := s.rawAs(t, "owner", "GET", "/secret-grants", "")
	if items, ok := listed.body["items"].([]any); !ok || listed.status != 200 || len(items) != 1 {
		t.Fatalf("the list: %d %v", listed.status, listed.body)
	}
	gone := s.rawAs(t, "owner", "DELETE", "/secret-grants/"+fmt.Sprint(created.body["id"]), "")
	if gone.status != 204 {
		t.Errorf("taking the grant away: %d", gone.status)
	}
	if again := s.rawAs(t, "owner", "DELETE", "/secret-grants/"+fmt.Sprint(created.body["id"]), ""); again.status != 404 {
		t.Errorf("taking it away again: %d", again.status)
	}
}
