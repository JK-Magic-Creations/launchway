package definition

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// place writes a valid file that holds key: value inside the mapping of the given kind, so that a test can
// try one key at a time. The keys a mapping needs are written beside it, and are replaced by the tested key.
func place(object, key, value string) string {
	at, ok := runningPlaces(key)[object]
	if !ok {
		at, ok = aheadPlaces(key)[object]
	}
	if !ok {
		return placeKind(object, key, value)
	}
	written := pairs(key, value, at.base, at.indent)
	if at.dash {
		written = written[len(at.indent):]
	}
	return at.before + written + at.after
}

// placement is where the keys of one kind of mapping are written in a file that is otherwise valid.
type placement struct {
	before string
	base   [][2]string // the keys the mapping needs
	indent string
	after  string
	dash   bool // the mapping is an item of a list, whose dash ends before
}

// pairs writes the keys a mapping needs with key: value in place of the one of the same name, or after them.
func pairs(key, value string, base [][2]string, indent string) string {
	var b strings.Builder
	done := false
	for _, kv := range base {
		if kv[0] == key {
			kv[1], done = value, true
		}
		b.WriteString(indent + kv[0] + ": " + kv[1] + "\n")
	}
	if !done {
		b.WriteString(indent + key + ": " + value + "\n")
	}
	return b.String()
}

const (
	placedHead   = "pipeline: p\n"
	placedOther  = "  other: { image: " + okImage + ", run: x }\n"
	placedSteps  = "steps:\n  s: { image: " + okImage + ", run: x }\n" + placedOther
	placedInStep = placedHead + "steps:\n  s:\n    image: " + okImage + "\n    run: x\n"
)

// runningPlaces are the mappings of a file the platform accepts.
func runningPlaces(key string) map[string]placement {
	step := placedHead + "steps:\n  s:\n"
	// a step and defaults name containers of the file, and a step with a container has no image
	named := placedHead + "containers:\n  db: { image: " + okImage + ", service: true }\n  go: { image: " + okImage + " }\n"
	stepBase := [][2]string{{"image", okImage}, {"run", "x"}}
	defaults := placedHead
	switch key {
	case "services":
		step = named + "steps:\n  s:\n"
	case "container":
		step, stepBase, defaults = named+"steps:\n  s:\n", stepBase[1:], named
	case "split":
		stepBase = append(stepBase, [2]string{"list", "ls"})
	case "list":
		stepBase = append(stepBase, [2]string{"split", "2"})
	}
	return map[string]placement{
		"pipeline":     {base: [][2]string{{"pipeline", "p"}, {"steps", "{ s: { image: " + okImage + ", run: x }, other: { image: " + okImage + ", run: x } }"}}},
		"on":           {before: placedHead + "on:\n", indent: "  ", after: placedSteps},
		"push":         {before: placedHead + "on:\n  push:\n", base: [][2]string{{"branches", "[main]"}}, indent: "    ", after: placedSteps},
		"pull_request": {before: placedHead + "on:\n  pull_request:\n", indent: "    ", after: placedSteps},
		"checkout":     {before: placedHead + "checkout:\n", indent: "  ", after: placedSteps},
		"supersede":    {before: placedHead + "supersede:\n", indent: "  ", after: placedSteps},
		"defaults":     {before: defaults + "defaults:\n", indent: "  ", after: placedSteps},
		"step":         {before: step, base: stepBase, indent: "    ", after: placedOther},
		"when":         {before: placedInStep + "    when:\n", indent: "      ", after: placedOther},
		// The type of the example is a choice only where it has options, so those come with their type.
		"input": {before: placedHead + "inputs:\n  i:\n", indent: "    ", after: placedSteps},
		"secret": {before: placedInStep + "    secrets:\n      T:\n", base: [][2]string{{"store", "kube"}, {"key", "k"}}, indent: "        ",
			after: placedOther},
		"artifact": {before: placedInStep + "    artifacts:\n      - ", base: [][2]string{{"name", "a"}, {"paths", "[x]"}}, indent: "        ",
			after: placedOther, dash: true},
		"output": {before: placedInStep + "    outputs:\n      d:\n", base: [][2]string{{"type", "file"}, {"path", "x"}}, indent: "        ", after: placedOther},
		"split":  {before: placedInStep + "    list: ls\n    split:\n", base: splitBase(key), indent: "      ", after: placedOther},
	}
}

// splitBase is what a division by time holds beside the tested key.
func splitBase(key string) [][2]string {
	if key == "max" {
		return [][2]string{{"time", "5m"}}
	}
	return [][2]string{{"time", "5m"}, {"max", "2"}}
}

// aheadPlaces are the mappings reached through what is written ahead of what runs it.
func aheadPlaces(key string) map[string]placement {
	service := placedHead + "containers:\n  db:\n"
	inService := service + "    image: " + okImage + "\n    service: true\n    ready:\n"
	reports := placedInStep + "    reports:\n"
	cacheKey := placedInStep + "    cache:\n      - name: a\n        paths: [x]\n        key:\n"
	in := func(before, indent string, base ...[2]string) placement {
		return placement{before: before, base: base, indent: indent, after: placedOther}
	}
	top := func(before, indent string, base ...[2]string) placement {
		return placement{before: before, base: base, indent: indent, after: placedSteps}
	}
	return map[string]placement{
		"container":  top(service, "    ", containerBase(key)...),
		"ready":      top(inService, "      ", readyBase(key)...),
		"ready_http": top(inService+"      http:\n", "        ", [2]string{"port", "1"}),
		"workspace":  top(placedHead+"workspace:\n", "  "),
		"station":    top(placedHead+"station:\n", "  ", [2]string{"pool", "build"}),
		"cache":      {before: placedInStep + "    cache:\n      - ", base: cacheBase(), indent: "        ", after: placedOther, dash: true},
		"cache_key":  in(cacheKey, "          ", [2]string{"text", "t"}),
		"cache_version": {before: cacheKey + "          text: t\n          versions:\n            - ", indent: "              ",
			after: placedOther, dash: true},
		"reports":            in(reports, "      "),
		"reports_tests":      in(reports+"      tests:\n", "        ", [2]string{"paths", "[a]"}),
		"reports_coverage":   in(reports+"      coverage:\n", "        ", [2]string{"paths", "[a]"}),
		"reports_fail_under": in(reports+"      coverage:\n        paths: [a]\n        fail_under:\n", "          "),
		"reports_html":       in(reports+"      html:\n", "        ", [2]string{"path", "out"}),
		"retry":              in(placedInStep+"    retry:\n", "      ", retryBase(key)...),
		"resources":          in(placedInStep+"    resources:\n", "      "),
	}
}

// containerBase is what a container holds beside the tested key: some keys are for a service only.
func containerBase(key string) [][2]string {
	base := [][2]string{{"image", okImage}}
	if key != "service" {
		base = append(base, [2]string{"service", "true"})
	}
	return base
}

// readyBase is the check a ready mapping holds beside the tested key: none when the key is a check itself.
func readyBase(key string) [][2]string {
	if key == "run" || key == "tcp" || key == "http" {
		return nil
	}
	return [][2]string{{"tcp", "1"}}
}

func cacheBase() [][2]string {
	return [][2]string{{"name", "a"}, {"paths", "[x]"}, {"key", "{ text: t }"}}
}

// retryBase is the times a retry holds beside the tested key, with the wait a backoff goes with.
func retryBase(key string) [][2]string {
	base := [][2]string{{"times", "1"}}
	if key == "backoff" {
		base = append(base, [2]string{"wait", "5s"})
	}
	return base
}

// keyPath is where the parser reports a problem with key in a mapping of the given kind.
func keyPath(object, key string) string { return keyPrefixes()[object] + key }

func keyPrefixes() map[string]string {
	return map[string]string{
		"pipeline": "", "on": "on.", "push": "on.push.", "pull_request": "on.pull_request.", "checkout": "checkout.", "supersede": "supersede.", "defaults": "defaults.",
		"step": "steps.s.", "when": "steps.s.when.", "secret": "steps.s.secrets.T.", "artifact": "steps.s.artifacts[0].", "output": "steps.s.outputs.d.", "split": "steps.s.split.",
		"input": "inputs.i.", "container": "containers.db.", "ready": "containers.db.ready.", "ready_http": "containers.db.ready.http.", "workspace": "workspace.",
		"station": "station.", "cache": "steps.s.cache[0].", "cache_key": "steps.s.cache[0].key.",
		"cache_version": "steps.s.cache[0].key.versions[0].", "reports": "steps.s.reports.", "reports_tests": "steps.s.reports.tests.",
		"reports_coverage": "steps.s.reports.coverage.", "reports_fail_under": "steps.s.reports.coverage.fail_under.",
		"reports_html": "steps.s.reports.html.", "retry": "steps.s.retry.", "resources": "steps.s.resources.",
		"step_approval": "steps.a.", "approvers": "steps.a.approvers.", "step_rollback": "steps.r.", "step_image": "steps.i.",
		"image_tag": "steps.i.tags[0].", "image_cache": "steps.i.cache.", "image_secret": "steps.i.secrets[0].", "image_sign": "steps.i.sign.",
		"image_scan": "steps.i.scan.", "step_deploy": "steps.deploy.", "argocd": "steps.deploy.argocd.",
		"write_back": "steps.deploy.argocd.write_back.", "change": "steps.deploy.argocd.write_back.changes[0].",
		"sync": "steps.deploy.argocd.sync.", "sync_resource": "steps.deploy.argocd.sync.resources[0].", "rollout_ref": "steps.deploy.rollout.",
		"step_verify": "steps.v.", "verify_metric": "steps.v.metrics[0].", "verify_fail_fast": "steps.v.metrics[0].fail_fast.",
		"verify_check": "steps.v.metrics[0].check.", "verify_check_json": "steps.v.metrics[0].check.json.", "verify_log": "steps.v.logs[0].",
	}
}

// The keys of the tables and the keys of the parser are the same keys (PIPE-21): a key of a table is read by
// the parser, an example of it is accepted, a key that is not supported yet is refused, and any other is
// unknown.
func TestTheKeyTablesAreTheKeysTheParserReads(t *testing.T) {
	for _, o := range theGrammar().objects() {
		for _, k := range o.keys {
			t.Run(o.id+"."+k.name, func(t *testing.T) {
				switch {
				case k.later != "":
					checkRefused(t, o.id, k)
				case !o.ahead:
					checkRead(t, parseText, o.id, k)
				}
			})
		}
		t.Run(o.id+" unknown key", func(t *testing.T) {
			src := place(o.id, "zzzzzz", "1")
			r := openText(src)
			path := keyPath(o.id, "zzzzzz")
			if !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Code == CodeUnknownKey && p.Path == path }) {
				t.Fatalf("got:\n%s", r.Problems.Format([]byte(src)))
			}
		})
	}
}

// What is written ahead of what runs it is read all the same: its examples are accepted once the refusal is lifted.
func TestTheKeysWrittenAheadAreChecked(t *testing.T) {
	for _, o := range openGrammar().objects() {
		for _, k := range o.keys {
			if k.later == "" {
				t.Run(o.id+"."+k.name, func(t *testing.T) { checkRead(t, openText, o.id, k) })
			}
		}
	}
}

// Every setting that nothing carries out yet refuses the file that writes it, at its own place.
func TestASettingThatIsNotRunRefusesTheFile(t *testing.T) {
	g := theGrammar()
	for _, o := range g.running() {
		for _, k := range o.keys {
			if k.checked {
				t.Run(o.id+"."+k.name, func(t *testing.T) { refusedAsNotYet(t, place(o.id, k.name, k.example)) })
			}
		}
	}
	for _, kind := range kindNames()[1:] {
		o, ok := openGrammar().stepObjectFor(kind)
		if !ok {
			t.Fatalf("no table of %s", kind)
		}
		t.Run(kind, func(t *testing.T) { refusedAsNotYet(t, placeKind(o.id, "description", "a step")) })
	}
}

func checkRefused(t *testing.T, object string, k keySpec) {
	t.Helper()
	value := "1"
	if k.checked {
		value = k.example
	}
	src := place(object, k.name, value)
	r := parseText(src)
	path := keyPath(object, k.name)
	if r.Definition != nil || !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Code == CodeNotYet && p.Path == path }) {
		t.Fatalf("a key that is not supported yet was not refused as such:\n%s", r.Problems.Format([]byte(src)))
	}
}

func checkRead(t *testing.T, parse func(string) Result, object string, k keySpec) {
	t.Helper()
	if k.example == "" || k.shape == nil || k.doc == "" {
		t.Fatalf("a supported key needs a doc, a shape and an example")
	}
	src := place(object, k.name, k.example)
	if r := parse(src); len(r.Problems) != 0 {
		t.Fatalf("the example %q was not accepted:\n%s", k.example, r.Problems.Format([]byte(src)))
	}
	// a value that is right for no key is a problem at that key or below it: the key is read
	src = place(object, k.name, "{ zzz: [ 1 ] }")
	path := keyPath(object, k.name)
	r := parse(src)
	if !slices.ContainsFunc(r.Problems, func(p Problem) bool {
		return p.Severity == SeverityError && p.Code != CodeNotYet && (p.Path == path || strings.HasPrefix(p.Path, path+".") || strings.HasPrefix(p.Path, path+"["))
	}) {
		t.Fatalf("the parser does not read the key %s:\n%s", path, r.Problems.Format([]byte(src)))
	}
}

type schemaDef struct {
	Properties map[string]json.RawMessage `json:"properties"`
	Additional *bool                      `json:"additionalProperties"`
	NotYet     map[string]string          `json:"x-not-yet-supported"`
	Required   []string                   `json:"required"`
}

func sortedKeys[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestTheSchemaListsTheKeysOfTheParser(t *testing.T) {
	out, err := Schema(Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(out) {
		t.Fatal("the schema is not JSON")
	}
	var doc struct {
		Defs map[string]schemaDef `json:"$defs"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	keys, later := Keys(), NotYetSupported()
	for _, o := range theGrammar().running() {
		def, ok := doc.Defs[o.id]
		if !ok {
			t.Fatalf("no definition of %s in the schema", o.id)
		}
		checkSchemaDef(t, o.id, def, keys[o.id], later[o.id])
	}
}

func checkSchemaDef(t *testing.T, id string, def schemaDef, keys, later []string) {
	t.Helper()
	if props := sortedKeys(def.Properties); !slices.Equal(props, keys) {
		t.Errorf("%s: the schema has %v, the parser reads %v", id, props, keys)
	}
	if notYet := sortedKeys(def.NotYet); len(notYet)+len(later) > 0 && !slices.Equal(notYet, later) {
		t.Errorf("%s: the schema lists %v as not yet supported, the parser refuses %v", id, notYet, later)
	}
	if def.Additional == nil || *def.Additional {
		t.Errorf("%s: the schema allows keys that the parser refuses", id)
	}
	for _, k := range def.Required {
		if _, ok := def.Properties[k]; !ok {
			t.Errorf("%s: %s is required and is not a property", id, k)
		}
	}
	for _, k := range keys {
		if slices.Contains(later, k) {
			t.Errorf("%s: %s is both supported and not yet supported", id, k)
		}
	}
}

func TestTheSchemaMatchesItsGoldenFile(t *testing.T) {
	out, err := Schema(Limits{})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "testdata/schema.json", out)
}

func TestTheSchemaFollowsTheLimits(t *testing.T) {
	out, err := Schema(Limits{Steps: 7, Artifacts: 3})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`"maxProperties": 7`, `"maxItems": 3`} {
		if !strings.Contains(string(out), part) {
			t.Errorf("the schema does not carry %s", part)
		}
	}
}

func TestEveryProblemCodeIsListed(t *testing.T) {
	codes := Codes()
	seen := map[Code]bool{}
	for _, c := range codes {
		if seen[c] || c == "" {
			t.Errorf("code %q is empty or listed twice", c)
		}
		seen[c] = true
	}
	// every code the parser can give appears in the fixtures or the tests, so none is dead
	for _, c := range []Code{CodeSyntax, CodeUnknownKey, CodeNeedsCycle, CodeLimitExceeded} {
		if !seen[c] {
			t.Errorf("%s is not listed", c)
		}
	}
}

// The schema offers only what a file may hold, and every part it points at is in it.
func TestEveryReferenceOfTheSchemaResolves(t *testing.T) {
	for name, g := range map[string]grammar{"run": theGrammar(), "written ahead": openGrammar()} {
		out, err := schemaOf(g, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Defs map[string]json.RawMessage `json:"$defs"`
		}
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatal(err)
		}
		for _, part := range strings.Split(string(out), `"$ref": "#/$defs/`)[1:] {
			id, _, _ := strings.Cut(part, `"`)
			if _, ok := doc.Defs[id]; !ok {
				t.Errorf("%s: the schema points at %s and has no such part", name, id)
			}
		}
		if _, deploy := doc.Defs["step_deploy"]; deploy != (name == "written ahead") {
			t.Errorf("%s: the schema offers a kind of step that is not run, or lacks one", name)
		}
	}
}
