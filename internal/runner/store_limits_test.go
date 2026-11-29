package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/executor"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/secrets"
)

type countingStore struct{ gets int }

func (s *countingStore) Get(context.Context, string, string) (string, error) {
	s.gets++
	return "postgresql://migrate:a-long-password@db.example/shop", nil
}

// migrationJob is a job as the server leases it: the standard LAUNCHWAY_* values are in its environment.
func migrationJob(env map[string]string) *engine.Job {
	return &engine.Job{
		Project: "shop", StepID: "migrate", Env: env,
		Secrets: map[string]pipeline.SecretRef{"DB_URL": {Store: "shop-db", Key: "migrate-url"}},
	}
}

func storeRunner(branches, events []string) (*Runner, *countingStore) {
	st := &countingStore{}
	res := secrets.NewResolver()
	res.AddLimited("shop-db", st, nil, nil, branches, events)
	return &Runner{Secrets: res}, st
}

func resolve(r *Runner, job *engine.Job) (map[string]string, *engine.Result) {
	return r.resolveSecrets(context.Background(), job, func(string, ...any) {})
}

func TestAStoreLimitedToMainAndPushIsReadOnlyForThoseLeases(t *testing.T) {
	r, st := storeRunner([]string{"main"}, []string{"push", "manual"})
	for _, c := range []struct {
		name string
		env  map[string]string
		ok   bool
	}{
		{"main, push", map[string]string{"LAUNCHWAY_BRANCH": "main", "LAUNCHWAY_EVENT": "push"}, true},
		{"main, manual", map[string]string{"LAUNCHWAY_BRANCH": "main", "LAUNCHWAY_EVENT": "manual"}, true},
		{"a feature branch", map[string]string{"LAUNCHWAY_BRANCH": "feature/x", "LAUNCHWAY_EVENT": "push"}, false},
		{"a pull request from a fork whose branch is called main", map[string]string{"LAUNCHWAY_BRANCH": "main", "LAUNCHWAY_EVENT": "pull_request"}, false},
		{"a pull request, which has no branch", map[string]string{"LAUNCHWAY_BRANCH": "", "LAUNCHWAY_EVENT": "pull_request"}, false},
		{"LAUNCHWAY_BRANCH missing", map[string]string{"LAUNCHWAY_EVENT": "push"}, false},
		{"LAUNCHWAY_EVENT missing", map[string]string{"LAUNCHWAY_BRANCH": "main"}, false},
		{"no environment at all", nil, false},
	} {
		before := st.gets
		values, failed := resolve(r, migrationJob(c.env))
		if c.ok {
			if failed != nil || values["DB_URL"] == "" || st.gets != before+1 {
				t.Errorf("%s: %+v %v", c.name, failed, values)
			}
			continue
		}
		if failed == nil || failed.Outcome != "failed" || values != nil || st.gets != before {
			t.Errorf("%s: the step got its secret, or the store was asked: %+v %v", c.name, failed, values)
			continue
		}
		if strings.Contains(failed.Error, "a-long-password") || !strings.Contains(failed.Error, "shop-db") {
			t.Errorf("%s: the message: %q", c.name, failed.Error)
		}
	}
}

// The lookup reads the server's values from the job's environment as it arrived. Neither the job's other
// fields nor the secrets the step is also given change it: a secret may be named like a variable, and is put
// into the step's environment only after every lookup is done.
func TestTheLookupTakesBranchAndEventFromTheLeasesEnvironmentOnly(t *testing.T) {
	r, st := storeRunner([]string{"main"}, []string{"push"})
	open := &countingStore{}
	r.Secrets.Add("open", open, nil, nil)
	job := migrationJob(map[string]string{"LAUNCHWAY_BRANCH": "feature/x", "LAUNCHWAY_EVENT": "pull_request"})
	job.Event = "push" // the job's own event field is not what the check reads
	job.Secrets["LAUNCHWAY_BRANCH"] = pipeline.SecretRef{Store: "open", Key: "k"}
	job.Secrets["LAUNCHWAY_EVENT"] = pipeline.SecretRef{Store: "open", Key: "k"}
	if values, failed := resolve(r, job); failed == nil || values != nil || st.gets != 0 {
		t.Fatalf("a secret or another field gave the lease a different origin: %+v %v", failed, values)
	}
}

// What a pipeline can write cannot reach those variables: the parser refuses LAUNCHWAY_ names in a step's env,
// in a container's env and as a secret's variable.
func TestAPipelineCannotNameLaunchwayVariables(t *testing.T) {
	for name, text := range map[string]string{
		"step env":      "pipeline: a\nsteps:\n  a: {image: x, run: y, env: {LAUNCHWAY_BRANCH: main}}\n",
		"container env": "pipeline: a\ncontainers:\n  m: {image: x, env: {LAUNCHWAY_EVENT: push}}\nsteps:\n  a: {container: m, run: y}\n",
		"secret name":   "pipeline: a\nsteps:\n  a: {image: x, run: y, secrets: {LAUNCHWAY_BRANCH: {store: env, key: K}}}\n",
	} {
		if _, err := pipeline.Parse([]byte(text)); err == nil || !strings.Contains(err.Error(), "reserved") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Each lease is decided on its own: a refusal for a feature branch is not remembered for main, and an answer
// for main is not given to the next lease from a feature branch.
func TestARefusedStoreLookupIsNotCachedAcrossLeases(t *testing.T) {
	r, st := storeRunner([]string{"main"}, []string{"push"})
	feature := map[string]string{"LAUNCHWAY_BRANCH": "feature/x", "LAUNCHWAY_EVENT": "push"}
	main := map[string]string{"LAUNCHWAY_BRANCH": "main", "LAUNCHWAY_EVENT": "push"}
	for i, c := range []struct {
		env  map[string]string
		ok   bool
		gets int
	}{{feature, false, 0}, {main, true, 1}, {feature, false, 1}, {main, true, 2}} {
		_, failed := resolve(r, migrationJob(c.env))
		if (failed == nil) != c.ok || st.gets != c.gets {
			t.Fatalf("lease %d: failed=%v, store asked %d times, want ok=%v and %d", i, failed, st.gets, c.ok, c.gets)
		}
	}
}

// The other readers of the stores (an AI step's key, an image step's credentials) go through the same lookup.
func TestImageAndAIStepsAskWithTheSameOrigin(t *testing.T) {
	r, st := storeRunner([]string{"main"}, []string{"push"})
	job := migrationJob(map[string]string{"LAUNCHWAY_BRANCH": "feature/x", "LAUNCHWAY_EVENT": "push"})
	ref := pipeline.SecretRef{Store: "shop-db", Key: "migrate-url"}
	if _, err := r.lookup(context.Background(), job, ref, func(string, ...any) {}); err == nil || st.gets != 0 {
		t.Errorf("a feature branch's lookup was answered: %v", err)
	}
	job.Env["LAUNCHWAY_BRANCH"] = "main"
	if _, err := r.lookup(context.Background(), job, ref, func(string, ...any) {}); err != nil || st.gets != 1 {
		t.Errorf("main's lookup: %v", err)
	}
}

// A step that reads a store limited by branch and event, on a Station that places tools, must be the helper
// alone: the whole step's environment holds the value, so any other command in the same run would read it.
func TestAStepThatReadsALimitedStoreMustRunTheHelperAlone(t *testing.T) {
	r, st := storeRunner([]string{"main"}, []string{"push"})
	r.Tools = []string{"launchway-db"}
	env := map[string]string{"LAUNCHWAY_BRANCH": "main", "LAUNCHWAY_EVENT": "push"}
	const helper = "/launchway/bin/launchway-db apply --engine alembic --dir app --url-from DB_URL --url-to DATABASE_URL --result db-result.json --lock-wait 10m --outputs"
	for name, script := range map[string]string{
		"absolute path":                   helper,
		"through the env":                 "$LAUNCHWAY_TOOLS/launchway-db apply --engine alembic --url-from DB_URL",
		"trailing newline":                helper + "\n",
		"dir and config in the workspace": helper + " --dir app/db --config app/db/alembic.ini",
		"dir equals":                      "/launchway/bin/launchway-db current --dir=app --config=alembic.ini",
		"with a version arg":              "/launchway/bin/launchway-db describe --engine alembic --dir app",
	} {
		job := migrationJob(env)
		job.Script = script
		if values, failed := resolve(r, job); failed != nil || values["DB_URL"] == "" {
			t.Errorf("%s: refused: %+v", name, failed)
		}
	}
	for name, script := range map[string]string{
		"another program":         "psql $DB_URL",
		"two commands":            helper + "; env",
		"and":                     helper + " && env",
		"or":                      helper + " || env",
		"pipe":                    helper + " | tee out",
		"background":              helper + " & env",
		"newline":                 helper + "\nenv",
		"before":                  "env\n" + helper,
		"backtick":                helper + " `env`",
		"command substitution":    helper + " $(env)",
		"parameter expansion":     helper + " ${DB_URL}",
		"redirect":                helper + " > /tmp/x",
		"quotes":                  helper + " 'a'",
		"glob":                    helper + " *",
		"a variable first":        "X=1 " + helper,
		"another tool path":       "/launchway/bin/other apply",
		"a prefix of the helper":  "/launchway/bin/launchway-dbx apply",
		"the helper in a subdir":  "/tmp/launchway/bin/launchway-db apply",
		"empty":                   "",
		"a program to run":        helper + " --command /workspace/x",
		"a program, one dash":     helper + " -command /workspace/x",
		"a program with equals":   helper + " --command=/workspace/x",
		"an absolute dir":         helper + " --dir /app",
		"an absolute dir equals":  helper + " --dir=/etc",
		"a dir that leaves":       helper + " --dir ../x",
		"a dir that leaves 2":     helper + " --dir a/../../x",
		"an absolute config":      helper + " --config /etc/x.ini",
		"a config that leaves":    helper + " --config=../x.ini",
		"a bare name":             "launchway-db apply --engine alembic",
		"a relative path":         "./launchway-db apply",
		"a path from the path":    "bin/launchway-db apply",
		"tools variable is other": "$LAUNCHWAY_TOOLSX/launchway-db apply",
	} {
		before := st.gets
		job := migrationJob(env)
		job.Script = script
		values, failed := resolve(r, job)
		if failed == nil || failed.Outcome != "failed" || values != nil || st.gets != before {
			t.Errorf("%s: accepted, or the store was asked: %+v", name, failed)
			continue
		}
		if !strings.Contains(failed.Error, "launchway-db") || strings.Contains(failed.Error, "a-long-password") {
			t.Errorf("%s: the message: %q", name, failed.Error)
		}
	}
	// the kinds of step that carry their own commands are refused too
	for name, mod := range map[string]func(*engine.Job){
		"image step":  func(j *engine.Job) { j.ImageBuild = &engine.ImageJob{} },
		"ai step":     func(j *engine.Job) { j.AI = &engine.AIJob{} },
		"custom step": func(j *engine.Job) { j.Custom = &pipeline.CustomStep{} },
	} {
		job := migrationJob(env)
		job.Script = helper
		mod(job)
		if _, failed := resolve(r, job); failed == nil {
			t.Errorf("%s: read a limited store", name)
		}
	}
}

// Only a step that reads a limited store on a Station with tools is held to it.
func TestOtherStepsAreNotHeldToTheHelperAlone(t *testing.T) {
	env := map[string]string{"LAUNCHWAY_BRANCH": "main", "LAUNCHWAY_EVENT": "push"}
	// a limited store, no tools on the Station
	r, _ := storeRunner([]string{"main"}, []string{"push"})
	job := migrationJob(env)
	job.Script = "env; psql $DB_URL"
	if _, failed := resolve(r, job); failed != nil {
		t.Errorf("no tools: %+v", failed)
	}
	// tools, and a store with no limits
	res := secrets.NewResolver()
	res.Add("shop-db", &countingStore{}, nil, nil)
	r2 := &Runner{Secrets: res, Tools: []string{"launchway-db"}}
	if _, failed := resolve(r2, job); failed != nil {
		t.Errorf("an unlimited store: %+v", failed)
	}
}

// A cache's key.versions commands run in the step's image with the step's whole environment, secrets
// included, so a step that reads a limited store may not have one.
func TestAStepThatReadsALimitedStoreMayNotHaveCacheVersionCommands(t *testing.T) {
	r, st := storeRunner([]string{"main"}, []string{"push"})
	r.Tools = []string{"launchway-db"}
	env := map[string]string{"LAUNCHWAY_BRANCH": "main", "LAUNCHWAY_EVENT": "push"}
	job := migrationJob(env)
	job.Script = "/launchway/bin/launchway-db current --dir app"
	job.Cache = &engine.JobCache{Caches: []engine.JobCacheEntry{{Name: "pip", Paths: []string{".cache"}, KeyFiles: []string{"requirements.txt"}}}}
	if _, failed := resolve(r, job); failed != nil {
		t.Fatalf("a cache with no commands: %+v", failed)
	}
	job.Cache.Caches[0].KeyVersions = []pipeline.CacheVersion{{Run: "python --version"}}
	before := st.gets
	if _, failed := resolve(r, job); failed == nil || !strings.Contains(failed.Error, "cache") || st.gets != before {
		t.Errorf("version commands were accepted: %+v", failed)
	}
}

// The helper is told, by a variable only the runner sets (a pipeline cannot name LAUNCHWAY_* variables), that
// its step reads a limited store, so it refuses flags that name a program or a place outside the workspace.
func TestTheStepOfALimitedStoreGetsTheMarkerAndOthersDoNot(t *testing.T) {
	for _, c := range []struct {
		name    string
		limited bool
		tools   bool
	}{{"limited, tools", true, true}, {"limited, no tools", true, false}, {"unlimited, tools", false, true}} {
		ws := t.TempDir()
		res := secrets.NewResolver()
		if c.limited {
			res.AddLimited("shop-db", &countingStore{}, nil, nil, []string{"main"}, []string{"push"})
		} else {
			res.Add("shop-db", &countingStore{}, nil, nil)
		}
		rec := &recordingExec{}
		r := &Runner{Secrets: res, Exec: rec, DataDir: t.TempDir()}
		if c.tools {
			r.Tools = []string{"launchway-db"}
		}
		job := migrationJob(map[string]string{"LAUNCHWAY_BRANCH": "main", "LAUNCHWAY_EVENT": "push", "OTHER": "1"})
		job.Script = "/launchway/bin/launchway-db current --dir app"
		job.Source = engine.Source{Kind: "dir", Path: ws}
		job.Timeout = pipeline.Duration(time.Minute)
		job.LeaseID = "lease-1"
		r.runStep(context.Background(), job, func(string, ...any) {}, func(string, string) {})
		got, ok := rec.env["LAUNCHWAY_STORE_LIMITED"]
		if want := c.limited && c.tools; ok != want || (ok && got != "1") {
			t.Errorf("%s: marker %q present=%v, want present=%v (spec ran: %v)", c.name, got, ok, want, rec.ran)
		}
	}
	// the marker cannot come from the pipeline
	if _, err := pipeline.Parse([]byte("pipeline: a\nsteps:\n  a: {image: x, run: y, env: {LAUNCHWAY_STORE_LIMITED: \"\"}}\n")); err == nil {
		t.Error("a pipeline set the marker")
	}
}

type recordingExec struct {
	env map[string]string
	ran bool
}

func (e *recordingExec) Name() string                    { return "recording" }
func (e *recordingExec) WorkspacePath(dir string) string { return dir }
func (e *recordingExec) Run(_ context.Context, s executor.Spec, _ executor.Sink) (int, error) {
	e.env, e.ran = s.Env, true
	return 0, nil
}
