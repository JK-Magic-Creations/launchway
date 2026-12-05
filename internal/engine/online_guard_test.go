package engine

import (
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store/online"
)

// `launchway migrate` applies the transaction part of each migration and runs no online step. An online step that changes tables
// runs as the table owner, so with the servers serving as a role that owns nothing, no one would ever run it. This fails when such
// a step is listed while the command does not run them.
func TestEveryOwnerStepIsRunByTheMigrateCommand(t *testing.T) {
	if migrateRunsOnlineSteps {
		return
	}
	for n, m := range onlineByNumber {
		for _, s := range m.steps {
			if s.RunsAs == online.RunsAsOwner {
				t.Errorf("migration %d step %s runs as the table owner, but `launchway migrate` runs no online steps, so a server that serves as a role "+
					"owning nothing could never finish it. Build this: have MigrateAs (migrate_only.go) call MigrateAll (online_run.go) after the "+
					"migrations, print each step, exit non-zero when one cannot run, make the chart's Job wait for it, then set migrateRunsOnlineSteps to true", n, s.Name)
			}
		}
	}
}
