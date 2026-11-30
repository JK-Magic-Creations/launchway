package pipeline

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// The project's own pipeline (.launchway/pipeline.yaml) must stop the deploy when a check is red, and must still ask
// a person before each environment. These tests read the real file, so a check added without being wired into the
// image, or a deploy that stops waiting for its approval, fails here and not in production.

func loadOwnPipeline(t *testing.T) (*Pipeline, map[string]*Step) {
	t.Helper()
	data, err := os.ReadFile("../../.launchway/pipeline.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*Step{}
	for _, s := range p.Steps {
		byID[s.ID] = s
	}
	return p, byID
}

// ancestors returns every step id a step waits for, directly or through others.
func ancestors(byID map[string]*Step, id string) map[string]bool {
	seen := map[string]bool{}
	var walk func(string)
	walk = func(id string) {
		s := byID[id]
		if s == nil {
			return
		}
		for _, n := range s.Needs {
			if !seen[n] {
				seen[n] = true
				walk(n)
			}
		}
	}
	walk(id)
	return seen
}

// Every step that runs a script and is not allowed to fail is waited for by the image. Steps that come after the
// image (the deploy steps and what watches them) are not checks.
func TestOwnPipelineEveryRequiredStepGatesTheImage(t *testing.T) {
	_, byID := loadOwnPipeline(t)
	if byID["image"] == nil {
		t.Fatal("no image step")
	}
	gates := ancestors(byID, "image")
	checks := 0
	for id, s := range byID {
		if s.Kind != "" || s.OnFailure == "continue" || id == "image" {
			continue
		}
		if ancestors(byID, id)["image"] {
			continue // after the image
		}
		checks++
		if !gates[id] {
			t.Errorf("step %q runs a script and may not fail, but the image does not wait for it: a red %s would not stop the deploy", id, id)
		}
	}
	if checks < 10 {
		t.Errorf("only %d required checks found; the pipeline lost its checks", checks)
	}
	// The Go tests are one step repeated over shards (for_each), so a step that needs it needs every shard.
	if tests := byID["test"]; tests == nil || tests.ForEach == nil {
		t.Error("the test step is no longer a loop over shards")
	}
	if !ancestors(byID, "build-ui")["test"] {
		t.Error("build-ui no longer waits for the tests")
	}
}

// A step allowed to fail is a decision: it has a name that says so, and the list stays short and visible.
func TestOwnPipelineAllowedFailuresAreListed(t *testing.T) {
	p, _ := loadOwnPipeline(t)
	var got []string
	for _, s := range p.Steps {
		if s.OnFailure == "continue" {
			got = append(got, s.ID)
		}
	}
	slices.Sort(got)
	// A loop's continue_for lets named members fail without failing the run: a shard allowed to fail unseen.
	for _, s := range p.Steps {
		if s.ForEach != nil && len(s.ForEach.ContinueFor) > 0 {
			t.Errorf("step %q has a continue_for: members of its loop may fail unseen", s.ID)
		}
	}
	// check-lint: make lint fails on main until its baseline is brought down (see the comment above the step).
	// Remove it from this list when the step becomes required; adding another needs a reason in the pipeline file.
	want := []string{"check-lint"}
	if !slices.Equal(got, want) {
		t.Errorf("steps allowed to fail: %v, want %v", got, want)
	}
}

// The approvals still gate the deploys, and the dev deploy still follows the sandbox's verification.
func TestOwnPipelineApprovalsStillGateTheDeploys(t *testing.T) {
	_, byID := loadOwnPipeline(t)
	for _, c := range []struct{ step, after string }{
		{"approve-sandbox", "image"},
		{"deploy-sandbox", "approve-sandbox"},
		{"deploy-sandbox", "image"},
		{"verify-sandbox", "deploy-sandbox"},
		{"approve-dev", "verify-sandbox"},
		{"deploy-dev", "approve-dev"},
		{"deploy-dev", "image"},
		{"verify-dev", "deploy-dev"},
	} {
		if byID[c.step] == nil {
			t.Fatalf("no step %q", c.step)
		}
		if !ancestors(byID, c.step)[c.after] {
			t.Errorf("%s no longer waits for %s", c.step, c.after)
		}
	}
	for _, id := range []string{"approve-sandbox", "approve-dev"} {
		if s := byID[id]; s.Kind != KindApproval {
			t.Errorf("%s is %q, not an approval", id, s.Kind)
		}
	}
	// The image and everything after it is for main only.
	for _, id := range []string{"image-context", "image", "approve-sandbox", "deploy-sandbox", "approve-dev", "deploy-dev"} {
		s := byID[id]
		if s.When == nil || !slices.Equal(s.When.Branch, []string{"main"}) {
			t.Errorf("%s must run on the branch main and no other", id)
		}
	}
}

// The database helper's contract test runs against real Alembic and a real PostgreSQL server, on every change, and
// gates the image like every other test. It is two steps: the program and the test are built in the Go image, and
// run in a Python image beside a PostgreSQL service.
func TestOwnPipelineRunsTheDatabaseContractForReal(t *testing.T) {
	_, byID := loadOwnPipeline(t)
	build, test, goTest := byID["build-db-contract"], byID["test-db-contract"], byID["test"]
	if build == nil || test == nil || goTest == nil {
		t.Fatal("the pipeline has no build-db-contract and test-db-contract steps (or lost its test step)")
	}
	if !slices.Contains(test.Needs, "build-db-contract") {
		t.Error("test-db-contract does not need the build that makes the program and the test binary it runs")
	}
	if build.Image != goTest.Image {
		t.Errorf("build-db-contract runs in %q, the Go tests in %q: the program and the test are built in the Go image", build.Image, goTest.Image)
	}
	if test.Image == "" || test.Image == build.Image || !strings.Contains(test.Image, "python") {
		t.Errorf("test-db-contract runs in %q, which must be a Python image (Alembic is Python)", test.Image)
	}
	// An unset switch would make the test skip, and a skip passes.
	if !slices.Contains(strings.Split(test.Run, "\n"), "export LAUNCHWAY_TEST_ALEMBIC=1") {
		t.Error("test-db-contract does not set LAUNCHWAY_TEST_ALEMBIC=1: the contract test would skip and the step would pass")
	}
	if !strings.Contains(test.Run, "LAUNCHWAY_TEST_POSTGRES=") || !strings.Contains(test.Run, "--- SKIP") {
		t.Error("test-db-contract does not point the test at the PostgreSQL service, or does not fail on a skipped test")
	}
	if !strings.Contains(test.Run, "cmd/launchway-db/testdata/contract-tests.txt") {
		t.Error("test-db-contract does not check the tests that passed against the list of contract tests")
	}
	if strings.Contains(test.Run, ".cache/db-contract-venv") || !strings.Contains(test.Run, "$HOME/db-contract-venv") {
		t.Error("test-db-contract builds its Python environment in the workspace, which later steps then carry")
	}
	if !strings.Contains(test.Run, "--require-hashes") {
		t.Error("test-db-contract installs Alembic without --require-hashes: a new upstream release could change the check")
	}
	// It tests the oldest Alembic the contract names and a newer one.
	if test.ForEach == nil || len(test.ForEach.Keys) != 1 || test.ForEach.Keys[0] != "alembic" || len(test.ForEach.Lists) != 1 ||
		len(test.ForEach.Lists[0].Values) < 2 || test.ForEach.Lists[0].Values[0] != "1.14.1" {
		t.Errorf("test-db-contract is not a loop over Alembic releases starting at 1.14.1: %+v", test.ForEach)
	}
	if test.ForEach != nil && len(test.ForEach.Lists) == 1 {
		for _, v := range test.ForEach.Lists[0].Values {
			if _, err := os.Stat("../../scripts/ci/db-contract/alembic-" + v + ".txt"); err != nil {
				t.Errorf("no pinned requirements for Alembic %s: %v", v, err)
			}
		}
	}
	if !slices.Equal(test.Services, []string{"contract-postgres"}) || !test.ServicesSet {
		t.Errorf("test-db-contract's services are %v: it needs exactly the PostgreSQL service", test.Services)
	}
	// The same rules as the Go tests: a red step stops the image, and it runs when they do.
	for _, s := range []*Step{build, test} {
		if s.OnFailure == "continue" {
			t.Errorf("%s may fail without stopping the deploy", s.ID)
		}
		if !ancestors(byID, "image")[s.ID] {
			t.Errorf("the image does not wait for %s", s.ID)
		}
		if !slices.Equal(s.When.Changed, goTest.When.Changed) {
			t.Errorf("%s runs on %v, the Go tests on %v", s.ID, s.When.Changed, goTest.When.Changed)
		}
	}
	if !slices.Contains(byID["image-context"].Needs, "test-db-contract") || !slices.Contains(byID["image-context"].Needs, "build-db-contract") {
		t.Error("image-context does not list the contract steps among what must pass before an image exists")
	}
}

// A service starts with the pod of every step that does not name its services, so the PostgreSQL servers would start
// beside every script step of the pipeline. Two steps name one: the contract test its own, and the Go tests in template mode
// theirs.
func TestOwnPipelineOnlyTheDatabaseStepsStartADatabase(t *testing.T) {
	p, byID := loadOwnPipeline(t)
	var services []string
	for _, c := range p.Containers {
		if c.Service {
			services = append(services, c.Name)
		}
	}
	if !slices.Equal(services, []string{"contract-postgres", "test-postgres"}) {
		t.Fatalf("the pipeline's services are %v, want contract-postgres and test-postgres", services)
	}
	named := map[string]string{"test-db-contract": "contract-postgres", "test-postgres-template": "test-postgres"}
	for id, s := range byID {
		if want, ok := named[id]; ok {
			if !s.ServicesSet || !slices.Equal(s.Services, []string{want}) {
				t.Errorf("step %q has services %v, want exactly [%s]", id, s.Services, want)
			}
			continue
		}
		if p.ContainerFor(s) == "" {
			continue
		}
		if !s.ServicesSet || len(s.Services) != 0 {
			t.Errorf("step %q starts the pipeline's services (add services: []): a database would start beside it", id)
		}
	}
}

// The Go tests in template mode are required (the image waits for them), run in template mode, and name the packages the
// Makefile's make test-template runs.
func TestOwnPipelineTemplateModeStepIsRequiredAndRunsTheMovedPackages(t *testing.T) {
	_, byID := loadOwnPipeline(t)
	s := byID["test-postgres-template"]
	if s == nil {
		t.Fatal("the pipeline has no test-postgres-template step")
	}
	if s.OnFailure == "continue" {
		t.Error("test-postgres-template is allowed to fail: the packages on it are moved, so it is required")
	}
	if !ancestors(byID, "image")["test-postgres-template"] {
		t.Error("the image does not wait for test-postgres-template")
	}
	if !slices.Contains(byID["image-context"].Needs, "test-postgres-template") {
		t.Error("image-context does not list test-postgres-template among what must pass before an image exists")
	}
	// The packages are never written out: the step, the Makefile and the hosted job all take them from the same command (every
	// package with database tests minus the failing ones of quality/sqlite-quarantine.json), so the three cannot run different sets.
	const generator = "go run ./scripts/quality/quarantine packages"
	for _, want := range []string{"LAUNCHWAY_TEST_DB=template", "LAUNCHWAY_TEST_POSTGRES=", "$(" + generator + ")", "go test -json -count=1 -timeout 28m $packages"} {
		if !strings.Contains(s.Run, want) {
			t.Errorf("test-postgres-template does not contain %q", want)
		}
	}
	if strings.Contains(s.Run, "./internal/") || strings.Contains(s.Run, "./cmd/") {
		t.Error("test-postgres-template names packages itself: it must take them from " + generator)
	}
	mk, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mk), "\nTEMPLATE_PACKAGES ?= $(shell "+generator+")\n") {
		t.Error("the Makefile's TEMPLATE_PACKAGES is not the output of " + generator)
	}
	wf, err := os.ReadFile("../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	job := string(wf)[strings.Index(string(wf), "\n  postgres-template:"):]
	if i := strings.Index(job[1:], "\n  containers:"); i > 0 {
		job = job[:i]
	}
	if !strings.Contains(job, "run: make test-template") || strings.Contains(job, "./internal/") {
		t.Error("the hosted postgres-template job does not run make test-template, or names packages itself")
	}
}

// The Runner runs a service as a numeric non-root user with no capabilities, and only its home and /tmp volumes are
// writable: the PostgreSQL image's default data directory and socket directory belong to root, and a server that keeps
// them there stops at start (the first real run of the contract step). The settings that make it run, proved in podman
// under the same constraints, are pinned here, together with a readiness that logs in with the configured role.
func TestOwnPipelineDatabaseServiceRunsUnderTheRestrictedProfile(t *testing.T) {
	for _, name := range []string{"contract-postgres", "test-postgres"} {
		t.Run(name, func(t *testing.T) { restrictedProfile(t, name) })
	}
}

func restrictedProfile(t *testing.T, name string) {
	p, _ := loadOwnPipeline(t)
	var svc *Container
	for _, c := range p.Containers {
		if c.Name == name {
			svc = c
		}
	}
	if svc == nil {
		t.Fatal("no service " + name)
	}
	if !strings.Contains(svc.Image, "@sha256:") {
		t.Errorf("the service image %q is not pinned by digest", svc.Image)
	}
	// Scram only: the contract test relies on a wrong password being refused.
	if args := svc.Env["POSTGRES_INITDB_ARGS"]; !strings.Contains(args, "--auth-host=scram-sha-256") || !strings.Contains(args, "--auth-local=scram-sha-256") {
		t.Errorf("POSTGRES_INITDB_ARGS = %q: every connection must ask for a scram password", args)
	}
	// The data directory is on a volume a non-root user can write: /tmp or the home volume, never the image's own path.
	data := svc.Env["PGDATA"]
	if !strings.HasPrefix(data, "/tmp/") && !strings.HasPrefix(data, "/home/launchway/") {
		t.Errorf("PGDATA = %q: it must be under /tmp or /home/launchway, the only places the restricted user can write (the image's /var/lib/postgresql is root's)", data)
	}
	// The socket directory is moved off /run/postgresql (root's), and the image's own setup client is pointed there.
	cmd := strings.Join(svc.Command, " ")
	if !strings.Contains(cmd, "unix_socket_directories=/tmp") || !strings.Contains(cmd, "docker-entrypoint.sh") {
		t.Errorf("the service command %q must run the image's entrypoint with the socket directory under /tmp", cmd)
	}
	if svc.Env["PGSERVICE"] == "" || !strings.HasPrefix(svc.Env["PGSERVICEFILE"], "/tmp/") || !strings.Contains(cmd, svc.Env["PGSERVICEFILE"]) || !strings.Contains(cmd, "host=/tmp") {
		t.Errorf("the image's setup client is not pointed at the socket in /tmp (PGSERVICE %q, PGSERVICEFILE %q, command %q)", svc.Env["PGSERVICE"], svc.Env["PGSERVICEFILE"], cmd)
	}
	// Ready means a login with the configured role over TCP, not an open port.
	if svc.Ready == nil || svc.Ready.Run == "" || svc.Ready.TCP != 0 {
		t.Fatalf("ready = %+v: use a run check that logs in (an open port is not a server that accepts logins)", svc.Ready)
	}
	for _, want := range []string{"psql", "-h 127.0.0.1", "-U launchway", "select 1"} {
		if !strings.Contains(svc.Ready.Run, want) {
			t.Errorf("the readiness check %q lacks %q", svc.Ready.Run, want)
		}
	}
}

// The quarantine list's check against the merge base runs where nothing can skip it: in the blocking architecture step and in the
// hosted job, with the base required; and the template step's own limit is not shorter than go test's inside it.
func TestOwnPipelineQuarantineIsCheckedAgainstItsBaseAndTheTemplateStepOutlivesGoTest(t *testing.T) {
	_, byID := loadOwnPipeline(t)
	arch := byID["check-architecture"]
	if arch == nil || !strings.Contains(arch.Run, "QUARANTINE_REQUIRE_BASE=1 sh scripts/ci/quarantine-check.sh") {
		t.Error("check-architecture does not run scripts/ci/quarantine-check.sh with the base required")
	}
	if arch != nil && arch.OnFailure == "continue" {
		t.Error("check-architecture is allowed to fail, so the quarantine list could grow")
	}
	wf, err := os.ReadFile("../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	job := string(wf)[strings.Index(string(wf), "\n  postgres-template:"):]
	if !strings.Contains(job, "QUARANTINE_REQUIRE_BASE: \"1\"") || !strings.Contains(job, "sh scripts/ci/quarantine-check.sh") || !strings.Contains(job, "fetch-depth: 0") {
		t.Error("the hosted postgres-template job does not check the quarantine list against its base with the history fetched")
	}
	step := byID["test-postgres-template"]
	if step == nil || time.Duration(step.Timeout) < 28*time.Minute {
		t.Errorf("test-postgres-template has a timeout shorter than the 28 minutes of the go test inside it: %v", step.Timeout)
	}
}
