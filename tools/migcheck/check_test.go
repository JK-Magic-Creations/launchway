package migcheck

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	pg "github.com/pganalyze/pg_query_go/v6"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/leaky"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func repoRules(t *testing.T) Rules {
	t.Helper()
	rules, err := LoadRules(filepath.Join(testlib.Root(t), "quality", "rules.json"))
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// fixtureSource is a directory of testdata with a migrations/ directory in it. It is the source "probe", unless the
// directory has a file named source that says another name.
func fixtureSource(t *testing.T, dir string) data.Source {
	t.Helper()
	name := "probe"
	if text, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "source"))); err == nil {
		name = strings.TrimSpace(string(text))
	}
	return data.Source{Name: name, FS: os.DirFS(dir)}
}

// allSources lists every source of the repository the way the repository check does.
func allSources(t *testing.T) []data.Source {
	t.Helper()
	sources, err := Discover(testlib.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	return sources
}

func TestTheRepositoryMigrationsFollowTheConventions(t *testing.T) {
	root := testlib.Root(t)
	sources := allSources(t)
	rules := repoRules(t)
	pool := testlib.DataPool(t, sources...)
	found, err := CheckPool(t.Context(), pool, rules, sources...)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		t.Error(f)
	}
	queries, err := CheckQueries(root, rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range queries {
		t.Error(f)
	}
	// The check must have seen something: the ledger is the one table of the kernel today.
	var tables int
	err = pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		cat, lerr := loadCatalogue(ctx, tx)
		tables = len(cat)
		return lerr
	})
	if err != nil || tables == 0 {
		t.Fatalf("the catalogue held %d tables, %v: a check that sees nothing passes nothing", tables, err)
	}
}

// The modules of the wall suite are test code, outside the folders the repository check reads; they are held to the same
// rules here: the example follows them, and the one that leaks on purpose is refused.
func TestTheExampleModuleFollowsTheConventionsAndTheLeakyOneIsRefused(t *testing.T) {
	rules := repoRules(t)
	good := wall.SourceOf(example.Name, example.Migrations())
	found, err := Check(t.Context(), testlib.Database(t, good), rules, good)
	if err != nil || len(found) != 0 {
		t.Fatalf("the example module: %v, %v", found, err)
	}
	bad := wall.SourceOf(leaky.Name, leaky.Migrations())
	found, err = Check(t.Context(), testlib.Database(t, bad), rules, bad)
	if err != nil || !slices.Contains(rulesOf(found), RuleRowSecurity) {
		t.Fatalf("the leaky module was not refused for its missing wall: %v, %v", found, err)
	}
	for _, want := range []string{RuleScopedUniqueIndex, RuleScopeColumn} {
		if !slices.Contains(rulesOf(found), want) {
			t.Errorf("the leaky module was not refused by %s: %v", want, rulesOf(found))
		}
	}
}

func TestTheExampleTableFollowsTheConventions(t *testing.T) {
	rules := repoRules(t)
	pool := testlib.Database(t, fixture.Source())
	found, err := Check(t.Context(), pool, rules, fixture.Source())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		t.Error(f)
	}
	cat, err := loadCatalogue(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, tb := range cat {
		seen = seen || tb.key() == "fixture.widgets"
	}
	if !seen {
		t.Fatal("the example table was not in the catalogue")
	}
}

// fixtureDirs lists the variants under testdata/<kind>/<rule>/, or under testdata/<kind>/ when rule is "".
func fixtureDirs(t *testing.T, kind, rule string) []string {
	t.Helper()
	dir := filepath.Join("testdata", kind, rule)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func rulesOf(found []Finding) []string {
	var out []string
	for _, f := range found {
		out = append(out, f.Rule)
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// fixtureRules is the rules file of a fixture directory: its rules.json, as the migrations part, or the repository's.
func fixtureRules(t *testing.T, dir string) Rules {
	t.Helper()
	path := filepath.Join(dir, "rules.json")
	text, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return repoRules(t)
	}
	rules, err := ParseRules(path, []byte(`{"migrations": `+string(text)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// Every rule that reads statements refuses a file that breaks it, and says which rule.
func TestEachStatementRuleRefusesItsFixtures(t *testing.T) {
	for _, rule := range StatementRules() {
		dirs := fixtureDirs(t, "refuse", rule)
		if len(dirs) == 0 {
			t.Errorf("rule %s has no fixture that proves it refuses a violation", rule)
		}
		for _, dir := range dirs {
			t.Run(rule+"/"+filepath.Base(dir), func(t *testing.T) {
				files, err := data.Load(fixtureSource(t, dir))
				if err != nil {
					t.Fatal(err)
				}
				got := rulesOf(CheckStatements(files, repoRules(t)))
				if !slices.Contains(got, rule) {
					t.Fatalf("the rule %s did not refuse its fixture (rules that did: %v)", rule, got)
				}
			})
		}
	}
}

// A fixture directory for a rule that does not exist, or a rule with a misspelt name, is refused: a test that looks for
// nothing proves nothing.
func TestNoFixtureIsForAnUnknownRule(t *testing.T) {
	for kind, known := range map[string][]string{"refuse": StatementRules(), "refuse-catalogue": CatalogueRules(), "refuse-query": QueryRules(), "refuse-class": ClassRules()} {
		for _, dir := range fixtureDirs(t, kind, "") {
			if !slices.Contains(known, filepath.Base(dir)) {
				t.Errorf("%s is a fixture for no rule", dir)
			}
		}
	}
	if n := len(StatementRules()) + len(CatalogueRules()) + len(QueryRules()) + len(ClassRules()); n < 45 {
		t.Fatalf("only %d rules are known", n)
	}
}

// rewrite makes a copy of the fixture's migrations in which the schema probe (and the schema other) has another name, so
// that many fixtures can live in one database, each in a schema of its own.
func rewrite(t *testing.T, dir, name string) data.Source {
	t.Helper()
	fsys := fstest.MapFS{}
	entries, err := fs.ReadDir(os.DirFS(dir), "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		text, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "migrations", e.Name())))
		if err != nil {
			t.Fatal(err)
		}
		body := strings.ReplaceAll(string(text), "probe", name)
		body = strings.ReplaceAll(body, "other", name+"_other")
		fsys["migrations/"+e.Name()] = &fstest.MapFile{Data: []byte(body)}
	}
	return data.Source{Name: name, FS: fsys}
}

// the catalogue fixtures that carry their own rules need their own database.
func hasOwnRules(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "rules.json"))
	return err == nil
}

// catalogueEntry is one fixture in the shared database: the schema it lives in and the rule it must be refused by.
type catalogueEntry struct {
	dir    string
	schema string
	rule   string // empty for a control
}

// shared makes the entries and sources of every catalogue fixture and every file that must pass.
func shared(t *testing.T) (entries []catalogueEntry, sources []data.Source) {
	t.Helper()
	add := func(dir, rule string) {
		schema := fmt.Sprintf("c%03d", len(entries))
		entries = append(entries, catalogueEntry{dir, schema, rule})
		sources = append(sources, rewrite(t, dir, schema))
	}
	for _, rule := range CatalogueRules() {
		dirs := fixtureDirs(t, "refuse-catalogue", rule)
		if len(dirs) == 0 {
			t.Errorf("rule %s has no fixture that proves it refuses a violation", rule)
		}
		for _, dir := range dirs {
			if !hasOwnRules(dir) {
				add(dir, rule)
			}
		}
	}
	for _, kind := range []string{"accept-catalogue", "accept"} {
		for _, dir := range fixtureDirs(t, kind, "") {
			if !hasOwnRules(dir) {
				add(dir, "")
			}
		}
	}
	return entries, sources
}

// ofSchema picks the findings that belong to the schema of one fixture.
func ofSchema(found []Finding, schema string) []Finding {
	var mine []Finding
	for _, f := range found {
		if strings.HasPrefix(f.Where, schema+".") || strings.HasPrefix(f.Where, schema+"_") || strings.HasPrefix(f.Where, schema+"/") {
			mine = append(mine, f)
		}
	}
	return mine
}

// Every catalogue fixture and every file that must pass is migrated into ONE database, each in a schema of its own, and the
// check reads the catalogue once. A rule that reads the catalogue refuses the schema that breaks it; the controls pass.
func TestTheCatalogueRulesRefuseTheirFixturesAndPassTheControls(t *testing.T) {
	entries, sources := shared(t)
	pool := testlib.Database(t, sources...)
	found, err := CheckCatalogue(t.Context(), pool, repoRules(t), schemasOf(sources))
	if err != nil {
		t.Fatal(err)
	}
	statements, err := data.Load(sources...)
	if err != nil {
		t.Fatal(err)
	}
	found = append(found, CheckStatements(statements, repoRules(t))...)
	for _, e := range entries {
		mine := ofSchema(found, e.schema)
		got := rulesOf(mine)
		if e.rule == "" && len(mine) > 0 {
			t.Errorf("%s should pass but was refused: %v", e.dir, mine)
		}
		if e.rule != "" && !slices.Contains(got, e.rule) {
			t.Errorf("the rule %s did not refuse %s (rules that did: %v)", e.rule, e.dir, got)
		}
	}
}

func schemasOf(sources []data.Source) []string {
	out := []string{data.KernelName}
	for _, s := range sources {
		out = append(out, s.Name)
	}
	return out
}

// Fixtures that bring their own rules (the lists of global tables) get a database each.
func TestCatalogueFixturesWithTheirOwnRules(t *testing.T) {
	for _, rule := range CatalogueRules() {
		for _, dir := range fixtureDirs(t, "refuse-catalogue", rule) {
			if !hasOwnRules(dir) {
				continue
			}
			t.Run(rule+"/"+filepath.Base(dir), func(t *testing.T) {
				src := fixtureSource(t, dir)
				pool := testlib.Database(t, src)
				found, err := CheckCatalogue(t.Context(), pool, fixtureRules(t, dir), schemasOf([]data.Source{src}))
				if err != nil {
					t.Fatal(err)
				}
				if got := rulesOf(found); !slices.Contains(got, rule) {
					t.Fatalf("the rule %s did not refuse its fixture (rules that did: %v)", rule, got)
				}
			})
		}
	}
}

// A control that brings its own rules (a listed exception) passes under them, in a database of its own.
func TestCatalogueControlsWithTheirOwnRulesPass(t *testing.T) {
	for _, dir := range fixtureDirs(t, "accept-catalogue", "") {
		if !hasOwnRules(dir) {
			continue
		}
		t.Run(filepath.Base(dir), func(t *testing.T) {
			src := fixtureSource(t, dir)
			pool := testlib.Database(t, src)
			found, err := CheckCatalogue(t.Context(), pool, fixtureRules(t, dir), schemasOf([]data.Source{src}))
			if err != nil || len(found) != 0 {
				t.Fatalf("refused: %v, %v", found, err)
			}
		})
	}
}

// withGoFiles copies a fixture directory into a directory of the test, where a file that ends in .go.txt becomes a .go
// file: a repository holds no Go code under testdata, so the fixtures keep their Go files under another name.
func withGoFiles(t *testing.T, dir string) string {
	t.Helper()
	out := t.TempDir()
	root, err := os.OpenRoot(out)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	source := os.DirFS(dir)
	err = fs.WalkDir(source, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return root.MkdirAll(p, 0o750)
		}
		body, err := fs.ReadFile(source, p)
		if err != nil {
			return err
		}
		return root.WriteFile(strings.TrimSuffix(p, ".txt")+suffixFor(p), body, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// suffixFor puts the .txt back on a file that is not a Go fixture, so only .go.txt files lose it.
func suffixFor(p string) string {
	if strings.HasSuffix(p, ".go.txt") {
		return ""
	}
	if strings.HasSuffix(p, ".txt") {
		return ".txt"
	}
	return ""
}

func TestEachQueryRuleRefusesItsFixturesAndTheControlsPass(t *testing.T) {
	for _, rule := range QueryRules() {
		dirs := fixtureDirs(t, "refuse-query", rule)
		if len(dirs) == 0 {
			t.Errorf("rule %s has no fixture", rule)
		}
		for _, dir := range dirs {
			t.Run(rule+"/"+filepath.Base(dir), func(t *testing.T) {
				tree := withGoFiles(t, dir)
				found, err := CheckQueries(tree, fixtureRules(t, dir))
				if err != nil {
					t.Fatal(err)
				}
				if got := rulesOf(found); !slices.Contains(got, rule) {
					t.Fatalf("the rule %s did not refuse its fixture (rules that did: %v)", rule, got)
				}
			})
		}
	}
	for _, dir := range fixtureDirs(t, "accept-query", "") {
		t.Run("accept/"+filepath.Base(dir), func(t *testing.T) {
			found, err := CheckQueries(withGoFiles(t, dir), fixtureRules(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range found {
				t.Error(f)
			}
		})
	}
	if _, err := CheckQueries("testdata/nowhere", repoRules(t)); err == nil {
		t.Error("a tree with no sqlc.yaml was accepted")
	}
}

func TestFindingsSayWhereAndWhy(t *testing.T) {
	files, err := data.Load(fixtureSource(t, "testdata/refuse/drop/column"))
	if err != nil {
		t.Fatal(err)
	}
	got := CheckStatements(files, repoRules(t))
	if len(got) != 1 || !strings.HasPrefix(got[0].Where, "probe/0002_change.sql:1") || !strings.Contains(got[0].String(), "[drop]") {
		t.Fatalf("got %v", got)
	}
}

func TestLoadRulesRefusesWhatItCannotUse(t *testing.T) {
	if _, err := LoadRules("testdata/rules/good.json"); err != nil {
		t.Fatalf("a good file: %v", err)
	}
	for _, name := range []string{"no-section", "not-json", "unknown-field", "no-scope-column", "no-reason", "unqualified", "twice", "kernel-no-reason", "dir-no-reason", "dir-no-kind", "fixture-outside-testlib", "system-outside-the-core"} {
		if _, err := LoadRules("testdata/rules/" + name + ".json"); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := LoadRules("testdata/rules/missing.json"); err == nil {
		t.Error("a file that is not there was accepted")
	}
}

// The lists that loosen the rules are pinned: every entry is named here, so a new one shows in review of this test and
// of quality/rules.json together.
func TestTheExemptionListsAreExactlyThese(t *testing.T) {
	rules := repoRules(t)
	var global, kernel, dirs []string
	for _, g := range rules.GlobalTables {
		global = append(global, g.Table)
	}
	for _, k := range rules.KernelStatements {
		kernel = append(kernel, k.Statement)
	}
	for _, d := range rules.QueryDirs {
		dirs = append(dirs, d.Dir+" -> "+d.Out+" "+d.Kind)
	}
	var tables []string
	for _, d := range rules.QueryDirs {
		for _, tb := range d.Tables {
			tables = append(tables, d.Dir+" "+tb.Table+" "+strings.Join(tb.Ops, ","))
		}
	}
	if want := []string{"kernel/api/queries kernel.idempotency_keys select,insert,update,delete", "kernel/access/stationqueries kernel.station_pools select,insert,update", "kernel/access/stationqueries kernel.station_join_codes select,insert,update", "kernel/access/stationqueries kernel.stations select,insert,update", "kernel/access/stationqueries kernel.station_seen select", "kernel/access/stationqueries kernel.station_items select", "kernel/access/stationqueries kernel.station_claim_assertions select,insert,delete", "kernel/access/tokenqueries kernel.service_accounts select,insert,update", "kernel/access/tokenqueries kernel.tokens select,insert,update", "kernel/access/tokenqueries kernel.token_use select,insert,update", "kernel/access/tokenqueries kernel.delegations select,insert,update", "kernel/access/tokenqueries kernel.delegation_uses select,insert", "kernel/access/rolequeries kernel.role_servers select,insert,update", "kernel/access/rolequeries kernel.role_replicas select,insert,update,delete", "kernel/access/rolequeries kernel.role_join_codes select,insert,update,delete", "kernel/access/rolequeries kernel.role_seen select,insert,update", "kernel/access/rolequeries kernel.role_old_key_uses select,insert,update", "kernel/access/stations/queries kernel.station_items select,insert,update,delete", "kernel/access/stations/queries kernel.station_objects select,insert,delete", "kernel/access/stations/queries kernel.stations select", "kernel/access/stations/queries kernel.station_seen insert,update", "kernel/blob/queries kernel.blob_candidates select,insert,delete", "kernel/blob/queries kernel.blob_growing select,insert,update,delete", "kernel/blob/queries kernel.blob_growing_parts select,insert,delete", "kernel/blob/queries kernel.blob_holds select,insert,update,delete", "kernel/blob/queries kernel.blob_objects select,insert,update,delete", "kernel/blob/queries kernel.blob_parts select,insert,update,delete", "kernel/blob/queries kernel.blob_placements select,insert,update", "kernel/blob/queries kernel.blob_quota_changes select,insert,delete", "kernel/blob/queries kernel.blob_quota_slices select,insert,update", "kernel/blob/queries kernel.blob_quota_totals select,insert,update", "kernel/blob/queries kernel.blob_refs select,insert,delete", "kernel/blob/queries kernel.blob_sessions select,insert,update,delete", "kernel/projects/queries kernel.projects select,insert,update,delete", "kernel/projects/queries kernel.project_aliases select,insert,delete", "kernel/projects/queries kernel.project_settings select,insert,update", "kernel/projects/queries kernel.project_hook_marks select,insert,update", "kernel/projects/queries kernel.resource_days select,insert,update,delete", "kernel/projects/queries kernel.resource_reports select,insert,delete", "kernel/projects/queries kernel.resource_work select,insert,update,delete", "kernel/projects/queries kernel.graph_sweeps select,insert,update,delete", "kernel/projects/queries kernel.variables select,insert,update,delete", "kernel/projects/queries kernel.variable_changes select,insert,delete", "kernel/projects/queries kernel.resources select,insert,update,delete", "kernel/access/queries kernel.operators select,insert", "kernel/access/queries kernel.operator_passkeys select,insert,update,delete", "kernel/access/queries kernel.host_codes select,insert,update,delete", "kernel/access/queries kernel.ceremonies select,insert,update,delete", "kernel/access/queries kernel.sessions select,insert,update,delete", "kernel/access/queries kernel.access_feed select,insert,delete", "kernel/access/queries kernel.people select,insert,update,delete", "kernel/access/queries kernel.person_passkeys select,insert,update,delete", "kernel/access/queries kernel.person_ssh_keys select,insert,update,delete", "kernel/access/queries kernel.deploy_keys select,insert,update,delete", "kernel/access/queries kernel.deploy_key_repositories select,insert,delete", "kernel/access/queries kernel.memberships select,insert,delete", "kernel/access/queries kernel.person_codes select,insert,update,delete", "kernel/access/queries kernel.person_ceremonies select,insert,update,delete", "kernel/access/queries kernel.person_sessions select,insert,update,delete", "kernel/access/queries kernel.person_feed select,insert,delete", "kernel/access/queries kernel.token_feed select,insert,delete", "kernel/access/queries kernel.org_notices select,insert,update,delete", "kernel/access/memberqueries kernel.members select,insert,update,delete", "kernel/access/memberqueries kernel.member_invitations select,insert,update,delete", "kernel/access/memberqueries kernel.member_names select,insert,update,delete", "kernel/access/memberqueries kernel.invitations select,insert,update", "kernel/access/memberqueries kernel.identity_connections select,insert,update,delete", "kernel/access/memberqueries kernel.external_identities select,insert,delete", "kernel/access/memberqueries kernel.identity_ceremonies select,insert,update,delete"}; !slices.Equal(tables, want) {
		t.Errorf("the tables the API, blob and identity parts may use changed: %v, was %v: a change here is a design decision", tables, want)
	}
	var unscoped []string
	for _, u := range rules.UnscopedIndexes {
		unscoped = append(unscoped, u.Index)
	}
	for name, c := range map[string][2][]string{
		"indexes that do not lead with the scope column": {unscoped, nil},
		"global tables":                         {global, {"kernel.organizations", "kernel.reserved_slugs", "kernel.organization_create_keys", "kernel.job_orgs", "kernel.job_counts", "kernel.job_count_changes", "kernel.job_wakes", "kernel.job_servers", "kernel.job_schedules", "kernel.job_singletons", "kernel.graph_sweeps", "kernel.audit_outbox", "kernel.cell_entries", "kernel.schema_migrations", "kernel.storage_roots", "kernel.peer_keys", "kernel.directory_keys", "kernel.operators", "kernel.operator_passkeys", "kernel.host_codes", "kernel.ceremonies", "kernel.sessions", "kernel.access_feed", "kernel.people", "kernel.person_passkeys", "kernel.person_ssh_keys", "kernel.deploy_keys", "kernel.deploy_key_repositories", "kernel.memberships", "kernel.person_codes", "kernel.person_ceremonies", "kernel.person_sessions", "kernel.token_feed", "kernel.person_feed", "kernel.org_notices", "kernel.role_servers", "kernel.role_replicas", "kernel.role_join_codes", "kernel.role_seen", "kernel.role_old_key_uses"}},
		"kernel statements":                     {kernel, {"table-storage", "create-function", "create-trig"}},
		"query directories with more functions": {dirs, {"kernel/data/queries -> kernel/data/internal/dbq system", "tools/migcheck/queries -> tools/migcheck/internal/catq system", "kernel/jobs/queries -> kernel/jobs/internal/jobsdb system", "kernel/jobs/claimqueries -> kernel/jobs/internal/claimdb system", "kernel/crypt/keystore/queries -> kernel/crypt/keystore/internal/keysdb system", "kernel/profile/queries -> kernel/profile/internal/profiledb system", "kernel/records/queries -> kernel/records/internal/recordsdb system", "kernel/work/queries -> kernel/work/internal/workdb unitcheck", "kernel/api/queries -> kernel/api/internal/apidb idempotency", "kernel/access/stationqueries -> kernel/access/internal/stationdb directory", "kernel/access/tokenqueries -> kernel/access/internal/tokendb directory", "kernel/access/rolequeries -> kernel/access/internal/roledb directory", "kernel/access/stations/queries -> kernel/access/stations/internal/itemdb directory", "kernel/blob/queries -> kernel/blob/internal/blobdb system", "kernel/projects/queries -> kernel/projects/internal/projectsdb system", "kernel/access/queries -> kernel/access/internal/accessdb directory", "kernel/access/memberqueries -> kernel/access/internal/memberdb directory", "kernel/tenancy/queries -> kernel/tenancy/internal/tenancydb tenancy", "internal/testlib/organizationsfix/queries -> internal/testlib/organizationsfix fixture", "internal/testlib/ledgerfix/queries -> internal/testlib/ledgerfix/ledgerfixdb fixture", "internal/testlib/projectsfix/queries -> internal/testlib/projectsfix/projectsfixdb fixture", "internal/testlib/registryfix/queries -> internal/testlib/registryfix/registryfixdb fixture", "internal/testlib/wall/queries -> internal/testlib/wall/walldb fixture", "internal/testlib/fixture/queries -> internal/testlib/fixture/fixturedb fixture"}},
	} {
		if !slices.Equal(c[0], c[1]) {
			t.Errorf("%s changed: %v, was %v: a change here is a design decision", name, c[0], c[1])
		}
	}
}

func TestDiscoverFindsModuleMigrationsAndRefusesStrayKernelOnes(t *testing.T) {
	tree := testlib.WriteTree(t, map[string]string{
		"modules/alpha/migrations/0001_one.sql": "-- one\n",
		"modules/beta/other/file.txt":           "x",
		"kernel/data/migrations/0001_x.sql":     "-- x\n",
	})
	got, err := Discover(tree)
	if err != nil || len(got) != 1 || got[0].Name != "alpha" {
		t.Fatalf("got %v, %v", got, err)
	}
	stray := testlib.WriteTree(t, map[string]string{"kernel/tenancy/migrations/0001_x.sql": "-- x\n"})
	if _, err := Discover(stray); err == nil {
		t.Fatal("a second kernel source was accepted")
	}
}

func TestCheckReportsAFileThatBreaksTheLoadingRules(t *testing.T) {
	pool := testlib.Database(t)
	bad := data.Source{Name: "probe", FS: os.DirFS("testdata/nowhere")}
	if _, err := Check(t.Context(), pool, repoRules(t), bad); err == nil {
		t.Fatal("a source that cannot be read was accepted")
	}
}

func TestCheckReportsADatabaseThatCannotBeRead(t *testing.T) {
	pool := testlib.Database(t)
	pool.Close()
	if _, err := Check(t.Context(), pool, repoRules(t)); err == nil {
		t.Fatal("a closed pool was accepted")
	}
}

// The lists of functions and operators are pinned: every entry is named here, so adding one shows in review of this test
// and of the list together.
func TestTheClosedListsArePinned(t *testing.T) {
	for name, c := range map[string]struct{ got, want string }{
		"migration functions":   {strings.Join(migrationFunctions(), " "), "now transaction_timestamp lower upper length char_length octet_length btrim ltrim rtrim abs jsonb_typeof jsonb_array_length starts_with position substring"},
		"application functions": {strings.Join(applicationFunctions(), " "), "now transaction_timestamp lower upper length char_length octet_length btrim ltrim rtrim abs jsonb_typeof jsonb_array_length starts_with position substring count sum min max avg bool_and bool_or array_agg string_agg jsonb_agg jsonb_build_object jsonb_build_array row_number rank dense_rank lag lead unnest array_length cardinality date_part date_trunc make_interval to_char split_part replace concat round floor ceil greatest least extract timezone sqlc.arg sqlc.narg sqlc.slice sqlc.embed pg_advisory_xact_lock hashtextextended"},
		"system functions":      {strings.Join(systemFunctions(), " "), "current_database has_table_privilege has_schema_privilege has_function_privilege has_database_privilege pg_get_expr pg_get_constraintdef pg_get_triggerdef pg_partition_root format_type aclexplode to_regclass shobj_description pg_try_advisory_lock pg_advisory_unlock"},
		"tenancy functions":     {strings.Join(tenancyFunctions(), " "), "pg_advisory_xact_lock hashtextextended set_config kernel.sweep_batch kernel.bind_for_write"},
		"directory functions":   {strings.Join(directoryFunctions(), " "), "pg_current_xact_id pg_current_snapshot pg_snapshot_xmin pg_is_in_recovery"},
		"fixture functions":     {strings.Join(fixtureFunctions(), " "), "set_config current_setting pg_advisory_lock pg_advisory_unlock pg_try_advisory_lock pg_sleep pg_backend_pid current_database shobj_description query_to_xml format generate_series lpad to_hex right"},
		"operators":             {strings.Join(operators(), " "), "= <> != < > <= >= + - * / % ^ || ~~ !~~ ~~* !~~* ~ !~ ~* !~* @> <@ && ? ?| ?& -> ->> #> #>> @ BETWEEN NOT BETWEEN BETWEEN SYMMETRIC NOT BETWEEN SYMMETRIC"},
	} {
		if c.got != c.want {
			t.Errorf("%s changed: a change here is a design decision\n got %s\nwant %s", name, c.got, c.want)
		}
	}
}

// substring is allowed only as the form that cuts by position; the forms that take a pattern are refused. The files in
// testdata/substring-forms say by their names which are which.
func TestSubstringIsAllowedOnlyWhereItCutsByPosition(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "substring-forms", "*.sql"))
	if err != nil || len(files) < 6 {
		t.Fatalf("the fixtures: %v, %v", files, err)
	}
	for _, f := range files {
		text, rerr := os.ReadFile(filepath.Clean(f))
		if rerr != nil {
			t.Fatal(rerr)
		}
		tree, perr := pg.Parse(string(text))
		if perr != nil {
			t.Fatalf("%s: %v", f, perr)
		}
		got := len(expressionProblems(tree.Stmts[0].Stmt, migrationFunctions(), [3]string{RuleUnlistedFunction, RuleUnlistedOperator, RuleUnlistedExpression}, true)) == 0
		if want := !strings.HasPrefix(filepath.Base(f), "refused"); got != want {
			t.Errorf("%s: accepted %v, want %v", f, got, want)
		}
	}
}

// The audit outbox is retired: no query of the repository reads or writes it. A query directory is read as the statements it holds,
// and any relation named audit_outbox in them fails the test.
func TestNoQueryNamesTheRetiredAuditOutbox(t *testing.T) {
	root := testlib.Root(t)
	rules := repoRules(t)
	if len(rules.QueryDirs) == 0 {
		t.Fatal("the rules list no query directory")
	}
	for _, d := range rules.QueryDirs {
		files, err := os.ReadDir(filepath.Join(root, d.Dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), ".sql") {
				continue
			}
			body, rerr := os.ReadFile(filepath.Clean(filepath.Join(root, d.Dir, f.Name())))
			if rerr != nil {
				t.Fatal(rerr)
			}
			tree, perr := pg.ParseToJSON(string(body))
			if perr != nil {
				t.Fatal(perr)
			}
			if strings.Contains(tree, `"relname":"audit_outbox"`) {
				t.Errorf("%s/%s names the retired kernel.audit_outbox", d.Dir, f.Name())
			}
		}
	}
}

// A directory of the idempotency kind must list its tables, a system directory may, and no other kind may; a list is never empty.
func TestTheListOfTablesOfADirectoryIsRequiredWhereItBelongs(t *testing.T) {
	base := `{"migrations": {"scope_column": "org_id", "global_tables": [], "query_dirs": [{"dir": "kernel/api/queries", "out": "kernel/api/internal/apidb", "kind": "idempotency", "reason": "x"%s}]}}`
	for name, tail := range map[string]string{
		"no list":             "",
		"an empty list":       `, "tables": []`,
		"a table with no op":  `, "tables": [{"table": "kernel.idempotency_keys", "ops": [], "reason": "x"}]`,
		"an unknown op":       `, "tables": [{"table": "kernel.idempotency_keys", "ops": ["truncate"], "reason": "x"}]`,
		"no reason":           `, "tables": [{"table": "kernel.idempotency_keys", "ops": ["select"], "reason": ""}]`,
		"an unqualified name": `, "tables": [{"table": "idempotency_keys", "ops": ["select"], "reason": "x"}]`,
	} {
		if _, err := ParseRules("rules.json", []byte(fmt.Sprintf(base, tail))); err == nil {
			t.Errorf("%s: the rules were accepted", name)
		}
	}
	other := `{"migrations": {"scope_column": "org_id", "global_tables": [], "query_dirs": [{"dir": "internal/testlib/fixture/queries", "out": "internal/testlib/fixture/fixturedb", "kind": "fixture", "reason": "x", "tables": [{"table": "kernel.organizations", "ops": ["select"], "reason": "x"}]}]}}`
	if _, err := ParseRules("rules.json", []byte(other)); err == nil {
		t.Error("a list of tables on a directory of another kind was accepted")
	}
	system := `{"migrations": {"scope_column": "org_id", "global_tables": [], "query_dirs": [{"dir": "kernel/blob/queries", "out": "kernel/blob/internal/blobdb", "kind": "system", "reason": "x"%s}]}}`
	if _, err := ParseRules("rules.json", []byte(fmt.Sprintf(system, `, "tables": [{"table": "kernel.blob_objects", "ops": ["select"], "reason": "x"}]`))); err != nil {
		t.Errorf("a system directory with a list of tables: %v", err)
	}
	if _, err := ParseRules("rules.json", []byte(fmt.Sprintf(system, `, "tables": []`))); err == nil {
		t.Error("a system directory with an empty list of tables was accepted")
	}
}

// globalsOutsideTheKernel are the tables a rules file lists as global that are not in the kernel's schema.
func globalsOutsideTheKernel(r Rules) []string {
	var out []string
	for _, g := range r.GlobalTables {
		if !strings.HasPrefix(g.Table, data.KernelName+".") {
			out = append(out, g.Table)
		}
	}
	return out
}

// Every table of a module belongs to an Organization and is behind the wall: the repository's rules list no table of a module
// (no table outside the kernel's schema) as global. The fixtures of the check list tables of their own source as global to
// prove the catalogue rules; this holds the repository's own list, which a module's tables never join.
func TestNoTableOfAModuleIsGlobal(t *testing.T) {
	if got := globalsOutsideTheKernel(Rules{GlobalTables: []GlobalTable{{Table: "notes.counts", Reason: "a module's table"}}}); !slices.Equal(got, []string{"notes.counts"}) {
		t.Fatalf("the check does not find a module's table listed global: %v", got)
	}
	if got := globalsOutsideTheKernel(repoRules(t)); len(got) != 0 {
		t.Errorf("quality/rules.json lists tables of modules as global: %v", got)
	}
}
