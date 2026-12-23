package contract_test

import (
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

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
		mints := op.IssuesCredential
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

// secretFields are the names of the properties of a response that may hold a secret a caller can come in with.
var secretField = regexp.MustCompile(`(?i)(^|_)(code|secret|token|link|invitation|password|credential)s?$`)

// handsOut are the schemas of the contract whose properties hold a secret that the server hands out; every operation whose answer
// holds one is marked x-launchway-issues-credential. harmless are the schemas with a property named like a secret that holds none,
// each with why. A new schema with such a property is in neither, and the test names it: say which it is.
var (
	handsOut = []string{"CreatedOrganization", "CreatedToken", "InvitationLink", "IssuedMemberInvitation", "RoleJoinCode", "StationJoinCode", "GitMirrorPushHeld"}
	harmless = map[string]string{
		"AuditActor":           "an id of how an actor came in, not a way in",
		"FileRead":             "a code that says how reading the file ended",
		"Delegation":           "the names of secrets by store and key, never a value",
		"FlightStep":           "the exit code of a step",
		"GitMergeBlocker":      "one of a closed list of reasons why a pull request cannot be merged",
		"InvitationText":       "what a person types to accept an invitation: a request, not an answer",
		"MemberInvitationList": "the invitations without their links",
		"NewDelegation":        "the names of secrets by store and key, never a value: a request",
		"Problem":              "the code of an error",
		"ProviderInvitation":   "what the page of a link sends to accept an invitation: a request, not an answer",
		"RoleJoin":             "a request: the join code the replica was given",
		"SetupCode":            "what the host prints and a person types: a request, not an answer",
		"StationEchoResult":    "the exit code of a step",
		"StationJoin":          "a request: the join code the Station was given",
		"StationJoinCodeNew":   "a request: the terms of the code to issue",
		"StationResult":        "the exit code of a step",
		"AssertionRequest":     "the passkey's signed answer, sent to the server, never handed out",
		"CeremonyAssertion":    "the passkey's signed answer, sent to the server, never handed out",
		"CeremonyRegistration": "the new passkey's public part, sent to the server",
		"RegistrationRequest":  "the new passkey's public part, sent to the server",
		"PlanWork":             "a name that points to what is kept elsewhere, never its value",
		"PlanResult":           "a code that says how reading the definition ended",
		"StepWork":             "names that point to what is kept elsewhere, never its values",
		"StepResult":           "a code and the exit code of a step",
		"FlightProblem":        "a code that names a kind of problem of a definition",
		"Pipeline":             "a name that points to what is kept elsewhere, never its value",
		"PipelineCredential":   "a name that points to what is kept elsewhere, never its value",
		"PipelineNew":          "a name that points to what is kept elsewhere, never its value",
		"PipelineTrashed":      "a name that points to what is kept elsewhere, never its value",
		"SecretReference":      "a name that points to what is kept elsewhere, never its value",
		"StartedCreation":      "the options of a passkey ceremony, public by design",
		"StartedRequest":       "the options of a passkey ceremony, public by design",

		"IdentityConnectionAdd": "the client secret of a provider, sent to the server and never answered",
		"IdentityCredentials":   "the client secret of a provider, sent to the server and never answered",
		"ProviderReturn":        "the provider's one-time code, sent to the server to be traded once",

		"InventoryProject":       "the labelled web addresses of a Project (runbook, dashboard), typed by a person, never a way in",
		"InventoryProjectChange": "the labelled web addresses of a Project, sent to the server",
	}
)

// reaches says whether the schema reaches one of the names through its references.
func reaches(schemas map[string]any, node any, names []string, seen map[string]bool) bool {
	switch v := node.(type) {
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok {
			name := ref[strings.LastIndex(ref, "/")+1:]
			if slices.Contains(names, name) {
				return true
			}
			if !seen[name] {
				seen[name] = true
				return reaches(schemas, schemas[name], names, seen)
			}
			return false
		}
		for _, child := range v {
			if reaches(schemas, child, names, seen) {
				return true
			}
		}
	case []any:
		for _, child := range v {
			if reaches(schemas, child, names, seen) {
				return true
			}
		}
	}
	return false
}

// Every operation that hands out a secret is marked x-launchway-issues-credential, so that none of them can be made to accept a
// bearer token. Found in the contract the server serves, not by name: an operation that sets a session cookie, one whose answer holds a
// schema of handsOut, and the operations that register a passkey are marked; and no schema has a property named like a secret
// unless it is on one of the two lists above.
func TestEveryOperationThatHandsOutASecretIsMarked(t *testing.T) {
	data, err := fs.ReadFile(os.DirFS("../../.."), "api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := contract.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	var tree contractTree
	if err := yaml.Unmarshal(data, &tree); err != nil {
		t.Fatal(err)
	}
	for name, schema := range tree.Components.Schemas {
		for prop := range asMap(asMap(schema)["properties"]) {
			if _, known := harmless[name]; secretField.MatchString(prop) && !known && !slices.Contains(handsOut, name) {
				t.Errorf("the schema %s has the property %s, named like a secret: add the schema to handsOut (and mark the operations that answer with it) or to harmless with the reason it holds none", name, prop)
			}
		}
	}
	marked := 0
	for _, op := range doc.Operations() {
		tree.checkInline(t, op)
		if tree.handsOutASecret(op) && !op.IssuesCredential {
			t.Errorf("%s hands out a secret (an answer with one, a session cookie or a passkey) and is not marked x-launchway-issues-credential", op.ID)
		}
		if op.IssuesCredential {
			marked++
			if op.Bearer {
				t.Errorf("%s hands out a secret and accepts a bearer token", op.ID)
			}
		}
	}
	if marked < 10 {
		t.Fatalf("only %d operations are marked: the test would see nothing", marked)
	}
}

// inlineSecretProperties are the properties named like a secret in the schemas written out inside the responses of an operation (not
// reached through a reference: those are the components', found by name above). Examples are not schemas and are not read.
func inlineSecretProperties(node any) []string {
	var found []string
	switch v := node.(type) {
	case map[string]any:
		for name := range asMap(v["properties"]) {
			if secretField.MatchString(name) {
				found = append(found, name)
			}
		}
		for key, child := range v {
			if key != "example" && key != "examples" {
				found = append(found, inlineSecretProperties(child)...)
			}
		}
	case []any:
		for _, child := range v {
			found = append(found, inlineSecretProperties(child)...)
		}
	}
	slices.Sort(found)
	return found
}

// checkInline wants an operation whose responses hold an inline schema with a secret to be marked.
func (c contractTree) checkInline(t *testing.T, op contract.Operation) {
	t.Helper()
	if props := inlineSecretProperties(asMap(c.Paths[op.Path][strings.ToLower(op.Method)])["responses"]); len(props) > 0 && !op.IssuesCredential {
		t.Errorf("%s answers with an inline schema that has %v, named like a secret, and is not marked x-launchway-issues-credential", op.ID, props)
	}
}

// A secret in a schema written out inside a response is found, one in an example or in a reference is not this function's to find,
// and a property that is not named like a secret is no finding.
func TestAnInlineSchemaWithASecretIsFound(t *testing.T) {
	var responses any
	text := "\"200\":\n  content:\n    application/json:\n      schema:\n        type: object\n        properties:\n          items:\n            type: array\n            items:\n              type: object\n              properties:\n                api_token: {type: string}\n                name: {type: string}\n      example:\n        secret: x\n"
	if err := yaml.Unmarshal([]byte(text), &responses); err != nil {
		t.Fatal(err)
	}
	if got := inlineSecretProperties(responses); !slices.Equal(got, []string{"api_token"}) {
		t.Errorf("found %v", got)
	}
	if got := inlineSecretProperties(map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/CreatedOrganization"}}); len(got) != 0 {
		t.Errorf("a reference was followed: %v", got)
	}
}

// contractTree is the document the server serves, as plain data.
type contractTree struct {
	Paths      map[string]map[string]any `yaml:"paths"`
	Components struct {
		Schemas map[string]any `yaml:"schemas"`
	} `yaml:"components"`
}

// asMap is the value as a map, or none when it is not one.
func asMap(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return m
}

// handsOutASecret says whether the operation answers with a schema of handsOut, sets a session cookie (and does not only clear it)
// or registers a passkey.
func (c contractTree) handsOutASecret(op contract.Operation) bool {
	responses := asMap(c.Paths[op.Path][strings.ToLower(op.Method)])["responses"]
	carries := reaches(c.Components.Schemas, responses, handsOut, map[string]bool{})
	cookie := slices.Contains(op.SetsCookies, "__Host-lw_session") || slices.Contains(op.SetsCookies, "__Host-lw_operator")
	clears := strings.HasPrefix(op.ID, "signOut") // sets the cookie only to end it
	passkey := strings.HasPrefix(op.ID, "finish") && strings.HasSuffix(op.ID, "Passkey")
	return carries || cookie && !clears || passkey
}

// The lint refuses a bearer token on a marked operation, and a mark that is not true.
func TestTheLintRefusesABearerOnAnOperationThatIssuesACredential(t *testing.T) {
	things := things(t)
	listed := "      operationId: listThings\n"
	for name, extra := range map[string]string{
		"a bearer token on a marked operation": "      x-launchway-bearer: true\n      x-launchway-issues-credential: true\n",
		"a mark that is not true":              "      x-launchway-issues-credential: false\n",
	} {
		if rules := bearerRules(t, changed(things, listed, listed+extra)); !slices.Contains(rules, "bearer listThings") {
			t.Errorf("%s: %v", name, rules)
		}
	}
}
