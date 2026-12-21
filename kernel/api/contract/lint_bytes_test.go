package contract_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

func bytesFragment(t *testing.T) contract.Fragment {
	return read(t, "contract/testdata/bytes.yaml")
}

// bytesFindings lints the core with the things fragment and the fragment of files, and returns the rule of each finding and the operation
// it is about.
func bytesFindings(t *testing.T, frag contract.Fragment) []string {
	t.Helper()
	doc, err := contract.Merge(core(t), things(t), frag)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range doc.Lint() {
		out = append(out, f.Rule+" "+f.Operation)
	}
	return out
}

// The shape of a route that takes a file and of one that gives a file passes the lint as it is, and reads as the operations of bytes.
func TestTheShapeOfTheRoutesOfAFilePassesTheLint(t *testing.T) {
	if found := bytesFindings(t, bytesFragment(t)); len(found) != 0 {
		t.Fatalf("the control was refused: %v", found)
	}
	doc, err := contract.Merge(core(t), things(t), bytesFragment(t))
	if err != nil {
		t.Fatal(err)
	}
	put, ok := doc.Operation("putTestFile")
	if !ok || put.Class != contract.BytesClass || put.Body == nil || !put.Body.Raw || put.BytesAnswer {
		t.Fatalf("the route that takes a file reads as %+v", put)
	}
	get, ok := doc.Operation("getTestFile")
	if !ok || get.Class != contract.BytesClass || !get.BytesAnswer || get.Responses[200].Media != "application/octet-stream" || get.Responses[206].Media != "application/octet-stream" {
		t.Fatalf("the route that gives a file reads as %+v", get)
	}
}

// Each way a route leaves the shape of a file is refused by the rule that names it: the class and the mark go together, a body of bytes is
// octet-stream, required and checked by a digest, a file is given by a GET in one of the safe media types and no other, and a type a
// browser would run is never one of them.
func TestTheLintHoldsTheRoutesOfAFileToTheirShape(t *testing.T) {
	for _, m := range []mutation{
		{name: "the class without the mark", from: "      x-launchway-class: bytes\n      x-launchway-scope: organization\n      x-launchway-auth: required\n      x-launchway-permission: test.files\n      x-launchway-bearer: true\n      x-launchway-idempotency: none\n      x-launchway-concurrency: none\n      x-launchway-safety: change\n", to: "      x-launchway-class: default\n      x-launchway-scope: organization\n      x-launchway-auth: required\n      x-launchway-permission: test.files\n      x-launchway-bearer: true\n      x-launchway-idempotency: none\n      x-launchway-concurrency: none\n      x-launchway-safety: change\n", rule: "request-body"},
		{name: "the mark of a body in any other value", from: "x-launchway-body: bytes", to: "x-launchway-body: text", rule: "request-body"},
		{name: "a body of bytes that is not octet-stream", from: "          application/octet-stream:\n            schema:\n              type: string\n              format: binary\n      responses:\n        \"204\"", to: "          text/html:\n            schema:\n              type: string\n              format: binary\n      responses:\n        \"204\"", rule: "request-body"},
		{name: "a body of bytes that is not binary", from: "              type: string\n              format: binary\n      responses:\n        \"204\"", to: "              type: object\n      responses:\n        \"204\"", rule: "request-body"},
		{name: "a body of bytes that is not required", from: "      requestBody:\n        required: true\n", to: "      requestBody:\n        required: false\n", rule: "request-body"},
		{name: "a body of bytes with no digest header", from: "        - name: X-Content-SHA256\n          in: header\n          required: true\n", to: "        - name: X-Content-Sha\n          in: header\n          required: true\n", rule: "request-body"},
		{name: "a body of bytes whose digest header is optional", from: "          in: header\n          required: true\n", to: "          in: header\n          required: false\n", rule: "request-body"},
		{name: "a body of bytes under a key", from: "      x-launchway-idempotency: none\n      x-launchway-concurrency: none\n      x-launchway-safety: change\n", to: "      x-launchway-idempotency: optional\n      x-launchway-concurrency: none\n      x-launchway-safety: change\n", rule: "request-body"},
		{name: "the mark of an answer in any other value", from: "x-launchway-answer: bytes", to: "x-launchway-answer: stream", rule: "answer"},
		{name: "a file that is given by a method that changes things", from: "    get:\n      operationId: getTestFile", to: "    post:\n      operationId: getTestFile", rule: "answer"},
		{name: "a file that is given with no answer of 200", from: "        \"200\":\n          description: The file.\n          content:\n            application/octet-stream:\n              schema:\n                type: string\n                format: binary\n", to: "", rule: "answer"},
		{name: "a file given as html", from: "        \"200\":\n          description: The file.\n          content:\n            application/octet-stream:", to: "        \"200\":\n          description: The file.\n          content:\n            text/html:", rule: "answer"},
		{name: "a file given as JSON", from: "        \"200\":\n          description: The file.\n          content:\n            application/octet-stream:\n              schema:\n                type: string\n                format: binary\n", to: "        \"200\":\n          description: The file.\n          content:\n            application/json:\n              schema:\n                type: object\n                additionalProperties: false\n", rule: "answer"},
		{name: "a part of a file of another type than the file", from: "        \"206\":\n          description: A part of the file.\n          content:\n            application/octet-stream:", to: "        \"206\":\n          description: A part of the file.\n          content:\n            text/plain:", rule: "answer"},
		{name: "an answer that is a file without the mark", from: "      x-launchway-answer: bytes\n", to: "", rule: "answer"},
		{name: "a file answered in the class of JSON", from: "      x-launchway-class: bytes\n      x-launchway-scope: organization\n      x-launchway-auth: required\n      x-launchway-permission: test.files\n      x-launchway-bearer: true\n      x-launchway-idempotency: none\n      x-launchway-concurrency: none\n      x-launchway-safety: read\n", to: "      x-launchway-class: default\n      x-launchway-scope: organization\n      x-launchway-auth: required\n      x-launchway-permission: test.files\n      x-launchway-bearer: true\n      x-launchway-idempotency: none\n      x-launchway-concurrency: none\n      x-launchway-safety: read\n", rule: "request-body"},
	} {
		frag := bytesFragment(t)
		text := strings.Replace(string(frag.Data), m.from, m.to, 1)
		if text == string(frag.Data) {
			t.Errorf("%s: the mutation changed nothing", m.name)
			continue
		}
		frag.Data = []byte(text)
		found := false
		for _, f := range bytesFindings(t, frag) {
			found = found || strings.HasPrefix(f, m.rule+" ")
		}
		if !found {
			t.Errorf("%s: no finding of the rule %s", m.name, m.rule)
		}
	}
}

// A file may be given in the two media types the contract names and no other: a type that a browser runs is never among them.
func TestAFileIsGivenInASafeMediaTypeOnly(t *testing.T) {
	got := contract.AnswerMedia()
	if len(got) != 2 || got[0] != "application/octet-stream" || got[1] != "text/plain" {
		t.Errorf("the media types of a file: %v", got)
	}
}
