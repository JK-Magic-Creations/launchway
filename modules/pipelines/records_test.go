package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A pipeline is made with its address, its reference and the defaults of its branch and file; its record and its entry commit
// together, and the reference is kept as a reference.
func TestAPipelineIsMadeWithItsDefaultsAndAnEntry(t *testing.T) {
	w := newWorld(t)
	p := w.mustCreate(t, w.a, pipe("payments"))
	if p.DefaultBranch != "main" || p.DefinitionPath != ".launchway/pipeline.yaml" || p.Version != 1 || p.Archived {
		t.Errorf("the pipeline: %+v", p)
	}
	if p.Credential != (keys.SecretRef{Store: "vault", Key: "apps/git/robot", Field: "token"}) {
		t.Errorf("the credential reference: %+v", p.Credential)
	}
	if got := w.kinds(); len(got) != 1 || got[0] != "pipelines.pipeline_created" {
		t.Errorf("entries: %v", got)
	}
}

// The name is unique among the Organization's live pipelines in any case; another Organization may take the same name.
func TestTheNameIsUniqueInTheOrganizationInAnyCase(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, pipe("payments"))
	if _, err := w.create(t, w.a, pipe("PAYMENTS")); !errors.Is(err, pipelines.ErrTaken) {
		t.Errorf("the same name in any case: %v", err)
	}
	w.mustCreate(t, w.b, pipe("payments"))
}

// The Organization may hold as many pipelines as its setting allows. Archived pipelines count, and so does the trash: a deleted
// pipeline keeps its place until it is removed for good, and then the place is free.
func TestTheOrganizationsLimitOfPipelinesIsHeld(t *testing.T) {
	w := newWorld(t)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxPipelines, "2"); err != nil {
		t.Fatal(err)
	}
	w.mustCreate(t, w.a, pipe("one"))
	second := w.mustCreate(t, w.a, pipe("two"))
	if _, err := w.create(t, w.a, pipe("three")); !errors.Is(err, pipelines.ErrLimit) {
		t.Fatalf("a third pipeline past the limit: %v", err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.Update(ctx, u, second.ID, second.Version, pipelines.Change{Archived: ptr(true)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.create(t, w.a, pipe("three")); !errors.Is(err, pipelines.ErrLimit) {
		t.Errorf("an archived pipeline does not count toward the limit: %v", err)
	}
	var trashed pipelines.Pipeline
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.r.Trash(ctx, u, second.ID, second.Version+1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.create(t, w.a, pipe("three")); !errors.Is(err, pipelines.ErrLimit) {
		t.Errorf("a pipeline in the trash frees its place: %v", err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.r.Purge(ctx, u, trashed.ID, trashed.Version, "two")
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.create(t, w.a, pipe("three")); err != nil {
		t.Errorf("a removed pipeline does not free its place: %v", err)
	}
	// Another Organization keeps the default, which is far above two.
	w.mustCreate(t, w.b, pipe("one"))
	w.mustCreate(t, w.b, pipe("two"))
	w.mustCreate(t, w.b, pipe("three"))
}

// Creations at once take the last place once: with one place left, ten creations in parallel leave exactly one pipeline, and
// the nine refused make nothing.
func TestConcurrentCreationsTakeTheLastPlaceOnce(t *testing.T) {
	w := newWorld(t)
	const most = 5
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxPipelines, "5"); err != nil {
		t.Fatal(err)
	}
	for i := range most - 1 {
		w.mustCreate(t, w.a, pipe(fmt.Sprintf("held-%d", i)))
	}
	const racers = 10
	errs := make(chan error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.create(t, w.a, pipe(fmt.Sprintf("racer-%d", i)))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	var won, refused int
	for err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, pipelines.ErrLimit):
			refused++
		default:
			t.Errorf("a creation failed for another reason: %v", err)
		}
	}
	if won != 1 || refused != racers-1 {
		t.Fatalf("creations at once: %d made, %d refused, want 1 and %d", won, refused, racers-1)
	}
	var live int
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := w.r.List(ctx, u, nil, 100)
		live = len(rows)
		return err
	}); err != nil || live != most {
		t.Errorf("pipelines after the race: %d, %v; want %d", live, err, most)
	}
}

// A change to a field is one entry per field, which names the field and never its value; a change to the values a pipeline has
// changes nothing and records nothing; a stale version is refused.
func TestAChangeRecordsTheFieldsAndNeverTheCredential(t *testing.T) {
	w := newWorld(t)
	p := w.mustCreate(t, w.a, pipe("payments"))
	secretRef := keys.SecretRef{Store: "vault", Key: "apps/git/other", Field: "token"}
	branch := "release"
	before := len(w.kinds())
	var got pipelines.Pipeline
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		got, err = w.r.Update(ctx, u, p.ID, p.Version, pipelines.Change{Credential: &secretRef, DefaultBranch: &branch, Proof: proved})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got.Version != p.Version+1 || got.Credential != secretRef || got.DefaultBranch != "release" {
		t.Errorf("the pipeline after the change: %+v", got)
	}
	if n := len(w.kinds()) - before; n != 2 {
		t.Errorf("entries for two fields: %d", n)
	}
	// Each change names its field, and neither entry holds the reference's text.
	var facts []string
	for _, r := range w.rec.Entries()[before:] {
		facts = append(facts, string(r.Facts))
	}
	if got := strings.Join(facts, " "); !strings.Contains(got, `"field":"credential"`) || !strings.Contains(got, `"field":"default_branch"`) ||
		strings.Contains(got, "apps/git") || strings.Contains(got, "vault") {
		t.Errorf("the entries of the change: %s", got)
	}
	// The same values again change nothing and record nothing.
	before = len(w.kinds())
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		same, err := w.r.Update(ctx, u, got.ID, got.Version, pipelines.Change{Credential: &secretRef, DefaultBranch: &branch})
		if same.Version != got.Version {
			t.Errorf("a change to the values a pipeline has moved its version to %d", same.Version)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.kinds()) - before; n != 0 {
		t.Errorf("entries for no change: %d", n)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.Update(ctx, u, p.ID, p.Version, pipelines.Change{Archived: ptr(true)})
		return err
	}); !errors.Is(err, pipelines.ErrVersion) {
		t.Errorf("a change against a version that moved: %v", err)
	}
}

// A pipeline in the trash keeps its name for nothing: the name is free at once, a restore is refused while another pipeline holds the
// name, and a purge needs the name typed exactly.
func TestTheTrashKeepsAPipelineUntilItIsRestoredOrPurged(t *testing.T) {
	w := newWorld(t)
	p := w.mustCreate(t, w.a, pipe("payments"))
	var trashed pipelines.Pipeline
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.r.Trash(ctx, u, p.ID, p.Version)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p.Version = trashed.Version
	if _, err := w.create(t, w.a, pipe("payments")); err != nil {
		t.Fatalf("the name of a pipeline in the trash is not free: %v", err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.Restore(ctx, u, p.ID, p.Version)
		return err
	}); !errors.Is(err, pipelines.ErrTaken) {
		t.Errorf("a restore under a name another pipeline holds: %v", err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.r.Purge(ctx, u, p.ID, p.Version, "not-the-name")
	}); !errors.Is(err, pipelines.ErrConfirm) {
		t.Errorf("a purge without the name typed: %v", err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.r.Purge(ctx, u, p.ID, p.Version, "payments")
	}); err != nil {
		t.Errorf("a purge with the name typed: %v", err)
	}
	var n int
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := w.r.ListTrash(ctx, u, uuid.Nil, 10)
		n = len(rows)
		return err
	}); err != nil || n != 0 {
		t.Errorf("the trash after the purge: %d, %v", n, err)
	}
}

// Another Organization reads none of a pipeline, and its listing holds only its own pipelines.
func TestAnotherOrganizationSeesNoneOfAPipeline(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, pipe("payments"))
	err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.Find(ctx, u, "payments")
		return err
	})
	if !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("another Organization reads the pipeline: %v", err)
	}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := w.r.List(ctx, u, nil, 10)
		if len(rows) != 1 {
			t.Errorf("the Organization lists %d pipelines of its own, want 1", len(rows))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := w.r.List(ctx, u, nil, 10)
		if len(rows) != 0 {
			t.Errorf("another Organization lists %d pipelines", len(rows))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// The wall of every table of the module is checked by the wall suite; the records here refuse a value before any row is written.
func TestAValueWrongInTheRecordIsRefusedBeforeARowIsWritten(t *testing.T) {
	w := newWorld(t)
	for _, in := range []pipelines.NewPipeline{
		{Name: "a", RepositoryURL: "https://tok@git.example.com/a.git"},
		{Name: "b", RepositoryURL: "https://git.example.com/b.git", Credential: keys.SecretRef{Store: "vault"}},
		{Name: "c", RepositoryURL: "https://git.example.com/c.git", DefinitionPath: "../x.yaml"},
	} {
		if _, err := w.create(t, w.a, in); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("%s: %v", in.Name, err)
		}
	}
	var n int
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := w.r.List(ctx, u, nil, 10)
		n = len(rows)
		return err
	}); err != nil || n != 0 {
		t.Errorf("pipelines after the refusals: %d, %v", n, err)
	}
}

func ptr[T any](v T) *T { return &v }

// Each field a change may set is recorded by its name, a refused value changes nothing, and a pipeline that is not there is
// not found by any of its routes.
func TestEachFieldAChangeSetsIsRecordedAndARefusalChangesNothing(t *testing.T) {
	w := newWorld(t)
	p := w.mustCreate(t, w.a, pipe("payments"))
	repo, path := "https://git.example.com/acme/other.git", "build/pipeline.yaml"
	var got pipelines.Pipeline
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		got, err = w.r.Update(ctx, u, p.ID, p.Version, pipelines.Change{RepositoryURL: &repo, DefinitionPath: &path, Archived: ptr(true)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got.RepositoryURL != repo || got.DefinitionPath != path || !got.Archived {
		t.Errorf("the pipeline after the change: %+v", got)
	}
	all := strings.Join(w.kinds(), " ")
	for _, want := range []string{"pipelines.pipeline_changed", "pipelines.pipeline_archived"} {
		if !strings.Contains(all, want) {
			t.Errorf("no entry %s in %s", want, all)
		}
	}
	for _, field := range []string{"repository_url", "definition_path"} {
		if !strings.Contains(strings.Join(factsOf(w), " "), `"field":"`+field+`"`) {
			t.Errorf("no entry names the field %s", field)
		}
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.Update(ctx, u, got.ID, got.Version, pipelines.Change{Archived: ptr(false)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(w.kinds(), " "), "pipelines.pipeline_unarchived") {
		t.Errorf("unarchiving left no entry")
	}
}

// A change with a refused value changes nothing: the URL with a password, a path that climbs out and settings with a key.
func TestARefusedChangeChangesNothing(t *testing.T) {
	w := newWorld(t)
	p := w.mustCreate(t, w.a, pipe("payments"))
	badURL := fmt.Sprintf("https://%s:%s@git.example.com/x.git", "robot", "test-only-not-a-secret")
	badPath := "../x.yaml"
	for _, c := range []pipelines.Change{{RepositoryURL: &badURL}, {DefinitionPath: &badPath}, {Settings: json.RawMessage(`{"a":1}`)}} {
		if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.r.Update(ctx, u, p.ID, p.Version, c)
			return err
		}); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("a refused change %+v: %v", c, err)
		}
	}
}

// The entries of the pipelines the unit made, as their facts.
func factsOf(w *world) []string {
	var out []string
	for _, r := range w.rec.Entries() {
		out = append(out, string(r.Facts))
	}
	return out
}

// An Organization's deletion erases its pipelines and its count, and leaves another Organization's untouched.
func TestTheModuleErasesWhatItKeepsOfADeletedOrganization(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.b, pipe("kept"))
	for _, name := range []string{"gone-one", "gone-two"} {
		w.mustCreate(t, w.a, pipe(name))
	}
	// Rows in every table: one that the deletion cannot go through stops it for good.
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		return errors.Join(seedOrganization(ctx, pipelinesdb.New(u.Tx()), u.Organization(), "every-table"), recordStart(ctx, u, uuid.New(), uuid.New()))
	}); err != nil {
		t.Fatal(err)
	}
	wall.DeleteOrganization(t, w.cell, w.a, 40)
	var kept int
	if err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := w.r.List(ctx, u, nil, 10)
		kept = len(rows)
		return err
	}); err != nil || kept != 1 {
		t.Errorf("the other Organization after the deletion: %d pipelines, %v", kept, err)
	}
}

// Every route to a pipeline that is not there says not found.
func TestEveryRouteToAMissingPipelineSaysNotFound(t *testing.T) {
	w := newWorld(t)
	missing := uuid.New()
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.Trash(ctx, u, missing, 1)
		return err
	}); !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("a trash of a pipeline that is not there: %v", err)
	}
	// A trash lookup locks the row for the change that follows, so it runs in a unit that may write.
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.FindTrashed(ctx, u, missing)
		return err
	}); !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("a trash lookup of a pipeline that is not there: %v", err)
	}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.Find(ctx, u, "not a name!")
		return err
	}); !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("a name that cannot be a pipeline's: %v", err)
	}
}

// The table refuses a value the module refuses, for a write that goes around the module's checks: an address that holds a query, a
// fragment or a password, and settings that are not the empty object. The module makes a good row first, so the rule is shown to
// refuse only the bad ones.
func TestTheTableRefusesWhatTheModuleRefuses(t *testing.T) {
	w := newWorld(t)
	insert := func(name, addr string, settings []byte) error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, err := pipelinesdb.New(u.Tx()).CreatePipeline(ctx, pipelinesdb.CreatePipelineParams{
				OrgID: u.Organization(), ID: uuid.New(), Name: name, NameKey: []byte(name), RepositoryUrl: addr,
				DefaultBranch: "main", DefinitionPath: ".launchway/pipeline.yaml", Settings: settings,
			})
			return err
		})
	}
	w.mustCreate(t, w.a, pipe("good"))
	for i, addr := range []string{
		"https://git.example.com/acme/payments.git?private_token=test-only-not-a-secret",
		"https://git.example.com/acme/payments.git#test-only-not-a-secret",
		"https://token@git.example.com/acme/payments.git",
		"ssh://git:test-only-not-a-secret@git.example.com/acme/payments.git",
		"git@git.example.com:acme/payments.git?private_token=test-only-not-a-secret",
	} {
		if err := insert(fmt.Sprintf("bad-%d", i), addr, []byte("{}")); !tenancy.IsViolation(err) {
			t.Errorf("a row with %s: %v", addr, err)
		}
	}
	if err := insert("settings", "https://git.example.com/acme/other.git", []byte(`{"a":1}`)); !tenancy.IsViolation(err) {
		t.Errorf("a row with settings: %v", err)
	}
}

// A pipeline saved before its default branch was held to what a Flight can run at opens as it was, takes every change but another such name,
// and may be sent its own name back; a start says which character is in the way.
func TestAPipelineSavedWithABranchNoFlightRunsAtOpensAndCanBeChanged(t *testing.T) {
	w := newFlightWorld(t)
	var p pipelines.Pipeline
	saved, other, main, path, id := "fix#12", "a;b", "main", ".launchway/other.yaml", uuid.New()
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := pipelinesdb.New(u.Tx()).CreatePipeline(ctx, pipelinesdb.CreatePipelineParams{
			OrgID: u.Organization(), ID: id, Name: "payments", NameKey: []byte("payments"), RepositoryUrl: "https://git.example.com/acme/payments.git",
			DefaultBranch: saved, DefinitionPath: ".launchway/pipeline.yaml", Settings: []byte("{}"), PoolID: &w.pool,
		})
		if err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: pipelines.KindChanged, Target: entry.Ref{Kind: pipelines.TargetPipeline, ID: id}, Facts: map[string]any{"field": "default_branch"}})
	}); err != nil {
		t.Fatal(err)
	}
	change := func(c pipelines.Change) error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
			found, err := w.records.Find(ctx, u, "payments")
			if err != nil {
				return err
			}
			p, err = w.records.Update(ctx, u, found.ID, found.Version, c)
			return err
		})
	}
	if err := change(pipelines.Change{DefinitionPath: &path, DefaultBranch: &saved}); err != nil || p.DefaultBranch != saved || p.DefinitionPath != path {
		t.Fatalf("a change of the path with the name it has: %+v, %v", p, err)
	}
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, serr := w.flights.Start(ctx, u, "payments", "")
		return serr
	})
	var refusal *pipelines.Refusal
	if !errors.As(err, &refusal) || !errors.Is(err, pipelines.ErrInvalid) || !strings.Contains(refusal.Detail, `holds "#"`) {
		t.Errorf("a start at the saved branch: %v", err)
	}
	if err := change(pipelines.Change{DefaultBranch: &other}); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("another name no Flight runs at: %v", err)
	}
	if err := change(pipelines.Change{DefaultBranch: &main}); err != nil || p.DefaultBranch != main {
		t.Errorf("a name a Flight runs at: %+v, %v", p, err)
	}
}
