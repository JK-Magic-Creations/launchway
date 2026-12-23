package definition

import (
	"slices"
	"strings"
	"testing"
)

const base = "pipeline: a\n"

func withTop(top, body string) string {
	return base + top + "steps:\n  s:\n    image: " + okImage + "\n    run: x\n" + body
}

func TestOperationalKeysAreChecked(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []want
	}{
		{"supersede as text", withTop("supersede: ‹yes\n", ""), []want{{code: CodeType, path: "supersede", msg: "must be true or false"}}},
		{"supersede with an unknown key", withTop("supersede: { ‹tags: true }\n", ""), []want{{code: CodeUnknownKey, path: "supersede.tags", msg: "not a key of supersede"}}},
		{"supersede of the default branch as text", withTop("supersede: { default_branch: ‹always }\n", ""), []want{{code: CodeType, path: "supersede.default_branch", msg: "must be true or false"}}},
		{"workspace excludes everything", withTop("workspace:\n  exclude: ‹[\"**\"]\n", ""), []want{{code: CodeValue, path: "workspace.exclude", msg: "leaves out the whole workspace"}}},
		{"workspace path leaves the workspace", withTop("workspace:\n  exclude: [‹../x]\n", ""), []want{{code: CodeValue, path: "workspace.exclude[0]", msg: "leaves the workspace"}}},
		{"workspace unknown key", withTop("workspace:\n  ‹include: [a]\n", ""), []want{{code: CodeUnknownKey, path: "workspace.include", msg: "not a key of workspace"}}},
		{"station with nothing", withTop("station: ‹{}\n", ""), []want{{code: CodeRequired, path: "station", msg: "neither a pool nor labels"}}},
		{"station pool not a name", withTop("station:\n  pool: ‹Build Pool\n", ""), []want{{code: CodeValue, path: "station.pool", msg: "not a pool name"}}},
		{"station label twice", withTop("station:\n  labels: [a, ‹a]\n", ""), []want{{code: CodeValue, path: "station.labels[1]", msg: "listed twice"}}},
		{"too many labels", withTop("station:\n  labels: ‹[a1, a2, a3, a4, a5, a6, a7, a8, a9, b1, b2, b3, b4, b5, b6, b7, b8]\n", ""),
			[]want{{code: CodeLimitExceeded, path: "station.labels", msg: "most allowed is 16"}}},
		{"step station empty", withTop("", "    ‹station:\n"), []want{{code: CodeRequired, path: "steps.s.station", msg: "station is empty"}}},
		{"cpu not a quantity", withTop("", "    resources:\n      cpu: ‹two\n"), []want{{code: CodeValue, path: "steps.s.resources.cpu", msg: "not a CPU quantity"}}},
		{"cpu below a millicore", withTop("", "    resources:\n      cpu: ‹0.0001\n"), []want{{code: CodeValue, path: "steps.s.resources.cpu", msg: "from 1m"}}},
		{"memory without a unit sense", withTop("", "    resources:\n      memory: ‹12Xi\n"), []want{{code: CodeValue, path: "steps.s.resources.memory", msg: "not a memory quantity"}}},
		{"memory too small", withTop("", "    resources:\n      memory: ‹1k\n"), []want{{code: CodeValue, path: "steps.s.resources.memory", msg: "from 1Mi to 16Ti"}}},
		{"cpu limit below cpu", withTop("", "    resources:\n      cpu: 2\n      cpu_limit: ‹1\n"), []want{{code: CodeValue, path: "steps.s.resources.cpu_limit", msg: "below cpu"}}},
		{"memory limit below memory", withTop("", "    resources:\n      memory: 2Gi\n      memory_limit: ‹1Gi\n"), []want{{code: CodeValue, path: "steps.s.resources.memory_limit", msg: "below memory"}}},
		{"resources empty", withTop("", "    ‹resources:\n"), []want{{code: CodeRequired, path: "steps.s.resources", msg: "resources is empty"}}},
		{"retry too many", withTop("", "    retry: ‹11\n"), []want{{code: CodeValue, path: "steps.s.retry", msg: "between 0 and 10"}}},
		{"retry without times", withTop("", "    retry:\n      ‹wait: 5s\n"), []want{{code: CodeRequired, path: "steps.s.retry.times", msg: "needs times"}}},
		{"backoff without wait", withTop("", "    retry:\n      times: 2\n      backoff: ‹2\n"), []want{{code: CodeValue, path: "steps.s.retry.backoff", msg: "goes with wait"}}},
		{"wait too long", withTop("", "    retry:\n      times: 2\n      wait: ‹2h\n"), []want{{code: CodeValue, path: "steps.s.retry.wait", msg: "from 1s to 1h"}}},
		{"retry cause unknown", withTop("", "    retry:\n      times: 2\n      on: [‹crash]\n"), []want{{code: CodeValue, path: "steps.s.retry.on[0]", msg: "not a cause"}}},
		{"retry cause twice", withTop("", "    retry:\n      times: 2\n      on: [exit, ‹exit]\n"), []want{{code: CodeValue, path: "steps.s.retry.on[1]", msg: "listed twice"}}},
		{"defaults retry too many", withTop("defaults:\n  retry: ‹40\n", ""), []want{{code: CodeValue, path: "defaults.retry", msg: "between 0 and 10"}}},
		{"on_failure other word", withTop("", "    on_failure: ‹ignore\n"), []want{{code: CodeValue, path: "steps.s.on_failure", msg: "not stop or continue"}}},
		{"service without an image", withTop("containers:\n  ‹db: { env: { A: b } }\n", ""), []want{{code: CodeRequired, path: "containers.db.image", msg: "no image"}}},
		{"service name invalid", withTop("containers:\n  ‹DB: { service: true, image: "+okImage+" }\n", ""), []want{{code: CodeValue, path: "containers.DB", msg: "not a valid container name"}}},
		{"service name reserved", withTop("containers:\n  ‹workspace: { service: true, image: "+okImage+" }\n", ""), []want{{code: CodeReserved, path: "containers.workspace", msg: "reserved"}}},
		{"service name reserved prefix", withTop("containers:\n  ‹image-x: { service: true, image: "+okImage+" }\n", ""), []want{{code: CodeReserved, path: "containers.image-x", msg: "reserved"}}},
		{"service ready needs one check", withTop("containers:\n  db:\n    service: true\n    image: "+okImage+"\n    ready: ‹{ tcp: 5432, run: x }\n", ""), []want{{code: CodeValue, path: "containers.db.ready", msg: "exactly one of"}}},
		{"service ready none", withTop("containers:\n  db:\n    service: true\n    image: "+okImage+"\n    ready: ‹{ every: 2s }\n", ""), []want{{code: CodeValue, path: "containers.db.ready", msg: "exactly one of"}}},
		{"service ready port out of range", withTop("containers:\n  db:\n    service: true\n    image: "+okImage+"\n    ready: { tcp: ‹70000 }\n", ""), []want{{code: CodeValue, path: "containers.db.ready.tcp", msg: "between 1 and 65535"}}},
		{"service ready http path", withTop("containers:\n  db:\n    service: true\n    image: "+okImage+"\n    ready: { http: { path: ‹\"/a b\", port: 80 } }\n", ""), []want{{code: CodeValue, path: "containers.db.ready.http.path", msg: "not a path to check"}}},
		{"service ready http port", withTop("containers:\n  db:\n    service: true\n    image: "+okImage+"\n    ready: { http: ‹{ path: /x } }\n", ""), []want{{code: CodeRequired, path: "containers.db.ready.http.port", msg: "needs a port"}}},
		{"service ready every too short", withTop("containers:\n  db:\n    service: true\n    image: "+okImage+"\n    ready: { tcp: 1, every: ‹0s }\n", ""), []want{{code: CodeValue, path: "containers.db.ready.every", msg: "from 1s"}}},
		{"service ready within too long", withTop("containers:\n  db:\n    service: true\n    image: "+okImage+"\n    ready: { tcp: 1, within: ‹11m }\n", ""), []want{{code: CodeValue, path: "containers.db.ready.within", msg: "to 600s"}}},
		{"service ready every after within", withTop("containers:\n  db:\n    service: true\n    image: "+okImage+"\n    ready: ‹{ tcp: 1, every: 30s, within: 10s }\n", ""), []want{{code: CodeValue, path: "containers.db.ready.every", msg: "longer than within"}}},
		{"service command empty", withTop("containers:\n  db:\n    service: true\n    image: "+okImage+"\n    command: ‹[]\n", ""), []want{{code: CodeRequired, path: "containers.db.command", msg: "command is empty"}}},
		{"step names an unknown service", withTop("containers:\n  db: { service: true, image: "+okImage+" }\n", "    services: [‹cache]\n"), []want{{code: CodeValue, path: "steps.s.services[0]", msg: "the services are db"}}},
		{"step names a service of a file with none", withTop("", "    services: [‹db]\n"), []want{{code: CodeValue, path: "steps.s.services[0]", msg: "names no services"}}},
		{"step names a service twice", withTop("containers:\n  db: { service: true, image: "+okImage+" }\n", "    services: [db, ‹db]\n"), []want{{code: CodeValue, path: "steps.s.services[1]", msg: "listed twice"}}},
		{"step services as text", withTop("containers:\n  db: { service: true, image: "+okImage+" }\n", "    services: ‹db\n"), []want{{code: CodeType, path: "steps.s.services", msg: "list of service names"}}},
		{"the services key of another form", withTop("‹services:\n  db: { image: "+okImage+" }\n", ""), []want{{code: CodeUnknownKey, path: "services", msg: "with service: true"}}},
		{"service that is not true or false", withTop("containers:\n  db: { image: "+okImage+", service: ‹maybe }\n", ""), []want{{code: CodeType, path: "containers.db.service", msg: "true or false"}}},
		{"command of a container steps run in", withTop("containers:\n  go: { image: "+okImage+", ‹command: [x] }\n", ""), []want{{code: CodeValue, path: "containers.go.command", msg: "is for a service"}}},
		{"ready of a container steps run in", withTop("containers:\n  go: { image: "+okImage+", ‹ready: { tcp: 1 } }\n", ""), []want{{code: CodeValue, path: "containers.go.ready", msg: "is for a service"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { expectOpen(t, c.src, c.want...) })
	}
}

func TestTooManyServicesAreRefused(t *testing.T) {
	top := "containers:\n"
	for _, n := range []string{"a", "b", "c"} {
		top += "  " + n + ": { image: " + okImage + ", service: true }\n"
	}
	r := openParse([]byte(withTop(top, "")), Options{File: DefaultPath, Limits: Limits{Services: 2}})
	if !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Code == CodeLimitExceeded && p.Limit == "services" }) {
		t.Fatalf("got %v", r.Problems)
	}
	r = openParse([]byte(withTop(strings.ReplaceAll(top, ", service: true", ""), "")), Options{File: DefaultPath, Limits: Limits{Containers: 2}})
	if !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Code == CodeLimitExceeded && p.Limit == "containers" }) {
		t.Fatalf("got %v", r.Problems)
	}
}

func TestOperationalKeysAreNormalized(t *testing.T) {
	src := withTop(`supersede: true
workspace: { exclude: [web/node_modules, backend/dist] }
station: { pool: build, labels: [b, a] }
defaults: { retry: 2 }
containers:
  db:
    service: true
    image: `+okImage+`
    env: { POSTGRES_PASSWORD: test }
    command: serve
    ready: { http: { port: 8080 }, within: 30s }
    cpu: 500m
    memory: 1Gi
  cache: { image: `+okImage+`, service: true }
`, `    resources: { cpu: 2, memory: 1Gi, memory_limit: 2Gi }
    on_failure: continue
    station: { labels: [arm64] }
  t:
    image: `+okImage+`
    run: y
    services: []
    retry: { times: 3, wait: 10s, on: [timeout, exit] }
    on_failure: stop
`)
	r := openText(src)
	if r.Definition == nil || len(r.Problems) != 0 {
		t.Fatalf("got %v", r.Problems)
	}
	d := r.Definition
	if d.Schema != heldSchema || d.Supersede == nil || !*d.Supersede || d.SupersedeDefaultBranch || !slices.Equal(d.Workspace.Exclude, []string{"backend/dist", "web/node_modules"}) ||
		d.Station.Pool != "build" || !slices.Equal(d.Station.Labels, []string{"a", "b"}) {
		t.Errorf("top level: %+v", d)
	}
	serviceIsNormalized(t, d.Services["db"])
	stepOperationsAreNormalized(t, d.Steps[0], d.Steps[1])
}

// supersede is accepted in a file that runs, by any server that reads version 1: true, false, or true for the default branch too.
func TestSupersedeIsReadInItsThreeForms(t *testing.T) {
	for text, want := range map[string][2]bool{"true": {true, false}, "false": {false, false}, "{ default_branch: true }": {true, true}, "{ default_branch: false }": {true, false}} {
		r := Parse([]byte(withTop("supersede: "+text+"\n", "")), Options{File: DefaultPath})
		if r.Err() != nil || r.Definition == nil || r.Definition.Schema != 1 || r.Definition.Supersede == nil {
			t.Fatalf("supersede: %s: %+v, %v", text, r.Definition, r.Problems)
		}
		if got := [2]bool{*r.Definition.Supersede, r.Definition.SupersedeDefaultBranch}; got != want {
			t.Errorf("supersede: %s: %v, want %v", text, got, want)
		}
	}
}

func serviceIsNormalized(t *testing.T, db Service) {
	t.Helper()
	if db.Ready == nil || db.Ready.Kind != ReadyHTTP || db.Ready.Path != "/" || db.Ready.Port != 8080 || db.Ready.EverySeconds != 2 || db.Ready.WithinSeconds != 30 ||
		!slices.Equal(db.Command, []string{"serve"}) || db.CPUMillis != 500 || db.MemoryBytes != 1<<30 {
		t.Errorf("service: %+v", db)
	}
}

func stepOperationsAreNormalized(t *testing.T, s, u Step) {
	t.Helper()
	if !slices.Equal(s.Services, []string{"cache", "db"}) || len(u.Services) != 0 {
		t.Errorf("services of steps: %v and %v", s.Services, u.Services)
	}
	if *s.Resources != (Resources{CPUMillis: 2000, CPULimitMillis: 2000, MemoryBytes: 1 << 30, MemoryLimitBytes: 2 << 30}) {
		t.Errorf("resources: %+v", s.Resources)
	}
	if s.Retry == nil || s.Retry.Times != 2 || u.Retry.Times != 3 || u.Retry.WaitSeconds != 10 || u.Retry.Backoff != 1 || !slices.Equal(u.Retry.On, []string{"exit", "timeout"}) {
		t.Errorf("retry: %+v and %+v", s.Retry, u.Retry)
	}
	if s.OnFailure != "continue" || u.OnFailure != "" || s.Station == nil || s.Station.Labels[0] != "arm64" {
		t.Errorf("failure and station: %q %q %+v", s.OnFailure, u.OnFailure, s.Station)
	}
}

func TestRetryZeroOverridesTheDefault(t *testing.T) {
	r := openText(withTop("defaults: { retry: 3 }\n", "    retry: 0\n"))
	if r.Definition == nil || r.Definition.Steps[0].Retry == nil || r.Definition.Steps[0].Retry.Times != 0 {
		t.Fatalf("got %+v %v", r.Definition, r.Problems)
	}
}

func TestADefinitionWithoutTheNewKeysStaysSchemaOne(t *testing.T) {
	r := openText(withTop("", ""))
	if r.Definition == nil || r.Definition.Schema != 1 {
		t.Fatalf("got %+v %v", r.Definition, r.Problems)
	}
}

// A file needs a later version of the format when it uses any one of the keys that version added, and only then: version 2 for what runs
// since, and one that no reader knows for what does not run yet.
func TestEachNewKeyAloneRaisesTheSchema(t *testing.T) {
	for name, c := range map[string]struct {
		src  string
		want int
	}{
		"workspace":      {withTop("workspace: { exclude: [a] }\n", ""), heldSchema},
		"services":       {withTop("containers: { db: { image: "+okImage+", service: true } }\n", ""), 3},
		"a container":    {withTop("containers: { go: { image: "+okImage+" } }\n", ""), 1},
		"station":        {withTop("station: { pool: p }\n", ""), 3},
		"resources":      {withTop("", "    resources: { cpu: 1 }\n"), 3},
		"step station":   {withTop("", "    station: { pool: p }\n"), 3},
		"sandbox":        {withTop("sandbox: strict\n", ""), SchemaVersion},
		"step sandbox":   {withTop("", "    sandbox: strict\n"), SchemaVersion},
		"retry":          {withTop("", "    retry: 1\n"), 2},
		"on_failure":     {withTop("", "    on_failure: continue\n"), 2},
		"when failed":    {withTop("", "  after:\n    image: "+okImage+"\n    run: x\n    when: failed\n"), 3},
		"defaults retry": {withTop("defaults: { retry: 1 }\n", ""), 2},
		"both kinds":     {withTop("", "    resources: { cpu: 1 }\n    station: { pool: p }\n"), 3},
		"test results":   {withTop("", "    reports: { tests: a.xml }\n"), 3},
		"split":          {withTop("", "    split: 2\n    list: ls\n"), SchemaVersion},
		"attachments":    {withTop("", "    reports: { tests: { paths: a.xml, attachments: m } }\n"), heldSchema},
		"coverage":       {withTop("", "    reports: { coverage: c.out }\n"), heldSchema},
	} {
		t.Run(name, func(t *testing.T) {
			r := openText(c.src)
			if r.Definition == nil || r.Definition.Schema != c.want {
				t.Fatalf("got %+v %v, want version %d", r.Definition, r.Problems, c.want)
			}
		})
	}
}

// sandbox takes root from a step and can give nothing: strict is its one value, and a step's reason comes before the file's.
func TestSandboxOnlyTightens(t *testing.T) {
	if r := openText(withTop("sandbox: open\n", "")); r.Err() == nil {
		t.Error("a value other than strict was read")
	}
	for src, want := range map[string]string{
		withTop("", ""):                                       "",
		withTop("sandbox: strict\n", ""):                      "the pipeline file says",
		withTop("sandbox: strict\n", "    sandbox: strict\n"): "the step says",
	} {
		r := openText(src)
		if r.Definition == nil {
			t.Fatal(r.Problems)
		}
		if got := r.Definition.StrictOf(r.Definition.Steps[0]); (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%q: strict is %q, want %q", src, got, want)
		}
	}
}
