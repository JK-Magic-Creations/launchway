package operate

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

const (
	scaleOrgs    = 10000
	scalePerOrg  = 100
	scaleWorkers = 8
)

func scaleOrgID(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("00000000-0000-7000-8000-%012x", n))
}

// seedScale fills a cell with a million queued jobs across ten thousand Organizations: in each, seventy ready jobs (some of
// higher priority) and thirty that wait for a later time. It uses the part's own Enqueue, in parallel, as a busy cell would.
func seedScale(t *testing.T, w *world) {
	t.Helper()
	ctx := t.Context()
	err := organizationsfix.New(testlib.OwnerHandle(t, w.url)).SeedOrganizations(ctx,
		organizationsfix.SeedOrganizationsParams{HomeCell: w.cell.Name(), Count: scaleOrgs})
	if err != nil {
		t.Fatal(err)
	}
	payloads := make([]any, 50)
	for i := range payloads {
		payloads[i] = i
	}
	var tasks []*spawn.Task
	for worker := range scaleWorkers {
		tasks = append(tasks, spawn.Go(ctx, "seed", func(ctx context.Context) error {
			for n := worker + 1; n <= scaleOrgs; n += scaleWorkers {
				if serr := seedOrganization(ctx, w, scaleOrgID(n), payloads); serr != nil {
					return serr
				}
			}
			return nil
		}))
	}
	for _, task := range tasks {
		if err = task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// databaseTime is the database's own clock, which a test that measures real time reads (the part's tests keep the machine's clock
// fake, and the real clock is not for tests).
func databaseTime(t *testing.T, w *world) time.Time {
	t.Helper()
	return databaseTimeAt(t.Context(), t, w)
}

// databaseTimeAt is databaseTime for code that has a context of its own to pass.
func databaseTimeAt(ctx context.Context, t *testing.T, w *world) time.Time {
	t.Helper()
	var now time.Time
	err := admin.ReadGlobal(ctx, w.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		now, err = jobsdb.New(tx).DatabaseNow(ctx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return now
}

// seedOrganization gives one Organization its hundred jobs.
func seedOrganization(ctx context.Context, w *world, id uuid.UUID, payloads []any) error {
	org, err := w.cell.GetByID(ctx, id)
	if err != nil {
		return err
	}
	scope := admin.OrgScope(org)
	if err = w.ensureKeys(ctx, scope); err != nil {
		return err
	}
	err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if _, eerr := w.q.EnqueueMany(ctx, tx, scope, "work", payloads); eerr != nil {
			return eerr
		}
		if _, eerr := w.q.EnqueueMany(ctx, tx, scope, "work", payloads[:20], Priority(5)); eerr != nil {
			return eerr
		}
		_, eerr := w.q.EnqueueMany(ctx, tx, scope, "work", payloads[:30], Delay(time.Hour))
		return eerr
	})
	if err != nil {
		return err
	}
	return w.q.applyWakes(ctx, []uuid.UUID{id})
}

// seedWakes leaves wakes nobody has applied: three each, for the first n Organizations (the ones a request that has not been seen yet
// would leave).
func seedWakes(t *testing.T, w *world, n int) {
	t.Helper()
	ids := make([]int, n)
	for i := range ids {
		ids[i] = i + 1
	}
	seedWakesOf(t, w, ids, 3)
}

// seedWakesOf leaves the given number of wakes nobody has applied for each of the Organizations scaleOrgID names.
func seedWakesOf(t *testing.T, w *world, ids []int, per int) {
	t.Helper()
	ctx := t.Context()
	var tasks []*spawn.Task
	for worker := range scaleWorkers {
		tasks = append(tasks, spawn.Go(ctx, "wakes", func(ctx context.Context) error {
			for i := worker; i < len(ids); i += scaleWorkers {
				org, err := w.cell.GetByID(ctx, scaleOrgID(ids[i]))
				if err != nil {
					return err
				}
				err = tenancy.InOrg(ctx, admin.OrgScope(org), tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
					for range per {
						if werr := w.q.touch(ctx, jobsdb.New(tx), org.ID(), "note", options{}); werr != nil {
							return werr
						}
					}
					return nil
				})
				if err != nil {
					return err
				}
			}
			return nil
		}))
	}
	for _, task := range tasks {
		if err := task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// seedNeeds gives the Organization the plans are read for, and two thousand others, jobs that need what no server of the test has: fifty
// thousand in the one, one in each other, with wakes left for some.
func seedNeeds(t *testing.T, w *world) {
	t.Helper()
	need := needCode("disk")
	give := func(ctx context.Context, n, jobs int, wake bool) error {
		org, err := w.cell.GetByID(ctx, scaleOrgID(n))
		if err != nil {
			return err
		}
		scope := admin.OrgScope(org)
		return tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			jq := jobsdb.New(tx)
			if _, eerr := w.q.EnqueueMany(ctx, tx, scope, "disk", make([]any, jobs)); eerr != nil || wake {
				return eerr
			}
			_, aerr := jq.ApplyNeeds(ctx, jobsdb.ApplyNeedsParams{OrgID: org.ID(), Needs: []int32{need}, LookMs: 60000})
			return aerr
		})
	}
	if err := give(t.Context(), 5000, 50000, false); err != nil {
		t.Fatal(err)
	}
	for n := range 2000 {
		if err := give(t.Context(), n+6001, 1, n%2 == 0); err != nil {
			t.Fatal(err)
		}
	}
}

// claimsPerSecond runs workers that each take n claims, one visit at a time, and returns how many a second all of them made.
func claimsPerSecond(t *testing.T, w *world, workers, n int) float64 {
	t.Helper()
	ctx := t.Context()
	started := databaseTime(t, w)
	var tasks []*spawn.Task
	claimed := make([]int, workers)
	for i := range workers {
		tasks = append(tasks, spawn.Go(ctx, "claimer", func(ctx context.Context) error {
			for claimed[i] < n {
				orgs, err := takeTurnsApplied(ctx, w.q)
				if err != nil {
					return err
				}
				for _, org := range orgs {
					c, err := w.q.visit(ctx, org)
					if err != nil {
						return err
					}
					if c != nil {
						claimed[i]++
					}
				}
			}
			return nil
		}))
	}
	for _, task := range tasks {
		if err := task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	total := 0
	for _, c := range claimed {
		total += c
	}
	return float64(total) / databaseTime(t, w).Sub(started).Seconds()
}

// claimPlan is a statement of the claim path and the arguments its plan is read with.
type claimPlan struct {
	name, dir, query string
	bound            bool
	args             []string
	// uses is an index the plan must use, when the case is there to prove one.
	uses string
}

// claimPlans is every statement of the claim path, for one Organization.
func claimPlans(org string) []claimPlan {
	orgArg, none := "'"+org+"'::uuid", "NULL::timestamptz"
	needArg := strconv.Itoa(int(needCode("disk")))
	needsArg := "'{" + needArg + "}'::int4[]"
	jobs := "kernel/jobs/internal/jobsdb"
	const dedupIndex = "jobs_org_id_topic_dedup_key_key"
	claim := "kernel/jobs/internal/claimdb"
	return []claimPlan{
		{"claim jobs", jobs, "claimJobs", true, []string{none, "30000", "'w'", orgArg, "32", "'{}'::int4[]"}, "jobs_org_id_priority_run_at_id_any_idx"},
		{"claim jobs that need something", jobs, "claimJobs", true, []string{none, "30000", "'w'", orgArg, "32", needsArg}, "jobs_org_id_needs_priority_run_at_id_idx"},
		{"put needs in the Organization's row", jobs, "applyNeeds", true, []string{orgArg, needsArg, none, "1000"}, ""},
		{"say what a job needs", jobs, "needJob", true, []string{needArg, none, orgArg, "'00000000-0000-0000-0000-000000000001'::uuid", "1"}, dedupIndex},
		{"when the oldest ready job was due", jobs, "oldestPending", true, []string{orgArg}, ""},
		{"take the next Organizations with jobs that need something", claim, "nextNeeding", false, []string{needsArg, "'80000000-0000-0000-0000-000000000000'::uuid", "1", "0"}, "job_orgs_needs_organization_id_idx"},
		{"look for jobs that need something", claim, "anyNeeding", false, []string{needsArg}, "job_orgs_needs_organization_id_idx"},
		{"read the wakes of jobs that need something", claim, "listNeedWakes", false, []string{needsArg, "'00000000-0000-0000-0000-000000000000'::uuid"}, "job_wakes_needs_organization_id_idx"},
		{"what waits for a server that has it", claim, "waitingNeeds", false, nil, "job_orgs_needs_organization_id_idx"},
		{"find expired leases", jobs, "listExpiredLeases", true, []string{orgArg, "100"}, ""},
		{"find expired leases at a time", jobs, "listExpiredLeasesAt", true, []string{orgArg, "now()", "100"}, ""},
		{"promote scheduled jobs", jobs, "promoteScheduled", true, []string{orgArg, "1000"}, ""},
		{"promote scheduled jobs at a time", jobs, "promoteScheduledAt", true, []string{"now()", orgArg, "1000"}, ""},
		{"count running jobs", jobs, "countRunning", true, []string{orgArg, "20"}, ""},
		{"what the Organization needs", jobs, "organizationNeeds", true, []string{orgArg}, ""},
		{"lock the Organization's row", jobs, "lockOrganization", true, []string{orgArg}, ""},
		{"settle the Organization's row", jobs, "settleOrganization", true, []string{"true", "false", needsArg, "20", orgArg, none, none, none, "5000", "60000"}, ""},
		{"find the holder of a key", jobs, "findPending", true, []string{orgArg, "'work'", "'k'"}, ""},
		{"fail a job", jobs, "failJob", true, []string{none, "1000", "NULL", orgArg, "'00000000-0000-0000-0000-000000000001'::uuid", "1"}, dedupIndex},
		{"expire a job", jobs, "expireJob", true, []string{none, "1000", "NULL", orgArg, "'00000000-0000-0000-0000-000000000001'::uuid", "1"}, dedupIndex},
		{"hand a job back", jobs, "deferJob", true, []string{none, "1000", "NULL", orgArg, "'00000000-0000-0000-0000-000000000001'::uuid", "1"}, dedupIndex},
		{"hold a job", jobs, "holdJob", true, []string{none, "1000", "'x'", orgArg, "'00000000-0000-0000-0000-000000000001'::uuid", "1"}, dedupIndex},
		{"release a job", jobs, "releaseJob", true, []string{none, orgArg, "'00000000-0000-0000-0000-000000000001'::uuid", "1"}, dedupIndex},
		{"put a failed job back", jobs, "retryJob", true, []string{none, orgArg, "'00000000-0000-0000-0000-000000000001'::uuid"}, dedupIndex},
		{"look for work", claim, "hasWork", false, []string{none}, ""},
		{"look for an Organization that is due", claim, "hasDue", false, []string{none}, ""},
		{"take the next Organizations", claim, "nextOrganizations", false, []string{"'80000000-0000-0000-0000-000000000000'::uuid", "2", "1"}, ""},
		{"take the first Organizations", claim, "firstOrganizations", false, []string{"2", "1"}, ""},
		{"promote Organizations that are due", claim, "promoteDueOrganizations", false, []string{none, "100"}, ""},
		{"read the wakes of one bucket", claim, "listWoken", false, []string{"3", "'00000000-0000-0000-0000-000000000000'::uuid"}, ""},
		{"read the Organizations with old wakes", claim, "staleWoken", false, []string{none, "100", "'00000000-0000-0000-0000-000000000000'::uuid"}, ""},
		{"read the changes of one bucket", claim, "changedOrganizations", false, []string{"3", "'00000000-0000-0000-0000-000000000000'::uuid"}, ""},
	}
}

// readsAnIndex reads the plan of a statement, which may read no table from beginning to end.
func readsAnIndex(t *testing.T, w *world, org string, c claimPlan) testlib.Plan {
	t.Helper()
	var plan testlib.Plan
	if c.bound {
		plan = testlib.ExplainGenericBound(t, w.url, org, c.dir, c.query, c.args...)
	} else {
		plan = testlib.ExplainGeneric(t, w.url, c.dir, c.query, c.args...)
	}
	t.Logf("%-36s indexes %v, seq scans %v, rows returned %d, rows read and thrown away %d", c.name, plan.Indexes, plan.SeqScans, plan.Returned, plan.Discarded)
	if len(plan.SeqScans) != 0 {
		t.Errorf("%s reads %v from beginning to end", c.name, plan.SeqScans)
	}
	return plan
}

// The claim path reads only through indexes however many jobs are queued. (How fast it claims is a figure, not an assertion here: the
// plans are what does not depend on the machine; the figures are in `make bench-jobs`.)
func TestTheClaimPathUsesOnlyIndexesWithAMillionQueuedJobs(t *testing.T) {
	w := newWorld(t, func(w *world) {
		register(t, w, "disk", noteless(new(atomic.Int64)), KindOptions{Needs: "disk"})
	}, func(c *Config) { c.StateClock, c.Has = nil, map[string]func() bool{"disk": never} })
	seedScale(t, w)
	// The statistics may be missing, on a new database or after an upgrade: what a server asks whether it has work or not reads an index then
	// too.
	const sample = 5000
	org := scaleOrgID(sample).String()
	for _, c := range claimPlans(org) {
		if !c.bound {
			readsAnIndex(t, w, org, c)
		}
	}
	for _, table := range []string{"kernel.jobs", "kernel.job_orgs"} {
		testlib.Analyze(t, w.url, table)
	}
	// Some jobs are running, so the plans see every state the claim path meets.
	t.Logf("%.0f claims a second with one worker, before the plans are read", claimsPerSecond(t, w, 1, 2000))
	seedWakes(t, w, 3000)
	seedNeeds(t, w)
	for _, table := range []string{"kernel.jobs", "kernel.job_orgs", "kernel.job_wakes", "kernel.job_count_changes"} {
		testlib.Analyze(t, w.url, table)
	}
	for _, c := range claimPlans(org) {
		plan := readsAnIndex(t, w, org, c)
		if c.uses != "" && !slices.Contains(plan.Indexes, c.uses) {
			t.Errorf("%s does not use the index %s: %v", c.name, c.uses, plan.Indexes)
		}
		if plan.Discarded > 200 {
			t.Errorf("%s reads %d rows and throws them away: its index does not hold its filter", c.name, plan.Discarded)
		}
	}
	rate := claimsPerSecond(t, w, scaleWorkers, 500)
	one := claimsPerSecond(t, w, 1, 500)
	t.Logf("claims a second with 1,000,000 jobs queued in %d Organizations: %.0f with one worker, %.0f with %d", scaleOrgs, one, rate, scaleWorkers)
}

// One Organization with a large backlog is served by thirty-two workers with few trips to the database for each job: a visit claims
// as many jobs as there are workers free, the counts are kept as added rows that nothing waits for, and a job's own transaction is
// its work and its end. Asserted by counting the trips and the visits that found the Organization held, not by elapsed time (the
// figure in jobs a second is in the benchmark, `make bench-jobs`).
func TestOneBusyOrganizationIsServedWithFewTripsToTheDatabaseForEachJobByThirtyTwoWorkers(t *testing.T) {
	var runs atomic.Int64
	w := newWorldIn(t, wall.Pool{MaxConns: 100}, func(w *world) {
		register(t, w, "tick", func(context.Context, tenancy.Tx, Lease, []byte) error { runs.Add(1); return nil }, KindOptions{})
	}, func(c *Config) {
		c.StateClock = nil
		c.Concurrency = 32
		c.Poll = 5 * time.Millisecond
	})
	const jobs = 20000
	big := w.org("busy-one")
	for range 2 {
		w.enqueueMany(big, "tick", jobs/2)
	}
	w.obs.target, w.obs.done = jobs, make(chan struct{})
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	<-w.obs.done
	if err = r.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	rounds := w.obs.roundsNow()
	trips := 0
	for kind, n := range rounds {
		if kind != "peek" && kind != "poll" && kind != "counts" { // what idle workers and the tick do depends on how long the run took
			trips += n
		}
	}
	t.Logf("%d jobs: %d claims (%.1f jobs for each), %d trips for the jobs; rounds %v", jobs, rounds["claim"], float64(jobs)/float64(max(rounds["claim"], 1)), trips, rounds)
	if rounds["claim"] > jobs/4 {
		t.Errorf("%d claims for %d jobs: fewer than four jobs for each claim", rounds["claim"], jobs)
	}
	if trips > jobs/2 {
		t.Errorf("%d trips of the part's own to the database for the jobs for %d jobs: more than one for every two jobs", trips, jobs)
	}
	if rounds["claim_locked"] > rounds["claim"]/4 {
		t.Errorf("%d of %d visits found the Organization held by another visit", rounds["claim_locked"], rounds["claim"])
	}
	if runs.Load() != jobs {
		t.Errorf("%d runs for %d jobs", runs.Load(), jobs)
	}
}
