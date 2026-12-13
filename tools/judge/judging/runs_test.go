package judging

import (
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
)

// Every gate reaches the run's server on its socket, the only address it has; a run with no server names none.
func TestEveryGateIsToldTheServersSocket(t *testing.T) {
	srv := database.Server{URL: "postgres:///postgres?host=%2Fjudge%2Fdb"}
	if got := databaseEnv(srv); !slices.Equal(got, []string{"LAUNCHWAY_TEST_POSTGRES=" + srv.URL}) {
		t.Errorf("a run with a server: %q", got)
	}
	if got := databaseEnv(database.Server{}); got != nil {
		t.Errorf("a run with none: %q", got)
	}
}
