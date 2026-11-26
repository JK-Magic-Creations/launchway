package legacy_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/expression"
	"github.com/jk-magic-creations/launchway/internal/expression/legacy"
)

// The events are shaped like the ones senders really make: a push, a pull
// request, a release, a bare webhook, and bodies that leave fields out or are
// not objects at all.
var recordedBodies = map[string]string{
	"push": `{"ref":"refs/heads/main","before":"0000","after":"abc123","repository":{"full_name":"acme/app","default_branch":"main","private":false},
		"pusher":{"name":"dev"},"head_commit":{"id":"abc123","message":"Fix the build\n\nlong text","author":{"name":"Dev One","email":"dev@example.test"}},
		"commits":[{"id":"abc123","added":["a.go"],"modified":[],"removed":[]},{"id":"def456","added":[],"modified":["b.go","c.go"],"removed":[]}]}`,
	"pull request": `{"action":"opened","number":42,"pull_request":{"title":"Add a thing","draft":false,"merged":false,"state":"open","head":{"ref":"feature/thing","sha":"def456"},
		"base":{"ref":"main"},"labels":[{"name":"ship"},{"name":"docs"}],"user":{"login":"dev"},"comments":0},"repository":{"full_name":"acme/app"}}`,
	"release": `{"action":"released","release":{"tag":"v1.4.0","draft":false,"prerelease":true,"n":3,"assets":[{"name":"a.zip"},{"name":"b.zip"}]},"env":"prod","labels":["ship","docs"]}`,
	"webhook": `{"event":"build.finished","id":"7","status":"failed","version":"2.10","count":"12","ratio":0.5,"tags":[],"meta":{},"note":"  Padded Text  ","none":null}`,
	"empty":   `{}`,
	"array":   `[1,"two",{"three":3},null]`,
	"text":    `"just text"`,
	"number":  `7`,
	"null":    `null`,
	"mixed":   `{"a":{"b":[{"c":"deep"}]},"n":"3","f":3,"t":"true","z":0,"s":"","l":["x",3,true]}`,
}

var recordedHeaders = map[string]string{"X-Event": "push", "Content-Type": "application/json"}

// forms has at least one expression for every form of the old language.
var forms = []string{
	// paths
	`body.release.tag`, `body.items[0].name`, `body.commits[1].modified[0]`, `body.a.b[0].c`, `body["release"]["tag"]`,
	`body["a.b"]`, `body.a["b.c"].d`, `body["x[0]"]`, `body.items[-1]`, `body.nothing.here`, `body.commits[9]`, `body.commits[-1]`, `body.release.tag.deeper`, `body`, `headers["X-Event"]`, `headers.X-Event`, `source`,
	// literals
	`"text"`, `'single'`, `12`, `1.5`, `-3`, `true`, `false`, `null`, `[1, "a", true, null]`, `[]`, `"quote\"s and \\ and \n"`,
	// comparison, text and numbers
	`body.action == "opened"`, `body.action != "opened"`, `body.number == 42`, `body.number != 42`, `body.n == "3"`, `body.n == 3`, `body.f == "3"`,
	`body.mixed == null`, `body.none == null`, `body.nothing == null`, `body.nothing != null`, `body.nothing == "x"`, `body.pull_request.draft == false`,
	`body.pull_request.draft == "false"`, `body.t == true`, `body.l == "x"`, `body.a == body.a`, `body.release.n == body.mixed`, `"3" == 3`, `body.s == ""`,
	`body.release.n > 2`, `body.release.n >= 3`, `body.release.n < 3`, `body.release.n <= 3`, `body.release.n > "10"`, `body.n > 2`, `body.n < "10"`,
	`body.version > "2.9"`, `body.version < "2.9"`, `body.nothing < 1`, `body.nothing >= body.nothing`, `body.action < "p"`, `body.count >= 12`,
	`1 < 2`, `"a" < "b"`, `body.ratio > 0.25 && body.ratio < 0.75`,
	// in, contains, startsWith, endsWith, glob
	`body.env in ["prod", "stage"]`, `body.env in []`, `body.release.n in [1, 2, 3]`, `body.nothing in [null]`, `body.n in [3]`, `body.env in body.labels`, `body.env in body`,
	`body.labels contains "ship"`, `body.labels contains "ghost"`, `body.labels contains null`, `body.note contains "Padded"`, `body.nothing contains "x"`,
	`body.release.n contains 3`, `body.release contains "x"`, `body.repository.full_name contains "acme/"`,
	`body.ref startsWith "refs/heads/"`, `body.ref startsWith "refs/tags/"`, `body.ref endsWith "main"`, `body.nothing startsWith "x"`, `body.ref startsWith body.nothing`, `body.f startsWith 3`,
	`body.ref glob "refs/heads/*"`, `body.pull_request.head.ref glob "feature/*"`, `body.release.tag glob "v2.*"`, `body.nothing glob "*"`, `body.ref glob "refs/[a-"`,
	// logic
	`body.action == "opened" && body.number == 42`, `body.action == "x" || body.number == 42`, `!body.pull_request.draft`, `!(body.action == "opened")`,
	`(body.env == "prod" || body.env == "stage") && body.action != "deleted"`, `!(!(body.number == 42))`, `body.action == "opened" && !body.pull_request.draft && body.pull_request.base.ref in ["main", "release"]`,
	`true && false`, `true || body.nothing`, `false && body.nothing`, `!body.nothing`, `body.action && true`,
	// functions
	`lower(body.note)`, `upper(body.env)`, `trim(body.note)`, `len(body.labels)`, `len(body.note)`, `len(body.nothing)`, `len(body)`, `len("héllo")`,
	`default(body.missing, "dev")`, `default(body.s, "empty")`, `default(body.env, "dev")`, `default(body.n, 0)`, `default(body.none, body.env)`,
	`join(body.labels, ",")`, `join(body.l, "-")`, `join(body.env, ",")`, `join(body.nothing, ",")`, `string(body.f)`, `string(body.ratio)`, `string(body.nothing)`,
	`string(body.labels)`, `string(body.release)`, `string(body.f == 3)`, `lower(body.env) == "prod"`, `upper(trim(body.note))`, `lower(headers["X-Event"]) == "push"`,
	`default(body.pull_request.head.ref, body.ref)`, `join([body.env, body.action], "/")`, `len(trim("  ab  "))`,
	// logic that meets a failure or a value that is not true or false: the old language reported each of these, and
	// so must the new ones (a missing flag is null, and null is not true or false)
	`body.draft || body.action == "opened"`, `body.pull_request.draft || body.action == "opened"`, `body.action == "opened" || body.draft`,
	`body.draft && body.action == "opened"`, `body.action == "opened" && body.draft`, `body.action == "x" && body.draft`, `body.action == "opened" || body.draft`,
	`body.env in "prod" || true`, `true || body.env in "prod"`, `false || body.env in "prod"`, `body.env in "prod" && false`, `false && body.env in "prod"`, `true && body.env in "prod"`,
	`body.ref glob "refs/[a-" || true`, `true || body.ref glob "refs/[a-"`, `false || body.ref glob "refs/[a-"`, `body.ref glob "refs/[a-" && false`,
	`!body.draft`, `!body.draft || true`, `true || !body.draft`, `!(body.draft || true)`, `(body.draft || true) && true`, `body.labels && true`, `true && body.labels`,
	`body.none || true`, `body.release.draft || body.release.prerelease`, `body.release.prerelease && !body.release.draft`, `lower(body.env) == "prod" || body.nothing`,
	`!!body.pull_request.draft`, `body.pull_request.draft || !body.pull_request.merged`, `body.number == 42 || body.draft`,
	// errors the old language reported, and the new ones must too
	`body.env in "prod"`, `body.env in body.nothing`, `nosuch.a`, `nosuch == 1`, `!"x"`, `lower(1, 2)`,
}

func TestConversionGivesTheSameAnswerOnRecordedEvents(t *testing.T) {
	env := expression.EventEnv
	for _, src := range forms {
		old, err := legacy.Parse(src)
		if err != nil {
			t.Fatalf("%s: the old language could not read it: %v", src, err)
		}
		celText, cerr := legacy.Convert(src, legacy.ToCELText)
		exprText, xerr := legacy.Convert(src, legacy.ToExprText)
		if cerr != nil || xerr != nil {
			t.Fatalf("%s: not converted: %v %v", src, cerr, xerr)
		}
		dec, derr := expression.CompileDecision(env, celText)
		val, verr := expression.CompileValue(env, exprText)
		for name, text := range recordedBodies {
			body, err := expression.ParseBody([]byte(text))
			if err != nil {
				t.Fatal(err)
			}
			h := map[string]any{}
			for k, v := range recordedHeaders {
				h[k] = v
			}
			vars := map[string]any{"body": body, "headers": h, "source": "hooks"}
			want, wantErr := old.Eval(vars)

			// The value, in expr.
			if verr != nil {
				if wantErr == nil {
					t.Errorf("%s -> %s does not compile in expr: %v", src, exprText, verr)
				}
			} else {
				got, gotErr := val.Evaluate(context.Background(), vars)
				switch {
				case wantErr != nil:
					if gotErr == nil {
						t.Errorf("[%s] %s -> %s: the old language failed (%v) and expr gave %#v", name, src, exprText, wantErr, got)
					}
				case gotErr != nil:
					t.Errorf("[%s] %s -> %s: expr failed: %v; the old language gave %#v", name, src, exprText, gotErr, want)
				case expression.Stringify(got) != expression.Stringify(want):
					t.Errorf("[%s] %s -> %s: expr gave %#v, the old language %#v", name, src, exprText, got, want)
				}
			}

			// The decision, in CEL, for what the old language answered with true or false.
			wantBool, isBool := want.(bool)
			if wantErr == nil && !isBool {
				continue
			}
			if derr != nil {
				if wantErr == nil {
					t.Errorf("%s -> %s does not compile in CEL: %v", src, celText, derr)
				}
				continue
			}
			got, gotErr := dec.Evaluate(context.Background(), vars)
			switch {
			case wantErr != nil:
				if gotErr == nil {
					t.Errorf("[%s] %s -> %s: the old language failed (%v) and CEL said %v", name, src, celText, wantErr, got)
				}
			case gotErr != nil:
				t.Errorf("[%s] %s -> %s: CEL failed: %v; the old language said %v", name, src, celText, gotErr, wantBool)
			case got != wantBool:
				t.Errorf("[%s] %s -> %s: CEL said %v, the old language %v", name, src, celText, got, wantBool)
			}
		}
	}
}

func TestExpressionsThatCannotBeConvertedAreRefused(t *testing.T) {
	for _, src := range []string{``, `body.a ==`, `body.a == "x`, `foo(1)`, `(body.a`, `body.a @ 1`, strings.Repeat("a", legacy.MaxLength+1)} {
		_, err := legacy.Convert(src, legacy.ToCELText)
		if !errors.Is(err, legacy.ErrNotConvertible) {
			t.Errorf("%q: %v", src, err)
		}
	}
}

func TestConvertedTextReadsNaturally(t *testing.T) {
	for src, want := range map[string]string{
		`body.action == "opened"`:                          `at(body, "action") == "opened"`,
		`body.ref startsWith "refs/heads/" && !body.draft`: `(begins(at(body, "ref"), "refs/heads/") ? !at(body, "draft") : false)`,
		`body.n >= 3`:    `ge(at(body, "n"), 3.0)`,
		`string(body.n)`: `text(at(body, "n"))`,
	} {
		got, err := legacy.Convert(src, legacy.ToCELText)
		if err != nil || got != want {
			t.Errorf("%s -> %q, %v; want %q", src, got, err, want)
		}
	}
}
