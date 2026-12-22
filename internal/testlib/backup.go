package testlib

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

// BackupLogin returns a pool on the database of a pool Database gave, connected as a fifth login made as the administrator makes
// the backup job's: a plain login that setup.Backup, rendered for its name, then gives its rights. The role is dropped when the test
// ends, with the probe roles.
func BackupLogin(t testing.TB, db *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	role := ProbeLogin(t, db, ProbePlain).Config().ConnConfig.User
	l := Logins()
	l.Backup = role
	text, err := setup.Render(setup.Backup, l, setup.Vars{})
	if err != nil {
		t.Fatalf("render %s: %v", setup.Backup, err)
	}
	if err = runScript(t.Context(), databaseURL(NeedPostgres(t), db.Config().ConnConfig.Database), text); err != nil {
		t.Fatalf("run %s: %v", setup.Backup, err)
	}
	return LoginPool(t, db, role)
}
