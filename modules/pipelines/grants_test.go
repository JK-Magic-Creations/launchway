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
	return w.grantNew(t, w.saying(t, pipelines.NewGrant{Store: store, Key: key, Field: field, TargetKind: kind, TargetID: target}))
}

// saying completes a grant with what the one who makes it was shown: where the pipeline reads from now, or the file most pipelines of
// these tests have in their repository.
func (w *flightWorld) saying(t *testing.T, in pipelines.NewGrant) pipelines.NewGrant {
	t.Helper()
	if in.TargetKind != pipelines.GrantToPipeline {
		in.DefinitionPaths = []string{".launchway/pipeline.yaml"}
		return in
	}
	in.Seen = pipelines.PipelineSource{RepositoryURL: "https://git.example.com/none.git", DefinitionPath: "none.yaml"}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.records.List(ctx, u, nil, 100)
		for _, p := range all {
			if p.ID == in.TargetID {
				in.Seen = pipelines.PipelineSource{RepositoryURL: p.RepositoryURL, DefinitionPath: p.DefinitionPath}
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return in
}

// grantNew makes a grant of the first Organization as a person.
func (w *flightWorld) grantNew(t *testing.T, in pipelines.NewGrant) (pipelines.Grant, error) {
	t.Helper()
	var g pipelines.Grant
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (e error) {
		g, e = w.records.CreateGrant(ctx, u, in)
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

// wantsPasskey is the refusal of one who used no passkey a moment ago, with the words that say how to go on.
func wantsPasskey(t *testing.T, what string, got answer, words string) {
	t.Helper()
	if got.status != 401 || got.body["code"] != "step_up_required" || !strings.Contains(fmt.Sprint(got.body["detail"]), words) {
		t.Errorf("%s: %d %v", what, got.status, got.body)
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
		return s.rawAs(t, token, "POST", "/secret-grants", fmt.Sprintf(`{"store":"vault","key":%q,"target":{"kind":"pipeline","id":%q},"repository_url":"https://git.example.com/acme/payments.git","definition_path":".launchway/pipeline.yaml"}`, key, target), "Idempotency-Key", "grant-key-"+strings.NewReplacer("/", "-", "*", "star").Replace(key)+"-"+target[:8])
	}
	if got := grant("maintainer", "apps/x", id); got.status != 404 {
		t.Errorf("a member without secrets.grant made a grant: %d (inside an Organization a refusal is not found)", got.status)
	}
	wantsPasskey(t, "a grant with no passkey of the last five minutes", grant("stale", "apps/x", id), "")
	wantsPasskey(t, "a grant with the word of an identity provider", grant("provider", "apps/x", id), "add one first")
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

// A pipeline that is made or changed is no easier way to a secret than the operations made for it: naming a credential, and a link to a
// repository that has grants, ask for the same passkey, and the answer says how to go on without one.
func TestAPipelineComesToASecretOnlyWithAPasskeyWhicheverWayItIsMade(t *testing.T) {
	s := newServer(t)
	for _, who := range []string{"stale", "provider"} {
		got := s.rawAs(t, who, "POST", "/pipelines", payments)
		wantsPasskey(t, who+" makes a pipeline that names a credential", got, "a person adds it afterwards")
		plain := s.rawAs(t, who, "POST", "/pipelines", fmt.Sprintf(`{"name":%q,"repository_url":"https://git.example.com/acme/plain.git"}`, who))
		if plain.status != 201 {
			t.Errorf("%s makes one that names none: %d %v", who, plain.status, plain.body)
		}
	}
	if got := s.call(t, "POST", "", payments); got.status != 201 {
		t.Errorf("with a passkey: %d %v", got.status, got.body)
	}
}

// Whoever may change a pipeline does not choose by it which file of an outside repository its credential reads: that takes the right to decide
// about credentials and a passkey, which a token never has. Without a credential the file is changed as before.
func TestAnotherFileForACredentialToReadTakesThePasskey(t *testing.T) {
	s := newServer(t)
	plain := `{"name":"plain","repository_url":"https://git.example.com/acme/plain.git"}`
	if a, b := s.call(t, "POST", "", payments), s.call(t, "POST", "", plain); a.status != 201 || b.status != 201 {
		t.Fatalf("make the pipelines: %d, %d", a.status, b.status)
	}
	change := func(who, name string) answer {
		return s.callAs(t, who, "PATCH", "/"+name, `{"definition_path":"config/`+who+`.yaml"}`, "If-Match", s.call(t, "GET", "/"+name, "").etag)
	}
	for _, who := range []string{"maintainer", "apitoken-maintainer"} {
		if got := change(who, "payments"); got.status != 403 {
			t.Errorf("%s: %d %v", who, got.status, got.body)
		}
	}
	for _, who := range []string{"stale", "provider"} {
		wantsPasskey(t, who, change(who, "payments"), "another file the credential would read")
	}
	if got := change("owner", "payments"); got.status != 200 || got.body["definition_path"] != "config/owner.yaml" || got.body["credential"] == nil {
		t.Errorf("with a passkey: %d %v", got.status, got.body)
	}
	for _, who := range []string{"maintainer", "apitoken-maintainer", "stale"} {
		if got := change(who, "plain"); got.status != 200 {
			t.Errorf("%s changes the file of a pipeline with no credential: %d %v", who, got.status, got.body)
		}
	}
}

// mustGrantUse is mustGrant for a use.
func (w *flightWorld) mustGrantUse(t *testing.T, use, store, key, kind string, target uuid.UUID) pipelines.Grant {
	t.Helper()
	g, err := w.grantNew(t, w.saying(t, pipelines.NewGrant{Store: store, Key: key, Use: use, TargetKind: kind, TargetID: target}))
	if err != nil {
		t.Fatalf("grant %s/%s: %v", store, key, err)
	}
	return g
}

// The refs a pipeline's secrets may be used on and the credential that clones its repository are changed by routes of their own, each a
// decision that needs a passkey of the last five minutes and the permission pipelines.credentials, and not by the change of the pipeline, which
// refuses both.
func TestWhatWidensWhoIsGivenASecretIsChangedOnlyByARouteThatAsksForAPasskey(t *testing.T) {
	s := newServer(t)
	made := s.call(t, "POST", "", `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git"}`)
	if made.status != 201 {
		t.Fatalf("make the pipeline: %d %v", made.status, made.body)
	}
	for _, c := range []struct{ path, body string }{
		{"/pipelines/payments/secret-refs", `{"repository_url":%q,"refs":["refs/heads/release/*"]}`},
		{"/pipelines/payments/credential", `{"repository_url":%q,"credential":{"store":"vault","key":"apps/git/robot","field":"token"}}`},
	} {
		const here, there = "https://git.example.com/acme/payments.git", "https://git.example.net/acme/payments.git"
		body, tag := fmt.Sprintf(c.body, here), s.call(t, "GET", "/payments", "").etag
		send := func(who, what, body string, h ...string) answer {
			return s.rawAs(t, who, "PUT", c.path, body, append([]string{"Idempotency-Key", what + strings.ReplaceAll(c.path[len("/pipelines/payments/"):], "/", "-")}, h...)...)
		}
		// What a person decided on an old page gives no secret to where the pipeline was pointed since.
		moved := s.call(t, "PATCH", "/payments", `{"repository_url":"`+there+`"}`, "If-Match", tag)
		if moved.status != 200 {
			t.Fatalf("point the pipeline elsewhere: %d %v", moved.status, moved.body)
		}
		if got := send("owner", "none-", body); got.status != 428 {
			t.Errorf("%s with no If-Match: %d %v", c.path, got.status, got.body)
		}
		if got := send("owner", "old-", body, "If-Match", tag); got.status != 412 {
			t.Errorf("%s of the version before the move: %d %v", c.path, got.status, got.body)
		}
		if got := send("owner", "seen-", body, "If-Match", moved.etag); got.status != 409 {
			t.Errorf("%s for the address before the move: %d %v", c.path, got.status, got.body)
		}
		tag = s.call(t, "PATCH", "/payments", `{"repository_url":"`+here+`"}`, "If-Match", moved.etag).etag
		wantsPasskey(t, c.path+" with no recent passkey", send("stale", "stale-", body, "If-Match", tag), "")
		wantsPasskey(t, c.path+" with the word of an identity provider", send("provider", "provider-", body, "If-Match", tag), "add one first")
		if got := send("owner", "owner-", body, "If-Match", tag); got.status != 200 {
			t.Errorf("%s: %d %v", c.path, got.status, got.body)
		}
	}
	read := s.call(t, "GET", "/payments", "")
	if refs, ok := read.body["secret_refs"].([]any); !ok || len(refs) != 1 || fmt.Sprint(read.body["credential"]) == "<nil>" {
		t.Errorf("the pipeline after the changes: %v", read.body)
	}
	for _, body := range []string{`{"secret_refs":["refs/heads/x"]}`, `{"credential":{"store":"vault","key":"k"}}`} {
		if got := s.call(t, "PATCH", "/payments", body, "If-Match", read.etag); got.status != 400 {
			t.Errorf("the change of the pipeline with %s: %d %v", body, got.status, got.body)
		}
	}
	if got := s.call(t, "POST", "", `{"name":"other","repository_url":"https://git.example.com/acme/other.git","secret_refs":["refs/heads/x"]}`); got.status != 400 {
		t.Errorf("a creation with secret_refs: %d %v", got.status, got.body)
	}
}
