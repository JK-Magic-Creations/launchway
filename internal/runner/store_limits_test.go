package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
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
