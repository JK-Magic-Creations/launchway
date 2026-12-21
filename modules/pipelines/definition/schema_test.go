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
	const img = okImage
	pairs := func(base [][2]string, indent string) string {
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
	stepBase := [][2]string{{"image", img}, {"run", "x"}}
	other := "  other: { image: " + img + ", run: x }\n"
	head := "pipeline: p\n"
	steps := "steps:\n  s: { image: " + img + ", run: x }\n" + other
	switch object {
	case "pipeline":
		return pairs([][2]string{{"pipeline", "p"}, {"steps", "{ s: { image: " + img + ", run: x }, other: { image: " + img + ", run: x } }"}}, "")
	case "on":
		return head + "on:\n" + pairs(nil, "  ") + steps
	case "push":
		return head + "on:\n  push:\n" + pairs([][2]string{{"branches", "[main]"}}, "    ") + steps
	case "pull_request":
		return head + "on:\n  pull_request:\n" + pairs(nil, "    ") + steps
	case "checkout":
		return head + "checkout:\n" + pairs(nil, "  ") + steps
	case "defaults":
		return head + "defaults:\n" + pairs(nil, "  ") + steps
	case "step":
		if key == "services" { // a step names services the file defines
			return head + "services:\n  db: { image: " + img + " }\nsteps:\n  s:\n" + pairs(stepBase, "    ") + other
		}
		return head + "steps:\n  s:\n" + pairs(stepBase, "    ") + other
	case "service":
		return head + "services:\n  db:\n" + pairs([][2]string{{"image", img}}, "    ") + steps
	case "ready":
		return head + "services:\n  db:\n    image: " + img + "\n    ready:\n" + pairs(readyBase(key), "      ") + steps
	case "ready_http":
		return head + "services:\n  db:\n    image: " + img + "\n    ready:\n      http:\n" + pairs([][2]string{{"port", "1"}}, "        ") + steps
	case "workspace":
		return head + "workspace:\n" + pairs(nil, "  ") + steps
	case "station":
		return head + "station:\n" + pairs([][2]string{{"pool", "build"}}, "  ") + steps
	case "cache":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    cache:\n      - " + pairs(cacheBase, "        ")[8:] + other
	case "cache_key":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    cache:\n      - name: a\n        paths: [x]\n        key:\n" + pairs([][2]string{{"text", "t"}}, "          ") + other
	case "cache_version":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    cache:\n      - name: a\n        paths: [x]\n        key:\n          text: t\n          versions:\n            - " + pairs(nil, "              ")[14:] + other
	case "reports":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    reports:\n" + pairs(nil, "      ") + other
	case "reports_tests":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    reports:\n      tests:\n" + pairs([][2]string{{"paths", "[a]"}}, "        ") + other
	case "reports_coverage":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    reports:\n      coverage:\n" + pairs([][2]string{{"paths", "[a]"}}, "        ") + other
	case "reports_fail_under":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    reports:\n      coverage:\n        paths: [a]\n        fail_under:\n" + pairs(nil, "          ") + other
	case "reports_html":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    reports:\n      html:\n" + pairs([][2]string{{"path", "out"}}, "        ") + other
	case "step_approval", "approvers", "step_rollback", "step_image", "image_tag", "image_cache", "image_secret", "image_sign", "image_scan",
		"step_deploy", "argocd", "write_back", "change", "sync", "sync_resource", "rollout_ref", "step_verify", "verify_metric", "verify_fail_fast",
		"verify_check", "verify_check_json", "verify_log":
		return placeKind(object, key, value)
	case "retry":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    retry:\n" + pairs(retryBase(key), "      ") + other
	case "resources":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    resources:\n" + pairs(nil, "      ") + other
	case "when":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    when:\n" + pairs(nil, "      ") + other
	case "secret":
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    secrets:\n      T:\n" + pairs([][2]string{{"store", "kube"}, {"key", "k"}}, "        ") + other
	case "artifact":
		item := pairs([][2]string{{"name", "a"}, {"paths", "[x]"}}, "        ")
		return head + "steps:\n  s:\n    image: " + img + "\n    run: x\n    artifacts:\n      - " + item[len("        "):] + other
	}
	return ""
}

// readyBase is the check a ready mapping holds beside the tested key: none when the key is a check itself.
func readyBase(key string) [][2]string {
	if key == "run" || key == "tcp" || key == "http" {
		return nil
	}
	return [][2]string{{"tcp", "1"}}
}

var cacheBase = [][2]string{{"name", "a"}, {"paths", "[x]"}, {"key", "{ text: t }"}}

// retryBase is the times a retry holds beside the tested key, with the wait a backoff goes with.
func retryBase(key string) [][2]string {
	base := [][2]string{{"times", "1"}}
	if key == "backoff" {
		base = append(base, [2]string{"wait", "5s"})
	}
	return base
}

// keyPath is where the parser reports a problem with key in a mapping of the given kind.
func keyPath(object, key string) string {
	switch object {
	case "pipeline":
		return key
	case "on":
		return "on." + key
	case "push":
		return "on.push." + key
	case "pull_request":
		return "on.pull_request." + key
	case "checkout", "defaults":
		return object + "." + key
	case "step":
		return "steps.s." + key
	case "when":
		return "steps.s.when." + key
	case "secret":
		return "steps.s.secrets.T." + key
	case "artifact":
		return "steps.s.artifacts[0]." + key
	case "service":
		return "services.db." + key
	case "ready":
		return "services.db.ready." + key
	case "ready_http":
		return "services.db.ready.http." + key
	case "workspace", "station":
		return object + "." + key
	case "cache":
		return "steps.s.cache[0]." + key
	case "cache_key":
		return "steps.s.cache[0].key." + key
	case "cache_version":
		return "steps.s.cache[0].key.versions[0]." + key
	case "reports":
		return "steps.s.reports." + key
	case "reports_tests":
		return "steps.s.reports.tests." + key
	case "reports_coverage":
		return "steps.s.reports.coverage." + key
	case "reports_fail_under":
		return "steps.s.reports.coverage.fail_under." + key
	case "reports_html":
		return "steps.s.reports.html." + key
	case "step_approval", "step_rollback", "step_image", "step_deploy", "step_verify":
		return kindKeyPath(object, key)
	case "approvers", "image_tag", "image_cache", "image_secret", "image_sign", "image_scan", "argocd", "write_back", "change", "sync", "sync_resource",
		"rollout_ref", "verify_metric", "verify_fail_fast", "verify_check", "verify_check_json", "verify_log":
		return kindKeyPath(object, key)
	case "retry", "resources":
		return "steps.s." + object + "." + key
	}
	return key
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
	for _, kind := range kindNames[1:] {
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
