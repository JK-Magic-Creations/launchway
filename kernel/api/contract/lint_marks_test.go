package contract_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

const (
	readMark    = "      x-launchway-safety: read\n"
	changeMark  = "      x-launchway-safety: change\n      x-launchway-records: []\n      x-launchway-records-reason: \"a fixture of the contract tests that writes no entry\"\n"
	recordsLine = "      x-launchway-records: []\n      x-launchway-records-reason: \"a fixture of the contract tests that writes no entry\"\n"
)

// marked changes the things fragment once and returns what the lint finds, as "rule operation: message" lines.
func marked(t *testing.T, from, to string) []string {
	t.Helper()
	frag := things(t)
	text := strings.Replace(string(frag.Data), from, to, 1)
	if text == string(frag.Data) {
		t.Fatalf("the change of %q changed nothing", from)
	}
	doc, err := contract.Merge(core(t), contract.Fragment{Name: frag.Name, Unitless: true, Data: []byte(text)})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range doc.Lint() {
		out = append(out, f.Rule+" "+f.String())
	}
	return out
}

// found says whether a finding of the rule names the operation and holds the words.
func found(findings []string, rule, operation, words string) bool {
	for _, f := range findings {
		if strings.HasPrefix(f, rule+" ") && strings.Contains(f, operation+":") && strings.Contains(f, words) {
			return true
		}
	}
	return false
}

func TestTheFixturesPassTheMarksLint(t *testing.T) {
	doc, err := contract.Merge(core(t), things(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Lint(); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	for _, op := range doc.Operations() {
		if op.Safety == "" {
			t.Errorf("%s reads with no safety", op.ID)
		}
		if op.Safe() != op.Reads() {
			t.Errorf("%s: %s is %s", op.ID, op.Method, op.Safety)
		}
		if !op.Reads() && !op.RecordsDeclared {
			t.Errorf("%s does not declare what it records", op.ID)
		}
	}
}

func TestEveryOperationDeclaresItsSafety(t *testing.T) {
	if got := marked(t, readMark, ""); !found(got, "safety", "listThings", "is required") {
		t.Errorf("an operation with no safety: %v", got)
	}
	for _, bad := range []string{"safe", "Read", ""} {
		if got := marked(t, readMark, "      x-launchway-safety: \""+bad+"\"\n"); !found(got, "safety", "listThings", "is one of") {
			t.Errorf("the safety %q: %v", bad, got)
		}
	}
}

func TestAReadIsASafeMethodAndASafeMethodIsARead(t *testing.T) {
	if got := marked(t, readMark, "      x-launchway-safety: change\n"); !found(got, "safety", "listThings", "only reads") {
		t.Errorf("a GET that is a change: %v", got)
	}
	if got := marked(t, changeMark[:len("      x-launchway-safety: change\n")], "      x-launchway-safety: read\n"); !found(got, "safety", "createThing", "read only on a route") {
		t.Errorf("a POST that is a read: %v", got)
	}
}

func TestADeleteOrPurgeIsDestructiveOrADecision(t *testing.T) {
	post := "    post:\n      operationId: createThing"
	del := "    delete:\n      operationId: createThing"
	if got := marked(t, post, del); !found(got, "safety", "createThing", "a deletion or a purge") {
		t.Errorf("a deletion that is a change: %v", got)
	}
	for _, safety := range []string{"destructive", "decision"} {
		fixed := strings.Replace(string(things(t).Data), post, del, 1)
		fixed = strings.Replace(fixed, changeMark[:len("      x-launchway-safety: change\n")], "      x-launchway-safety: "+safety+"\n", 1)
		doc, err := contract.Merge(core(t), contract.Fragment{Name: "things", Data: []byte(fixed)})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range doc.Lint() {
			if f.Rule == "safety" {
				t.Errorf("a deletion that is %s: %s", safety, f)
			}
		}
	}
	if got := marked(t, "operationId: createThing", "operationId: purgeThing"); !found(got, "safety", "purgeThing", "a deletion or a purge") {
		t.Errorf("a purge that is a change: %v", got)
	}
}

func TestACeremonyStepIsAChange(t *testing.T) {
	frag := accessFragment(t)
	text := strings.Replace(string(frag.Data), "x-launchway-safety: change", "x-launchway-safety: decision", 1)
	if text == string(frag.Data) {
		t.Fatal("the fixture has no change to change")
	}
	frag.Data = []byte(text)
	doc, err := contract.Merge(core(t), things(t), frag)
	if err != nil {
		t.Fatal(err)
	}
	var ok bool
	for _, f := range doc.Lint() {
		ok = ok || (f.Rule == "safety" && strings.Contains(f.Message, "ceremony"))
	}
	if !ok {
		t.Errorf("a step of a ceremony that is a decision: %v", doc.Lint())
	}
}

func TestAHiddenToolNamesItsReason(t *testing.T) {
	const at = "      x-launchway-safety: read\n"
	reason := "it is the endpoint's own door, not a tool of its own"
	if got := marked(t, at, at+"      x-launchway-mcp: {expose: false}\n"); !found(got, "mcp", "listThings", "reason of at least 20") {
		t.Errorf("a hidden tool with no reason: %v", got)
	}
	if got := marked(t, at, at+"      x-launchway-mcp: {expose: false, reason: short}\n"); !found(got, "mcp", "listThings", "reason of at least 20") {
		t.Errorf("a hidden tool with a short reason: %v", got)
	}
	if got := marked(t, at, at+"      x-launchway-mcp: {expose: false, reason: \""+reason+"\", note: x}\n"); !found(got, "mcp", "listThings", "has the key note") {
		t.Errorf("a mark with another key: %v", got)
	}
	if got := marked(t, at, at+"      x-launchway-mcp: {expose: false, reason: \""+reason+"\"}\n"); len(got) != 0 {
		t.Errorf("a hidden tool with its reason: %v", got)
	}
	frag := things(t)
	text := strings.Replace(string(frag.Data), at, at+"      x-launchway-mcp: {expose: false, reason: \""+reason+"\"}\n", 1)
	doc, err := contract.Merge(core(t), contract.Fragment{Name: frag.Name, Unitless: true, Data: []byte(text)})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range doc.Operations() {
		if op.ID == "listThings" && (!op.MCPHidden || op.MCPReason != reason) {
			t.Errorf("the mark is read as hidden=%v reason=%q", op.MCPHidden, op.MCPReason)
		}
	}
}

func TestExposeTrueIsRefused(t *testing.T) {
	const at = "      x-launchway-safety: read\n"
	if got := marked(t, at, at+"      x-launchway-mcp: {expose: true, reason: \"asserting what is computed instead\"}\n"); !found(got, "mcp", "listThings", "expose: true is refused") {
		t.Errorf("expose true: %v", got)
	}
	if got := marked(t, at, at+"      x-launchway-mcp: true\n"); !found(got, "mcp", "listThings", "{expose: false, reason") {
		t.Errorf("a mark that is not an object: %v", got)
	}
}

func TestEveryChangeDeclaresWhatItRecords(t *testing.T) {
	if got := marked(t, recordsLine, ""); !found(got, "records", "createThing", "is required") {
		t.Errorf("a change with no records: %v", got)
	}
	if got := marked(t, "      x-launchway-records-reason: \"a fixture of the contract tests that writes no entry\"\n", ""); !found(got, "records", "createThing", "needs x-launchway-records-reason") {
		t.Errorf("an empty list with no reason: %v", got)
	}
	if got := marked(t, recordsLine, "      x-launchway-records: [things.thing_made]\n"); len(got) != 0 {
		t.Errorf("a change with a kind: %v", got)
	}
	if got := marked(t, recordsLine, "      x-launchway-records: [things.thing_made]\n      x-launchway-records-reason: \"a reason that has no place beside a kind\"\n"); !found(got, "records", "createThing", "goes with an empty") {
		t.Errorf("a reason beside a kind: %v", got)
	}
	if got := marked(t, recordsLine, "      x-launchway-records: [things.thing_made, things.thing_made]\n"); !found(got, "records", "createThing", "twice") {
		t.Errorf("a kind twice: %v", got)
	}
	if got := marked(t, recordsLine, "      x-launchway-records: [Things]\n"); !found(got, "records", "createThing", "lower-case words joined by dots") {
		t.Errorf("a kind that is not in the grammar: %v", got)
	}
	if got := marked(t, recordsLine, "      x-launchway-records: things.thing_made\n"); !found(got, "records", "createThing", "is a list of kinds") {
		t.Errorf("records that is not a list: %v", got)
	}
	if got := marked(t, readMark, readMark+"      x-launchway-records: [things.thing_made]\n"); !found(got, "records", "listThings", "changes nothing") {
		t.Errorf("a read that records: %v", got)
	}
}

func TestAnOperationThatIssuesACredentialIsADecision(t *testing.T) {
	const at = "      x-launchway-safety: change\n"
	issues := "      x-launchway-issues-credential: true\n"
	if got := marked(t, at, issues+at); !found(got, "safety", "createThing", "issues a credential") {
		t.Errorf("an operation that issues a credential and is a change: %v", got)
	}
	got := marked(t, at, issues+"      x-launchway-safety: decision\n")
	for _, f := range got {
		if strings.HasPrefix(f, "safety ") {
			t.Errorf("an operation that issues a credential and is a decision: %s", f)
		}
	}
}

// The exemption of the two step-up finishes is by operation id: another operation whose path holds step-up is not exempt.
func TestOnlyTheTwoStepUpFinishesAreExemptFromTheCredentialRule(t *testing.T) {
	if got := contract.StepUpFinishes(); len(got) != 2 || got[0] != "finishMemberStepUp" || got[1] != "finishOperatorStepUp" {
		t.Fatalf("the exempt operations are %v", got)
	}
	frag := things(t)
	text := strings.Replace(string(frag.Data), "x-launchway-safety: change\n", "x-launchway-issues-credential: true\n      x-launchway-safety: change\n", 1)
	text = strings.Replace(text, "/v1/organizations/{organization}/things:", "/v1/organizations/{organization}/step-up/things:", 1)
	doc, err := contract.Merge(core(t), contract.Fragment{Name: frag.Name, Unitless: true, Data: []byte(text)})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range doc.Lint() {
		out = append(out, f.Rule+" "+f.String())
	}
	if !found(out, "safety", "createThing", "issues a credential") {
		t.Errorf("an issuer whose path holds step-up is not exempt: %v", out)
	}
}

// Only one operation of the contract has a safe method and changes something, and the list says why; a longer list is a change to
// this test.
func TestTheOnlySafeMethodThatChangesSomethingIsTheClaim(t *testing.T) {
	got := contract.SafeMethodExceptions()
	if len(got) != 1 || len(got["claimStationItems"]) < 20 {
		t.Fatalf("the exceptions are %v", got)
	}
	// The exception is a change that records, and never a read.
	if f := marked(t, "operationId: listThings", "operationId: claimStationItems"); !found(f, "safety", "claimStationItems", "is not read") {
		t.Errorf("the claim marked as a read: %v", f)
	}
	frag := things(t)
	text := strings.Replace(string(frag.Data), readMark, changeMark, 1)
	text = strings.Replace(text, "operationId: listThings", "operationId: claimStationItems", 1)
	doc, err := contract.Merge(core(t), contract.Fragment{Name: frag.Name, Unitless: true, Data: []byte(text)})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range doc.Lint() {
		if f.Rule == "safety" || f.Rule == "records" {
			t.Errorf("the claim as a change that records: %s", f)
		}
	}
	// Any other GET marked a change is still refused.
	if f := marked(t, readMark, "      x-launchway-safety: change\n"); !found(f, "safety", "listThings", "only reads") {
		t.Errorf("another GET that is a change: %v", f)
	}
}

// Only the operations the kernel names run without a unit of work, they are POSTs inside an Organization, and the mark says none.
func TestOnlyTheEndpointOfTheToolsRunsWithoutAUnit(t *testing.T) {
	if got := contract.UnitlessOperations(); len(got) != 1 || len(got["mcpCall"]) < 20 {
		t.Fatalf("the operations without a unit are %v", got)
	}
	const at = "      x-launchway-safety: change\n"
	if f := marked(t, at, "      x-launchway-unit: none\n"+at); !found(f, "unit", "createThing", "is for the operations the kernel names") {
		t.Errorf("an operation that is not named: %v", f)
	}
	if f := marked(t, at, "      x-launchway-unit: yes\n"+at); !found(f, "unit", "createThing", "is none, or is left out") {
		t.Errorf("another value: %v", f)
	}
	// Named, but with no mark, or on a GET: both are refused.
	frag := things(t)
	named := strings.Replace(string(frag.Data), "operationId: createThing", "operationId: mcpCall", 1)
	doc, err := contract.Merge(core(t), contract.Fragment{Name: frag.Name, Unitless: true, Data: []byte(named)})
	if err != nil {
		t.Fatal(err)
	}
	var findings []string
	for _, f := range doc.Lint() {
		findings = append(findings, f.Rule+" "+f.String())
	}
	if !found(findings, "unit", "mcpCall", "is none on this operation") {
		t.Errorf("a named operation with no mark: %v", findings)
	}
	onGet := strings.Replace(named, "      x-launchway-safety: read\n", "      x-launchway-unit: none\n      x-launchway-safety: read\n", 1)
	onGet = strings.Replace(onGet, "operationId: mcpCall", "operationId: createThing", 1)
	onGet = strings.Replace(onGet, "operationId: listThings", "operationId: mcpCall", 1)
	doc, err = contract.Merge(core(t), contract.Fragment{Name: frag.Name, Unitless: true, Data: []byte(onGet)})
	if err != nil {
		t.Fatal(err)
	}
	findings = nil
	for _, f := range doc.Lint() {
		findings = append(findings, f.Rule+" "+f.String())
	}
	if !found(findings, "unit", "mcpCall", "is for a POST inside an Organization") {
		t.Errorf("the mark on a GET: %v", findings)
	}
}

// Only the fragment the server marks as its own tools endpoint may declare x-launchway-unit: another module that did would be handed the
// means to run other operations through the door.
func TestOnlyTheServersOwnToolsFragmentMayDeclareTheUnitMark(t *testing.T) {
	frag := things(t)
	marked := strings.Replace(string(frag.Data), "      x-launchway-safety: change\n", "      x-launchway-unit: none\n      x-launchway-safety: change\n", 1)
	if marked == string(frag.Data) {
		t.Fatal("the fragment has no change operation to mark")
	}
	if _, err := contract.Merge(core(t), contract.Fragment{Name: frag.Name, Data: []byte(marked)}); !errors.Is(err, contract.ErrMerge) {
		t.Errorf("a module that declares the mark: %v", err)
	}
	if _, err := contract.Merge(core(t), contract.Fragment{Name: frag.Name, Data: []byte(marked), Unitless: true}); err != nil {
		t.Errorf("the server's own fragment: %v", err)
	}
}

// x-launchway-session says why a route takes a signed-in person only: it is refused where a delegation of an area would let a token in,
// where the route takes a bearer token, and with no sentence.
func TestARouteOfASignedInPersonSaysWhyAndNoDelegationReachesIt(t *testing.T) {
	const at = "      operationId: createThing\n"
	why := "      x-launchway-session: a fixture route that only a person may call\n"
	if got := marked(t, at, at+why); len(got) != 0 {
		t.Errorf("a reason: %v", got)
	}
	if got := marked(t, at, at+why+"      x-launchway-delegation: {person: \"a person, in this fixture\"}\n"); len(got) != 0 {
		t.Errorf("a reason and a person's decision: %v", got)
	}
	if got := marked(t, at, at+why+"      x-launchway-delegation: {area: general}\n"); !found(got, "session", "createThing", "no delegation of an area") {
		t.Errorf("a reason and a delegation of an area: %v", got)
	}
	if got := marked(t, at, at+why+"      x-launchway-bearer: true\n"); !found(got, "session", "createThing", "takes no bearer token") {
		t.Errorf("a reason on a route that takes a token: %v", got)
	}
	if got := marked(t, at, at+"      x-launchway-session: short\n"); !found(got, "session", "createThing", "a reason of at least 20") {
		t.Errorf("a short reason: %v", got)
	}
}
