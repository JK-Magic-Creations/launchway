package core

import (
	"fmt"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

const (
	seededOrganizations = 200_000
	tenancyQueries      = "kernel/tenancy/internal/tenancydb"
	// seedStatementTimeout is the statement timeout of the statements that seed and change the 200,000 Organizations: they are
	// set-up, not what the test checks, so a loaded machine must not end them at the application login's own limit.
	seedStatementTimeout = 5 * time.Minute
)

// Every query that lists or finds Organizations, run with a generic plan over 200,000 Organizations (a twentieth of them
// suspended): none may read a table from beginning to end, and none may throw away more rows than a small multiple of what
// it returns, however far into the list the cursor is.
func TestEveryListQueryUsesAnIndexAtTwoHundredThousandOrganizations(t *testing.T) {
	dbURL := testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), data.Config{URL: dbURL, StatementTimeout: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell := cellOn(t, pool, "c1")
	mustCreate(t, cell, "plan-first")
	q := organizationsfix.New(seedHandle(t, dbURL))
	if err = q.SeedOrganizations(t.Context(), organizationsfix.SeedOrganizationsParams{HomeCell: "c1", Count: seededOrganizations}); err != nil {
		t.Fatal(err)
	}
	if err = q.SuspendEveryNth(t.Context(), organizationsfix.SuspendEveryNthParams{HomeCell: "c1", Every: 20}); err != nil {
		t.Fatal(err)
	}
	testlib.Analyze(t, dbURL, "kernel.organizations")
	checkListPlans(t, dbURL)
}

// The same, when nineteen in twenty of the Organizations are deleted (deleted ones are kept for ever, so a cell comes to hold
// mostly those): the walk of the active, and of every other state, still reads little more than it returns.
func TestEveryListQueryStillUsesAnIndexWhenMostOrganizationsAreDeleted(t *testing.T) {
	dbURL := testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), data.Config{URL: dbURL, StatementTimeout: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell := cellOn(t, pool, "c1")
	mustCreate(t, cell, "plan-first")
	q := organizationsfix.New(seedHandle(t, dbURL))
	if err = q.SeedOrganizations(t.Context(), organizationsfix.SeedOrganizationsParams{HomeCell: "c1", Count: seededOrganizations}); err != nil {
		t.Fatal(err)
	}
	if err = q.BeginDeletingAllButEveryNth(t.Context(), organizationsfix.BeginDeletingAllButEveryNthParams{HomeCell: "c1", Every: 20}); err != nil {
		t.Fatal(err)
	}
	if err = q.FinishDeletingAll(t.Context(), "c1"); err != nil {
		t.Fatal(err)
	}
	testlib.Analyze(t, dbURL, "kernel.organizations")
	checkListPlans(t, dbURL)
}

// seedHandle is a handle as the application login whose connections carry seedStatementTimeout, asked for when they connect: it
// takes the place of the login's own limit for the statements of the set-up and for nothing else.
func seedHandle(t *testing.T, dbURL string) data.DBTX {
	t.Helper()
	u, err := url.Parse(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	params := u.Query()
	params.Set("statement_timeout", strconv.FormatInt(seedStatementTimeout.Milliseconds(), 10))
	u.RawQuery = params.Encode()
	return testlib.AppHandle(t, u.String())
}

// checkListPlans runs every list and find query with a generic plan and judges the plans.
func checkListPlans(t *testing.T, dbURL string) {
	t.Helper()
	deep := fmt.Sprintf("'00000000-0000-7000-8000-%012x'::uuid", seededOrganizations-150)
	start := "'00000000-0000-0000-0000-000000000000'::uuid"
	cases := []struct {
		name, query string
		args        []string
	}{
		{"the first page of all", "listOrganizations", []string{"'c1'", start, "101"}},
		{"a page deep in the list", "listOrganizations", []string{"'c1'", deep, "101"}},
		{"the first page of the suspended", "listSuspendedOrganizations", []string{"'c1'", start, "101"}},
		{"a deep page of the suspended", "listSuspendedOrganizations", []string{"'c1'", deep, "101"}},
		{"the first page of the active", "listActiveOrganizations", []string{"'c1'", start, "101"}},
		{"a deep page of the active", "listActiveOrganizations", []string{"'c1'", deep, "101"}},
		{"the first page of those being deleted", "listDeletingOrganizations", []string{"'c1'", start, "101"}},
		{"the first page of the deleted", "listDeletedOrganizations", []string{"'c1'", start, "101"}},
		{"by id", "getOrganizationByID", []string{deep}},
		{"by slug", "getOrganizationBySlug", []string{"'org777'"}},
	}
	for _, c := range cases {
		plan := testlib.ExplainGeneric(t, dbURL, tenancyQueries, c.query, c.args...)
		if len(plan.SeqScans) > 0 {
			t.Errorf("%s: %s reads %v from beginning to end", c.name, c.query, plan.SeqScans)
		}
		if plan.Discarded > 10*plan.Returned+100 {
			t.Errorf("%s: %s reads and throws away %d rows to return %d", c.name, c.query, plan.Discarded, plan.Returned)
		}
	}
}
