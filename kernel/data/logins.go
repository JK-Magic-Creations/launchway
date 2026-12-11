package data

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
)

// The names of the three database logins. The owner migrates and owns every table; the application reads and
// writes rows and runs no DDL; the read login only reads. The scripts in package setup make the grants for them.
const (
	OwnerLogin = "lw_owner"
	AppLogin   = "lw_app"
	ReadLogin  = "lw_read"
)

// ErrLoginTooPowerful means the login the application connected with can do more than the application may.
var ErrLoginTooPowerful = errors.New("data: the application's database login has rights it must not have")

// CheckApplicationLogin refuses a login that owns tables, is a superuser or can run DDL, or has any other right
// beyond reading and writing rows: a server that holds such a login can be turned against its own schema by one
// flaw. It reads the facts from the database about the login of the session, so it holds whatever the setup did.
// The pool runs it when it opens, so the application does not start under the wrong login.
func CheckApplicationLogin(ctx context.Context, db DBTX) error {
	f, err := dbq.New(db).LoginFacts(ctx)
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
