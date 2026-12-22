package definition

import (
	"slices"
	"strings"
	"testing"
)

// openGrammar is the grammar with no refusal of what is written ahead of what runs it: the checks and the normalized form
// of those settings are tested through it, so that the slice that runs one finds it working. Parse never reads with it.
func openGrammar() grammar {
	g := buildGrammar()
	for _, list := range []*[]keySpec{&g.top.keys, &g.defaults.keys, &g.step.keys} {
		for i, k := range *list {
			if k.checked {
				(*list)[i].later = ""
			}
		}
	}
	for i := range g.kinds {
		g.kinds[i].later = ""
		g.kinds[i].ahead = false
	}
	for _, o := range []*object{&g.service, &g.ready, &g.readyHTTP, &g.workspace, &g.retry, &g.resources, &g.station,
		&g.cache, &g.cacheKey, &g.cacheVersion, &g.reports, &g.reportsTests, &g.reportsCoverage, &g.reportsFailUnder, &g.reportsHTML} {
		o.ahead = false
	}
	return g
}

func openParse(data []byte, opt Options) Result {
	p := newParser(opt)
	p.g = openGrammar()
	def := p.run(data)
	return p.result(def)
}

func openText(src string) Result { return openParse([]byte(src), Options{File: DefaultPath}) }

// openValid is valid for a file that uses settings written ahead of what runs them.
func openValid(t *testing.T, src string) *Definition {
	t.Helper()
	r := openText(src)
	if len(r.Problems) != 0 || r.Definition == nil {
		t.Fatalf("expected a valid definition, got:\n%s", r.Problems.Format([]byte(src)))
	}
	return r.Definition
}

// refusedAsNotYet holds that the platform refuses src, with nothing wrong in it but settings it does not run yet.
func refusedAsNotYet(t *testing.T, src string) {
	t.Helper()
	r := parseText(src)
	errs := r.Problems.Errors()
	if r.Definition != nil || len(errs) == 0 || slices.ContainsFunc(errs, func(p Problem) bool { return p.Code != CodeNotYet }) {
		t.Fatalf("want a refusal of what is not run yet and nothing else:\n%s", r.Problems.Format([]byte(src)))
	}
}

// expectOpen is expect for a file that uses settings written ahead of what runs them.
func expectOpen(t *testing.T, src string, wants ...want) Result {
	t.Helper()
	r, wrong := compare(openText, src, wants)
	if len(wrong) != 0 {
		t.Fatal(strings.Join(wrong, "\n"))
	}
	return r
}
