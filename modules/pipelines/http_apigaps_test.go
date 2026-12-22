package pipelines_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A Flight is read over the wire by the number of its pipeline, by a caller who may only read, in the form the read by id gives; a number
// that is none, a number no Flight has and a pipeline that is not there are told apart only as the contract says (400 for what is not a
// number, 404 for what is not there).
func TestAFlightIsReadByItsNumberOverTheWire(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	s.pipeline(t, "billing", s.pool)
	var ids []string
	for _, path := range []string{"/pipelines/payments/flights", "/pipelines/payments/flights", "/pipelines/billing/flights"} {
		got, _ := s.send(t, "owner", "POST", path, `{}`)
		ids = append(ids, field(got.body, "id"))
	}
	for name, c := range map[string]struct {
		path string
		want int
		id   string
	}{
		"the second Flight of a pipeline":        {"/pipelines/payments/flights/by-number/2", 200, ids[1]},
		"number one of the other pipeline":       {"/pipelines/billing/flights/by-number/1", 200, ids[2]},
		"the pipeline's name in another case":    {"/pipelines/PAYMENTS/flights/by-number/1", 200, ids[0]},
		"a number no Flight has":                 {"/pipelines/payments/flights/by-number/3", 404, ""},
		"a pipeline that is not there":           {"/pipelines/nothing/flights/by-number/1", 404, ""},
		"zero":                                   {"/pipelines/payments/flights/by-number/0", 400, ""},
		"a number that is not one":               {"/pipelines/payments/flights/by-number/two", 400, ""},
		"a number past what the contract allows": {"/pipelines/payments/flights/by-number/99999999999999999999", 400, ""},
	} {
		got, _ := s.send(t, "maintainer", "GET", c.path, "")
		if got.status != c.want || c.id != "" && field(got.body, "id") != c.id {
			t.Errorf("%s: %d %v, want %d %s", name, got.status, got.body, c.want, c.id)
		}
	}
	byID, _ := s.send(t, "maintainer", "GET", "/flights/"+ids[1], "")
	byNumber, _ := s.send(t, "maintainer", "GET", "/pipelines/payments/flights/by-number/2", "")
	if fmt.Sprint(byID.body) != fmt.Sprint(byNumber.body) {
		t.Errorf("the read by number %v is not the read by id %v", byNumber.body, byID.body)
	}
}

// seedPushFlight writes a Flight a push started, as the push's job does, and answers its number.
func (s *flightServer) seedPushFlight(t *testing.T, pipeline uuid.UUID) int64 {
	t.Helper()
	var number int64
	if err := s.units.Do(actortest.User(t.Context(), person, uuid.New()), s.scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		q := pipelinesdb.New(u.Tx())
		if number, err = q.TakeFlightNumber(ctx, pipelinesdb.TakeFlightNumberParams{OrgID: u.Organization(), ID: uuid.New(), PipelineID: pipeline}); err != nil {
			return err
		}
		wait := "definition_pending"
		params := pipelinesdb.InsertTriggeredFlightParams{
			OrgID: u.Organization(), ID: uuid.New(), PipelineID: pipeline, Number: number, WaitReason: &wait, Ref: "main", StartedByKind: "person", StartedBy: person,
			DeadlineAt: fixedNow.Add(72 * time.Hour), TriggerEvent: new(uuid.UUID), TriggerCommit: new(string), TriggerRefKind: "branch", TriggerPush: new(uuid.UUID),
		}
		*params.TriggerEvent, *params.TriggerCommit, *params.TriggerPush = uuid.New(), strings.Repeat("a", 40), uuid.New()
		params.TriggerPushOrder.Int64, params.TriggerPushOrder.Valid = 1, true
		if _, err = q.InsertTriggeredFlight(ctx, params); err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: pipelines.KindFlightStarted, Target: entry.Ref{Kind: pipelines.TargetFlight, ID: params.ID},
			Facts: map[string]any{"flight": params.ID, "pipeline": pipeline, "number": number, "ref": "main"}})
	}); err != nil {
		t.Fatal(err)
	}
	return number
}

// A Flight says who started it and what started it: a push to the repository, or a person asking. Every list of Flights says so for each of
// its rows, the read by id and the read by number say so alike, and the one who started it is the id the Flight kept.
func TestAFlightSaysWhatStartedIt(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	made, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{}`)
	got, _ := s.send(t, "owner", "GET", "/pipelines/payments", "")
	pipeline := uuid.MustParse(field(got.body, "id"))
	pushed := s.seedPushFlight(t, pipeline)
	if again, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{}`); field(again.body, "trigger") != "manual" {
		t.Errorf("a Flight a person started: %v", again.body)
	}
	if field(made.body, "trigger") != "manual" {
		t.Errorf("the answer of a start: %v", made.body)
	}
	listed, _ := s.send(t, "maintainer", "GET", "/pipelines/payments/flights", "")
	triggers := map[string]string{}
	for _, it := range items(listed.body) {
		obj := asMap(it)
		by := asMap(obj["started_by"])
		if field(by, "kind") != "person" || field(by, "id") != person.String() {
			t.Errorf("started_by of Flight %v: %v", obj["number"], obj["started_by"])
		}
		triggers[fmt.Sprint(obj["number"])] = field(obj, "trigger")
	}
	if want := map[string]string{"1": "manual", fmt.Sprint(pushed): "push", "3": "manual"}; fmt.Sprint(triggers) != fmt.Sprint(want) {
		t.Errorf("what started each Flight of the list: %v, want %v", triggers, want)
	}
	for _, path := range []string{fmt.Sprintf("/pipelines/payments/flights/by-number/%d", pushed)} {
		one, _ := s.send(t, "maintainer", "GET", path, "")
		if field(one.body, "trigger") != "push" {
			t.Errorf("%s: %v", path, one.body)
		}
		byID, _ := s.send(t, "maintainer", "GET", "/flights/"+field(one.body, "id"), "")
		if field(byID.body, "trigger") != "push" {
			t.Errorf("the read by id of the Flight a push started: %v", byID.body)
		}
	}
}

// A pipeline says whether the caller may start a Flight of it, decided by the Authorizer as the start is: a caller who holds pipelines.run is
// told so on the read, on the list and on the answer of a creation; one who does not is told they may not.
func TestAPipelineSaysWhetherTheCallerMayRunIt(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	s.pipeline(t, "legacy", s.pool)
	canRun := func(a answer) string {
		can, ok := a.body["can"].(map[string]any)
		if !ok {
			return fmt.Sprintf("no can in %v", a.body)
		}
		return fmt.Sprint(can["run"])
	}
	for token, want := range map[string]string{"owner": "true", "maintainer": "false"} {
		one, _ := s.send(t, token, "GET", "/pipelines/payments", "")
		if one.status != 200 || canRun(one) != want {
			t.Errorf("%s reads the pipeline: %d, can.run %s, want %s", token, one.status, canRun(one), want)
		}
		listed, _ := s.send(t, token, "GET", "/pipelines", "")
		for _, it := range items(listed.body) {
			obj := asMap(it)
			if canRun(answer{body: obj}) != want {
				t.Errorf("%s lists %v: can.run %s, want %s", token, obj["name"], canRun(answer{body: obj}), want)
			}
		}
	}
	made, _ := s.send(t, "owner", "POST", "/pipelines", `{"name":"fresh","repository_url":"https://git.example.com/acme/fresh.git"}`)
	if made.status != 201 || canRun(made) != "true" {
		t.Errorf("the creation: %d %v", made.status, made.body)
	}
}

// An archived pipeline is shown to everyone as one they may not run, and the trash says nothing of what the caller may do.
func TestAnArchivedPipelineCannotBeRunAndTheTrashSaysNothingOfIt(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	s.pipeline(t, "legacy", s.pool)
	canRun := func(a answer) string { return fmt.Sprint(asMap(a.body["can"])["run"]) }
	_, header := s.send(t, "owner", "GET", "/pipelines/legacy", "")
	if archived, _ := s.sendWith(t, "owner", "POST", "/pipelines/legacy/archive", "", "If-Match", header.Get("ETag")); archived.status != 200 || canRun(archived) != "false" {
		t.Errorf("an archived pipeline: %d %v", archived.status, archived.body)
	}
	for _, token := range []string{"owner", "maintainer"} {
		if one, _ := s.send(t, token, "GET", "/pipelines/legacy", ""); canRun(one) != "false" {
			t.Errorf("%s reads an archived pipeline: can.run %s", token, canRun(one))
		}
	}
	_, header = s.send(t, "owner", "GET", "/pipelines/payments", "")
	if trashed, _ := s.sendWith(t, "owner", "DELETE", "/pipelines/payments", "", "If-Match", header.Get("ETag")); trashed.status != 200 {
		t.Fatalf("trash: %d %v", trashed.status, trashed.body)
	}
	listed, _ := s.send(t, "owner", "GET", "/pipelines/trash", "")
	if got := items(listed.body); len(got) != 1 {
		t.Fatalf("the trash: %v", listed.body)
	} else if obj := asMap(got[0]); obj["can"] != nil {
		t.Errorf("a pipeline of the trash says what the caller may do: %v", obj)
	}
}

// What the caller may run is asked of the same permission the start asks: the caller the Authorizer refuses is refused the start and shown
// that they may not run, and the one it allows is shown that they may and starts.
func TestWhatTheCallerIsShownIsWhatTheStartDecides(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	for token, c := range map[string]struct {
		may   bool
		start int
	}{"owner": {true, 201}, "maintainer": {false, 404}} {
		one, _ := s.send(t, token, "GET", "/pipelines/payments", "")
		can := asMap(one.body["can"])
		start, _ := s.send(t, token, "POST", "/pipelines/payments/flights", `{}`)
		if can["run"] != c.may || start.status != c.start {
			t.Errorf("%s: shown %v, start %d, want %v and %d", token, can["run"], start.status, c.may, c.start)
		}
	}
}

// A check answers the problems with their lines and columns, and the graph a Flight would run.
const checkedDefinition = `pipeline: payments
steps:
  build:
    image: registry.example.com/acme/builder:1
    run: make build
  lint:
    image: registry.example.com/acme/builder:1
    run: make lint
  test:
    image: registry.example.com/acme/builder:1
    run: make test
    needs: [build, lint]
`

func jsonString(s string) string {
	return fmt.Sprintf("%q", s)
}

func (s *flightServer) validate(t *testing.T, token, text string) answer {
	t.Helper()
	got, _ := s.send(t, token, "POST", "/pipelines/validate", `{"definition":`+jsonString(text)+`}`)
	return got
}

func namesOf(v any) []string {
	var out []string
	list := asList(v)
	for _, it := range list {
		switch x := it.(type) {
		case string:
			out = append(out, x)
		case map[string]any:
			out = append(out, field(x, "name"))
		}
	}
	return out
}

// A definition that reads is answered with the steps a Flight would make: the clone step first, the steps in the order of the file, what
// each needs, the stage it is in and the steps of each stage, which can run at once.
func TestAValidDefinitionIsAnsweredWithTheGraphAFlightWouldRun(t *testing.T) {
	s := newFlightServer(t)
	got := s.validate(t, "maintainer", checkedDefinition)
	graph := asMap(got.body["graph"])
	if got.status != 200 || !is(got.body, "valid", true) || field(got.body, "name") != "payments" || len(items2(got.body["problems"])) != 0 || graph == nil {
		t.Fatalf("a definition that reads: %d %v", got.status, got.body)
	}
	steps := asList(graph["steps"])
	if want := []string{"checkout", "build", "lint", "test"}; !slices.Equal(namesOf(steps), want) {
		t.Errorf("the steps: %v, want %v", namesOf(steps), want)
	}
	needs := map[string]string{}
	stage := map[string]string{}
	for _, it := range steps {
		obj := asMap(it)
		needs[field(obj, "name")], stage[field(obj, "name")] = fmt.Sprint(obj["needs"]), fmt.Sprint(obj["stage"])
	}
	if fmt.Sprint(needs) != "map[build:[checkout] checkout:[] lint:[checkout] test:[build lint]]" || fmt.Sprint(stage) != "map[build:2 checkout:1 lint:2 test:3]" {
		t.Errorf("needs %v, stages %v", needs, stage)
	}
	stages := asList(graph["stages"])
	var grouped []string
	for _, st := range stages {
		grouped = append(grouped, strings.Join(namesOf(st), "+"))
	}
	if want := []string{"checkout", "build+lint", "test"}; !slices.Equal(grouped, want) {
		t.Errorf("the stages: %v, want %v", grouped, want)
	}
	if first := asMap(steps[0]); field(first, "kind") != "checkout" {
		t.Errorf("the first step: %v", first)
	}
	if second := asMap(steps[1]); field(second, "kind") != "step" || field(second, "image") != "registry.example.com/acme/builder:1" {
		t.Errorf("an authored step: %v", second)
	}
}

func items2(v any) []any { return asList(v) }

// asMap and asList read a decoded JSON value as an object or a list, and as none when it is not one.
func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asList(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

// is says whether the field of the body is the boolean given, which a field that is absent or not a boolean is not.
func is(body map[string]any, key string, want bool) bool {
	v, ok := body[key].(bool)
	return ok && v == want
}

// A definition that does not read is answered with what is wrong, where, and in words, and no graph; a warning alone leaves it valid.
func TestAnInvalidDefinitionIsAnsweredWithItsProblemsAndNoGraph(t *testing.T) {
	s := newFlightServer(t)
	got := s.validate(t, "maintainer", "pipeline: payments\nsteps:\n  build:\n    image: registry.example.com/acme/builder:1\n    run: make\n    needs: [missing]\n")
	problems := items2(got.body["problems"])
	if got.status != 200 || !is(got.body, "valid", false) || got.body["graph"] != nil || len(problems) == 0 {
		t.Fatalf("a definition that does not read: %d %v", got.status, got.body)
	}
	first := asMap(problems[0])
	if field(first, "severity") != "error" || field(first, "code") != "needs_unknown" || first["line"] != float64(6) || first["column"] == nil || field(first, "message") == "" {
		t.Errorf("the problem: %v", first)
	}
	if got = s.validate(t, "maintainer", ""); got.status != 200 || !is(got.body, "valid", false) || len(items2(got.body["problems"])) == 0 {
		t.Errorf("an empty text: %d %v", got.status, got.body)
	}
}

// A check is a read: it takes the permission to read pipelines and no more, takes no Idempotency-Key, keeps nothing and starts nothing.
func TestACheckChangesNothingAndTakesNoKey(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	if got, _ := s.send(t, "maintainer", "POST", "/pipelines/validate", `{"definition":"x"}`); got.status != 200 {
		t.Errorf("a caller who may read: %d %v", got.status, got.body)
	}
	for _, bad := range []string{`{}`, `{"definition":"x","path":"/etc/passwd"}`, `{"definition":"x","pipeline":"no way"}`, `{"definition":"x","extra":1}`} {
		if got, _ := s.send(t, "owner", "POST", "/pipelines/validate", bad); got.status < 400 {
			t.Errorf("%s: %d %v", bad, got.status, got.body)
		}
	}
	if flights, _ := s.send(t, "owner", "GET", "/pipelines/payments/flights", ""); len(items(flights.body)) != 0 {
		t.Errorf("a check started a Flight: %v", flights.body)
	}
}

// The text a check is given may be as long as the longest file a Flight reads and no longer: the check and the planner agree to the byte.
func TestACheckAndThePlannerHoldATextToTheSameLength(t *testing.T) {
	s := newFlightServer(t)
	bound := pipelines.FileBound()
	padded := func(n int) string {
		return checkedDefinition + "#" + strings.Repeat("x", n-len(checkedDefinition)-2) + "\n"
	}
	for name, c := range map[string]struct {
		size  int
		valid bool
	}{"the longest file": {bound, true}, "one byte more": {bound + 1, false}} {
		text := padded(c.size)
		if len(text) != c.size {
			t.Fatalf("%s: the text is %d bytes, not %d", name, len(text), c.size)
		}
		got := s.validate(t, "maintainer", text)
		if got.status != 200 || !is(got.body, "valid", c.valid) {
			t.Errorf("a check of %s: %d %v", name, got.status, fmt.Sprint(got.body)[:min(300, len(fmt.Sprint(got.body)))])
		}
		result := pipelines.PlanResult{Outcome: "succeeded", Code: pipelines.CodeRead, Commit: strings.Repeat("a", 40), RefKind: pipelines.RefBranch, Definition: text}
		if planned := result.Check() == nil; planned != c.valid {
			t.Errorf("the planner holds %s to %v, the check to %v", name, planned, c.valid)
		}
	}
	long := s.validate(t, "maintainer", padded(bound+1))
	problems := items2(long.body["problems"])
	if first := asMap(problems[0]); field(first, "code") != "limit_exceeded" {
		t.Errorf("a text past the longest file: %v", long.body)
	}
	if got, _ := s.send(t, "maintainer", "POST", "/pipelines/validate", `{"definition":`+jsonString(strings.Repeat("x", 1<<20+1))+`}`); got.status != 413 {
		t.Errorf("a text past what the door allows: %d", got.status)
	}
}

// A check with a key is refused and stores nothing under it.
func TestACheckWithAnIdempotencyKeyIsRefused(t *testing.T) {
	s := newFlightServer(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.ts.URL+"/v1/organizations/acme/pipelines/validate", strings.NewReader(`{"definition":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer maintainer")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "check-key-1")
	res, err := s.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = res.Body.Close(); err != nil {
		t.Error(err)
	}
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a check with a key: %d", res.StatusCode)
	}
}
