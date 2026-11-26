package load

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestReportRoundTripsAsJSONAndSummarizes(t *testing.T) {
	r := &Report{Scenario: Presets()["burst"], Target: "http://127.0.0.1:1", ElapsedSec: 12}
	r.Runs = RunReport{Asked: 100, Started: 99, StartErrors: 1, StartToFirstLease: Dist{Count: 99, P50: 120, P95: 900, P99: 1500, Max: 2000}}
	r.HTTP = HTTPReport{Requests: 10, Errors: 1, ErrorRate: 0.1, Routes: map[string]RouteReport{
		"v1/lease": {Count: 7}, "v1/finish": {Count: 3, Errors: 1, Latency: Dist{Count: 3, P50: 5}}}}
	r.Server = &ServerReport{DBInsertsPerS: 321, DBMeanMs: map[string]float64{"insert": 1.5}, DBStatements: map[string]float64{"insert": 900}}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var back Report
	if err := json.Unmarshal(b, &back); err != nil || back.Runs.Started != 99 || back.Server.DBInsertsPerS != 321 {
		t.Fatalf("%v %+v", err, back)
	}
	var out bytes.Buffer
	r.Summary(&out)
	for _, want := range []string{`"burst"`, "p95 900", "v1/lease", "(long poll)", "db inserts 321/s", "10.00%"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("summary lacks %q:\n%s", want, out.String())
		}
	}
}
