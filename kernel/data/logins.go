package data

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
)

// ErrNotErase means a pool for the erasure of the ledger was opened on a login that is not the erase login.
var ErrNotErase = errors.New("data: the pool for the erasure of the ledger runs only as the erase login")

// ErrLoginTooPowerful means the login the application connected with can do more than the application may.
var ErrLoginTooPowerful = errors.New("data: the application's database login has rights it must not have")

// CheckApplicationLogin refuses a login that owns tables, is a superuser or can run DDL, or has any other right
// beyond reading and writing rows: a server that holds such a login can be turned against its own schema by one
// flaw. It reads the facts from the database about the login of the session, so it holds whatever the setup did.
// The pool runs it when it opens, so the application does not start under the wrong login.
func CheckApplicationLogin(ctx context.Context, db DBTX) error {
	f, err := dbq.New(db).LoginFacts(ctx, dbq.LoginFactsParams{ListedFunctions: pinnedFunctions(), ListedSettings: pinnedSettings()})
	if err != nil {
		return fmt.Errorf("data: check the login: %w", err)
	}
	var problems []string
	for _, c := range []struct {
		bad  bool
		what string
	}{
		{f.IsSuperuser, "is a superuser"},
		{f.BypassesRowSecurity, "bypasses row-level security"},
		{f.CanCreateRoles, "can create roles"},
		{f.CanCreateDatabases, "can create databases"},
		{f.CanReplicate, "can replicate"},
		{f.OwnsRelations, "owns tables, views or sequences"},
		{f.OwnsSchemas, "owns schemas"},
		{f.OwnsFunctions, "owns functions"},
		{f.CanCreateInSchema, "can create objects in a schema"},
		{f.CanCreateInDatabase, "can create schemas"},
		{f.HasMemberships, "is a member of another role"},
		{f.OwnsObjects, "owns database objects"},
		{f.HasUnlistedExecute, "has EXECUTE on a function whose rights were set by hand"},
		{f.HasParameterRights, "has rights on a server setting"},
		{f.HasDefaultPrivileges, "is named in default privileges"},
		{f.HasUnlistedSettings, "has stored settings other than the timeouts"},
		{f.HasHeavyTableRights, "has TRUNCATE, TRIGGER or REFERENCES on a table"},
	} {
		if c.bad {
			problems = append(problems, c.what)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: it %s", ErrLoginTooPowerful, strings.Join(problems, ", "))
	}
	return nil
}

// pinnedFunctions are the functions, as schema.name, whose rights were set by hand and that the login may still execute.
// There are two: the door for writers and the deletion sweep's batch, which the setup grants to the application login and which runs with the caller's
// rights, so the wall applies to it. A change to this list is a design decision.
func pinnedFunctions() []string { return []string{"kernel.bind_for_write", "kernel.sweep_batch"} }

// pinnedSettings are the settings the setup stores: the three limits (the pool sets them again in every transaction), the
// longest transaction of the logins the server connects as, and the read login's read-only default.
func pinnedSettings() []string {
	return []string{"statement_timeout", "lock_timeout", "idle_in_transaction_session_timeout", "transaction_timeout", "default_transaction_read_only"}
}

// checkLongestTransaction refuses a session whose transaction_timeout is not the one stored on its login (by the user or the
// user in this database: not one the address or the server's defaults gave) or is longer than LongestTransaction, and returns it:
// the limit every transaction of the pool sets for itself (limits.apply).
func checkLongestTransaction(ctx context.Context, db DBTX) (time.Duration, error) {
	limit, err := dbq.New(db).TransactionLimit(ctx)
	if err != nil {
		return 0, fmt.Errorf("data: read the longest transaction: %w", err)
	}
	if limit.Ms <= 0 || limit.Ms > LongestTransaction.Milliseconds() || (limit.Source != "user" && limit.Source != "database user") {
		return 0, fmt.Errorf("%w: %d ms from %s, want at most %s stored on the login", ErrNoLongestTransaction, limit.Ms, limit.Source, LongestTransaction)
	}
	return time.Duration(limit.Ms) * time.Millisecond, nil
}
