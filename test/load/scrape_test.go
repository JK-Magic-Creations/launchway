package load

import (
	"os"
	"strings"
	"testing"
)

func TestParseMetrics(t *testing.T) {
	m := ParseMetrics(strings.NewReader(`# HELP x help
# TYPE launchway_runs_started_total counter
launchway_runs_started_total 12
launchway_db_query_duration_seconds_count{family="insert"} 40
launchway_db_query_duration_seconds_count{family="select"} 60
launchway_db_query_duration_seconds_sum{family="select"} 1.5
not a sample
launchway_go_heap_alloc_bytes 1.5e+07
`))
	if m.Get("launchway_runs_started_total") != 12 || m.Get(`launchway_db_query_duration_seconds_count{family="insert"}`) != 40 {
		t.Fatalf("%v", m)
	}
	if got := m.Sum("launchway_db_query_duration_seconds_count"); got != 100 {
		t.Fatalf("sum %v", got)
	}
	if m.Get("launchway_go_heap_alloc_bytes") != 15e6 {
		t.Fatalf("%v", m)
	}
}

func TestReadProcOnSelf(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("no /proc")
	}
	p, ok := ReadProc(os.Getpid())
	if !ok || p.RSS == 0 {
		t.Fatalf("%+v %v", p, ok)
	}
}
