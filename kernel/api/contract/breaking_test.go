package contract_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// variant is the merged document with one place of the core or of the things fragment changed.
func variant(t *testing.T, onCore bool, from, to string) *contract.Document {
	t.Helper()
	c, th := core(t), things(t)
	target := &th
	if onCore {
		target = &c
	}
	text := strings.Replace(string(target.Data), from, to, 1)
	if text == string(target.Data) {
		t.Fatalf("the change %q did nothing", from)
	}
	target.Data = []byte(text)
	doc, err := contract.Merge(c, th)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func keys(changes []contract.Change) string {
	var out []string
	for _, c := range changes {
		out = append(out, c.Key)
	}
	return strings.Join(out, " | ")
}

const stateParam = "        - name: state\n          in: query\n          required: false\n          description: Only the things in this state.\n          schema:\n            type: string\n            enum: [open, closed]\n"

func TestBreakingNamesEachPromiseThatWasBroken(t *testing.T) {
	cases := []struct {
		name   string
		onCore bool
		from   string
		to     string
		want   string
	}{
		{"a request field is now required", false, "      required: [name]\n      properties:\n        name:", "      required: [name, tag]\n      properties:\n        tag:\n          type: string\n          description: A tag.\n          maxLength: 10\n        name:", "createThing:new-required-field:request.tag"},
		{"a request field was removed", false, "      required: [name]\n      properties:\n        name:", "      required: [name]\n      properties:\n        title:", "createThing:removed-field:request.name"},
		{"a request field is narrowed", false, "          minLength: 1\n          maxLength: 40", "          minLength: 1\n          maxLength: 20", "createThing:changed-bound:request.name.maxLength"},
		{"a request field is narrowed from below", false, "          minLength: 1\n          maxLength: 40", "          minLength: 2\n          maxLength: 40", "createThing:changed-bound:request.name.minLength"},
		{"a response field was removed", false, "        state:\n          type: string\n          description: Whether the thing is open or closed.\n          enum: [open, closed]\n", "", "createThing:removed-field:response201.state"},
		{"a response field is optional", false, "      required: [id, name, state]", "      required: [id, name]", "createThing:optional-field:response201.state"},
		{"a response enum grew", false, "          description: Whether the thing is open or closed.\n          enum: [open, closed]", "          description: Whether the thing is open or closed.\n          enum: [open, closed, archived]", "createThing:widened-enum:response201.state"},
		{"a response enum is gone", false, "          description: Whether the thing is open or closed.\n          enum: [open, closed]", "          description: Whether the thing is open or closed.", "createThing:widened-enum:response201.state"},
		{"a response format is gone", false, "          format: uuid\n          description: The id of the thing.", "          description: The id of the thing.", "createThing:changed-format:response201.id"},
		{"a query parameter is required", false, "        - name: state\n          in: query\n          required: false", "        - name: state\n          in: query\n          required: true", "listThings:param-now-required:query.state"},
		{"a query parameter was removed", false, stateParam, "", "listThings:removed-param:query.state"},
		{"a query enum is narrowed", false, "            enum: [open, closed]\n      responses", "            enum: [open]\n      responses", "listThings:changed-enum:query.state"},
		{"a key is required", false, "x-launchway-idempotency: optional", "x-launchway-idempotency: required", "createThing:idempotency-key-required"},
		{"If-Match is required", false, "x-launchway-idempotency: optional\n      x-launchway-concurrency: none", "x-launchway-idempotency: optional\n      x-launchway-concurrency: etag", "createThing:if-match-required"},
		{"an operation needs authentication", true, "x-launchway-auth: none", "x-launchway-auth: required", "getHealth:authentication-added"},
		{"an operation moved", true, "  /v1/health:", "  /v1/healthy:", "getHealth:moved-operation"},
		{"the scope changed", true, "operationId: getHealth\n      summary: Tell whether the server is running\n      description: Answers 200 while the process is running. It does not look at the database; use the readiness check for that.\n      tags: [platform]\n      x-launchway-class: quick\n      x-launchway-scope: global", "operationId: getHealth\n      summary: Tell whether the server is running\n      description: Answers 200 while the process is running. It does not look at the database; use the readiness check for that.\n      tags: [platform]\n      x-launchway-class: quick\n      x-launchway-scope: organization", "getHealth:changed-scope"},
		{"an error code changed status", true, "  conflict:\n    status: 409", "  conflict:\n    status: 400", ":changed-error-status:conflict"},
		{"a class takes smaller bodies", true, "max-body-bytes: 1048576", "max-body-bytes: 1000", ":smaller-body-limit:default"},
		{"the success response was removed", true, "        \"200\":\n          description: The server is running.", "        \"201\":\n          description: The server is running.", "getHealth:removed-response:200"},
	}
	for _, c := range cases {
		base, err := contract.Merge(core(t), things(t))
		if err != nil {
			t.Fatal(err)
		}
		got := contract.Breaking(base, variant(t, c.onCore, c.from, c.to))
		if !strings.Contains(keys(got), c.want) {
			t.Errorf("%s: want %q in %q", c.name, c.want, keys(got))
		}
	}
}

func TestBreakingSeesWhatTheOtherWayRoundIsAnAddition(t *testing.T) {
	base, err := contract.Merge(core(t), things(t))
	if err != nil {
		t.Fatal(err)
	}
	// What was added to the base is what the base lacks: the same documents, compared the other way round, say what was lost.
	cases := []struct {
		name   string
		onCore bool
		from   string
		to     string
		want   string
	}{
		{"a request body that is now not required", false, "      requestBody:\n        required: true\n        content:\n          application/json:\n            schema:\n              $ref: \"#/components/schemas/NewThing\"\n            example:\n              name: first\n", "      requestBody:\n        required: false\n        content:\n          application/json:\n            schema:\n              $ref: \"#/components/schemas/NewThing\"\n            example:\n              name: first\n", "createThing:body-now-required"},
	}
	for _, c := range cases {
		got := contract.Breaking(variant(t, c.onCore, c.from, c.to), base)
		if !strings.Contains(keys(got), c.want) {
			t.Errorf("%s: want %q in %q", c.name, c.want, keys(got))
		}
	}
	if got := contract.Breaking(variant(t, true, "  conflict:\n", "  conflicting:\n    status: 409\n    title: x\n    description: x\n  conflict:\n"), base); !strings.Contains(keys(got), ":removed-error-code:conflicting") {
		t.Errorf("a removed error code: %q", keys(got))
	}
	removed := strings.Index(string(things(t).Data), "  /v1/organizations/{organization}/things/{thing}:")
	cut := contract.Fragment{Name: "cut", Data: things(t).Data[:removed]}
	short, err := contract.Merge(core(t), cut)
	if err != nil {
		t.Fatal(err)
	}
	if got := contract.Breaking(base, short); !strings.Contains(keys(got), "replaceThing:removed-operation") {
		t.Errorf("a removed operation: %q", keys(got))
	}
	if got := contract.Breaking(short, base); len(got) != 0 {
		t.Errorf("an added operation is not a break: %q", keys(got))
	}
}

func TestAdditionsAreNotBreaking(t *testing.T) {
	base, err := contract.Merge(core(t), things(t))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		onCore bool
		from   string
		to     string
	}{
		{"an optional request field", false, "      required: [name]\n      properties:\n        name:", "      required: [name]\n      properties:\n        tag:\n          type: string\n          description: A tag.\n          maxLength: 10\n        name:"},
		{"a wider request bound", false, "          minLength: 1\n          maxLength: 40", "          minLength: 1\n          maxLength: 80"},
		{"a response field", false, "        state:\n          type: string", "        colour:\n          type: string\n          description: A colour.\n        state:\n          type: string"},
		{"a tighter response bound", false, "          description: The things of the page.\n", "          description: The things of the page.\n          maxItems: 5\n"},
		{"a wider query enum", false, "            enum: [open, closed]\n      responses", "            enum: [open, closed, archived]\n      responses"},
		{"a new error code", true, "  conflict:\n", "  teapot:\n    status: 418\n    title: A teapot\n    description: It is a teapot.\n  conflict:\n"},
		{"a bigger body limit", true, "max-body-bytes: 1048576", "max-body-bytes: 2000000"},
		{"a description", true, "The server is running.", "The server is up."},
	}
	for _, c := range cases {
		if got := contract.Breaking(base, variant(t, c.onCore, c.from, c.to)); len(got) != 0 {
			t.Errorf("%s: reported as breaking: %q", c.name, keys(got))
		}
	}
	if got := contract.Breaking(base, base); len(got) != 0 {
		t.Errorf("a document against itself: %q", keys(got))
	}
}

func TestOverridesAllowOnlyWhatTheyNameAndGoStale(t *testing.T) {
	changes := []contract.Change{{Key: "a:removed-operation", Message: "a"}, {Key: "b:removed-operation", Message: "b"}}
	overrides := []contract.Override{{Key: "a:removed-operation", Reason: "r"}, {Key: "c:removed-operation", Reason: "r"}}
	remaining, stale := contract.Unreviewed(changes, overrides)
	if len(remaining) != 1 || remaining[0].Key != "b:removed-operation" {
		t.Errorf("remaining: %v", remaining)
	}
	if len(stale) != 1 || stale[0].Key != "c:removed-operation" {
		t.Errorf("stale: %v", stale)
	}
}

func TestBreakingSeesAStreamThatStoppedBeingOneOrLostAnEvent(t *testing.T) {
	base := variant(t, false, "        events: [hello, thing]\n", "        events: [hello, thing, extra]\n")
	next, err := contract.Merge(core(t), things(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := keys(contract.Breaking(base, next)); !strings.Contains(got, "extra") {
		t.Errorf("a removed event was not seen: %q", got)
	}
	plain := variant(t, false, "      x-launchway-stream:\n        events: [hello, thing]\n        heartbeat-ms: 1000\n        idle-ms: 5000\n        recheck-ms: 2000\n        write-timeout-ms: 3000\n        buffer-events: 4\n        max-event-bytes: 1024\n        reconnect-ms: 500\n", "")
	if got := contract.Breaking(plain, next); len(got) == 0 {
		t.Error("an operation that became a stream was not seen")
	}
}
