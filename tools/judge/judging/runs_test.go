package judging

import (
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
)

// A gate with the host's network reaches the run's server on its port; any other gate on its socket (it has no
// network of its own to reach a port with); a run with no server names none.
func TestEachGateIsToldTheAddressItCanReach(t *testing.T) {
	srv := database.Server{URL: "postgres:///postgres?host=%2Fjudge%2Fdb", TCP: "postgres://127.0.0.1:5000/postgres"}
	cases := []struct {
		srv  database.Server
		gate string
		want []string
	}{
		{srv, "test", []string{"LAUNCHWAY_TEST_POSTGRES=" + srv.TCP}},
		{srv, "arch", []string{"LAUNCHWAY_TEST_POSTGRES=" + srv.URL}},
		{srv, "check", []string{"LAUNCHWAY_TEST_POSTGRES=" + srv.URL}},
		{database.Server{}, "test", nil},
	}
	for _, c := range cases {
		if got := databaseEnv(c.srv, c.gate); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.gate, got, c.want)
		}
	}
}
