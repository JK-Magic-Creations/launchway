package definition

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
)

func TestTheJSONFormIsStable(t *testing.T) {
	src := "pipeline: api\nsteps:\n  b: { image: " + okImage + ", run: y, needs: [a] }\n  a: { image: " + okImage + ", run: x }\n"
	// a step is written before the one it needs: order is the order of the file, the graph is in needs
	d1, d2 := valid(t, src), valid(t, src)
	j1, j2 := mustJSON(t, d1), mustJSON(t, d2)
	if !bytes.Equal(j1, j2) {
		t.Fatal("the same file gave different bytes")
	}
	for _, leaked := range []string{`"line"`, `"column"`, "Line", "Column"} {
		if strings.Contains(string(j1), leaked) {
			t.Fatalf("a position leaked into the definition: %s", leaked)
		}
	}
	if !bytes.HasSuffix(j1, []byte("}\n")) || !json.Valid(j1) {
		t.Fatal("the JSON is not a document ending in a newline")
	}
	if !strings.Contains(string(j1), `"schema": 1`) {
		t.Fatal("no schema version")
	}
	// lists are never null
	for _, null := range []string{": null", "[null"} {
		if strings.Contains(string(j1), null) {
			t.Fatalf("a null in the definition: %s", null)
		}
	}
}

func TestTheJSONFormKeepsCharactersReadable(t *testing.T) {
	d := valid(t, step("image: "+okImage+"\nrun: a > b && c < d & e"))
	out := mustJSON(t, d)
	if !strings.Contains(string(out), "a > b && c < d & e") {
		t.Fatalf("the commands were escaped: %s", out)
	}
}

func TestSecretsSurviveAsReferencesOnly(t *testing.T) {
	d := valid(t, step("image: "+okImage+"\nrun: echo\nsecrets:\n  REGISTRY_PASSWORD: { store: vault, key: apps/registry/robot, field: password }\n  PACKAGE_TOKEN: { store: env, key: PACKAGE_TOKEN }"))
	out := mustJSON(t, d)
	back, err := Decode(out)
	if err != nil {
		t.Fatal(err)
	}
	got := back.Steps[0].Secrets
	if got["REGISTRY_PASSWORD"] != (keys.SecretRef{Store: "vault", Key: "apps/registry/robot", Field: "password"}) || got["PACKAGE_TOKEN"].Field != "" {
		t.Fatalf("got %+v", got)
	}
	// the type has fields for where a secret is, and for nothing else
	var fields map[string]any
	ref, err := json.Marshal(keys.SecretRef{Store: "a", Key: "b", Field: "c"})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(ref, &fields); err != nil || len(fields) != 3 {
		t.Fatalf("got %v", fields)
	}
}

func TestDecodeRefusesWhatItDoesNotUnderstand(t *testing.T) {
	d := valid(t, step("image: "+okImage+"\nrun: x"))
	good := mustJSON(t, d)
	if _, err := Decode(good); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		text string
		is   error
	}{
		{"a newer version", strings.Replace(string(good), `"schema": 1`, fmt.Sprintf(`"schema": %d`, SchemaVersion+1), 1), ErrNewerSchema},
		{"an unknown field", strings.Replace(string(good), `"schema": 1,`, `"schema": 1, "extra": true,`, 1), nil},
		{"no version", strings.Replace(string(good), `"schema": 1`, `"schema": 0`, 1), nil},
		{"text after the end", string(good) + "{}", nil},
		{"not JSON", "pipeline: x", nil},
		{"a field of the wrong type", strings.Replace(string(good), `"timeout_seconds": 3600`, `"timeout_seconds": "an hour"`, 1), nil},
	}
	for _, c := range cases {
		_, err := Decode([]byte(c.text))
		if err == nil {
			t.Errorf("%s: accepted", c.name)
		} else if c.is != nil && !errors.Is(err, c.is) {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
}

func TestTheVersionIsTheLowestThatCanReadTheDefinition(t *testing.T) {
	d := valid(t, step("image: "+okImage+"\nrun: x"))
	if d.Schema != 1 || SchemaVersion < d.Schema {
		t.Fatalf("got %d", d.Schema)
	}
}

// Ported from the tests of the original parser: other tools' words get a pointer to the key here, and only at
// the level where the pointer is true.
func TestOtherToolsWordsGetAPointer(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"jobs", "pipeline: a\njobs: {}\nsteps: { s: { image: " + okImage + ", run: x } }\n", "written as steps"},
		{"if", step("image: " + okImage + "\nrun: x\nif: x"), "write when: { if:"},
		{"requires", step("image: " + okImage + "\nrun: x\nrequires: a"), "needs: [other-step]"},
		{"script", step("image: " + okImage + "\nscript: x"), "written as run:"},
		{"variables", step("image: " + okImage + "\nrun: x\nvariables: {}"), "env: { NAME: value }"},
		{"allow_failure", step("image: " + okImage + "\nrun: x\nallow_failure: true"), "on_failure: continue"},
		{"continue-on-error", step("image: " + okImage + "\nrun: x\ncontinue-on-error: true"), "on_failure: continue"},
		{"retries", step("image: " + okImage + "\nrun: x\nretries: 2"), "retry: 2"},
		{"runs-on", step("image: " + okImage + "\nrun: x\nruns-on: x"), "chosen with station"},
		{"timeout-minutes", step("image: " + okImage + "\nrun: x\ntimeout-minutes: 5"), "timeout: 10m"},
		{"shell", step("image: " + okImage + "\nrun: x\nshell: bash"), "interpreter: python3"},
		{"working-directory", step("image: " + okImage + "\nrun: x\nworking-directory: a"), "start run with cd"},
		{"top-level env", "pipeline: a\nenv: {}\nsteps: { s: { image: " + okImage + ", run: x } }\n", "defaults: { env:"},
		{"runner", "pipeline: a\nrunner: {}\nsteps: { s: { image: " + okImage + ", run: x } }\n", "chosen with station"},
		{"include", "pipeline: a\ninclude: x.yaml\nsteps: { s: { image: " + okImage + ", run: x } }\n", "cannot include another"},
		{"a secret value", step("image: " + okImage + "\nrun: x\nsecrets: { T: { store: a, key: b, password: c } }"), "never written in the file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := parseText(c.src)
			found := false
			for _, p := range r.Problems {
				if p.Code == CodeUnknownKey && strings.Contains(p.Message+p.Suggestion, c.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("no pointer %q in:\n%s", c.want, r.Problems.Format([]byte(c.src)))
			}
		})
	}
}

func TestAPointerIsGivenOnlyWhereItIsTrue(t *testing.T) {
	cases := map[string]string{
		"jobs inside when":      step("image: " + okImage + "\nrun: x\nwhen:\n  jobs: x"),
		"if at the top":         "pipeline: a\nif: x\nsteps: { s: { image: " + okImage + ", run: x } }\n",
		"script inside when":    step("image: " + okImage + "\nrun: x\nwhen:\n  script: x"),
		"jobs inside a step":    step("image: " + okImage + "\nrun: x\njobs: x"),
		"requires at the top":   "pipeline: a\nrequires: x\nsteps: { s: { image: " + okImage + ", run: x } }\n",
		"password in a step":    step("image: " + okImage + "\nrun: x\npassword: x"),
		"script in an artifact": step("image: " + okImage + "\nrun: x\nartifacts: [{ name: a, paths: [x], script: y }]"),
	}
	hints := []string{"written as", "write when:", "needs: [other-step]", "never written in the file", "written as steps"}
	for name, src := range cases {
		r := parseText(src)
		if len(r.Problems) == 0 {
			t.Fatalf("%s: accepted", name)
		}
		for _, p := range r.Problems {
			if p.Code != CodeUnknownKey {
				continue
			}
			for _, h := range hints {
				if strings.Contains(p.Message, h) && !strings.Contains(name, "jobs inside a step") {
					t.Errorf("%s: a pointer was given at the wrong level: %s", name, p.Message)
				}
			}
		}
	}
}

// Ported: a whole number that is not one says which field it is.
func TestAWholeNumberErrorNamesTheField(t *testing.T) {
	r := parseText("pipeline: a\ncheckout:\n  depth: two\nsteps: { s: { image: " + okImage + ", run: x } }\n")
	if len(r.Problems) != 1 || r.Problems[0].Path != "checkout.depth" || !strings.Contains(r.Problems[0].Message, "checkout.depth must be a whole number from 0 to 1000000") {
		t.Fatalf("got %v", r.Problems)
	}
}
