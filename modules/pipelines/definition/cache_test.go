package definition

import (
	"slices"
	"testing"
)

func TestCachesAndReportsAreChecked(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []want
	}{
		{"cache as a mapping", withTop("", "    cache: ‹{ name: go }\n"), []want{{code: CodeType, path: "steps.s.cache", msg: "must be a list of caches"}}},
		{"cache without a name", withTop("", "    cache:\n      - ‹{ paths: [a], key: { text: x } }\n"), []want{{code: CodeRequired, path: "steps.s.cache[0].name", msg: "needs name"}}},
		{"cache without paths", withTop("", "    cache:\n      - ‹{ name: a, key: { text: x } }\n"), []want{{code: CodeRequired, path: "steps.s.cache[0].paths", msg: "needs paths"}}},
		{"cache without a key", withTop("", "    cache:\n      - ‹{ name: a, paths: [x] }\n"), []want{{code: CodeRequired, path: "steps.s.cache[0].key", msg: "needs key"}}},
		{"cache key with nothing", withTop("", "    cache:\n      - { name: a, paths: [x], key: ‹{ files: [] } }\n"), []want{{code: CodeRequired, path: "steps.s.cache[0].key", msg: "needs files, text or both"}}},
		{"cache name invalid", withTop("", "    cache:\n      - { name: ‹Go, paths: [x], key: { text: x } }\n"), []want{{code: CodeValue, path: "steps.s.cache[0].name", msg: "not a valid cache name"}}},
		{"cache name twice", withTop("", "    cache:\n      - { name: a, paths: [x], key: { text: x } }\n      - { name: ‹a, paths: [y], key: { text: x } }\n"),
			[]want{{code: CodeDuplicateKey, path: "steps.s.cache[1].name", msg: "written twice"}}},
		{"cache path leaves the workspace", withTop("", "    cache:\n      - { name: a, paths: [‹../x], key: { text: x } }\n"), []want{{code: CodeValue, path: "steps.s.cache[0].paths[0]", msg: "leaves the workspace"}}},
		{"cache fallback unknown", withTop("", "    cache:\n      - { name: a, paths: [x], key: { text: x }, fallback: ‹newest }\n"), []want{{code: CodeValue, path: "steps.s.cache[0].fallback", msg: "not one of none, latest"}}},
		{"cache save unknown", withTop("", "    cache:\n      - { name: a, paths: [x], key: { text: x }, save: ‹sometimes }\n"), []want{{code: CodeValue, path: "steps.s.cache[0].save", msg: "not one of success, always, never"}}},
		{"cache max_age too short", withTop("", "    cache:\n      - { name: a, paths: [x], key: { text: x }, max_age: ‹30m }\n"), []want{{code: CodeValue, path: "steps.s.cache[0].max_age", msg: "from 1 hour to 365 days"}}},
		{"cache max_age not an age", withTop("", "    cache:\n      - { name: a, paths: [x], key: { text: x }, max_age: ‹week }\n"), []want{{code: CodeValue, path: "steps.s.cache[0].max_age", msg: "not an age"}}},
		{"cache version with both", withTop("", "    cache:\n      - { name: a, paths: [x], key: { versions: [‹{ run: x, file: y }] } }\n"), []want{{code: CodeValue, path: "steps.s.cache[0].key.versions[0]", msg: "exactly one of run and file"}}},
		{"cache version command empty", withTop("", "    cache:\n      - { name: a, paths: [x], key: { versions: [‹\"\"] } }\n"), []want{{code: CodeRequired, path: "steps.s.cache[0].key.versions[0]", msg: "command is empty"}}},
		{"cache share invalid", withTop("", "    cache:\n      - { name: a, paths: [x], key: { text: x }, share: ‹Group }\n"), []want{{code: CodeValue, path: "steps.s.cache[0].share", msg: "not a valid group name"}}},
		{"reports tests empty", withTop("", "    reports:\n      tests: ‹[]\n"), []want{{code: CodeRequired, path: "steps.s.reports.tests", msg: "at least one path"}}},
		{"reports tests mapping without paths", withTop("", "    reports:\n      tests: ‹{ attachments: media }\n"), []want{{code: CodeRequired, path: "steps.s.reports.tests.paths", msg: "needs paths"}}},
		{"reports attachments is the workspace", withTop("", "    reports:\n      tests: { paths: [a], attachments: ‹. }\n"), []want{{code: CodeValue, path: "steps.s.reports.tests.attachments", msg: "not the workspace itself"}}},
		{"reports unknown kind", withTop("", "    reports:\n      ‹lint: x\n"), []want{{code: CodeUnknownKey, path: "steps.s.reports.lint", msg: "not a key of reports"}}},
		{"coverage percent over 100", withTop("", "    reports:\n      coverage: { paths: [c], fail_under: ‹101 }\n"), []want{{code: CodeValue, path: "steps.s.reports.coverage.fail_under", msg: "above 0 and at most 100"}}},
		{"coverage percent text", withTop("", "    reports:\n      coverage: { paths: [c], fail_under: ‹high }\n"), []want{{code: CodeValue, path: "steps.s.reports.coverage.fail_under", msg: "not a percentage"}}},
		{"coverage fail_under empty mapping", withTop("", "    reports:\n      coverage: { paths: [c], fail_under: ‹{} }\n"), []want{{code: CodeRequired, path: "steps.s.reports.coverage.fail_under", msg: "names no percentage"}}},
		{"html without a path", withTop("", "    reports:\n      html: ‹{ name: x }\n"), []want{{code: CodeRequired, path: "steps.s.reports.html.path", msg: "needs a path"}}},
		{"html name twice", withTop("", "    reports:\n      html:\n        - { path: a/report }\n        - ‹{ path: b/report }\n"), []want{{code: CodeDuplicateKey, path: "steps.s.reports.html[1]", msg: "used twice"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { expectOpen(t, c.src, c.want...) })
	}
}

func TestCachesAndReportsAreNormalized(t *testing.T) {
	src := withTop("defaults:\n  cache: [{ name: d, paths: [.d], key: { text: v1 } }]\n", `    cache:
      - name: tools
        paths: bin/tools
        key: { files: [Makefile, go.mod], text: tools, versions: ["go version", { file: .nvmrc }] }
        fallback: latest
        save: always
        sensitive: true
        share: toolchain
        max_age: 7d
      - { name: go, paths: [.cache/go-mod, .cache/go-build], key: { files: [go.sum] } }
    reports:
      tests: { paths: [reports/go-test.json], attachments: reports/media }
      coverage: { paths: [coverage.out], fail_under: "80%" }
      findings: out.sarif
      sbom: [sbom.json]
      html: { path: playwright-report/ }
  t:
    image: `+okImage+`
    run: y
    cache: []
  u:
    image: `+okImage+`
    run: y
    reports: { tests: a.xml, coverage: { paths: [c], fail_under: { lines: 70, branches: 50.5 } } }
`)
	r := openText(src)
	if r.Definition == nil || len(r.Problems) != 0 {
		t.Fatalf("got %v", r.Problems)
	}
	s, tt, u := r.Definition.Steps[0], r.Definition.Steps[1], r.Definition.Steps[2]
	cachesAreNormalized(t, s, tt, u)
	reportsAreNormalized(t, s, u)
}

func cachesAreNormalized(t *testing.T, s, tt, u Step) {
	t.Helper()
	if len(s.Cache) != 2 || s.Cache[0].Name != "go" || s.Cache[1].Name != "tools" {
		t.Fatalf("caches sorted by name: %+v", s.Cache)
	}
	toolsCacheIsNormalized(t, s.Cache[1])
	if g := s.Cache[0]; g.Fallback != FallbackNone || g.Save != SaveSuccess || g.MaxAgeSeconds != 0 {
		t.Errorf("the defaults of a cache: %+v", g)
	}
	if len(tt.Cache) != 0 || len(u.Cache) != 1 || u.Cache[0].Name != "d" {
		t.Errorf("the defaults' cache: %v and %v", tt.Cache, u.Cache)
	}
}

func toolsCacheIsNormalized(t *testing.T, tools Cache) {
	t.Helper()
	if tools.Fallback != FallbackLatest || tools.Save != SaveAlways || !tools.Sensitive || tools.Share != "toolchain" || tools.MaxAgeSeconds != 7*86400 ||
		!slices.Equal(tools.Key.Files, []string{"Makefile", "go.mod"}) || tools.Key.Text != "tools" ||
		len(tools.Key.Versions) != 2 || tools.Key.Versions[0].Run != "go version" || tools.Key.Versions[1].File != ".nvmrc" {
		t.Errorf("the tools cache: %+v", tools)
	}
}

func reportsAreNormalized(t *testing.T, s, u Step) {
	t.Helper()
	rp := s.Reports
	if rp == nil || rp.Tests.Attachments != "reports/media" || rp.Coverage.FailUnder.Lines != 80 || rp.Findings[0] != "out.sarif" ||
		rp.HTML[0].Name != "playwright-report" || rp.HTML[0].Path != "playwright-report" || rp.HTML[0].Index != "index.html" {
		t.Errorf("reports: %+v", rp)
	}
	if f := u.Reports.Coverage.FailUnder; f.Lines != 70 || f.Branches != 50.5 || u.Reports.Tests.Paths[0] != "a.xml" {
		t.Errorf("reports of u: %+v", u.Reports)
	}
}
