package data_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// schemaOf opens, as the application login, a fresh database migrated with the probe source of dir.
func schemaOf(t *testing.T, dir string) *data.Pool {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: testlib.DatabaseURL(t, probe(dir))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func probeVersion(t *testing.T, s data.SchemaState) data.SourceVersion {
	t.Helper()
	for _, v := range s.Versions {
		if v.Source == "probe" {
			return v
		}
	}
	t.Fatalf("no versions of the probe source in %v", s.Versions)
	return data.SourceVersion{}
}

func TestCheckSchemaAcceptsTheBuildsOwnSchemaAndNamesItsVersions(t *testing.T) {
	s, err := schemaOf(t, "ok").CheckSchema(t.Context(), probe("ok"))
	if err != nil {
		t.Fatal(err)
	}
	if v := probeVersion(t, s); v.Build != 3 || v.Database != 3 || len(s.Ahead) != 0 || len(s.Waiting) != 0 {
		t.Errorf("a schema as the build expects: %+v", s)
	}
	if s.Versions[0].Source != data.KernelName || s.Versions[0].Build == 0 || s.Versions[0].Build != s.Versions[0].Database {
		t.Errorf("the kernel's versions: %+v", s.Versions[0])
	}
}

// An older build runs on a schema a newer one expanded: a rollout starts the new servers while the old ones still serve.
func TestCheckSchemaAcceptsExpandingMigrationsAheadAndNamesThem(t *testing.T) {
	s, err := schemaOf(t, "ok").CheckSchema(t.Context(), probe("missing"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"probe/0002_add_note", "probe/0003_index_names"}
	if v := probeVersion(t, s); !slices.Equal(s.Ahead, want) || v.Build != 1 || v.Database != 3 {
		t.Errorf("ahead: %+v", s)
	}
}

// A source the build lacks altogether (a module that left it) is a schema left behind: the check passes, names it and the
// schema's migrations ahead, and a build that has the source names none.
func TestCheckSchemaNamesASchemaLeftBehind(t *testing.T) {
	pool := schemaOf(t, "ok")
	s, err := pool.CheckSchema(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Left, []string{"probe"}) || len(s.Ahead) != 3 || !strings.Contains(s.String(), "sources recorded in the ledger of migrations that this build does not have, their schemas presumably left behind (kept, not removed): probe") {
		t.Errorf("a source the build does not have: %+v", s)
	}
	again, err := pool.CheckSchema(t.Context())
	if err != nil || !slices.Equal(again.Left, []string{"probe"}) {
		t.Errorf("the second check: %+v %v", again, err)
	}
	if s, err = pool.CheckSchema(t.Context(), probe("ok")); err != nil || len(s.Left) != 0 {
		t.Errorf("a build that has the source: %+v %v", s, err)
	}
}

func TestCheckSchemaRefusesARemovingMigrationAheadOfTheBuild(t *testing.T) {
	if _, err := schemaOf(t, "removing_last").CheckSchema(t.Context(), probe("expanded")); !errors.Is(err, data.ErrAhead) {
		t.Errorf("a removed column the build may read: %v", err)
	}
}

func TestCheckSchemaRefusesASchemaBehindOrChanged(t *testing.T) {
	pool := schemaOf(t, "missing")
	if _, err := pool.CheckSchema(t.Context(), probe("ok")); !errors.Is(err, data.ErrBehind) {
		t.Errorf("a schema behind the build: %v", err)
	}
	if _, err := pool.CheckSchema(t.Context(), probe("changed")); !errors.Is(err, data.ErrChanged) {
		t.Errorf("a changed migration: %v", err)
	}
	if _, err := pool.CheckSchema(t.Context(), probe("gap")); !errors.Is(err, data.ErrInvalidMigration) {
		t.Errorf("a source with a gap: %v", err)
	}
}

// The build's own removing migration waits for the job after the rollout; an expanding one behind it cannot wait with it.
func TestCheckSchemaLetsRemovingMigrationsWaitButNotWhatFollowsThem(t *testing.T) {
	pool := schemaOf(t, "expanded")
	s, err := pool.CheckSchema(t.Context(), probe("removing_last"))
	if err != nil || !slices.Equal(s.Waiting, []string{"probe/0003_contract_drop_note"}) {
		t.Errorf("a waiting removing migration: %+v %v", s, err)
	}
	if _, err = pool.CheckSchema(t.Context(), probe("removing")); !errors.Is(err, data.ErrBehind) {
		t.Errorf("an expanding migration behind a waiting removing one: %v", err)
	}
}

func names(ms []data.Migration) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Source+"/"+m.File())
	}
	return out
}

// The run before a rollout holds the removing migrations back, and what follows them in their source; the run after applies them.
// A new database has no older build, so even the run before applies everything.
func TestTheRunBeforeARolloutHoldsRemovingMigrationsBack(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("expanded")); err != nil {
		t.Fatal(err)
	}
	before := ownerConfig(url)
	before.HoldRemoving = true
	res, err := data.Apply(t.Context(), before, probe("removing"))
	held := []string{"probe/0003_contract_drop_note.sql", "probe/0004_add_size.sql"}
	if err != nil || len(res.Done) != 0 || !slices.Equal(names(res.Held), held) {
		t.Fatalf("the run before: done %v held %v, %v", names(res.Done), names(res.Held), err)
	}
	res, err = data.Apply(t.Context(), ownerConfig(url), probe("removing"))
	if err != nil || !slices.Equal(names(res.Done), held) || len(res.Held) != 0 {
		t.Fatalf("the run after: done %v held %v, %v", names(res.Done), names(res.Held), err)
	}
	fresh := ownerConfig(testlib.EmptyDatabaseURL(t))
	fresh.HoldRemoving = true
	res, err = data.Apply(t.Context(), fresh, probe("removing"))
	if err != nil || len(res.Held) != 0 || !slices.Contains(names(res.Done), "probe/0003_contract_drop_note.sql") {
		t.Fatalf("a new database: done %v held %v, %v", names(res.Done), names(res.Held), err)
	}
}

// The first and last file that let a member be a maintainer or a developer.
const firstRolesMigration, lastRolesMigration = 98, 101

// A server that has every file before the roles of members is rolled out with HoldRemoving: a wider CHECK is no removal, so none of them is
// held back and the new build starts.
func TestTheMigrationsOfTheRolesOfMembersAreExpandingAndTheRunBeforeARolloutHoldsNoneBack(t *testing.T) {
	files, err := data.Load(data.KernelSource())
	if err != nil {
		t.Fatal(err)
	}
	var before, release []data.Migration
	for _, m := range files {
		switch {
		case m.Version < firstRolesMigration:
			before = append(before, m)
		case m.Version <= lastRolesMigration:
			release = append(release, m)
		}
	}
	if len(release) != lastRolesMigration-firstRolesMigration+1 {
		t.Fatalf("the files of the roles: %v", names(release))
	}
	url := testlib.EmptyDatabaseURL(t)
	if _, err = data.ApplyFiles(t.Context(), ownerConfig(url), before); err != nil {
		t.Fatal(err)
	}
	cfg := ownerConfig(url)
	cfg.HoldRemoving = true
	res, err := data.ApplyFiles(t.Context(), cfg, append(slices.Clone(before), release...))
	if err != nil || len(res.Held) != 0 || !slices.Equal(names(res.Done), names(release)) {
		t.Fatalf("the run before the rollout: done %v held %v, %v", names(res.Done), names(res.Held), err)
	}
}

// The release of the members and of the graph's spans adds twelve files (0075 to 0086). A server of the release before it (everything
// before 0075 applied, removing files included) is rolled out as the job before the rollout runs with HoldRemoving: none of them may be
// held back, or the new build would stop at its start (ErrBehind) until an operator ran the removing job with the older builds stopped,
// which is downtime.
func TestTheMigrationsOfTheMembersAndGraphReleaseAreAllExpandingAndTheRunBeforeARolloutHoldsNoneBack(t *testing.T) {
	files, err := data.Load(data.KernelSource())
	if err != nil {
		t.Fatal(err)
	}
	var before, release []data.Migration
	for _, m := range files {
		switch {
		case m.Version <= 74:
			before = append(before, m)
		case m.Version <= 86:
			release = append(release, m)
		}
	}
	if len(release) != 12 {
		t.Fatalf("the release is the twelve files 0075 to 0086, got %v", names(release))
	}
	for _, m := range release {
		if m.Removing() {
			t.Errorf("%s removes or tightens: it would stall a rollout", m.File())
		}
	}
	url := testlib.EmptyDatabaseURL(t)
	if _, err = data.ApplyFiles(t.Context(), ownerConfig(url), before); err != nil {
		t.Fatal(err)
	}
	cfg := ownerConfig(url)
	cfg.HoldRemoving = true
	res, err := data.ApplyFiles(t.Context(), cfg, append(slices.Clone(before), release...))
	if err != nil || len(res.Held) != 0 || !slices.Equal(names(res.Done), names(release)) {
		t.Fatalf("the run before the rollout: done %v held %v, %v", names(res.Done), names(res.Held), err)
	}
}

// graphEvidenceFirst and graphEvidenceLast are the numbers of the first and last file of the release of the graph's evidence.
const graphEvidenceFirst, graphEvidenceLast = 88, 89

// The release of the graph's evidence adds the record of the look at every Organization and the tables of the evidence
// (graphEvidenceFirst to graphEvidenceLast): a run before a rollout holds neither back.
func TestTheMigrationsOfTheGraphEvidenceReleaseAreAllExpanding(t *testing.T) {
	files, err := data.Load(data.KernelSource())
	if err != nil {
		t.Fatal(err)
	}
	var release []data.Migration
	for _, m := range files {
		if m.Version >= graphEvidenceFirst && m.Version <= graphEvidenceLast {
			release = append(release, m)
		}
	}
	if len(release) != graphEvidenceLast-graphEvidenceFirst+1 {
		t.Fatalf("the release is the files %d to %d, got %v", graphEvidenceFirst, graphEvidenceLast, names(release))
	}
	for _, m := range release {
		if m.Removing() {
			t.Errorf("%s removes or tightens: it would stall a rollout", m.File())
		}
	}
}
