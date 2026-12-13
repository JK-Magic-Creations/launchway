package contract_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// mutation changes one place of the core or of the things fragment and names the rule that must notice.
type mutation struct {
	name  string
	core  bool
	from  string
	to    string
	rule  string
	count int
}

func lintMutations() []mutation {
	return []mutation{
		{name: "no operation id", from: "      operationId: listThings\n", to: "", rule: "operation-id"},
		{name: "an operation id that is not camel case", from: "operationId: listThings", to: "operationId: list_things", rule: "operation-id"},
		{name: "no summary", from: "      summary: List the things of an Organization\n", to: "", rule: "summary"},
		{name: "a short description", from: "Returns a page of the things of the Organization, in the order asked for, with a cursor for the next page.", to: "Short.", rule: "description"},
		{name: "no tag", from: "      tags: [things]\n", to: "", rule: "tags", count: 1},
		{name: "an undeclared class", from: "x-launchway-class: default", to: "x-launchway-class: huge", rule: "class", count: 1},
		{name: "an unknown scope", from: "x-launchway-scope: organization", to: "x-launchway-scope: everywhere", rule: "scope", count: 1},
		{name: "an unknown authentication", from: "x-launchway-auth: required", to: "x-launchway-auth: maybe", rule: "auth", count: 1},
		{name: "an organization route open to everyone", from: "x-launchway-auth: required", to: "x-launchway-auth: none", rule: "scope", count: 1},
		{name: "a global route open to everyone that changes something", core: true, from: "  /v1/health:\n    get:", to: "  /v1/health:\n    post:", rule: "auth"},
		{name: "an unknown idempotency", from: "x-launchway-idempotency: optional", to: "x-launchway-idempotency: sometimes", rule: "idempotency"},
		{name: "a key that is taken and not declared", from: "        - $ref: \"#/components/parameters/IdempotencyKey\"\n", to: "", rule: "idempotency"},
		{name: "a global route with a key", core: true, from: "x-launchway-idempotency: none", to: "x-launchway-idempotency: optional", rule: "idempotency", count: 1},
		{name: "an open request object", from: "      description: What is sent to make or replace a thing.\n      additionalProperties: false\n", to: "      description: What is sent to make or replace a thing.\n", rule: "closed-object"},
		{name: "an open response on an operation the core does not list", core: true, from: "operationId: getContract", to: "operationId: getTheContract", rule: "closed-object"},
		{name: "a request example that does not fit", from: "              name: first\n      responses:", to: "              name: \"\"\n      responses:", rule: "request-example", count: 1},
		{name: "no request example", from: "            example:\n              name: first\n", to: "", rule: "request-example", count: 1},
		{name: "a response example that does not fit", from: "state: open\n        \"403\":", to: "state: wide\n        \"403\":", rule: "response-example"},
		{name: "a limit that is not the list's maximum", from: "            maximum: 5", to: "            maximum: 9", rule: "list"},
		{name: "a sort that is not the list's sorts", from: "            enum: [name, created]\n        - name: state", to: "            enum: [name]\n        - name: state", rule: "list"},
		{name: "a page without a next cursor", from: "        next_cursor:\n          type: [string, \"null\"]", to: "        next:\n          type: [string, \"null\"]", rule: "list"},
		{name: "an etag route that forgets the precondition", from: "[precondition_failed, precondition_required, not_found]", to: "[precondition_failed, not_found]", rule: "concurrency"},
		{name: "a declared code with no response", from: "idempotency_key_reuse, not_found]", to: "idempotency_key_reuse, not_found, gone]", rule: "errors"},
		{name: "a code that is not in the catalogue", from: "idempotency_key_reuse, not_found]", to: "idempotency_key_reuse, not_found, nonsense]", rule: "errors"},
		{name: "a path parameter that is not bounded", from: "            type: string\n            format: uuid\n        - $ref: \"#/components/parameters/IfMatch\"", to: "            type: string\n        - $ref: \"#/components/parameters/IfMatch\"", rule: "path-param"},
		{name: "a query parameter that is not bounded", from: "            minimum: 1\n", to: "", rule: "query-param"},
		{name: "a dangling reference", from: "$ref: \"#/components/schemas/NewThing\"", to: "$ref: \"#/components/schemas/Nope\"", rule: "reference", count: 1},
		{name: "a schema that says nothing", from: "      description: A thing.\n", to: "", rule: "schema-description"},
		{name: "a one-line property whose description holds a comma", from: "        name:\n          type: string\n          description: The name of the thing.\n          minLength: 1\n          maxLength: 40\n", to: "        name: {type: string, description: The name, of the thing., minLength: 1, maxLength: 40}\n", rule: "schema-key"},
		{name: "a property with a key of OpenAPI 3.0", from: "          description: Whether the thing is open or closed.\n", to: "          description: Whether the thing is open or closed.\n          nullable: true\n", rule: "schema-key"},
		{name: "a named schema with a key no schema has", from: "      required: [items, next_cursor]\n", to: "      required: [items, next_cursor]\n      requird: [items]\n", rule: "schema-key"},
		{name: "a parameter schema with a key no schema has", from: "            minimum: 1\n", to: "            minimum: 1\n            maximun: 9\n", rule: "schema-key"},
		{name: "a key with no value", from: "          description: The name of the thing.\n          minLength: 1\n", to: "          description: The name of the thing.\n          minLength:\n", rule: "schema-key"},
		{name: "no problem schema", core: true, from: "    Problem:\n", to: "    Trouble:\n", rule: "problem-schema"},
		{name: "no default class", core: true, from: "  default:\n    max-body-bytes: 1048576\n    timeout-ms: 15000\n", to: "", rule: "classes"},
		{name: "OpenAPI 3.0", core: true, from: "openapi: 3.1.0", to: "openapi: 3.0.3", rule: "openapi-version"},
		{name: "no title", core: true, from: "  title: Launchway API\n", to: "", rule: "info"},
		{name: "an Organization route that names no permission", from: "      x-launchway-permission: thing.read\n", to: "", rule: "permission"},
		{name: "a permission not in the catalogue", from: "x-launchway-permission: thing.write", to: "x-launchway-permission: thing.erase", rule: "permission"},
		{name: "an Organization route with a permission of the installation", from: "    held: organization\n    roles: [viewer, developer, maintainer, owner]\n", to: "    held: installation\n", rule: "permission"},
		{name: "a catalogue entry Owner does not hold", from: "    roles: [developer, maintainer, owner]\n", to: "    roles: [developer, maintainer]\n", rule: "permissions"},
		{name: "a catalogue entry with a role that is not built in", from: "    roles: [developer, maintainer, owner]\n", to: "    roles: [developer, admin, owner]\n", rule: "permissions"},
		{name: "a catalogue entry held nowhere", from: "    held: organization\n", to: "    held: everywhere\n", rule: "permissions"},
		{name: "a catalogue entry of the installation held by a role", core: true, from: "    held: installation\n", to: "    held: installation\n    roles: [owner]\n", rule: "permissions"},
		{name: "a catalogue entry that says nothing", from: "    description: \"Lets a member read the things of the Organization.\"\n", to: "    description: \"Reads.\"\n", rule: "permissions"},
		{name: "a catalogue entry with an unknown key", from: "    held: organization\n", to: "    held: organization\n    tier: high\n", rule: "permissions"},
		{name: "an Organization route that accepts an operator", from: "      x-launchway-permission: thing.read\n", to: "      x-launchway-permission: thing.read\n      x-launchway-credential: operator\n", rule: "credential"},
		{name: "a route outside any Organization that needs a credential and names no kind", core: true, from: "      x-launchway-class: quick\n      x-launchway-scope: global\n      x-launchway-auth: none\n", to: "      x-launchway-class: quick\n      x-launchway-scope: global\n      x-launchway-auth: required\n", rule: "credential"},
		{name: "a route open to all that names a credential", core: true, from: "      operationId: getHealth\n", to: "      operationId: getHealth\n      x-launchway-credential: person\n", rule: "credential"},
		{name: "a permission that is not a resource and a verb", from: "      x-launchway-permission: thing.read\n", to: "      x-launchway-permission: Things\n", rule: "permission"},
		{name: "a permission of a route open to everyone", core: true, from: "      operationId: getHealth\n", to: "      operationId: getHealth\n      x-launchway-permission: platform.read\n", rule: "permission"},
		{name: "a recorded read that changes something", from: "      operationId: createThing\n", to: "      operationId: createThing\n      x-launchway-recorded-read: each\n", rule: "recorded-read"},
		{name: "a recorded read of no known way", from: "      operationId: listThings\n", to: "      operationId: listThings\n      x-launchway-recorded-read: true\n", rule: "recorded-read"},
		{name: "a recorded read of the installation", core: true, from: "      operationId: getHealth\n", to: "      operationId: getHealth\n      x-launchway-recorded-read: windowed\n", rule: "recorded-read"},
	}
}

func TestLintRefusesEachWayTheDocumentIsNotGoodEnough(t *testing.T) {
	base := map[bool]contract.Fragment{true: core(t), false: things(t)}
	for _, m := range lintMutations() {
		frag := base[m.core]
		count := m.count
		if count == 0 {
			count = 1
		}
		text := strings.Replace(string(frag.Data), m.from, m.to, count)
		if text == string(frag.Data) {
			t.Errorf("%s: the mutation changed nothing", m.name)
			continue
		}
		changed := contract.Fragment{Name: frag.Name, Data: []byte(text)}
		other := base[!m.core]
		var doc *contract.Document
		var err error
		if m.core {
			doc, err = contract.Merge(changed, other)
		} else {
			doc, err = contract.Merge(base[true], changed)
		}
		if err != nil {
			t.Errorf("%s: %v", m.name, err)
			continue
		}
		found := false
		for _, f := range doc.Lint() {
			found = found || f.Rule == m.rule
		}
		if !found {
			t.Errorf("%s: no finding of the rule %s in %v", m.name, m.rule, doc.Lint())
		}
	}
}

func TestLintFindingsAreWrittenWithTheirOperation(t *testing.T) {
	f := contract.Finding{Operation: "x", Rule: "r", Message: "m"}
	g := contract.Finding{Rule: "r", Message: "m"}
	if f.String() != "x: r: m" || g.String() != "r: m" {
		t.Errorf("%q %q", f, g)
	}
}

func streamMutations() []mutation {
	return []mutation{
		{name: "a stream that is not a GET", from: "  /v1/organizations/{organization}/thing-events:\n    get:", to: "  /v1/organizations/{organization}/thing-events:\n    post:", rule: "stream"},
		{name: "a stream with no events named", from: "        events: [hello, thing]\n", to: "        events: []\n", rule: "stream"},
		{name: "an idle time shorter than the heartbeat", from: "        idle-ms: 5000\n", to: "        idle-ms: 500\n", rule: "stream"},
		{name: "no buffer", from: "        buffer-events: 4\n", to: "        buffer-events: 0\n", rule: "stream"},
		{name: "an event larger than a megabyte", from: "        max-event-bytes: 1024\n", to: "        max-event-bytes: 2000000\n", rule: "stream"},
		{name: "a stream that does not declare the cap", from: "[not_found, rate_limited, unavailable]", to: "[not_found, unavailable]", rule: "stream"},
		{name: "a stream whose answer is not events", from: "            text/event-stream:", to: "            application/json:", rule: "stream"},
	}
}

func TestLintRefusesEachWayAStreamIsNotDeclaredWell(t *testing.T) {
	for _, m := range streamMutations() {
		frag := things(t)
		text := strings.Replace(string(frag.Data), m.from, m.to, 1)
		if text == string(frag.Data) {
			t.Fatalf("%s: the change did nothing", m.name)
		}
		frag.Data = []byte(text)
		doc, err := contract.Merge(core(t), frag)
		if err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		found := false
		for _, f := range doc.Lint() {
			found = found || f.Rule == m.rule
		}
		if !found {
			t.Errorf("%s: the lint did not see it", m.name)
		}
	}
}

func TestAnEventResponseWithoutStreamDeclarationIsRefused(t *testing.T) {
	frag := things(t)
	text := strings.Replace(string(frag.Data), "      x-launchway-stream:\n", "      x-launchway-not-a-stream:\n", 1)
	frag.Data = []byte(text)
	doc, err := contract.Merge(core(t), frag)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range doc.Lint() {
		found = found || f.Rule == "stream"
	}
	if !found {
		t.Error("an event response with no declaration passed the lint")
	}
}

// A module may not say that a response is open, anywhere in its fragment: the key is the core's, and only for the answers it lists.
func TestAModuleFragmentCannotMarkAnythingOpen(t *testing.T) {
	frag := things(t)
	text := strings.Replace(string(frag.Data), "      description: A thing.\n", "      description: A thing.\n      x-launchway-open: Whatever the module likes.\n", 1)
	if text == string(frag.Data) {
		t.Fatal("the change did nothing")
	}
	_, err := contract.Merge(core(t), contract.Fragment{Name: frag.Name, Data: []byte(text)})
	if !errors.Is(err, contract.ErrMerge) {
		t.Errorf("a fragment that marks a schema open was merged: %v", err)
	}
	if _, err = contract.Merge(core(t), frag); err != nil {
		t.Errorf("the same fragment without the mark was refused: %v", err)
	}
}
