package definition

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// Tests for the findings of the independent review of the parser: what a diagnostic may show, what bounds the
// work and the output of a diagnostic, how the structure of the text is limited, how conditions read flight,
// and the forms that were silently accepted.

// secretPart is the part of a credential-shaped text that must never appear in what is printed.
type credential struct{ text, secret string }

func credentials() map[string]credential {
	token := "ghp_" + strings.Repeat("aB3", 12)
	return map[string]credential{
		"a token":                  {token, token},
		"a cloud access key":       {"AKIA" + strings.Repeat("B", 16), "AKIA" + strings.Repeat("B", 16)},
		"a private key":            {"-----BEGIN RSA PRIVATE" + " KEY-----", "RSA PRIVATE"},
		"a password in an address": {"https://deploy:pw12345@git.example/repo.git", "pw12345"},
	}
}

// placements put a text into one field of a file. %s is the text. Each is a file that is valid with a
// harmless text in the place, so a refusal is the credential's.
func placements() map[string]string {
	img := okImage
	return map[string]string{
		"an environment value": "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    env:\n      V: '%s'\n",
		"the commands":         "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: |\n      echo '%s'\n",
		"a description":        "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    description: '%s'\n",
		"a condition":          "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    when: { if: \"flight.branch == '%s'\" }\n",
		"an image":             "pipeline: p\nsteps:\n  s:\n    image: '%s'\n    run: x\n",
		"a secret key":         "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    secrets:\n      T: { store: kube, key: '%s' }\n",
		"a secret field":       "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    secrets:\n      T: { store: kube, key: k, field: '%s' }\n",
		"a store":              "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    secrets:\n      T: { store: '%s', key: k }\n",
		"a branch pattern":     "pipeline: p\non: { push: { branches: ['%s'] } }\nsteps: { s: { image: " + img + ", run: x } }\n",
		"a tag pattern":        "pipeline: p\non: { push: { tags: ['%s'] } }\nsteps: { s: { image: " + img + ", run: x } }\n",
		"a path pattern":       "pipeline: p\non: { push: { branches: [main], paths: ['%s'] } }\nsteps: { s: { image: " + img + ", run: x } }\n",
		"a sparse path":        "pipeline: p\ncheckout: { sparse: ['%s'] }\nsteps: { s: { image: " + img + ", run: x } }\n",
		"an artifact name":     "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    artifacts: [{ name: '%s', paths: [x] }]\n",
		"an artifact path":     "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    artifacts: [{ name: a, paths: ['%s'] }]\n",
		"a need":               "pipeline: p\nsteps:\n  s: { image: " + img + ", run: x, needs: ['%s'] }\n",
		"a step name":          "pipeline: p\nsteps:\n  '%s': { image: " + img + ", run: x }\n",
		"the pipeline name":    "pipeline: '%s'\nsteps: { s: { image: " + img + ", run: x } }\n",
		"a variable name":      "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    env: { '%s': 1 }\n",
		"a secret name":        "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    secrets: { '%s': { store: kube, key: k } }\n",
		"an unknown key":       "pipeline: p\n'%s': 1\nsteps: { s: { image: " + img + ", run: x } }\n",
		"a repeated key":       "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    env: { '%s': 1, '%[1]s': 2 }\n",
		"a duration":           "pipeline: p\nsteps:\n  s:\n    image: " + img + "\n    run: x\n    timeout: '%s'\n",
		"a depth":              "pipeline: p\ncheckout: { depth: '%s' }\nsteps: { s: { image: " + img + ", run: x } }\n",
	}
}

func TestNoDiagnosticRepeatsACredential(t *testing.T) {
	for what, c := range credentials() {
		for where, tmpl := range placements() {
			t.Run(what+" in "+where, func(t *testing.T) {
				src := fmt.Sprintf(tmpl, c.text)
				r := parseText(src)
				if r.Definition != nil || r.Err() == nil {
					t.Fatalf("a credential was accepted:\n%s", src)
				}
				var errs Problems
				if !errors.As(r.Err(), &errs) || len(errs) == 0 {
					t.Fatal("Err gave no problems")
				}
				out, err := marshal(errs)
				if err != nil {
					t.Fatal(err)
				}
				seen := []string{string(out), r.Problems.Format([]byte(src))}
				for _, p := range errs {
					seen = append(seen, p.String())
				}
				for _, s := range seen {
					if strings.Contains(s, c.secret) {
						t.Fatalf("a diagnostic repeats the credential:\n%s", s)
					}
				}
			})
		}
	}
}

func TestAnExcerptOfALineThatHoldsACredentialIsNotShown(t *testing.T) {
	cred := credentials()["a token"].text
	cases := map[string]string{
		"a comment on the line":     "pipeline: p\nsteps:\n  s:\n    image: " + okImage + "\n    run: x\n    colour: blue # " + cred + "\n",
		"a value written as secret": "pipeline: p\nsteps:\n  s:\n    image: " + okImage + "\n    run: x\n    secrets:\n      T: hunter2\n",
		"a value in a variable":     "pipeline: p\nsteps:\n  s:\n    image: " + okImage + "\n    run: x\n    env:\n      DB_PASSWORD: correct-horse-battery\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			r := parseText(src)
			out := r.Problems.Format([]byte(src))
			for _, leak := range []string{cred, "hunter2", "correct-horse-battery"} {
				if strings.Contains(out, leak) {
					t.Fatalf("the excerpt shows %q:\n%s", leak, out)
				}
			}
			if len(r.Problems) == 0 {
				t.Fatal("no problem")
			}
		})
	}
}

func TestAFileTooLargeIsRefusedBeforeAnythingIsCopied(t *testing.T) {
	data := []byte(strings.Repeat("a: 1\n", 200_000)) // 1 MB in 200,000 lines
	opt := Options{File: DefaultPath, Limits: Limits{FileBytes: 1000}}
	allocs := testing.AllocsPerRun(3, func() { Parse(data, opt) })
	if allocs > 40 {
		t.Fatalf("a refused file cost %v allocations", allocs)
	}
	if r := Parse(data, opt); limitProblem(r.Problems) == nil || limitProblem(r.Problems).Limit != "file_bytes" {
		t.Fatalf("got %v", r.Problems)
	}
}

func TestTheNumberOfDiagnosticsIsBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("pipeline: p\nsteps:\n  s:\n    image: " + okImage + "\n    run: x\n")
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&b, "    k%d: 1\n", i)
	}
	src := b.String()
	r := parseText(src)
	limit := DefaultLimits().Problems
	if len(r.Problems) > limit+1 || len(r.Problems) < limit {
		t.Fatalf("%d problems for a limit of %d", len(r.Problems), limit)
	}
	var notice *Problem
	for i := range r.Problems {
		if r.Problems[i].Code == CodeLimitExceeded && r.Problems[i].Limit == "problems" {
			notice = &r.Problems[i]
		}
	}
	if notice == nil || !strings.Contains(notice.Message, "more problems") || r.Definition != nil {
		t.Fatalf("no notice of the problems left out: %+v", notice)
	}
	if out := r.Problems.Format([]byte(src)); len(out) > 64<<10 {
		t.Fatalf("the printed problems are %d bytes", len(out))
	}
}

func TestEachExcerptAndEachPathIsBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("pipeline: p\nsteps: { s: { image: " + okImage + ", run: x, ")
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&b, "unknown_key_number_%d: 1, ", i)
	}
	b.WriteString("} }\n")
	src := b.String()
	r := parseText(src)
	out := r.Problems.Format([]byte(src))
	if len(out) > 64<<10 {
		t.Fatalf("%d bytes printed for %d problems on one line of %d bytes", len(out), len(r.Problems), len(src))
	}
	for _, line := range strings.Split(out, "\n") {
		if len(line) > 600 {
			t.Fatalf("a printed line of %d bytes", len(line))
		}
	}
	// keys of 200 characters, thirty levels deep
	key := strings.Repeat("k", 200)
	deep := "pipeline: p\nx:\n"
	for i := 0; i < 30; i++ {
		deep += strings.Repeat(" ", i+1) + key + ":\n"
	}
	deep += strings.Repeat(" ", 31) + "bad: 1\n"
	for _, p := range parseText(deep).Problems {
		if len(p.Path) > 600 || len(p.Message) > 900 {
			t.Fatalf("a path of %d bytes and a message of %d bytes", len(p.Path), len(p.Message))
		}
	}
}

func TestSuggestionsAreBoundedAndNeverNameAnInvalidStep(t *testing.T) {
	build := func(needs int) []byte {
		var b strings.Builder
		b.WriteString("pipeline: p\nsteps:\n")
		for i := 0; i < 300; i++ {
			fmt.Fprintf(&b, "  step-number-%03d-with-a-long-name-to-compare: { image: %s, run: x }\n", i, okImage)
		}
		b.WriteString("  consumer: { image: " + okImage + ", run: x, needs: [")
		for i := 0; i < needs; i++ {
			fmt.Fprintf(&b, "stp-nmber-%03d-with-a-long-name-to-compare, ", i)
		}
		b.WriteString("] }\n")
		return []byte(b.String())
	}
	base := testing.AllocsPerRun(1, func() { Parse(build(0), Options{File: DefaultPath}) })
	many := build(400)
	with := testing.AllocsPerRun(1, func() { Parse(many, Options{File: DefaultPath}) })
	// the cost of a need that names no step must not grow with the number of steps it is compared with
	if perNeed := (with - base) / 400; perNeed > 100 {
		t.Fatalf("an unknown need cost %v allocations; the file costs %v", perNeed, base)
	}
	p := newParser(Options{File: DefaultPath})
	p.run(many)
	if p.searches > DefaultLimits().SuggestionSearches {
		t.Fatalf("%d searches", p.searches)
	}
	named := parseText("pipeline: p\nsteps:\n  Bad_Name: { image: " + okImage + ", run: x }\n  s: { image: " + okImage + ", run: x, needs: [Bad_Nam] }\n")
	for _, p := range named.Problems {
		if strings.Contains(p.Suggestion, "Bad_Name") {
			t.Fatalf("an invalid step name is suggested: %s", p.Suggestion)
		}
	}
}

func TestDeepTextIsRefusedBeforeItIsDecoded(t *testing.T) {
	cases := map[string]string{
		"flow lists":    "pipeline: a\nx: " + strings.Repeat("[", 100_000) + "\n",
		"flow mappings": "pipeline: a\nx: " + strings.Repeat("{a: ", 50_000) + "\n",
		"block mapping": func() string {
			var b strings.Builder
			for i := 0; i < 700; i++ {
				b.WriteString(strings.Repeat(" ", i) + "k:\n")
			}
			return b.String()
		}(),
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			data := []byte(src)
			var r Result
			allocs := testing.AllocsPerRun(1, func() { r = Parse(data, Options{File: DefaultPath}) })
			if p := limitProblem(r.Problems); p == nil || p.Limit != "yaml_depth" || p.Line < 1 {
				t.Fatalf("got %v", r.Problems)
			}
			if allocs > 300 {
				t.Fatalf("%v allocations before the refusal", allocs)
			}
		})
	}
}

func TestTagsAndComplexKeysAreRefusedWherever(t *testing.T) {
	good := "steps: { s: { image: " + okImage + ", run: x } }\n"
	cases := map[string]struct{ src, msg string }{
		"a tag on a value":         {"pipeline: !!str a\n" + good, "tag"},
		"a bare tag on a value":    {"pipeline: ! a\n" + good, "tag"},
		"a tag on a key":           {"!!str pipeline: a\n" + good, "tag"},
		"a local tag on a key":     {"!x pipeline: a\n" + good, "tag"},
		"a tag on a flow key":      {"pipeline: a\nsteps: { !!str s: { image: " + okImage + ", run: x } }\n", "tag"},
		"a tag on a list item":     {"pipeline: a\nsteps: { s: { image: " + okImage + ", run: x, needs: [!!str a] } }\n", "tag"},
		"a list as a key":          {"? [x]\n: y\npipeline: a\n" + good, "key must be plain text"},
		"a mapping as a key":       {"? { x: y }\n: z\npipeline: a\n" + good, "key must be plain text"},
		"an alias as a key":        {"x: &k a\n*k : b\npipeline: a\n" + good, ""},
		"a second document":        {"pipeline: a\n" + good + "---\npipeline: b\n", "more than one"},
		"a second document ending": {"pipeline: a\n" + good + "...\n---\nx: 1\n", "more than one"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := parseText(c.src)
			if r.Definition != nil {
				t.Fatal("accepted")
			}
			var all []string
			for _, p := range r.Problems {
				all = append(all, p.Message)
			}
			if !strings.Contains(strings.Join(all, "\n"), c.msg) {
				t.Fatalf("no problem about %q:\n%s", c.msg, r.Problems.Format([]byte(c.src)))
			}
		})
	}
	for name, src := range map[string]string{
		"a block text with a bang": "pipeline: a\nsteps:\n  s:\n    image: " + okImage + "\n    run: |\n      !important\n      echo !!\n",
		"a quoted bang":            "pipeline: a\nsteps:\n  s:\n    image: " + okImage + "\n    run: '! not a tag'\n",
		"a comment with a bang":    "pipeline: a # !!tag\nsteps: { s: { image: " + okImage + ", run: x } }\n",
		"a bang inside plain text": "pipeline: a\nsteps: { s: { image: " + okImage + ", run: echo hi! }, }\n",
	} {
		t.Run(name, func(t *testing.T) { valid(t, src) })
	}
}

func TestFlightIsReadOnlyByTheKeysItHas(t *testing.T) {
	refused := []string{
		"(flight).brnch == 'x'",
		"(flight).branch == 'x' && (flight).tg == ''",
		"flight[('bran' + 'ch')] == 'x'",
		"size(flight) > 0",
		"flight.size() > 0",
		"flight.`tag` == ''",
		"flight.?brnch.orValue('') == ''",
		"[1].all(flight, flight > 0)",
		"flight == flight",
		"has(flight.tg)",
		"flight.\nbrnch == 'x'",
	}
	for _, e := range refused {
		t.Run(e, func(t *testing.T) {
			r := parseText(step("image: " + okImage + "\nrun: x\nwhen: { if: " + yamlQuote(e) + " }"))
			if r.Definition != nil {
				t.Fatal("accepted")
			}
		})
	}
	for _, e := range []string{"flight.branch == 'x'", "flight['branch'] == 'x'", "flight . branch == 'x'", "flight.?tag.orValue('') == ''", "flight\n.branch == 'x'"} {
		t.Run(e, func(t *testing.T) {
			valid(t, step("image: "+okImage+"\nrun: x\nwhen: { if: "+yamlQuote(e)+" }"))
		})
	}
}

func TestAHugeConditionIsNotScanned(t *testing.T) {
	text := strings.Repeat("flight.branch == 'a' || ", 9000) + "true"
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, problems, err := checkCondition(text)
	runtime.ReadMemStats(&after)
	if err != nil || len(problems) != 1 {
		t.Fatalf("got %v %v", problems, err)
	}
	if grown := after.TotalAlloc - before.TotalAlloc; grown > 1<<20 {
		t.Fatalf("%d bytes allocated for text over the source limit", grown)
	}
}

func TestAPositionInAnEscapedTextIsExactOrTheStartOfTheText(t *testing.T) {
	for name, line := range map[string]string{
		"a double quoted text with escapes": `    when: { if: "'\u0041\t' == flight.brnch" }`,
		"a single quoted text with doubles": `    when: { if: '''x'' == flight.brnch' }`,
	} {
		t.Run(name, func(t *testing.T) {
			src := "pipeline: p\nsteps:\n  s:\n    image: " + okImage + "\n    run: x\n" + line + "\n"
			r := parseText(src)
			if len(r.Problems) != 1 {
				t.Fatalf("got %v", r.Problems)
			}
			p := r.Problems[0]
			text := []rune(strings.Split(src, "\n")[p.Line-1])
			start := strings.Index(line, "if: ") + len("if: ") + 1 // column of the quote
			rest := string(text[p.Column-1:])
			if p.Column != start && !strings.HasPrefix(rest, "brnch") {
				t.Fatalf("column %d points at %q; the text starts at column %d", p.Column, rest, start)
			}
		})
	}
}

func TestAnArtifactNeedsAtLeastOnePath(t *testing.T) {
	for name, paths := range map[string]string{"an empty list": "[]", "nothing": "", "an empty text": "''"} {
		t.Run(name, func(t *testing.T) {
			src := step("image: " + okImage + "\nrun: x\nartifacts:\n  - name: a\n    paths: " + paths)
			r := parseText(src)
			if r.Definition != nil || len(r.Problems) != 1 || r.Problems[0].Code != CodeRequired || r.Problems[0].Path != "steps.s.artifacts[0].paths" {
				t.Fatalf("got %v", r.Problems)
			}
		})
	}
	out, err := Schema(Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs map[string]struct {
			Properties map[string]struct {
				OneOf []struct {
					MinItems int `json:"minItems"`
					Type     string
				} `json:"oneOf"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, alt := range doc.Defs["artifact"].Properties["paths"].OneOf {
		if alt.Type == "array" && alt.MinItems == 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("the schema lets an artifact have no paths")
	}
}

func TestDecodeReadsExactlyOneLowercaseSchemaMember(t *testing.T) {
	good := string(mustJSON(t, valid(t, step("image: "+okImage+"\nrun: x"))))
	cases := map[string]string{
		"a repeated member":                    strings.Replace(good, `"schema": 1,`, `"schema": 1, "schema": 1,`, 1),
		"a repeated member with another value": strings.Replace(good, `"schema": 1,`, `"schema": 9, "schema": 1,`, 1),
		"an upper case member":                 strings.Replace(good, `"schema": 1,`, `"Schema": 1,`, 1),
		"a member in capitals":                 strings.Replace(good, `"schema": 1,`, `"SCHEMA": 1,`, 1),
		"both spellings":                       strings.Replace(good, `"schema": 1,`, `"schema": 1, "SCHEMA": 2,`, 1),
		"a version that is not a whole number": strings.Replace(good, `"schema": 1,`, `"schema": 1.5,`, 1),
		"a version as text":                    strings.Replace(good, `"schema": 1,`, `"schema": "1",`, 1),
		"no member":                            strings.Replace(good, `"schema": 1,`, ``, 1),
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode([]byte(text)); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	if _, err := Decode([]byte(good)); err != nil {
		t.Fatal(err)
	}
}

func TestSchemaAndParserAgreeOnCheckout(t *testing.T) {
	accepted := map[string]bool{"false": true, "{ depth: 1 }": true, "{}": true, "true": false, "none": false, "[]": false, "1": false}
	for value, want := range accepted {
		r := parseText("pipeline: p\ncheckout: " + value + "\nsteps: { s: { image: " + okImage + ", run: x } }\n")
		if (r.Definition != nil) != want {
			t.Errorf("checkout: %s accepted=%v, want %v (%v)", value, r.Definition != nil, want, r.Problems)
		}
	}
	out, err := Schema(Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs map[string]struct {
			Properties map[string]struct {
				OneOf []map[string]any `json:"oneOf"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	alts := doc.Defs["pipeline"].Properties["checkout"].OneOf
	if len(alts) != 2 || !isFalse(alts[0]["const"]) || alts[1]["$ref"] != "#/$defs/checkout" {
		t.Fatalf("the schema says %v", alts)
	}
}

func isFalse(v any) bool {
	b, ok := v.(bool)
	return ok && !b
}
