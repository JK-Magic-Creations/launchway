package toggles_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
)

// stateOn is a state that is on, serves true, and names the prerequisites (toggles that must serve true) given.
func stateOn(prerequisites ...string) string {
	list := make([]string, 0, len(prerequisites))
	for _, p := range prerequisites {
		list = append(list, fmt.Sprintf(`{"toggle":%q,"value":true}`, p))
	}
	return `{"on":true,"off_value":false,"prerequisites":[` + strings.Join(list, ",") + `],"fallthrough":{"value":true}}`
}

const stateOff = `{"on":false,"off_value":false,"fallthrough":{"value":false}}`

// put sets the state of a toggle in an environment as the token, by the route given ("" for the ordinary one, "/protected" for the
// protected one), against the version it reads first, and holds the answer to the status.
func (s *server) put(t *testing.T, token string, want int, what, key, env, route, state string) answer {
	t.Helper()
	path := "/toggles/" + key + "/environments/" + env
	cur := s.callAs(t, token, "acme", "GET", path, "")
	return s.statusAs(t, token, want, what, "PUT", path+route, state, "If-Match", cur.etag)
}

// archive archives the toggle against the version it reads first.
func (s *server) archive(t *testing.T, want int, what, key string) answer {
	t.Helper()
	cur := s.status(t, 200, "read "+key, "GET", "/toggles/"+key, "")
	return s.status(t, want, what, "POST", "/toggles/"+key+"/archive", "{}", "If-Match", cur.etag)
}

// A toggle that is on in a production-like environment is not archived until a decision turns it off: archiving would change what
// production serves. A kill switch is turned off by the ordinary route, so the refusal never keeps it from being thrown; archived, it
// answers its safe value, and another toggle answers as one that is not there.
func TestAToggleThatIsOnInProductionIsNotArchivedUntilItIsTurnedOff(t *testing.T) {
	s := newServer(t)
	s.make(t, "checkout-redesign", "", "boolean", "")
	s.make(t, "payments-kill", "kill", "boolean", "false")
	s.put(t, "owner", 200, "on in staging", "checkout-redesign", "staging", "", stateOn())
	s.put(t, "owner", 200, "on in production", "checkout-redesign", "production", "/protected", stateOn())
	got := s.archive(t, 422, "archive a toggle that is on in production", "checkout-redesign")
	if detail := text(got.body, "detail"); !strings.Contains(detail, "protected route") || !strings.Contains(detail, "production") {
		t.Errorf("the refusal says what to do and where: %v", got.body)
	}
	if read := s.status(t, 200, "read", "GET", "/toggles/checkout-redesign", ""); !no(read.body["archived"]) {
		t.Errorf("the toggle was archived anyway: %v", read.body)
	}
	if f := s.facts("toggles.toggle_archived"); len(f) != 0 {
		t.Errorf("a refused archive is no entry: %v", f)
	}
	s.put(t, "developer", 422, "a developer turns it off by the ordinary route", "checkout-redesign", "production", "", stateOff)
	s.put(t, "owner", 200, "a decision turns it off", "checkout-redesign", "production", "/protected", stateOff)
	s.archive(t, 200, "archive once it is off in production", "checkout-redesign")

	s.put(t, "owner", 200, "the kill switch on in production", "payments-kill", "production", "/protected", `{"on":true,"off_value":false,"fallthrough":{"value":true}}`)
	s.archive(t, 422, "archive a kill switch that is on in production", "payments-kill")
	s.put(t, "developer", 200, "a developer throws the kill switch", "payments-kill", "production", "", `{"on":false,"off_value":false,"fallthrough":{"value":true}}`)
	s.archive(t, 200, "archive the kill switch once it is off", "payments-kill")

	if got := s.ask(t, 200, "an archived kill switch", "production", "payments-kill", ""); !no(got.body["value"]) || text(got.body, "reason") != eval.ReasonOff || text(got.body, "why") != eval.WhyArchived {
		t.Errorf("an archived kill switch serves its safe value: %v", got.body)
	}
	if got := s.ask(t, 200, "an archived release toggle", "staging", "checkout-redesign", ""); text(got.body, "reason") != eval.ReasonNotFound || got.body["value"] != nil {
		t.Errorf("an archived release toggle answers as one that is not there: %v", got.body)
	}
}

// A toggle that a live toggle names as a prerequisite in a production-like environment is not archived, even when the toggle that names it
// is off there; one named only in an environment that is not production-like, or only by an archived toggle, is.
func TestAToggleThatIsAPrerequisiteInProductionIsNotArchived(t *testing.T) {
	s := newServer(t)
	for _, key := range []string{"beta", "gamma", "delta", "alpha"} {
		s.make(t, key, "", "boolean", "")
	}
	s.put(t, "owner", 200, "alpha names beta in production, off", "alpha", "production", "/protected", `{"on":false,"off_value":false,"prerequisites":[{"toggle":"beta","value":true}],"fallthrough":{"value":true}}`)
	s.put(t, "owner", 200, "alpha names gamma in staging", "alpha", "staging", "", stateOn("gamma"))
	if got := s.archive(t, 422, "archive beta, a prerequisite in production", "beta"); !strings.Contains(text(got.body, "detail"), "alpha") {
		t.Errorf("the refusal names the toggle that needs it: %v", got.body)
	}
	s.archive(t, 200, "archive gamma, a prerequisite in staging only", "gamma")
	s.put(t, "owner", 200, "alpha drops beta in production", "alpha", "production", "/protected", stateOff)
	s.archive(t, 200, "archive beta once nothing names it", "beta")
	s.put(t, "owner", 200, "delta is named by an archived toggle", "delta", "production", "/protected", stateOff)
	s.put(t, "owner", 200, "alpha names delta in production", "alpha", "production", "/protected", `{"on":false,"off_value":false,"prerequisites":[{"toggle":"delta","value":true}],"fallthrough":{"value":true}}`)
	s.status(t, 422, "delta cannot go while alpha names it", "POST", "/toggles/delta/archive", "{}", "If-Match", s.status(t, 200, "read delta", "GET", "/toggles/delta", "").etag)
	s.put(t, "owner", 200, "alpha is off in staging", "alpha", "staging", "", stateOff)
	s.put(t, "owner", 200, "alpha drops everything in production", "alpha", "production", "/protected", stateOff)
	s.archive(t, 200, "archive alpha", "alpha")
	s.archive(t, 200, "delta, named by nothing live", "delta")
}

// Two changes of states at once, each naming the other toggle as its prerequisite, cannot both be kept: exactly one is refused as a
// loop, and no loop is stored.
func TestTwoChangesThatWouldMakeALoopOfPrerequisitesAreNotBothKept(t *testing.T) {
	s := newServer(t)
	const pairs = 12
	type pair struct{ a, b, etagA, etagB string }
	all := make([]pair, 0, pairs)
	for i := range pairs {
		p := pair{a: fmt.Sprintf("left-%d", i), b: fmt.Sprintf("right-%d", i)}
		s.make(t, p.a, "", "boolean", "")
		s.make(t, p.b, "", "boolean", "")
		p.etagA = s.status(t, 200, "read", "GET", "/toggles/"+p.a+"/environments/dev", "").etag
		p.etagB = s.status(t, 200, "read", "GET", "/toggles/"+p.b+"/environments/dev", "").etag
		all = append(all, p)
	}
	statuses := make([][2]int, pairs)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, p := range all {
		for side, set := range []struct{ key, etag, names string }{{p.a, p.etagA, p.b}, {p.b, p.etagB, p.a}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				statuses[i][side] = s.callAs(t, "owner", "acme", "PUT", "/toggles/"+set.key+"/environments/dev", stateOn(set.names), "If-Match", set.etag).status
			}()
		}
	}
	close(start)
	wg.Wait()
	for i, p := range all {
		ok, refused := 0, 0
		for _, code := range statuses[i] {
			switch code {
			case 200:
				ok++
			case 422:
				refused++
			}
		}
		if ok != 1 || refused != 1 {
			t.Errorf("pair %d: the answers were %v, want one change kept and one refused as a loop", i, statuses[i])
		}
		kept := 0
		for _, key := range []string{p.a, p.b} {
			if got := s.status(t, 200, "read "+key, "GET", "/toggles/"+key+"/environments/dev", ""); yes(got.body["on"]) {
				kept++
			}
		}
		if kept != 1 {
			t.Errorf("pair %d: %d states with a prerequisite are stored, want 1", i, kept)
		}
	}
}

// Creations of toggles at once cannot pass the Organization's limit.
func TestCreationsAtOnceCannotPassTheLimitOfToggles(t *testing.T) {
	s := newServer(t)
	const limit, askers = 3, 14
	if err := s.cell.SetModuleSetting(t.Context(), s.acme.Organization(), toggles.Name, toggles.SettingMaxToggles, fmt.Sprint(limit)); err != nil {
		t.Fatal(err)
	}
	other := s.project(t, "payments")
	codes := make([]int, askers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range askers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			prefix := ""
			if i%2 == 1 {
				prefix = other.String() + "@"
			}
			codes[i] = s.callAs(t, "owner", "acme", "POST", prefix+"/toggles", fmt.Sprintf(`{"key":"toggle-%d","type":"boolean"}`, i)).status
		}()
	}
	close(start)
	wg.Wait()
	made, refused := 0, 0
	for _, code := range codes {
		switch code {
		case 201:
			made++
		case 422:
			refused++
		}
	}
	if made != limit || refused != askers-limit {
		t.Errorf("the answers were %v: %d made and %d refused, want %d and %d", codes, made, refused, limit, askers-limit)
	}
	if got := s.status(t, 200, "the list across the Projects", "GET", "all@/toggles", ""); len(listed(got.body)) != limit {
		t.Errorf("the Organization holds %d toggles, want %d", len(listed(got.body)), limit)
	}
}

// A toggle belongs to a Project: its key is its own in it, the lists are of a Project or of the Organization across its Projects, a
// Project that is not there or is archived takes no toggle, and the limit counts them all.
// The list across the Projects of an Organization is in key order and then Project order, and holds nothing of another Organization.
func TestTheOrganizationListsItsTogglesAcrossItsProjects(t *testing.T) {
	s := newServer(t)
	payments := s.project(t, "payments")
	in := payments.String() + "@"
	s.make(t, "checkout-redesign", "", "boolean", "")
	s.status(t, 201, "the same key in another Project", "POST", in+"/toggles", `{"key":"checkout-redesign","type":"boolean"}`)
	s.status(t, 201, "a second key there", "POST", in+"/toggles", `{"key":"dark-mode","type":"boolean"}`)
	var seen []string
	next := ""
	for range 5 {
		more := ""
		if next != "" {
			more = "&cursor=" + url.QueryEscape(next)
		}
		got := s.status(t, 200, "across the Projects", "GET", "all@/toggles?limit=1"+more, "")
		for _, item := range listed(got.body) {
			m, ok := item.(map[string]any)
			if !ok {
				t.Fatalf("an item: %v", item)
			}
			seen = append(seen, text(m, "key")+"@"+text(m, "project_id"))
		}
		if next = text(got.body, "next_cursor"); next == "" {
			break
		}
	}
	first, second := s.defaultProject("acme").String(), payments.String()
	if second < first {
		first, second = second, first
	}
	want := []string{"checkout-redesign@" + first, "checkout-redesign@" + second, "dark-mode@" + payments.String()}
	if strings.Join(seen, " ") != strings.Join(want, " ") {
		t.Errorf("the list across the Projects is %v, want %v: by key, then by Project", seen, want)
	}
	if got := s.callAs(t, "owner", "globex", "GET", "all@/toggles", ""); len(listed(got.body)) != 0 {
		t.Errorf("another Organization lists %v", got.body)
	}

}

func TestAToggleBelongsToAProject(t *testing.T) {
	s := newServer(t)
	payments := s.project(t, "payments")
	in := payments.String() + "@"
	s.make(t, "checkout-redesign", "", "boolean", "")
	if got := s.status(t, 201, "the same key in another Project", "POST", in+"/toggles", `{"key":"checkout-redesign","type":"boolean"}`); text(got.body, "project_id") != payments.String() {
		t.Errorf("a toggle says its Project: %v", got.body)
	}
	s.status(t, 201, "a second key there", "POST", in+"/toggles", `{"key":"dark-mode","type":"boolean"}`)
	s.status(t, 409, "the same key in the same Project", "POST", in+"/toggles", `{"key":"dark-mode","type":"boolean"}`)
	s.status(t, 404, "a toggle of one Project asked for in another", "GET", "/toggles/dark-mode/environments/dev", "")
	s.status(t, 404, "a toggle read in the Project that does not hold it", "GET", "/toggles/dark-mode", "")
	s.status(t, 404, "a Project that is not there", "POST", uuid.NewString()+"@/toggles", `{"key":"x1","type":"boolean"}`)

	page := s.status(t, 200, "one Project", "GET", in+"/toggles?limit=1", "")
	if keyAt(page.body, 0) != "checkout-redesign" || text(page.body, "next_cursor") == "" {
		t.Errorf("the first page of the Project: %v", page.body)
	}
	if rest := s.status(t, 200, "the rest", "GET", in+"/toggles?limit=1&cursor="+url.QueryEscape(text(page.body, "next_cursor")), ""); keyAt(rest.body, 0) != "dark-mode" {
		t.Errorf("the second page of the Project: %v", rest.body)
	}
	s.ask(t, 200, "evaluated in the default Project", "dev", "checkout-redesign", "")
	s.put(t, "owner", 200, "on in the default Project", "checkout-redesign", "dev", "", stateOn())
	if got := s.ask(t, 200, "evaluated in the default Project", "dev", "checkout-redesign", `[{"name":"key","value":"u"}]`); !yes(got.body["value"]) {
		t.Errorf("a state set in the default Project: %v", got.body)
	}
	if got := s.status(t, 200, "evaluated in the other Project", "POST", in+"/environments/dev/evaluate", `{"key":"checkout-redesign"}`); !no(got.body["value"]) || text(got.body, "reason") != eval.ReasonOff {
		t.Errorf("the same key in another Project is its own toggle: %v", got.body)
	}
	s.archiveProject(t, payments)
	s.status(t, 409, "an archived Project takes no new toggle", "POST", in+"/toggles", `{"key":"x2","type":"boolean"}`)
}

// archiveProject archives the Project of acme in the name of the owner.
func (s *server) archiveProject(t *testing.T, id uuid.UUID) {
	t.Helper()
	ctx := actortest.User(t.Context(), owner, uuid.New())
	archived := true
	err := s.rec.InOrg(ctx, s.acme, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := s.places.Update(ctx, tx, s.acme, id, projects.Change{Archived: &archived}, func(projects.Project) error { return nil })
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// An evaluation reads no more than the evaluator follows: a chain of prerequisites deeper than it follows is reported as too deep, a
// prerequisite that is not a live toggle as missing, and a chain that needs more evaluations than its budget as the error the evaluator
// gives for it.
func TestAnEvaluationIsBoundedAndSaysWhichBoundWasPassed(t *testing.T) {
	s := newServer(t)
	const length = eval.MaxPrerequisiteDepth + 4
	for i := length - 1; i >= 0; i-- {
		key := fmt.Sprintf("chain-%02d", i)
		s.make(t, key, "", "boolean", "")
		if i == length-1 {
			s.put(t, "owner", 200, "the end of the chain", key, "dev", "", stateOn())
			continue
		}
		s.put(t, "owner", 200, "a link of the chain", key, "dev", "", stateOn(fmt.Sprintf("chain-%02d", i+1)))
	}
	got := s.ask(t, 200, "a chain deeper than an evaluation follows", "dev", "chain-00", "")
	if text(got.body, "reason") != eval.ReasonPrerequisite || text(got.body, "why") != eval.WhyLoop || text(got.body, "prerequisite") != "chain-01" {
		t.Errorf("a chain that is too deep: %v", got.body)
	}
	if got = s.ask(t, 200, "a chain an evaluation follows", "dev", fmt.Sprintf("chain-%02d", length-eval.MaxPrerequisiteDepth), ""); !yes(got.body["value"]) {
		t.Errorf("a chain of ten that is followed: %v", got.body)
	}

	s.make(t, "needs-it", "", "boolean", "")
	s.make(t, "needed", "", "boolean", "")
	s.put(t, "owner", 200, "needs-it names needed", "needs-it", "dev", "", stateOn("needed"))
	s.archive(t, 200, "needed is archived where nothing in production needs it", "needed")
	if got = s.ask(t, 200, "a prerequisite that is gone", "dev", "needs-it", ""); text(got.body, "reason") != eval.ReasonPrerequisite || text(got.body, "why") != eval.WhyMissingPQ {
		t.Errorf("a missing prerequisite is reported as missing: %v", got.body)
	}
	s.wide(t)
}

// wide makes a toggle with ten prerequisites that each have ten of their own, which is more toggles than an evaluation may evaluate.
func (s *server) wide(t *testing.T) {
	t.Helper()
	var top []string
	for i := range 10 {
		mid := fmt.Sprintf("mid-%d", i)
		var leaves []string
		for j := range 10 {
			leaf := fmt.Sprintf("leaf-%d-%d", i, j)
			s.make(t, leaf, "", "boolean", "")
			s.put(t, "owner", 200, "a leaf", leaf, "dev", "", stateOn())
			leaves = append(leaves, leaf)
		}
		s.make(t, mid, "", "boolean", "")
		s.put(t, "owner", 200, "a middle toggle", mid, "dev", "", stateOn(leaves...))
		top = append(top, mid)
	}
	s.make(t, "wide-root", "", "boolean", "")
	s.put(t, "owner", 200, "the root", "wide-root", "dev", "", stateOn(top...))
	got := s.ask(t, 200, "more toggles than an evaluation may evaluate", "dev", "wide-root", "")
	if text(got.body, "reason") != eval.ReasonError || text(got.body, "why") != eval.WhyBudget {
		t.Errorf("a ruleset past the evaluation's budget: %v", got.body)
	}
}

// A kill switch that was never set is turned off by the ordinary route in production, from its resting state; the comparison does not
// care whether the rules of the state carry their ids.
func TestAKillSwitchIsTurnedOffFromItsRestingStateAndWithOrWithoutRuleIds(t *testing.T) {
	s := newServer(t)
	s.make(t, "payments-kill", "kill", "boolean", "false")
	s.put(t, "developer", 200, "off from the resting state", "payments-kill", "production", "", stateOff)
	if got := s.status(t, 200, "stored", "GET", "/toggles/payments-kill/environments/production", ""); !yes(got.body["stored"]) || !no(got.body["on"]) {
		t.Errorf("the kill switch, turned off from rest: %v", got.body)
	}

	rule := func(id string) string {
		if id != "" {
			id = `"id":"` + id + `",`
		}
		return `"rules":[{` + id + `"clauses":[{"attribute":"email","op":"suffix","values":["@example.com"]}],"serve":{"value":true}}]`
	}
	on := `{"on":true,"off_value":false,` + rule("") + `,"fallthrough":{"value":true}}`
	off := func(id string) string {
		return `{"on":false,"off_value":false,` + rule(id) + `,"fallthrough":{"value":true}}`
	}
	s.put(t, "owner", 200, "on, rules without ids", "payments-kill", "production", "/protected", on)
	s.put(t, "developer", 200, "off, rules without ids", "payments-kill", "production", "", off(""))
	s.put(t, "owner", 200, "on again", "payments-kill", "production", "/protected", on)
	s.put(t, "developer", 200, "off, rules with the ids the module gave", "payments-kill", "production", "", off("r1"))
	s.put(t, "owner", 200, "on again, once more", "payments-kill", "production", "/protected", on)
	s.put(t, "developer", 422, "off with another rule id is another change", "payments-kill", "production", "", off("mine"))
}

// A state belongs to the environment by its id: the ledger names both, and the state is not carried to another environment of the same name.
func TestAStateBelongsToTheEnvironmentByItsIdAndTheLedgerNamesBoth(t *testing.T) {
	s := newServer(t)
	s.make(t, "checkout-redesign", "", "boolean", "")
	got := s.put(t, "owner", 200, "set in staging", "checkout-redesign", "STAGING", "", stateOn())
	if text(got.body, "environment") != "staging" || text(got.body, "environment_id") != stubEnvironment("staging").String() {
		t.Errorf("the state names its environment: %v", got.body)
	}
	if f := s.facts("toggles.state_changed"); len(f) != 1 || f[0]["environment_id"] != stubEnvironment("staging").String() || f[0]["environment"] != "staging" {
		t.Errorf("the ledger names the environment and its id: %v", f)
	}
	if other := s.status(t, 200, "dev", "GET", "/toggles/checkout-redesign/environments/dev", ""); yes(other.body["stored"]) {
		t.Errorf("a state in another environment: %v", other.body)
	}
}
