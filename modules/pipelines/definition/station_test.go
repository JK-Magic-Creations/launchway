package definition

import (
	"slices"
	"testing"
)

// A file that chooses Stations runs: station is read at the top and on a step, and nothing is refused.
func TestAFileMayChooseTheStationsThatRunIt(t *testing.T) {
	r := Parse([]byte(withTop("station: { pool: office }\n", "    station: { pool: aws, labels: [arm64] }\n")), Options{File: DefaultPath})
	if r.Definition == nil || len(r.Problems.Errors()) != 0 {
		t.Fatalf("got %v", r.Problems)
	}
	if r.Definition.Station.Pool != "office" || r.Definition.Steps[0].Station.Pool != "aws" {
		t.Errorf("read %+v and %+v", r.Definition.Station, r.Definition.Steps[0].Station)
	}
}

// The combine rule: the pool is the step's, else the file's, else the pipeline's own (""); the labels are the step's station's when the
// step writes station, else the file's, and they are never added together.
func TestHowTheStationOfAStepAndOfTheFileCombine(t *testing.T) {
	for name, c := range map[string]struct {
		file, step *Station
		pool       string
		labels     []string
	}{
		"neither":                      {nil, nil, "", nil},
		"the file alone":               {&Station{Pool: "office", Labels: []string{"x"}}, nil, "office", []string{"x"}},
		"the step's pool":              {&Station{Pool: "office", Labels: []string{"x"}}, &Station{Pool: "aws"}, "aws", nil},
		"the step's labels alone":      {&Station{Pool: "office", Labels: []string{"x"}}, &Station{Labels: []string{"y"}}, "office", []string{"y"}},
		"the step without a file one":  {nil, &Station{Labels: []string{"y"}}, "", []string{"y"}},
		"the step's pool and labels":   {&Station{Labels: []string{"x"}}, &Station{Pool: "aws", Labels: []string{"y"}}, "aws", []string{"y"}},
		"the file's labels, no pool":   {&Station{Labels: []string{"x"}}, nil, "", []string{"x"}},
		"the step's pool, file labels": {&Station{Labels: []string{"x"}}, &Station{Pool: "aws"}, "aws", nil},
	} {
		d := &Definition{Station: c.file}
		pool, labels := d.StationOf(Step{Station: c.step})
		if pool != c.pool || !slices.Equal(labels, c.labels) {
			t.Errorf("%s: pool %q labels %v, want %q %v", name, pool, labels, c.pool, c.labels)
		}
	}
}

// A pool name and a label are what the server takes for them: a file cannot name a pool that could not be made, and can ask for every
// label a Station can be given.
func TestThePoolNamesAndLabelsOfAFileAreTheServers(t *testing.T) {
	ok := Parse([]byte(withTop("station: { pool: linux-x64, labels: [a_b, zone=eu, v1.2] }\n", "")), Options{File: DefaultPath})
	if ok.Err() != nil {
		t.Fatalf("got %v", ok.Problems)
	}
	for _, src := range []string{"station: { pool: linux_x64 }\n", "station: { pool: 1builders }\n", "station: { labels: ['=a'] }\n"} {
		if r := Parse([]byte(withTop(src, "")), Options{File: DefaultPath}); r.Err() == nil {
			t.Errorf("%q was read", src)
		}
	}
}

// Every pool a file names is listed with its place, so a caller that knows the Organization's pools can point at the one that is wrong.
func TestThePoolsAFileNamesAreListedWithTheirPlace(t *testing.T) {
	r := Parse([]byte(withTop("station: { pool: office }\n", "    station: { pool: aws }\n")), Options{File: DefaultPath})
	if len(r.Pools) != 2 || r.Pools[0].Path != "station.pool" || r.Pools[0].Pool != "office" || r.Pools[0].Line == 0 ||
		r.Pools[1].Path != "steps.s.station.pool" || r.Pools[1].Pool != "aws" || r.Pools[1].Column == 0 {
		t.Errorf("listed %+v", r.Pools)
	}
}
