package contract_test

import (
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// bearerRules are the findings of the lint, as "rule operation", for the core and the fragments given, the made-up identity part
// among them when it is one.
func bearerRules(t *testing.T, frags ...contract.Fragment) []string {
	t.Helper()
	doc, err := contract.Merge(core(t), frags...)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range doc.Lint() {
		out = append(out, f.Rule+" "+f.Operation)
	}
	return out
}

func changed(frag contract.Fragment, from, to string) contract.Fragment {
	return contract.Fragment{Name: frag.Name, Identity: frag.Identity, Data: []byte(strings.Replace(string(frag.Data), from, to, 1))}
}

// A route accepts a bearer token only where one may be used: a person's route of an Organization, with its header against forged
// requests optional, or an operator's outside every Organization; never a route open to all, a step of a ceremony, a person's route
// that asks for a recent passkey, a route of the identity part's account, or one whose value is not true.
func TestTheLintAcceptsABearerOnlyWhereItMayBe(t *testing.T) {
	things := things(t)
	listed := "      operationId: listThings\n"
	flagged := listed + "      x-launchway-bearer: true\n"
	if rules := bearerRules(t, changed(things, listed, flagged)); len(rules) != 0 {
		t.Fatalf("a bearer token on a person's route inside an Organization: %v", rules)
	}
	access := accessFragment(t)
	if rules := bearerRules(t, things, changed(access, "parameters/CSRFWithSession", "parameters/CSRF")); len(rules) != 0 {
		t.Fatalf("an operator's route with the header required and no bearer token: %v", rules)
	}
	danger := "      operationId: doTestDanger\n"
	cases := []struct {
		name string
		frag contract.Fragment
		rule string
		op   string
	}{
		{"a value that is not true", changed(things, listed, listed+"      x-launchway-bearer: false\n"), "bearer", "listThings"},
		{"a value that is not a boolean", changed(things, listed, listed+"      x-launchway-bearer: yes please\n"), "bearer", "listThings"},
		{"a person's route that asks for a recent passkey", changed(changed(things, "      operationId: createThing\n", "      operationId: createThing\n      x-launchway-bearer: true\n      x-launchway-step-up: 300\n"),
			"x-launchway-error-codes: [already_exists,", "x-launchway-error-codes: [step_up_required, already_exists,"), "bearer", "createThing"},
		{"a route of an Organization that accepts an operator", changed(things, listed, flagged+"      x-launchway-credential: operator\n"), "bearer", "listThings"},
		{"a step of a ceremony", changed(access, "      x-launchway-ceremony: sign_in_finish\n", "      x-launchway-ceremony: sign_in_finish\n      x-launchway-bearer: true\n"), "bearer", "finishTestSignIn"},
		{"an operator's route that still needs the header against forged requests", changed(changed(access, danger, danger+"      x-launchway-bearer: true\n"), "parameters/CSRFWithSession", "parameters/CSRF"), "csrf", "doTestDanger"},
	}
	for _, c := range cases {
		frags := []contract.Fragment{c.frag}
		if c.frag.Identity {
			frags = []contract.Fragment{things, c.frag}
		}
		if rules := bearerRules(t, frags...); !slices.Contains(rules, c.rule+" "+c.op) {
			t.Errorf("%s: no finding of %s for %s in %v", c.name, c.rule, c.op, rules)
		}
	}
}

// shutToABearer are the ids of the operations that may never accept a bearer token, each seen not to.
func shutToABearer(t *testing.T, doc *contract.Document) []string {
	t.Helper()
	var shut []string
	for _, op := range doc.Operations() {
		mints := op.ID == "issueStationJoinCode" || op.Method == "POST" && strings.HasSuffix(op.Path, "/tokens")
		personStepUp := op.StepUp != 0 && op.Credential == contract.CredentialPerson
		identity := strings.HasPrefix(op.Path, "/v1/access/") || op.Path == "/v1/me" || strings.HasPrefix(op.Path, "/v1/me/")
		if mints || personStepUp || identity {
			shut = append(shut, op.ID)
			if op.Bearer {
				t.Errorf("%s accepts a bearer token: it makes a credential, asks for a recent passkey or is the identity part's", op.ID)
			}
		}
	}
	return shut
}

// No operation that makes a token accepts one, so a program never makes another's way in: over the contract the server serves, no
// route that asks for a recent passkey as a person's, and none whose path is the identity part's or the caller's own account, accepts
// a bearer token, and none that makes a token does. And the lint holds each of them to it: with the key put on every one of those
// routes, it refuses exactly them.
func TestNoOperationThatMintsAcceptsABearer(t *testing.T) {
	data, err := fs.ReadFile(os.DirFS("../../.."), "api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := contract.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	shut := shutToABearer(t, doc)
	if len(shut) == 0 {
		t.Fatal("no operation of the contract asks for a recent passkey: the test would see nothing")
	}
	// Every one of them with the key on it is refused by the lint.
	flagged := string(data)
	for _, id := range shut {
		flagged = strings.Replace(flagged, "      operationId: "+id+"\n", "      operationId: "+id+"\n      x-launchway-bearer: true\n", 1)
	}
	withKey, err := contract.Parse([]byte(flagged))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range withKey.Lint() {
		if f.Rule == "bearer" {
			found[f.Operation] = true
		}
	}
	for _, id := range shut {
		if !found[id] {
			t.Errorf("the lint let a bearer token on %s", id)
		}
	}
}
