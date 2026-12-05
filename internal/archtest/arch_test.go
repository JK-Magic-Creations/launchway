// Package archtest holds the architecture and size tests of the repository.
// It has no production code: the tests read the source tree and fail when a
// change breaks a boundary or grows something already too big. See
// docs/development/quality-gates.md.
package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "github.com/jk-magic-creations/launchway/"

// allowedImports is the import graph of today (20 November 2026, schema 22):
// for each package, the internal packages it may import. A package or edge
// that is not in this table fails TestImportsAreInTheTable. To add an edge,
// add it here in the same pull request and say why; to remove one, delete it
// (TestTableHasNoStaleEdges makes the table shrink as the code is cleaned up).
// Edges the audit calls harmful may not be added at all: see forbidden below.
var allowedImports = map[string][]string{
	"cmd/launchway":                                        {"internal/ai", "internal/profiling", "internal/logsafe", "internal/api", "internal/auth", "internal/blobstore", "internal/bootstrap", "internal/config", "internal/debrief", "internal/deploy/argocd", "internal/depupdate/osv", "internal/depupdate/plan", "internal/depupdate/preview", "internal/depupdate/propose", "internal/depupdate/service", "internal/egress", "internal/engine", "internal/eventsrc/brokers", "internal/executor", "internal/findings", "internal/fleet", "internal/forge", "internal/forge/githttp", "internal/forge/hosting", "internal/forge/providers/launchway", "internal/forge/storage", "internal/forge/webhooks", "internal/gitexec", "internal/graph", "internal/imagebuild", "internal/installer", "internal/installer/kube", "internal/keyring", "internal/keyring/transit", "internal/localauth", "internal/pipeline", "internal/registry", "internal/registry/enginedb", "internal/runner", "internal/sealing", "internal/secrets", "internal/securitycheck", "internal/settings", "internal/source", "internal/standards", "internal/standards/service", "internal/starters", "internal/toggles", "internal/togglestore", "internal/configstore", "internal/verify/source", "internal/store", "internal/deploy/inspect", "internal/importer", "internal/metrics", "internal/trace", "internal/stepkit", "internal/steptest", "internal/forge/egress", "internal/forge/hosts", "internal/stationscale"},
	"cmd/launchway-db":                                     {"internal/dbadapter", "internal/dbadapter/alembic", "internal/dbadapter/pgsession"},
	"internal/accept":                                      {},
	"internal/ai":                                          {"internal/pipeline"},
	"internal/ai/aitest":                                   {},
	"internal/api":                                         {"internal/change", "internal/ai", "internal/auth", "internal/cac/ansible", "internal/cac/tfplan", "internal/cac/tfstate", "internal/debrief", "internal/depupdate", "internal/depupdate/preview", "internal/engine", "internal/eventsrc", "internal/findings", "internal/forge", "internal/forge/archive", "internal/forge/files", "internal/forge/githttp", "internal/forge/gitssh", "internal/forge/mirror", "internal/forge/pulls", "internal/forge/refrules", "internal/forge/sshkeys", "internal/forge/storage", "internal/forge/webhooks", "internal/graph", "internal/hub", "internal/ids", "internal/keyring", "internal/localauth", "internal/pipeline", "internal/policy", "internal/redact", "internal/registry", "internal/release", "internal/release/outside", "internal/resources", "internal/runnerauth", "internal/sealing", "internal/secrets", "internal/securitycheck", "internal/settings", "internal/source", "internal/standards", "internal/standards/service", "internal/toggles", "internal/togglestore", "internal/appconfig", "internal/configstore", "internal/openfeature", "internal/verify", "internal/work", "internal/deploy/inspect", "internal/forge/signing", "internal/mail", "internal/notices", "internal/notify", "internal/importer", "internal/metrics", "internal/trace", "internal/forge/egress", "internal/forge/forks", "internal/forge/hosts", "internal/stationscale", "internal/inventory", "internal/store"},
	"internal/auth":                                        {},
	"internal/cac/ansible":                                 {},
	"internal/cac/tfplan":                                  {"internal/cac/ansible"},
	"internal/cac/tfstate":                                 {"internal/ids", "internal/keyring"},
	"internal/blobstore":                                   {"internal/awssig"},
	"internal/bootstrap":                                   {},
	"internal/config":                                      {"internal/profiling", "internal/change", "internal/accept", "internal/ai", "internal/auth", "internal/blobstore", "internal/deploy/argocd", "internal/engine", "internal/executor", "internal/forge/egress", "internal/imagebuild", "internal/notify", "internal/pipeline", "internal/policy", "internal/secrets", "internal/source", "internal/starters", "internal/verify/source", "internal/mail"},
	"internal/coverage":                                    {},
	"internal/debrief":                                     {},
	"internal/dbadapter":                                   {},
	"internal/dbadapter/alembic":                           {"internal/dbadapter"},
	"internal/dbadapter/pgsession":                         {"internal/dbadapter"},
	"internal/depupdate":                                   {},
	"internal/depupdate/gitfs":                             {"internal/gitexec"},
	"internal/depupdate/container":                         {"internal/depupdate"},
	"internal/depupdate/ecosystems":                        {"internal/depupdate", "internal/depupdate/container", "internal/depupdate/gomod", "internal/depupdate/npm", "internal/depupdate/python", "internal/depupdate/workflow"},
	"internal/depupdate/gomod":                             {"internal/depupdate"},
	"internal/depupdate/npm":                               {"internal/depupdate", "internal/depupdate/version"},
	"internal/depupdate/osv":                               {"internal/depupdate", "internal/depupdate/version"},
	"internal/depupdate/plan":                              {"internal/depupdate", "internal/depupdate/osv", "internal/depupdate/source", "internal/depupdate/version"},
	"internal/depupdate/preview":                           {"internal/depupdate", "internal/depupdate/ecosystems", "internal/depupdate/osv", "internal/depupdate/plan", "internal/depupdate/source"},
	"internal/depupdate/propose":                           {"internal/depupdate", "internal/depupdate/container", "internal/depupdate/gomod", "internal/depupdate/npm", "internal/depupdate/plan", "internal/depupdate/python", "internal/depupdate/version", "internal/depupdate/workflow", "internal/executor", "internal/forge", "internal/gitexec", "internal/redact"},
	"internal/depupdate/python":                            {"internal/depupdate"},
	"internal/graph":                                       {"internal/depupdate", "internal/depupdate/container", "internal/depupdate/ecosystems", "internal/depupdate/gitfs", "internal/depupdate/osv", "internal/engine", "internal/pipeline"},
	"internal/depupdate/service":                           {"internal/depupdate/gitfs", "internal/depupdate/osv", "internal/depupdate/plan", "internal/depupdate/preview", "internal/depupdate/propose", "internal/depupdate/source", "internal/forge/pulls"},
	"internal/depupdate/source":                            {"internal/depupdate/version"},
	"internal/depupdate/version":                           {},
	"internal/depupdate/workflow":                          {"internal/depupdate"},
	"internal/deploy":                                      {"internal/pipeline"},
	"internal/deploy/inspect/inspectfake":                  {},
	"internal/deploy/inspect":                              {"internal/secrets"},
	"internal/deploy/argocd":                               {"internal/appconfig", "internal/deploy", "internal/deploy/edit", "internal/deploy/gitops", "internal/engine", "internal/pipeline", "internal/secrets", "internal/deploy/inspect"},
	"internal/deploy/edit":                                 {},
	"internal/deploy/gitops":                               {"internal/gitexec", "internal/redact"},
	"internal/egress":                                      {},
	"internal/metrics":                                     {},
	"internal/profiling":                                   {},
	"internal/stationscale":                                {"internal/metrics"},
	"internal/trace":                                       {"internal/metrics"},
	"internal/engine":                                      {"internal/change", "internal/accept", "internal/ai", "internal/blobstore", "internal/coverage", "internal/debrief", "internal/deploy", "internal/deploy/edit", "internal/findings", "internal/hub", "internal/ids", "internal/keyring", "internal/notify", "internal/pipeline", "internal/policy", "internal/redact", "internal/release", "internal/resources", "internal/runnerauth", "internal/sbom", "internal/standards", "internal/starters", "internal/testreport", "internal/verify", "internal/verify/source", "internal/store", "internal/store/online", "internal/metrics", "internal/trace", "internal/stepkit"},
	"internal/executor":                                    {"internal/resources", "internal/stepkit"},
	"internal/fakeidp":                                     {},
	"internal/localauth":                                   {},
	"internal/findings":                                    {"internal/findings/jsonscan"},
	"internal/standards":                                   {"internal/findings", "internal/pipeline"},
	"internal/standards/service":                           {"internal/engine", "internal/gitexec", "internal/pipeline", "internal/settings", "internal/source", "internal/standards"},
	"internal/standards/standardstest":                     {},
	"internal/findings/jsonscan":                           {},
	"internal/forge":                                       {},
	"internal/fleet":                                       {"internal/engine", "internal/pipeline"},
	"internal/forge/archive":                               {"internal/forge", "internal/store"}, // the archive's statements, which the wall keeps in internal/store
	"internal/forge/egress":                                {},
	"internal/forge/files":                                 {"internal/forge", "internal/forge/signing", "internal/forge/storage", "internal/gitexec"},
	"internal/forge/forgetest":                             {"internal/forge", "internal/engine", "internal/store"}, // SeedRepository, for tests that give the storage a ledger
	"internal/forge/hookfake":                              {},
	"internal/eventsrc":                                    {"internal/awssig", "internal/pipeline"},
	"internal/eventsrc/brokers":                            {"internal/eventsrc"},
	"internal/forge/forks":                                 {"internal/forge", "internal/forge/signing", "internal/forge/storage", "internal/forge/store", "internal/gitexec", "internal/store"},
	"internal/awssig":                                      {},
	"internal/forge/hosts":                                 {"internal/forge", "internal/forge/egress", "internal/forge/providers/github", "internal/forge/providers/anygit", "internal/forge/providers/azuredevops", "internal/forge/providers/bitbucket", "internal/forge/providers/bitbucketdc", "internal/forge/providers/codecommit", "internal/forge/providers/gitea", "internal/forge/providers/gitlab", "internal/forge/store", "internal/ids", "internal/store"},
	"internal/forge/providers/restkit":                     {"internal/forge", "internal/forge/egress", "internal/redact"},
	"internal/forge/providers/azuredevops":                 {"internal/forge", "internal/forge/egress", "internal/forge/providers/restkit"},
	"internal/forge/providers/azuredevops/azuredevopsfake": {},
	"internal/forge/providers/anygit":                      {"internal/forge", "internal/forge/egress", "internal/gitexec", "internal/redact"},
	"internal/forge/providers/anygit/anygitfake":           {},
	"internal/forge/providers/codecommit":                  {"internal/awssig", "internal/forge", "internal/forge/egress", "internal/forge/providers/restkit", "internal/gitexec", "internal/redact"},
	"internal/forge/providers/codecommit/codecommitfake":   {"internal/awssig"},
	"internal/forge/providers/bitbucket":                   {"internal/forge", "internal/forge/egress", "internal/forge/providers/restkit"},
	"internal/forge/providers/bitbucket/bitbucketfake":     {"internal/forge/hookfake"},
	"internal/forge/providers/bitbucketdc":                 {"internal/forge", "internal/forge/egress", "internal/forge/providers/restkit"},
	"internal/forge/providers/bitbucketdc/bitbucketdcfake": {"internal/forge/hookfake"},
	"internal/forge/providers/gitea":                       {"internal/forge", "internal/forge/egress", "internal/forge/providers/restkit"},
	"internal/forge/providers/gitea/giteafake":             {"internal/forge/hookfake"},
	"internal/forge/providers/gitlab":                      {"internal/forge", "internal/forge/egress", "internal/forge/providers/restkit"},
	"internal/forge/providers/gitlab/gitlabfake":           {"internal/forge/hookfake"},
	"internal/forge/providers/github":                      {"internal/forge", "internal/forge/egress", "internal/redact"},
	"internal/forge/providers/github/githubfake":           {"internal/forge/hookfake"},
	"internal/forge/githttp":                               {"internal/forge", "internal/forge/storage"},
	"internal/forge/gitssh":                                {},
	"internal/forge/refrules":                              {"internal/ids", "internal/store"}, // the rules' statements, which the wall keeps in internal/store
	"internal/forge/signing":                               {"internal/forge/storage", "internal/gitexec", "internal/ids", "internal/store"},
	"internal/mail":                                        {"internal/ids", "internal/metrics", "internal/pipeline", "internal/store"},
	"internal/mail/smtptest":                               {},
	"internal/notices":                                     {"internal/ids", "internal/mail", "internal/store"},
	"internal/forge/pulls":                                 {"internal/forge/signing", "internal/forge/storage", "internal/gitexec", "internal/ids", "internal/store"},
	"internal/forge/sshkeys":                               {"internal/ids", "internal/store"},
	"internal/forge/webhooks":                              {"internal/ids", "internal/verify", "internal/metrics", "internal/store"},
	"internal/forge/hosting":                               {"internal/auth", "internal/blobstore", "internal/egress", "internal/engine", "internal/forge", "internal/forge/egress", "internal/forge/githttp", "internal/forge/mirror", "internal/forge/providers/launchway", "internal/forge/pulls", "internal/forge/refrules", "internal/forge/sshkeys", "internal/forge/storage", "internal/forge/store", "internal/forge/webhooks", "internal/gitexec", "internal/sealing", "internal/forge/forks", "internal/store"},
	"internal/forge/mirror":                                {"internal/forge", "internal/forge/egress", "internal/forge/storage", "internal/forge/store", "internal/gitexec", "internal/ids", "internal/redact", "internal/metrics", "internal/store"}, // the mirrors' statements, which the wall keeps in internal/store
	"internal/forge/providers/launchway":                   {"internal/forge", "internal/forge/pulls", "internal/forge/store", "internal/store"},
	"internal/forge/providers/plain":                       {"internal/forge", "internal/forge/store", "internal/gitexec", "internal/source"},
	"internal/forge/storage":                               {"internal/blobstore", "internal/engine", "internal/gitexec", "internal/store"},
	"internal/forge/storagespike":                          {},
	"internal/forge/store":                                 {"internal/forge", "internal/ids", "internal/store"},
	"internal/gitexec":                                     {"internal/redact"},
	"internal/hub":                                         {},
	"internal/expression":                                  {},
	"internal/expression/legacy":                           {},
	"internal/ids":                                         {},
	"internal/keyring":                                     {},
	"internal/keyring/transit":                             {"internal/keyring", "internal/secrets"},
	"internal/installer":                                   {"internal/localauth"},
	"internal/installer/kube":                              {"internal/installer"},
	"internal/imagebuild":                                  {"internal/findings", "internal/pipeline"},
	"internal/imagebuild/imagetest":                        {},
	"internal/parity":                                      {},
	"internal/pipeline":                                    {"internal/deploy/edit", "internal/expression", "internal/resources", "internal/starters", "internal/stepkit"},
	"internal/notify":                                      {"internal/pipeline"},
	"internal/release":                                     {},
	"internal/release/outside":                             {"internal/forge", "internal/forge/egress", "internal/redact", "internal/forge/providers/github"}, // pure rules: versions, notes, windows, measures; imports nothing of the product
	"internal/policy":                                      {},
	"internal/redact":                                      {},
	"internal/logsafe":                                     {},
	"internal/resources":                                   {},
	"internal/securitycheck":                               {},
	"internal/runner":                                      {"internal/appconfig", "internal/deploy/inspect", "internal/accept", "internal/ai", "internal/debrief", "internal/deploy/argocd", "internal/engine", "internal/executor", "internal/gitexec", "internal/imagebuild", "internal/pipeline", "internal/redact", "internal/runnerauth", "internal/secrets", "internal/starters", "internal/verify", "internal/verify/source", "internal/trace", "internal/metrics", "internal/stepkit"},
	"internal/registry":                                    {"internal/blobstore", "internal/ids"},
	"internal/registry/enginedb":                           {"internal/engine", "internal/registry"},
	"internal/store":                                       {"internal/store/pgpipe"},
	"internal/store/online":                                {"internal/store"}, // the jobs table's statements take store.Rebind
	"internal/store/pgpipe":                                {},
	"internal/store/pgtest":                                {}, // the SQL that administers the tests' throwaway server; the wall keeps SQL in internal/store
	"internal/change":                                      {"internal/expression"},
	"internal/inventory":                                   {"internal/egress", "internal/expression", "internal/store"},
	"internal/runnerauth":                                  {},
	"internal/sealing":                                     {"internal/auth", "internal/keyring"},
	"internal/toggles":                                     {},
	"internal/togglestore":                                 {"internal/engine", "internal/toggles"},
	"internal/appconfig":                                   {},
	"internal/configstore":                                 {"internal/appconfig", "internal/engine", "internal/store", "internal/toggles"},
	"internal/openfeature":                                 {"internal/toggles"},
	"internal/sbom":                                        {"internal/findings/jsonscan"},
	"internal/secrets":                                     {"internal/pipeline"},
	"internal/importer":                                    {},
	"internal/starters/library/steps/go-licenses":          {},
	"internal/stepkit":                                     {},
	"internal/steptest":                                    {"internal/executor", "internal/secrets", "internal/stepkit"},
	"internal/starters":                                    {},
	"internal/settings":                                    {"internal/ai", "internal/blobstore", "internal/config", "internal/egress", "internal/engine", "internal/notify", "internal/pipeline", "internal/redact", "internal/resources", "internal/source", "internal/store"},
	"internal/source":                                      {"internal/change", "internal/egress", "internal/engine", "internal/eventsrc", "internal/eventsrc", "internal/expression", "internal/expression/legacy", "internal/forge", "internal/forge/store", "internal/gitexec", "internal/pipeline", "internal/policy", "internal/redact", "internal/release", "internal/starters", "internal/metrics", "internal/stepkit"},
	"internal/testdb":                                      {"internal/store/pgtest"}, // template mode: roles, template and clones
	"internal/testdb/enginetest":                           {"internal/engine", "internal/testdb"},
	"internal/testlib":                                     {},
	"internal/testreport":                                  {},
	"internal/work":                                        {"internal/ids", "internal/store"},
	"internal/verify":                                      {},
	"internal/verify/source":                               {"internal/egress", "internal/pipeline", "internal/verify", "internal/deploy/inspect"},
	"internal/verify/source/sourcetest":                    {},
}

// rule forbids a family of edges. A rule is stronger than the table: an edge
// that matches a rule fails even when it is in the table, unless it is listed
// in knownExceptions.
type rule struct {
	why   string
	from  func(pkg string) bool
	to    func(pkg string) bool
	label string
}

func in(set ...string) func(string) bool {
	return func(p string) bool {
		for _, s := range set {
			if p == s {
				return true
			}
		}
		return false
	}
}

func under(prefixes ...string) func(string) bool {
	return func(p string) bool {
		for _, s := range prefixes {
			if p == s || strings.HasPrefix(p, s+"/") {
				return true
			}
		}
		return false
	}
}

// leaves import nothing internal (audit 2.1). Keep them that way: they are
// what every other package may depend on.
var leaves = []string{
	"internal/redact", "internal/ids", "internal/resources", "internal/hub",
	"internal/policy", "internal/auth", "internal/verify", "internal/testreport",
	"internal/blobstore", "internal/awssig", "internal/coverage", "internal/runnerauth", "internal/accept", "internal/forge",
	"internal/keyring", "internal/store",
}

// runnerSide packages run on the runner or are linked into it. They must not
// depend on the server's engine: wire types belong in a small internal/wire
// package (audit problem 2, step 5), not in engine.
var runnerSide = []string{
	"internal/runner", "internal/executor", "internal/imagebuild", "internal/verify",
	"internal/deploy", "internal/secrets", "internal/redact", "internal/resources",
}

var forbidden = []rule{
	{
		label: "leaf packages import nothing internal",
		why:   "leaf packages are the foundation; an internal import turns them into a node of the graph",
		from:  in(leaves...),
		// internal/awssig is itself a leaf (the standard library only): the object store client and the
		// AWS CodeCommit provider share its one implementation of request signing, so a leaf may use it.
		// internal/store/pgpipe is the store's own PostgreSQL driver (it imports nothing internal): the store sends an
		// Organization's binding with a transaction's first statement through it, so the store may use its own package.
		to: func(p string) bool {
			return under("internal")(p) && p != "internal/awssig" && p != "internal/store/pgpipe"
		},
	},
	{
		label: "runner-side packages must not import internal/engine",
		why:   "the runner binary would link the whole server; move the shared types to internal/wire",
		from:  under(runnerSide...),
		to:    in("internal/engine"),
	},
	{
		label: "engine must not import api, runner, source, config or cmd",
		why:   "engine is below its callers; use an interface the caller implements",
		from:  under("internal/engine"),
		to:    in("internal/api", "internal/runner", "internal/source", "internal/config", "cmd/launchway"),
	},
	{
		label: "api must not import config, runner or cmd",
		why:   "api receives its dependencies from the composition root; it must not load configuration or run steps",
		from:  under("internal/api"),
		to:    in("internal/config", "internal/runner", "cmd/launchway"),
	},
	{
		label: "nothing but cmd imports config",
		why: "config is a composition root; only the binary may depend on it, and internal/settings, " +
			"which keeps the same settings in the database and must compose and check them with the same code as the file",
		from: func(p string) bool {
			return p != "cmd/launchway" && p != "internal/config" && p != "internal/settings"
		},
		to: in("internal/config"),
	},
	{
		label: "clients of the forge never import a provider",
		why:   "the API, MCP server and screens see only internal/forge (doc 26 section 3.4); providers are wired in by cmd through the registry",
		from:  func(p string) bool { return p != "cmd/launchway" && !strings.HasPrefix(p, "internal/forge/") },
		to:    func(p string) bool { return strings.HasPrefix(p, "internal/forge/providers/") },
	},
	{
		label: "nothing imports cmd",
		why:   "cmd is the top of the graph",
		from:  func(p string) bool { return p != "cmd/launchway" },
		to:    in("cmd/launchway"),
	},
	{
		label: "production code must not import test support packages",
		why:   "testdb, testlib, fakeidp and the *test packages are for tests only",
		from: func(p string) bool {
			return !strings.HasSuffix(p, "test") && !strings.HasSuffix(p, "integration") &&
				p != "internal/testdb" && p != "internal/testlib" && p != "internal/fakeidp"
		},
		to: func(p string) bool {
			return p == "internal/testdb" || p == "internal/testlib" || p == "internal/fakeidp" || p == "internal/store/pgtest" ||
				strings.HasSuffix(p, "/aitest") || strings.HasSuffix(p, "/imagetest") || strings.HasSuffix(p, "/sourcetest")
		},
	},
}

// knownExceptions are today's violations of the rules above. They may only
// shrink: TestKnownExceptionsAreStillNeeded fails when one disappears, so it
// is deleted from here.
var knownExceptions = map[string]string{
	// TODO(audit step 5): extract internal/wire (Job, Result, CollectedReports,
	// ...), alias it from engine, switch the runner to it, then delete these.
	"internal/runner -> internal/engine": "runner uses engine.Job/Result/CollectedReports (wire types live in engine)",
	// TODO(audit step 5): argocd needs a callback interface instead of engine.
	"internal/deploy/argocd -> internal/engine":                   "argocd deploy driver uses engine types; engine imports deploy (proxy cycle)",
	"internal/release/outside -> internal/forge/providers/github": "a push mirror's release is published with the same calls as a connection's (one code path); the address and credential are the mirror's",
}

// forbiddenEdgeExceptions lists exceptions for edges that match a rule other
// than runner-side->engine. Keyed the same way as knownExceptions.
func exceptionFor(from, to string) (string, bool) {
	why, ok := knownExceptions[from+" -> "+to]
	return why, ok
}

// graph reads the non-test imports of every package under internal/ and cmd/.
func graph(t *testing.T) map[string][]string {
	t.Helper()
	root := repoRoot(t)
	g := map[string][]string{}
	fset := token.NewFileSet()
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, filepath.Dir(path))
			pkg := filepath.ToSlash(rel)
			if _, ok := g[pkg]; !ok {
				g[pkg] = nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if strings.HasPrefix(p, modulePath+"internal/") || strings.HasPrefix(p, modulePath+"cmd/") {
					g[pkg] = appendUnique(g[pkg], strings.TrimPrefix(p, modulePath))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for k := range g {
		sort.Strings(g[k])
	}
	return g
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		if d == filepath.Dir(d) {
			t.Fatal("go.mod not found above " + dir)
		}
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// TestImportsAreInTheTable fails on an import edge, or a whole package, that
// is not in allowedImports.
func TestImportsAreInTheTable(t *testing.T) {
	for pkg, imports := range graph(t) {
		allowed, known := allowedImports[pkg]
		if !known {
			t.Errorf("new package %s: add it to allowedImports in internal/archtest/arch_test.go with the internal packages it may import", pkg)
			continue
		}
		for _, imp := range imports {
			if !contains(allowed, imp) {
				t.Errorf("%s imports %s, which is not in the allowed table. If the edge is right, add it to allowedImports and explain why in the pull request; otherwise move the code", pkg, imp)
			}
		}
	}
}

// TestTableHasNoStaleEdges keeps the table honest: an edge that no longer
// exists must be removed, so the table only shrinks.
func TestTableHasNoStaleEdges(t *testing.T) {
	g := graph(t)
	for pkg, allowed := range allowedImports {
		actual, exists := g[pkg]
		if !exists {
			t.Errorf("%s is in allowedImports but the package no longer exists: delete the row", pkg)
			continue
		}
		for _, imp := range allowed {
			if !contains(actual, imp) {
				t.Errorf("%s no longer imports %s: delete the edge from allowedImports", pkg, imp)
			}
		}
	}
}

// TestForbiddenEdges applies the rules; known exceptions pass.
func TestForbiddenEdges(t *testing.T) {
	for pkg, imports := range graph(t) {
		for _, imp := range imports {
			for _, r := range forbidden {
				if !r.from(pkg) || !r.to(imp) {
					continue
				}
				if _, ok := exceptionFor(pkg, imp); ok {
					continue
				}
				t.Errorf("%s -> %s breaks the rule %q: %s", pkg, imp, r.label, r.why)
			}
		}
	}
}

// TestKnownExceptionsAreStillNeeded makes the exception list shrink: once the
// edge is gone, its entry must go too, so it cannot come back unnoticed.
// The administration of the tests' throwaway server is test support: a product package that imports it fails.
func TestProductionMayNotImportTheTestServerAdministration(t *testing.T) {
	var found bool
	for _, r := range forbidden {
		if r.label != "production code must not import test support packages" {
			continue
		}
		found = true
		for _, from := range []string{"internal/engine", "internal/store", "internal/api", "cmd/launchway"} {
			if !r.from(from) || !r.to("internal/store/pgtest") {
				t.Errorf("%s importing internal/store/pgtest is not forbidden", from)
			}
		}
		for _, from := range []string{"internal/testdb", "internal/store/pgtest"} {
			if r.from(from) {
				t.Errorf("%s may not import its own support package", from)
			}
		}
	}
	if !found {
		t.Fatal("the rule about test support packages is gone")
	}
}

func TestKnownExceptionsAreStillNeeded(t *testing.T) {
	g := graph(t)
	for edge := range knownExceptions {
		parts := strings.Split(edge, " -> ")
		if !contains(g[parts[0]], parts[1]) {
			t.Errorf("the exception %q no longer applies: delete it from knownExceptions", edge)
		}
	}
}
