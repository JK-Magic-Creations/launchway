package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const formPipeline = `
pipeline: deploy
on: { push: { branches: [main] } }
inputs:
  service:
    type: choice
    options: [api, web]
  version:
    type: choice
    options_from:
      source: depot.tags
      with:
        image: { expr: inputs.service }
        semver: "true"
  ticket:
    type: string
    pattern: '^[A-Z]+-[0-9]+$'
    message: 'Use a ticket such as OPS-12'
    min_length: 4
    max_length: 12
    when: inputs.service == "api"
  regions:
    type: choice
    multiple: true
    options: [east, west, north]
    min_items: 1
    max_items: 2
    default: [east]
  day:
    type: date
  note:
    type: string
    default_expr: 'upper(inputs.service)'
steps:
  build:
    image: alpine:3.22
    run: echo hi
`

func TestFormInputsParse(t *testing.T) {
	p := mustParse(t, formPipeline)
	v := p.Input("version")
	if v.OptionsFrom == nil || v.OptionsFrom.Source != SourceDepotTags || v.OptionsFrom.With["image"].Expr != "inputs.service" {
		t.Fatalf("options_from not read: %+v", v.OptionsFrom)
	}
	if got := v.DependsOn(); len(got) != 1 || got[0] != "service" {
		t.Fatalf("depends on %v", got)
	}
}

func TestFormInputsRefused(t *testing.T) {
	for name, c := range map[string]struct{ yaml, want string }{
		"unknown source": {"inputs:\n  a:\n    type: choice\n    options_from: { source: nope }", "the source is one of"},
		"missing param":  {"inputs:\n  a:\n    type: choice\n    options_from: { source: depot.tags }", "needs image"},
		"bad param":      {"inputs:\n  a:\n    type: choice\n    options_from: { source: git.tags, with: { image: x } }", "takes match, semver"},
		"both":           {"inputs:\n  a:\n    type: choice\n    options: [x]\n    options_from: { source: git.tags }", "not both"},
		"bad CEL":        {"inputs:\n  a:\n    type: string\n    when: 'inputs.b =='\n  b:\n    type: string", "CEL condition"},
		"unknown ref":    {"inputs:\n  a:\n    type: string\n    when: 'inputs.zzz == \"x\"'", "does not declare"},
		"cycle":          {"inputs:\n  a:\n    type: string\n    when: 'inputs.b == \"x\"'\n  b:\n    type: string\n    when: 'inputs.a == \"x\"'", "circle"},
		"message alone":  {"inputs:\n  a:\n    type: string\n    message: hi", "give a pattern"},
		"custom fixed":   {"inputs:\n  a:\n    type: choice\n    options: [x]\n    allow_custom: true", "options_from"},
		"lookup step":    {"inputs:\n  a:\n    type: choice\n    options_from: { source: lookup, with: { step: nope } }", "lookup step of this pipeline"},
	} {
		_, err := Parse([]byte("pipeline: p\non: { push: { branches: [main] } }\n" + c.yaml + "\nsteps:\n  s: { image: alpine, run: x }\n"))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want a problem containing %q, got %v", name, c.want, err)
		}
	}
}

func TestFormValidation(t *testing.T) {
	p := mustParse(t, formPipeline)
	vals, err := ResolveInputs(p, map[string]string{"service": "api", "ticket": "OPS-12", "regions": `["east","west"]`, "day": "2026-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	if vals["note"] != "API" {
		t.Fatalf("default_expr gave %q", vals["note"])
	}
	_, err = ResolveInputs(p, map[string]string{"service": "api", "ticket": "abcde", "regions": "[]", "day": "tomorrow"})
	var ie InputErrors
	if !errors.As(err, &ie) {
		t.Fatalf("want input errors, got %v", err)
	}
	for _, n := range []string{"ticket", "regions", "day"} {
		if ie[n] == "" {
			t.Errorf("no problem for %s: %v", n, ie)
		}
	}
	if ie["ticket"] != "Use a ticket such as OPS-12" {
		t.Errorf("the pattern message was not used: %q", ie["ticket"])
	}
	// A hidden input is not checked and takes its default.
	vals, err = ResolveInputs(p, map[string]string{"service": "web", "ticket": "nonsense!"})
	if err != nil || vals["ticket"] != "" {
		t.Fatalf("hidden ticket: %v %v", vals, err)
	}
	if err := CheckValues(p, vals); err != nil {
		t.Fatalf("CheckValues: %v", err)
	}
}

func fakeTags(calls *atomic.Int32) map[string]SourceFunc {
	return map[string]SourceFunc{
		SourceDepotTags: func(ctx context.Context, q SourceQuery) ([]Option, error) {
			calls.Add(1)
			if q.Params["image"] == "api" {
				return []Option{{Value: "v1.2.0", Label: "v1.2.0"}, {Value: "latest"}, {Value: "v1.10.0"}, {Value: "v1.2.0-rc1"}, {Value: "x\x00y"}}, nil
			}
			return []Option{{Value: "v9.0.0"}}, nil
		},
	}
}

func TestFormDependentOptions(t *testing.T) {
	p := mustParse(t, formPipeline)
	var calls atomic.Int32
	r := NewResolver(fakeTags(&calls))
	st := r.Form(context.Background(), p, Asker{User: "ann"}, FormRequest{Given: map[string]string{}})
	v := field(st, "version")
	if v.Options.Status != OptionsWaiting || v.Options.WaitingFor[0] != "service" {
		t.Fatalf("version should wait for service: %+v", v.Options)
	}
	st = r.Form(context.Background(), p, Asker{User: "ann"}, FormRequest{Given: map[string]string{"service": "api"}})
	v = field(st, "version")
	got := []string{}
	for _, o := range v.Options.Options {
		got = append(got, o.Value)
	}
	if strings.Join(got, ",") != "v1.10.0,v1.2.0,v1.2.0-rc1" {
		t.Fatalf("semver order: %v", got)
	}
	// A value that is not among the options of the new service is cleared.
	st = r.Form(context.Background(), p, Asker{User: "ann"}, FormRequest{Given: map[string]string{"service": "web", "version": "v1.2.0"}})
	v = field(st, "version")
	if v.Given || v.Value != "" || !strings.Contains(v.Cleared, "not available") {
		t.Fatalf("version should be cleared: %+v", v)
	}
	if f := field(st, "ticket"); f.Visible {
		t.Fatalf("ticket should be hidden for web")
	}
	if !st.Valid {
		t.Fatalf("nothing is required or wrong: %+v", st)
	}
}

func field(st *FormState, name string) FieldState {
	for _, f := range st.Fields {
		if f.Name == name {
			return f
		}
	}
	return FieldState{}
}

func TestResolverCacheSearchPagingAndBreaker(t *testing.T) {
	p := mustParse(t, formPipeline)
	var calls atomic.Int32
	now := time.Unix(1000, 0)
	r := NewResolver(fakeTags(&calls))
	r.Now = func() time.Time { return now }
	in := p.Input("version")
	typed := typedAnswers(p, map[string]string{"service": "api"})
	ans := map[string]string{"service": "api"}
	for range 3 {
		r.Options(context.Background(), in, ans, typed, Asker{User: "ann"}, Request{})
	}
	if calls.Load() != 1 {
		t.Fatalf("the source was asked %d times; the answer should be kept", calls.Load())
	}
	r.Options(context.Background(), in, ans, typed, Asker{User: "bob"}, Request{})
	if calls.Load() != 2 {
		t.Fatalf("a list must not be shared between people: %d calls", calls.Load())
	}
	l := r.Options(context.Background(), in, ans, typed, Asker{User: "ann"}, Request{Search: "RC", Limit: 1})
	if l.Total != 1 || l.Options[0].Value != "v1.2.0-rc1" {
		t.Fatalf("search: %+v", l)
	}
	l = r.Options(context.Background(), in, ans, typed, Asker{User: "ann"}, Request{Limit: 2})
	if len(l.Options) != 2 || l.Next != "2" || l.Total != 3 {
		t.Fatalf("paging: %+v", l)
	}
	now = now.Add(time.Minute)
	r.Options(context.Background(), in, ans, typed, Asker{User: "ann"}, Request{})
	if calls.Load() != 3 {
		t.Fatalf("an old answer should be asked again: %d", calls.Load())
	}

	var fails atomic.Int32
	bad := NewResolver(map[string]SourceFunc{SourceDepotTags: func(context.Context, SourceQuery) ([]Option, error) {
		fails.Add(1)
		return nil, errors.New("down")
	}})
	bad.Now = func() time.Time { return now }
	for i := range 6 {
		l = bad.Options(context.Background(), in, map[string]string{"service": string(rune('a' + i))}, typedAnswers(p, map[string]string{"service": "api"}), Asker{User: "ann"}, Request{})
		if l.Status != OptionsFailed {
			t.Fatalf("status %s", l.Status)
		}
	}
	if fails.Load() != breakAfter {
		t.Fatalf("a failing source was called %d times; it should be left alone after %d", fails.Load(), breakAfter)
	}
}

func TestCheckChoices(t *testing.T) {
	p := mustParse(t, formPipeline)
	var calls atomic.Int32
	r := NewResolver(fakeTags(&calls))
	errs := r.CheckChoices(context.Background(), p, map[string]string{"service": "api", "version": "v0.0.1"}, Asker{User: "ann"})
	if errs["version"] == "" {
		t.Fatalf("a version that is not an option should be refused: %v", errs)
	}
	if errs = r.CheckChoices(context.Background(), p, map[string]string{"service": "api", "version": "v1.2.0"}, Asker{User: "ann"}); errs != nil {
		t.Fatalf("a listed version: %v", errs)
	}
}

func TestLookupStepsAndInputStep(t *testing.T) {
	p := mustParse(t, `
pipeline: x
on: { push: { branches: [main] } }
inputs:
  cluster:
    type: choice
    options_from: { source: lookup, with: { step: clusters } }
steps:
  clusters:
    kind: lookup
    image: alpine:3.22
    run: 'echo options=["a","b"] >> "$LAUNCHWAY_OUTPUTS"'
  ask:
    kind: input
    message: Which version?
    approvers: { groups: [release] }
    timeout: 2h
    on_timeout: default
    inputs:
      version: { type: string, default: v1, pattern: '^v[0-9]+$' }
  go:
    image: alpine:3.22
    run: echo go
    needs: ask
`)
	b, err := Bind(p, map[string]string{}, BindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range b.Steps {
		if s.IsLookup() {
			t.Fatalf("a Flight must not run a lookup step")
		}
	}
	lp, err := LookupRun(p, "clusters")
	if err != nil || len(lp.Steps) != 1 || lp.Steps[0].Kind != "" || lp.Steps[0].Timeout.D() != DefaultLookupTimeout {
		t.Fatalf("lookup run: %+v %v", lp, err)
	}
	ask := p.Steps[1]
	if !ask.IsInput() || !ask.WaitsForPerson() {
		t.Fatal("not an input step")
	}
	if _, err := ask.Answers(map[string]string{"version": "latest"}); err == nil {
		t.Fatal("an answer that does not match the pattern must be refused")
	}
	if got, ok := ask.AnswersOnTimeout(); !ok || got["version"] != "v1" {
		t.Fatalf("defaults on timeout: %v %v", got, ok)
	}
	opts, err := ParseLookupOutput(`[{"value":"a","label":"A"},"b"]`)
	if err != nil || len(opts) != 2 || opts[1].Value != "b" {
		t.Fatalf("lookup output: %v %v", opts, err)
	}
	if _, err := ParseLookupOutput(`{"a":1}`); err == nil {
		t.Fatal("an object is not a list")
	}
}

func TestLookupReadsAndInputStepRules(t *testing.T) {
	for name, c := range map[string]struct{ yaml, want string }{
		"reads an unknown input":  {"steps:\n  l: { kind: lookup, image: x, run: x, reads: [nope] }\n", "does not declare"},
		"reads on a plain step":   {"steps:\n  l: { image: x, run: x, reads: [a] }\n", "only for lookup steps"},
		"lookup in an input step": {"steps:\n  l: { kind: lookup, image: x, run: x }\n  ask:\n    kind: input\n    message: m\n    inputs:\n      a: { type: choice, options_from: { source: lookup, with: { step: l } } }\n", "cannot use a lookup step"},
	} {
		_, err := Parse([]byte("pipeline: p\non: { push: { branches: [main] } }\ninputs:\n  a: { type: string }\n" + c.yaml))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q, got %v", name, c.want, err)
		}
	}
	p := mustParse(t, "pipeline: p\non: { push: { branches: [main] } }\ninputs:\n  a: { type: string }\n  b: { type: string }\nsteps:\n  l: { kind: lookup, image: x, run: x, reads: [a] }\n")
	got := LookupAnswers(p, p.Steps[0], map[string]string{"a": "1", "b": "2"})
	if len(got) != 1 || got["a"] != "1" {
		t.Fatalf("a lookup is given only what it reads: %v", got)
	}
}

func TestSubmitSeesWhoAsked(t *testing.T) {
	p := mustParse(t, "pipeline: p\non: { push: { branches: [main] } }\ninputs:\n  ticket: { type: string, when: 'me.user == \"ann\"', default: T-1 }\nsteps:\n  s: { image: x, run: x }\n")
	for who, want := range map[string]string{"ann": "given", "bob": "T-1"} {
		vals, _, err := ResolveInputsAs(WithAsker(context.Background(), Asker{User: who}), p, map[string]string{"ticket": "given"}, nil)
		if err != nil || vals["ticket"] != want {
			t.Errorf("%s: %v %v", who, vals, err)
		}
	}
}

func TestRefusalsDoNotTripTheBreaker(t *testing.T) {
	p := mustParse(t, formPipeline)
	r := NewResolver(map[string]SourceFunc{SourceDepotTags: func(context.Context, SourceQuery) ([]Option, error) {
		return nil, fmt.Errorf("%w: not for you", ErrRefused)
	}})
	for range 6 {
		l := r.Options(context.Background(), p.Input("version"), nil, typedAnswers(p, map[string]string{"service": "api"}), Asker{User: "x"}, Request{})
		if l.Message != "not for you" {
			t.Fatalf("message %q", l.Message)
		}
	}
	if len(r.broken) != 0 {
		t.Fatalf("a refusal counted as a failure: %v", r.broken)
	}
}

// A parsed pipeline is shared by every request that reads it, so reading an answer loosely (without
// requiring it) must not change the input it reads with, even for a moment: the race detector fails
// this test when two readers of one input overlap, and the input must still be required after.
func TestLooseReadingOfAnAnswerDoesNotChangeTheSharedInput(t *testing.T) {
	in := &Input{Name: "ticket", Type: InputString, Required: true}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				if _, msg := in.canonLoose(""); msg != "" {
					t.Errorf("an empty answer read loosely is refused: %s", msg)
					return
				}
				if _, msg := in.Canon(""); msg == "" {
					t.Error("a required input accepted an empty answer")
					return
				}
			}
		}()
	}
	wg.Wait()
	if !in.Required {
		t.Fatal("the input is no longer required after it was read loosely")
	}
}
