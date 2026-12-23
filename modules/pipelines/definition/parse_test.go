package definition

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
)

func TestTheFileIsRead(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []want
	}{
		{"empty file", "", []want{{code: CodeSyntax, msg: "the file is empty", nopos: true}}},
		{"only comments", "# nothing here\n", []want{{code: CodeSyntax, msg: "the file is empty", nopos: true}}},
		{"a list at the top", "‹- pipeline: a\n", []want{{code: CodeType, msg: "must be a mapping of keys, but this is a list"}}},
		{"text at the top", "‹hello\n", []want{{code: CodeType, msg: "must be a mapping of keys, but this is text"}}},
		{"two documents", "pipeline: a\nsteps: { s: { image: registry.example/t:1, run: x } }\n‹---\npipeline: b\n",
			[]want{{code: CodeSyntax, msg: "more than one YAML document"}}},
		{"a tab", "pipeline: a\nsteps:\n  s:\n‹\timage: " + okImage + "\n", []want{{code: CodeSyntax, msg: "indented with a tab"}}},
		{"a broken line", "pipeline: a\nsteps:\n  s: [\n‹", []want{{code: CodeSyntax, msg: "did not find"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "a broken line" {
				// the library reports the line it gave up at; the file has 3 lines plus the empty one
				r := parseText(strings.ReplaceAll(c.src, marker, ""))
				if len(r.Problems) != 1 || r.Problems[0].Code != CodeSyntax || r.Problems[0].Line == 0 || r.Problems[0].Column == 0 {
					t.Fatalf("got %v", r.Problems)
				}
				return
			}
			expect(t, c.src, c.want...)
		})
	}
}

func TestTextThatIsNotUTF8IsRefused(t *testing.T) {
	r := Parse([]byte("pipeline: \xff\n"), Options{File: DefaultPath})
	if len(r.Problems) != 1 || r.Problems[0].Code != CodeSyntax || r.Problems[0].Line != 0 || !strings.Contains(r.Problems[0].Message, "not valid text") {
		t.Fatalf("got %v", r.Problems)
	}
}

func TestKeysAreClosed(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []want
	}{
		{"unknown top key", "pipeline: a\n‹stepz: {}\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeUnknownKey, path: "stepz", msg: `did you mean "steps"?`}}},
		{"unknown step key with a near name", step("‹colour: blue\nimage: " + okImage + "\nrun: x"),
			[]want{{code: CodeUnknownKey, path: "steps.s.colour", msg: "the keys of a step are artifacts, container, description, env, if_disconnected, image, kind, needs, on_failure, outputs, reports, resources, retry, run, secrets, services, timeout, when"}}},
		{"a slip of the keys", step("image: " + okImage + "\nrun: x\n‹timout: 5m"),
			[]want{{code: CodeUnknownKey, path: "steps.s.timout", msg: `did you mean "timeout"?`}}},
		{"hyphen for underscore", "pipeline: a\non:\n  push:\n    branches: [main]\n    ‹paths-ignore: [docs/**]\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeUnknownKey, path: "on.push.paths-ignore", msg: `did you mean "paths_ignore"?`}}},
		{"upper case", "pipeline: p\nsteps:\n  ‹s:\n    image: " + okImage + "\n    ‹Run: x\n",
			[]want{{code: CodeRequired, path: "steps.s.run", msg: "no commands"}, {code: CodeUnknownKey, path: "steps.s.Run", msg: `did you mean "run"?`}}},
		{"not yet, top", "pipeline: a\n‹libraries: {}\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeNotYet, path: "libraries", msg: "shared libraries are not supported yet"}}},
		{"not yet, step", step("image: " + okImage + "\nrun: x\n‹station: { pool: p }"),
			[]want{{code: CodeNotYet, path: "steps.s.station", msg: "choosing a Station for one step is not supported yet"}}},
		{"near a key not yet supported", step("image: " + okImage + "\nrun: x\n‹staiton: 2"),
			[]want{{code: CodeUnknownKey, path: "steps.s.staiton", msg: `did you mean "station"? It is not supported yet`}}},
		{"not yet, when", step("image: " + okImage + "\nrun: x\nwhen:\n  ‹branch: main"),
			[]want{{code: CodeNotYet, path: "steps.s.when.branch", msg: `write when: { if: "flight.branch == 'main'" }`}}},
		{"not yet, schedule", "pipeline: a\non:\n  ‹schedule: []\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeNotYet, path: "on.schedule", msg: "schedules are not supported yet"}}},
		{"not yet, checkout ref", "pipeline: a\ncheckout:\n  ‹ref: main\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeNotYet, path: "checkout.ref", msg: "always the Flight's commit"}}},
		{"not yet, artifact when", step("image: " + okImage + "\nrun: x\nartifacts:\n  - name: a\n    paths: [out/]\n    ‹when: always"),
			[]want{{code: CodeNotYet, path: "steps.s.artifacts[0].when", msg: "when files are kept"}}},
		{"not yet, defaults cache", "pipeline: a\ndefaults:\n  ‹cache: [{ name: go, paths: [.cache/go], key: { files: [go.sum] } }]\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeNotYet, path: "defaults.cache", msg: "caches are not supported yet"}}},
		{"a repeated key", "pipeline: a\nsteps:\n  s:\n    image: " + okImage + "\n    run: x\n    ‹run: y\n",
			[]want{{code: CodeDuplicateKey, path: "steps.s.run", msg: "first is on line 5"}}},
		{"a repeated step", "pipeline: a\nsteps:\n  s: { image: " + okImage + ", run: x }\n  ‹s: { image: " + okImage + ", run: y }\n",
			[]want{{code: CodeDuplicateKey, path: "steps.s", msg: "first is on line 3"}}},
		{"a repeated variable", step("image: " + okImage + "\nrun: x\nenv:\n  A: 1\n  ‹A: 2"),
			[]want{{code: CodeDuplicateKey, path: "steps.s.env.A", msg: "written twice"}}},
		{"a repeated top key", "pipeline: a\nsteps: { s: { image: " + okImage + ", run: x } }\n‹pipeline: b\n",
			[]want{{code: CodeDuplicateKey, path: "pipeline", msg: "first is on line 1"}}},
		{"a key that is a list", "pipeline: a\n? ‹[x]\n: y\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeType, msg: "a key must be plain text"}}},
		{"an anchor and an alias", "pipeline: a\nsteps:\n  a: ‹&base { image: " + okImage + ", run: x }\n  b: ‹*base\n",
			[]want{{code: CodeAnchor, path: "steps.a", msg: "anchor &base is not supported"}, {code: CodeAnchor, path: "steps.b", msg: "an alias (*name) is not supported"}}},
		{"a merge key", "pipeline: a\nsteps:\n  a: ‹&x { image: " + okImage + ", run: x }\n  b:\n    ‹<<: ‹*x\n",
			[]want{{code: CodeAnchor, path: "steps.a", msg: "anchor &x"}, {code: CodeAnchor, path: `steps.b["<<"]`, msg: "merge key << is not supported"}, {code: CodeAnchor, path: `steps.b["<<"]`, msg: "alias"}}},
		{"a tag", step("image: ‹!!str " + okImage + "\nrun: x"),
			[]want{{code: CodeSyntax, msg: "a tag is not supported"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expect(t, c.src, c.want...)
		})
	}
}

func TestValuesAreChecked(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []want
	}{
		{"a bad name", "pipeline: ‹My_App\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeValue, path: "pipeline", msg: "not a valid pipeline name"}}},
		{"no steps", "pipeline: a\nsteps: ‹{}\n", []want{{code: CodeRequired, path: "steps", msg: "needs at least one step"}}},
		{"steps missing", "‹pipeline: a\n", []want{{code: CodeRequired, path: "steps", msg: "no steps"}}},
		{"a step of a list without a name", "pipeline: a\nsteps:\n  - ‹run: x\n", []want{{code: CodeRequired, path: "steps[0].name", msg: "needs a name"}}},
		{"a bad step name", "pipeline: a\nsteps:\n  ‹Build_It: { image: " + okImage + ", run: x }\n",
			[]want{{code: CodeValue, path: "steps.Build_It", msg: "not a valid step name"}}},
		{"a reserved step name", "pipeline: a\nsteps:\n  ‹gate: { image: " + okImage + ", run: x }\n",
			[]want{{code: CodeReserved, path: "steps.gate", msg: "the platform adds that step itself"}}},
		{"an empty step", "pipeline: a\nsteps:\n  ‹s:\n", []want{{code: CodeRequired, path: "steps.s", msg: "has no keys"}}},
		{"a step that is text", "pipeline: a\nsteps:\n  s: ‹go test\n", []want{{code: CodeType, path: "steps.s", msg: "must be a mapping of keys, but this is text"}}},
		{"no commands", "pipeline: a\nsteps:\n  ‹s: { image: " + okImage + " }\n", []want{{code: CodeRequired, path: "steps.s.run", msg: "no commands to run"}}},
		{"empty commands", step("image: " + okImage + "\nrun: ‹\"  \""), []want{{code: CodeRequired, path: "steps.s.run", msg: "run is empty"}}},
		{"commands as a list", step("image: " + okImage + "\nrun: ‹[a, b]"), []want{{code: CodeType, path: "steps.s.run", msg: "must be text, but this is a list"}}},
		{"no image", "pipeline: a\nsteps:\n  ‹s: { run: x }\n", []want{{code: CodeRequired, path: "steps.s.image", msg: "or set defaults.image"}}},
		{"timeout without a unit", step("image: " + okImage + "\nrun: x\ntimeout: ‹600"), []want{{code: CodeValue, path: "steps.s.timeout", msg: "a number needs a unit"}}},
		{"timeout too short", step("image: " + okImage + "\nrun: x\ntimeout: ‹0s"), []want{{code: CodeValue, path: "steps.s.timeout", msg: "from 1s to 24h"}}},
		{"timeout too long", step("image: " + okImage + "\nrun: x\ntimeout: ‹25h"), []want{{code: CodeValue, path: "steps.s.timeout", msg: "from 1s to 24h"}}},
		{"timeout with a fraction", step("image: " + okImage + "\nrun: x\ntimeout: ‹1.5h"), []want{{code: CodeValue, path: "steps.s.timeout", msg: "only whole numbers"}}},
		{"timeout units out of order", step("image: " + okImage + "\nrun: x\ntimeout: ‹5m1h"), []want{{code: CodeValue, path: "steps.s.timeout", msg: "largest first"}}},
		{"a description of two lines", step("image: " + okImage + "\nrun: x\ndescription: ‹\"a\\nb\""), []want{{code: CodeValue, path: "steps.s.description", msg: "one line"}}},
		{"a bad variable name", step("image: " + okImage + "\nrun: x\nenv:\n  ‹1A: x"), []want{{code: CodeValue, path: "steps.s.env.1A", msg: "not a valid variable name"}}},
		{"a reserved variable name", step("image: " + okImage + "\nrun: x\nenv:\n  ‹launchway_x: 1"), []want{{code: CodeReserved, path: "steps.s.env.launchway_x", msg: "reserved for the platform"}}},
		{"a variable that is a list", step("image: " + okImage + "\nrun: x\nenv:\n  A: ‹[1, 2]"), []want{{code: CodeType, path: "steps.s.env.A", msg: "must be text, but this is a list"}}},
		{"env as a list", step("image: " + okImage + "\nrun: x\nenv: ‹[A=1]"), []want{{code: CodeType, path: "steps.s.env", msg: "must be a mapping of names to variables"}}},
		{"yes is not true", "pipeline: a\ncheckout:\n  large_files: ‹yes\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeType, path: "checkout.large_files", msg: `"yes"`}}},
		{"depth below zero", "pipeline: a\ncheckout:\n  depth: ‹-1\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeValue, path: "checkout.depth", msg: "between 0 and 1000000"}}},
		{"submodules misspelt", "pipeline: a\ncheckout:\n  submodules: ‹recursiv\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeValue, path: "checkout.submodules", msg: "false, true or recursive"}}},
		{"checkout empty", "pipeline: a\n‹checkout:\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeValue, path: "checkout", msg: "checkout is empty"}}},
		{"on empty", "pipeline: a\n‹on:\nsteps: { s: { image: " + okImage + ", run: x } }\n", []want{{code: CodeValue, path: "on", msg: "on is empty"}}},
		{"paths and paths_ignore", "pipeline: a\non:\n  push:\n    branches: [main]\n    paths: [a/**]\n    ‹paths_ignore: [b/**]\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeValue, path: "on.push.paths_ignore", msg: "cannot be written together"}}},
		{"a pattern that excludes", "pipeline: a\non:\n  push:\n    branches: [‹\"!old\"]\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeValue, path: "on.push.branches[0]", msg: "reserved for leaving patterns out"}}},
		{"a pattern that is broken", "pipeline: a\non:\n  pull_request:\n    into: [‹\"rel[\"]\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeValue, path: "on.pull_request.into[0]", msg: "not a valid pattern"}}},
		{"a pull request with branches", "pipeline: a\non:\n  pull_request:\n    ‹branches: [main]\nsteps: { s: { image: " + okImage + ", run: x } }\n",
			[]want{{code: CodeUnknownKey, path: "on.pull_request.branches", msg: "write into: [main]"}}},
		{"an artifact path out of the workspace", step("image: " + okImage + "\nrun: x\nartifacts:\n  - name: a\n    paths: [‹../secrets]"),
			[]want{{code: CodeValue, path: "steps.s.artifacts[0].paths[0]", msg: "leaves the workspace"}}},
		{"an artifact without paths", step("image: " + okImage + "\nrun: x\nartifacts:\n  - ‹name: a"),
			[]want{{code: CodeRequired, path: "steps.s.artifacts[0].paths", msg: "needs paths"}}},
		{"two artifacts with one name", step("image: " + okImage + "\nrun: x\nartifacts:\n  - { name: a, paths: [x] }\n  - { name: ‹a, paths: [y] }"),
			[]want{{code: CodeDuplicateKey, path: "steps.s.artifacts[1].name", msg: "first is on line 7"}}},
		{"a bad artifact name", step("image: " + okImage + "\nrun: x\nartifacts:\n  - { name: ‹A b, paths: [y] }"),
			[]want{{code: CodeValue, path: "steps.s.artifacts[0].name", msg: "not a valid artifact name"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { expect(t, c.src, c.want...) })
	}
}

func TestEveryProblemIsReportedNotTheFirst(t *testing.T) {
	src := `pipeline: ‹BAD
steps:
  ‹a: { image: ‹alpine, run: x, needs: [‹zzz] }
  b:
    image: ` + okImage + `
    ‹resources: { cpu: 1 }
    ‹colour: red
`
	// five problems and a missing run in a; the order is the order in the file
	clean, marks := stripMarkers(src)
	r := parseText(clean)
	if len(r.Problems) < 5 {
		t.Fatalf("got only %d problems:\n%s", len(r.Problems), r.Problems.Format([]byte(clean)))
	}
	var lines []int
	for _, p := range r.Problems {
		lines = append(lines, p.Line)
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] < lines[i-1] {
			t.Fatalf("problems are not in file order: %v", lines)
		}
	}
	_ = marks
}

func TestWarningsDoNotBlock(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []want
	}{
		{"the tag latest", step("image: ‹registry.example/team/tool:latest\nrun: x"),
			[]want{{code: CodeFloatingTag, path: "steps.s.image", msg: "the tag latest moves", warn: true}}},
		{"a substitution syntax in a variable", step("image: " + okImage + "\nrun: x\nenv:\n  V: ‹${{ a.b }}"),
			[]want{{code: CodeSubstitution, path: "steps.s.env.V", msg: "values are never filled in", warn: true}}},
		{"a variable named for a credential", step("image: " + okImage + "\nrun: x\nenv:\n  DB_PASSWORD: ‹correct-horse-battery"),
			[]want{{code: CodeSecretName, path: "steps.s.env.DB_PASSWORD", msg: "looks like it holds a credential", warn: true}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := expect(t, c.src, c.want...)
			if r.Definition == nil || r.Err() != nil {
				t.Fatalf("a warning blocked the definition: %v", r.Problems)
			}
		})
	}
	t.Run("not a credential", func(t *testing.T) {
		valid(t, step("image: "+okImage+"\nrun: x\nenv:\n  PASSWORD_MIN_LENGTH: 12\n  TOKEN_FILE: /run/token\n  SECRET_NAME: db-credentials-prod\n  CACHE_TOKEN: true"))
	})
	t.Run("a script may hold shell substitutions", func(t *testing.T) {
		valid(t, step("image: "+okImage+"\nrun: |\n  echo ${HOME} ${{ not filled }} <<EOF\n  EOF\n"))
	})
}

// credentialShapes are texts that have the shape of a credential, by what they look like. They are built from
// parts, so that no real-looking credential is written in this file.
func credentialShapes() map[string]string {
	return map[string]string{
		"a Git host access token":  "ghp_" + strings.Repeat("aB3", 12),
		"a Git host token":         "glpat-" + strings.Repeat("x", 20),
		"a chat service token":     "xoxb-1234567890-" + strings.Repeat("q", 10),
		"a cloud access key":       "AKIA" + strings.Repeat("B", 16),
		"a JSON web token":         "eyJ" + strings.Repeat("a", 12) + ".eyJ" + strings.Repeat("b", 12) + "." + strings.Repeat("c", 12),
		"a private key":            "-----BEGIN RSA PRIVATE" + " KEY-----",
		"a password in an address": "https" + marker + "://deploy:" + "pw12345" + "@git.example/repo.git",
		"a package registry token": "npm_" + strings.Repeat("z9", 18),
	}
}

func TestInlineSecretsAreRefused(t *testing.T) {
	for kind, value := range credentialShapes() {
		t.Run(kind+" in a variable", func(t *testing.T) {
			if !strings.Contains(value, marker) {
				value = marker + value
			}
			src := step("image: " + okImage + "\nrun: x\nenv:\n  V: " + value)
			value = strings.ReplaceAll(value, marker, "")
			r := expect(t, src, want{code: CodeInlineSecret, path: "steps.s.env.V", msg: "looks like " + kind})
			if strings.Contains(r.Problems[0].Message+r.Problems[0].Suggestion, value) {
				t.Errorf("the message repeats the value: %s", r.Problems[0].Message)
			}
		})
	}
	t.Run("in the commands, at the line", func(t *testing.T) {
		expect(t, step("image: "+okImage+"\nrun: |\n  echo start\n  curl -H 'Authorization: token ‹ghp_"+strings.Repeat("aB3", 12)+"' x"),
			want{code: CodeInlineSecret, path: "steps.s.run", msg: "a Git host access token"})
	})
	t.Run("in a secret reference", func(t *testing.T) {
		expect(t, step("image: "+okImage+"\nrun: x\nsecrets:\n  T: { store: kube, key: ‹ghp_"+strings.Repeat("aB3", 12)+" }"),
			want{code: CodeInlineSecret, path: "steps.s.secrets.T.key", msg: "looks like a Git host access token"})
	})
	t.Run("in a description", func(t *testing.T) {
		expect(t, step("image: "+okImage+"\nrun: x\ndescription: ‹glpat-"+strings.Repeat("x", 20)),
			want{code: CodeInlineSecret, path: "steps.s.description", msg: "a Git host token"})
	})
	t.Run("in a condition", func(t *testing.T) {
		expect(t, step("image: "+okImage+"\nrun: x\nwhen: { if: \"flight.branch == '‹ghp_"+strings.Repeat("aB3", 12)+"'\" }"),
			want{code: CodeInlineSecret, path: "steps.s.when.if", msg: "looks like a Git host access token"})
	})
	t.Run("in an image", func(t *testing.T) {
		expect(t, step("image: ‹ghp_"+strings.Repeat("aB3", 12)+".example/x:1\nrun: x"),
			want{code: CodeInlineSecret, path: "steps.s.image", msg: "a Git host access token"})
	})
}

func TestSecretsAreReferences(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []want
	}{
		{"a value instead of a reference", "secrets:\n  T: ‹hunter2", []want{{code: CodeInlineSecret, path: "steps.s.secrets.T", msg: "never a value"}}},
		{"a field that holds a value", "secrets:\n  T: { store: kube, key: k, ‹value: abc }", []want{{code: CodeUnknownKey, path: "steps.s.secrets.T.value", msg: "a secret is never written in the file"}}},
		{"no store", "secrets:\n  ‹T: { key: k }", []want{{code: CodeRequired, path: "steps.s.secrets.T.store", msg: "needs a store"}}},
		{"no key", "secrets:\n  ‹T: { store: kube }", []want{{code: CodeRequired, path: "steps.s.secrets.T.key", msg: "needs a key"}}},
		{"a bad store name", "secrets:\n  T: { store: ‹Kube, key: k }", []want{{code: CodeValue, path: "steps.s.secrets.T.store", msg: "not a store name"}}},
		{"a bad variable name", "secrets:\n  ‹1T: { store: kube, key: k }", []want{{code: CodeValue, path: "steps.s.secrets.1T", msg: "not a valid variable name"}}},
		{"a reserved variable name", "secrets:\n  ‹LAUNCHWAY_T: { store: kube, key: k }", []want{{code: CodeReserved, path: "steps.s.secrets.LAUNCHWAY_T", msg: "reserved"}}},
		{"also in env", "env:\n  T: 1\nsecrets:\n  ‹T: { store: kube, key: k }", []want{{code: CodeEnvConflict, path: "steps.s.secrets.T", msg: "one or the other"}}},
		{"a list of secrets", "secrets: ‹[T]", []want{{code: CodeType, path: "steps.s.secrets", msg: "must be a mapping of names to secret references"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expect(t, step("image: "+okImage+"\nrun: x\n"+c.body), c.want...)
		})
	}
	t.Run("a reference", func(t *testing.T) {
		d := valid(t, step("image: "+okImage+"\nrun: x\nsecrets:\n  A: { store: vault, key: apps/registry/robot, field: password }\n  B: { store: kube, key: pkg }"))
		got := d.Steps[0].Secrets
		if got["A"] != (keys.SecretRef{Store: "vault", Key: "apps/registry/robot", Field: "password"}) || got["B"] != (keys.SecretRef{Store: "kube", Key: "pkg"}) {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("the environment of defaults counts", func(t *testing.T) {
		expect(t, "pipeline: p\ndefaults:\n  env: { T: 1 }\nsteps:\n  s:\n    image: "+okImage+"\n    run: x\n    secrets:\n      ‹T: { store: kube, key: k }\n",
			want{code: CodeEnvConflict, path: "steps.s.secrets.T", msg: "one or the other"})
	})
}

func TestTheDefinitionIsNormalized(t *testing.T) {
	t.Run("defaults reach every step and a step's own value wins", func(t *testing.T) {
		d := valid(t, `pipeline: p
defaults:
  image: registry.example/team/base:1
  env: { A: from-defaults, B: from-defaults }
  timeout: 30m
steps:
  one:
    run: x
  two:
    image: registry.example/team/other:2
    env: { B: own, C: own }
    timeout: 90s
    run: y
`)
		one, two := d.Steps[0], d.Steps[1]
		if one.Image.Ref != "registry.example/team/base:1" || one.TimeoutSeconds != 1800 || len(one.Env) != 2 || one.Env["A"] != "from-defaults" {
			t.Errorf("step one: %+v", one)
		}
		if two.Image.Ref != "registry.example/team/other:2" || two.TimeoutSeconds != 90 || two.Env["A"] != "from-defaults" || two.Env["B"] != "own" || two.Env["C"] != "own" {
			t.Errorf("step two: %+v", two)
		}
	})
	t.Run("a step with nothing set takes the default timeout of an hour", func(t *testing.T) {
		d := valid(t, step("image: "+okImage+"\nrun: x"))
		if d.Steps[0].TimeoutSeconds != 3600 {
			t.Fatalf("got %d", d.Steps[0].TimeoutSeconds)
		}
	})
	t.Run("steps keep the order of the file and needs are sorted", func(t *testing.T) {
		d := valid(t, `pipeline: p
steps:
  zed: { image: `+okImage+`, run: x }
  alpha: { image: `+okImage+`, run: x }
  join: { image: `+okImage+`, run: x, needs: [zed, alpha] }
  single: { image: `+okImage+`, run: x, needs: alpha }
`)
		var names []string
		for _, s := range d.Steps {
			names = append(names, s.Name)
		}
		if strings.Join(names, ",") != "zed,alpha,join,single" {
			t.Errorf("order %v", names)
		}
		if strings.Join(d.Steps[2].Needs, ",") != "alpha,zed" || strings.Join(d.Steps[3].Needs, ",") != "alpha" {
			t.Errorf("needs %v %v", d.Steps[2].Needs, d.Steps[3].Needs)
		}
	})
}

func TestTheDefinitionKeepsWhatWasWritten(t *testing.T) {
	t.Run("a version is kept as it was written", func(t *testing.T) {
		d := valid(t, step("image: "+okImage+"\nrun: x\nenv:\n  GO_VERSION: 1.10\n  MODE: 0755\n  EMPTY:\n  FLAG: true"))
		env := d.Steps[0].Env
		if env["GO_VERSION"] != "1.10" || env["MODE"] != "0755" || env["EMPTY"] != "" || env["FLAG"] != "true" {
			t.Fatalf("got %v", env)
		}
	})
	t.Run("the name is the file name when the file gives none", func(t *testing.T) {
		r := Parse([]byte("steps: { s: { image: "+okImage+", run: x } }\n"), Options{File: ".launchway/pipelines/nightly.yaml", Key: "nightly"})
		if r.Definition == nil || r.Definition.Name != "nightly" {
			t.Fatalf("got %v %v", r.Definition, r.Problems)
		}
	})
}

func TestTheDefinitionHasItsDefaults(t *testing.T) {
	t.Run("checkout", func(t *testing.T) {
		d := valid(t, "pipeline: p\ncheckout: { depth: 0, sparse: [src/], submodules: recursive, large_files: true }\nsteps: { s: { image: "+okImage+", run: x } }\n")
		want := Checkout{Enabled: true, Depth: 0, Sparse: []string{"src/"}, Submodules: SubmodulesRecursive, LargeFiles: true}
		if d.Checkout.Enabled != want.Enabled || d.Checkout.Depth != 0 || d.Checkout.Submodules != want.Submodules || !d.Checkout.LargeFiles || len(d.Checkout.Sparse) != 1 {
			t.Fatalf("got %+v", d.Checkout)
		}
		off := valid(t, "pipeline: p\ncheckout: false\nsteps: { s: { image: "+okImage+", run: x } }\n")
		if off.Checkout.Enabled || off.Checkout.Depth != 1 {
			t.Fatalf("got %+v", off.Checkout)
		}
		def := valid(t, step("image: "+okImage+"\nrun: x"))
		if !def.Checkout.Enabled || def.Checkout.Depth != 1 || def.Checkout.Submodules != SubmodulesOff {
			t.Fatalf("the clone is not shallow by default: %+v", def.Checkout)
		}
	})
}

func TestTheDefinitionHasItsTriggers(t *testing.T) {
	t.Run("a pull request with nothing in it matches every pull request", func(t *testing.T) {
		d := valid(t, "pipeline: p\non:\n  push: { tags: [\"v*\"] }\n  pull_request:\nsteps: { s: { image: "+okImage+", run: x } }\n")
		if d.On.Push == nil || len(d.On.Push.Branches) != 0 || len(d.On.Push.Tags) != 1 || d.On.PullRequest == nil || len(d.On.PullRequest.Into) != 0 {
			t.Fatalf("got %+v", d.On)
		}
	})
	t.Run("no on means a pipeline started by hand", func(t *testing.T) {
		d := valid(t, step("image: "+okImage+"\nrun: x"))
		if d.On.Push != nil || d.On.PullRequest != nil {
			t.Fatalf("got %+v", d.On)
		}
	})
}

func TestResultErrorIsProblems(t *testing.T) {
	r := parseText("pipeline: a\nsteps: {}\n")
	var ps Problems
	if !errors.As(r.Err(), &ps) || len(ps) != 1 {
		t.Fatalf("got %v", r.Err())
	}
	if r.Definition != nil {
		t.Fatal("a definition came with an error")
	}
	if ok := parseText(step("image: " + okImage + "\nrun: x")); ok.Err() != nil {
		t.Fatalf("got %v", ok.Err())
	}
}

func TestPathKey(t *testing.T) {
	cases := []struct {
		path string
		key  string
		ok   bool
	}{
		{".launchway/pipeline.yaml", "", true},
		{".launchway/pipelines/nightly.yaml", "nightly", true},
		{".launchway/pipelines/release-2.yaml", "release-2", true},
		{".launchway/pipelines/Bad_Name.yaml", "", false},
		{".launchway/pipelines/sub/x.yaml", "", false},
		{".launchway/pipelines/x.yml", "", false},
		{".launchway/other.yaml", "", false},
		{"pipeline.yaml", "", false},
	}
	for _, c := range cases {
		if key, ok := PathKey(c.path); key != c.key || ok != c.ok {
			t.Errorf("PathKey(%q) = %q, %v; want %q, %v", c.path, key, ok, c.key, c.ok)
		}
	}
}

// Found by the fuzz test: a carriage return alone ends a line for the YAML reader, so it must for the
// positions and the marked excerpt too.
func TestCarriageReturnsCountAsLineBreaks(t *testing.T) {
	r := Parse([]byte("\"\r\r0"), Options{File: DefaultPath})
	if len(r.Problems) != 1 || r.Problems[0].Code != CodeSyntax || r.Problems[0].Line < 1 || r.Problems[0].Line > 3 {
		t.Fatalf("got %v", r.Problems)
	}
	_ = r.Problems.Format([]byte("\"\r\r0"))
	for _, nl := range []string{"\r\n", "\r", "\n", "\u2028"} {
		src := strings.Join([]string{"pipeline: p", "steps:", "  s:", "    image: " + okImage, "    run: |", "      echo ghp_" + strings.Repeat("aB3", 12), ""}, nl)
		r := Parse([]byte(src), Options{File: DefaultPath})
		if len(r.Problems) != 1 || r.Problems[0].Line != 6 || r.Problems[0].Column != 12 {
			t.Errorf("line ends %q: got %v", nl, r.Problems)
		}
	}
}

func TestAPushTriggerWithNoListStartsForEveryBranch(t *testing.T) {
	cases := []struct {
		name, body                    string
		all                           bool
		branches, tags, paths, ignore int
	}{
		{"an empty mapping", "push: {}", true, 0, 0, 0, 0},
		{"nothing", "push:", true, 0, 0, 0, 0},
		{"only a path filter", "push:\n    paths: [src/]", true, 0, 0, 1, 0},
		{"only a path to ignore", "push:\n    paths_ignore: [docs/]", true, 0, 0, 0, 1},
		{"branches narrow it", "push: { branches: [main] }", false, 1, 0, 0, 0},
		{"tags narrow it, and no branch starts it", "push: { tags: [\"v*\"] }", false, 0, 1, 0, 0},
		{"branches and tags", "push: { branches: [main], tags: [\"v*\"] }", false, 1, 1, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := valid(t, "pipeline: p\non:\n  "+c.body+"\nsteps: { s: { image: "+okImage+", run: x } }\n")
			push := d.On.Push
			if push == nil || push.AllBranches != c.all || len(push.Branches) != c.branches || len(push.Tags) != c.tags || len(push.Paths) != c.paths || len(push.PathsIgnore) != c.ignore {
				t.Fatalf("got %+v", push)
			}
		})
	}
}

func TestTheDefaultFileIsNamedDefault(t *testing.T) {
	body := "steps: { s: { image: " + okImage + ", run: x } }\n"
	if d := valid(t, body); d.Name != "default" {
		t.Fatalf("got %q", d.Name)
	}
	if d := valid(t, "pipeline: build\n"+body); d.Name != "build" {
		t.Fatalf("a name the file writes is kept: %q", d.Name)
	}
	other := Parse([]byte(body), Options{File: ".launchway/pipelines/nightly.yaml", Key: "nightly"})
	if other.Definition == nil || other.Definition.Name != "nightly" {
		t.Fatalf("another file takes its key: %v", other.Problems)
	}
	if bad := Parse([]byte(body), Options{File: "x", Key: "Bad_Key"}); bad.Definition != nil {
		t.Fatal("a key that is not a name was accepted")
	}
}

// A key the format does not have names the key to write.
func TestAKeyOfAnotherFormNamesTheKeyToWrite(t *testing.T) {
	cases := []struct{ name, src, old, current string }{
		{"runner at the top", "pipeline: p\nrunner: { pool: a }\nsteps: { s: { image: " + okImage + ", run: x } }\n", "runner", "station"},
		{"runner in a step", step("image: " + okImage + "\nrun: x\nrunner: a"), "runner", "station"},
		{"params at the top", "pipeline: p\nparams: {}\nsteps: { s: { image: " + okImage + ", run: x } }\n", "params", "inputs"},
		{"params in a step", step("image: " + okImage + "\nrun: x\nparams: {}"), "params", "inputs"},
		{"skip at the top", "pipeline: p\nskip: [a]\nsteps: { s: { image: " + okImage + ", run: x } }\n", "skip", "change"},
		{"extend in a step", step("image: " + okImage + "\nrun: x\nextend: []"), "extend", "change"},
		{"replace in a step", step("image: " + okImage + "\nrun: x\nreplace: {}"), "replace", "change"},
		{"stages in a step", step("image: " + okImage + "\nrun: x\nstages: {}"), "stages", "change"},
		{"fetch in a step", step("image: " + okImage + "\nrun: x\nfetch: []"), "fetch", "outputs"},
		{"shell in a step", step("image: " + okImage + "\nrun: x\nshell: python"), "shell", "interpreter"},
		{"history in checkout", "pipeline: p\ncheckout: { history: full }\nsteps: { s: { image: " + okImage + ", run: x } }\n", "history", "depth"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := parseText(c.src)
			for _, p := range r.Problems {
				if p.Code == CodeUnknownKey && strings.HasSuffix(p.Path, "."+c.old) || p.Path == c.old {
					if p.Suggestion != `did you mean "`+c.current+`"?` {
						t.Fatalf("got suggestion %q", p.Suggestion)
					}
					return
				}
			}
			t.Fatalf("no problem for %s:\n%s", c.old, r.Problems.Format([]byte(c.src)))
		})
	}
}

// The keys of the accepted form are reserved: they are refused as not supported yet, not as unknown.
func TestTheAcceptedKeysOfLaterSlicesAreReserved(t *testing.T) {
	for _, c := range []struct{ body, path string }{
		{"interpreter: python3", "steps.s.interpreter"},
		{"split: { into: 8, tests: \"t/**\" }", "steps.s.split"},
		{"change: { a: skip }", "steps.s.change"},
		{"add: {}", "steps.s.add"},
		{"include: []", "steps.s.include"},
		{"exclude: []", "steps.s.exclude"},
	} {
		r := parseText(step("image: " + okImage + "\nrun: x\n" + c.body))
		if !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Code == CodeNotYet && p.Path == c.path }) {
			t.Errorf("%s:\n%s", c.body, r.Problems.Format([]byte(c.body)))
		}
	}
	if r := parseText(step("image: " + okImage + "\nrun: x\nadd: {}")); len(r.Problems) != 1 || strings.Contains(r.Problems[0].Message, "combinations") || !strings.Contains(r.Problems[0].Message, "to a template") {
		t.Errorf("add names two things: %v", r.Problems)
	}
	r := parseText("pipeline: p\nchange: {}\nadd: {}\nsteps: { s: { image: " + okImage + ", run: x } }\n")
	if len(r.Problems) != 2 || r.Problems[0].Code != CodeNotYet || r.Problems[1].Code != CodeNotYet {
		t.Fatalf("got %v", r.Problems)
	}
}

func TestCheckoutNoneNamesTheKeyToWrite(t *testing.T) {
	expect(t, "pipeline: p\ncheckout: ‹none\nsteps: { s: { image: "+okImage+", run: x } }\n",
		want{code: CodeValue, path: "checkout", msg: "write checkout: false"})
}

func TestLongInlineCommandsGetAWarning(t *testing.T) {
	lines := func(n int) string {
		var b strings.Builder
		b.WriteString("run: |\n")
		for i := 0; i < n; i++ {
			b.WriteString("  echo line\n")
			if i%3 == 0 {
				b.WriteString("\n") // blank lines are not counted
			}
		}
		return "image: " + okImage + "\n" + b.String()
	}
	if r := parseText(step(lines(10))); len(r.Problems) != 0 {
		t.Fatalf("ten lines: %v", r.Problems)
	}
	r := parseText(step(lines(11)))
	if len(r.Problems) != 1 || r.Problems[0].Code != CodeInlineLong || r.Problems[0].Severity != SeverityWarning || r.Definition == nil ||
		!strings.Contains(r.Problems[0].Message, `the step "s" runs 11 lines`) || r.Problems[0].Path != "steps.s.run" {
		t.Fatalf("eleven lines: %v", r.Problems)
	}
	// an Organization may tighten the limit
	tight := Parse([]byte(step(lines(4))), Options{File: DefaultPath, Limits: Limits{InlineLines: 3}})
	if len(tight.Problems) != 1 || tight.Problems[0].Code != CodeInlineLong {
		t.Fatalf("got %v", tight.Problems)
	}
}

// A trigger that starts nothing yet is said when the file is read, at its key, and does not make the file invalid.
func TestAPullRequestTriggerSaysThatItStartsNothingYet(t *testing.T) {
	for _, src := range []string{"on:\n  push: {}\n  pull_request: {}\n", "on:\n  push: {}\n  pull_request:\n    into: [main]\n"} {
		r := parseText("pipeline: a\n" + src + "steps: { s: { image: " + okImage + ", run: x } }\n")
		if r.Definition == nil || r.Definition.On.PullRequest == nil || len(r.Problems) != 1 {
			t.Fatalf("got %+v %v", r.Definition, r.Problems)
		}
		if p := r.Problems[0]; p.Code != CodeNotStarted || p.Severity != SeverityWarning || p.Path != "on.pull_request" || p.Line != 4 || p.Message != "pull requests do not start runs yet" {
			t.Errorf("the warning: %+v", p)
		}
	}
	if r := parseText("pipeline: a\non: { push: {} }\nsteps: { s: { image: " + okImage + ", run: x } }\n"); len(r.Problems) != 0 {
		t.Errorf("a file without the trigger: %v", r.Problems)
	}
}
