package contract_test

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

func read(t *testing.T, path string) contract.Fragment {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(".."), path)
	if err != nil {
		t.Fatal(err)
	}
	return contract.Fragment{Name: path, Data: data}
}

func core(t *testing.T) contract.Fragment { return read(t, "core.yaml") }

func things(t *testing.T) contract.Fragment { return read(t, "contract/testdata/things.yaml") }

func build(t *testing.T) *contract.Document {
	t.Helper()
	doc, err := contract.Merge(core(t), things(t))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestTheCoreAndAModuleMergeAndLintClean(t *testing.T) {
	doc := build(t)
	for _, f := range doc.Lint() {
		t.Errorf("finding: %s", f)
	}
	if _, ok := doc.Operation("listThings"); !ok {
		t.Error("the module's operation is not in the merged document")
	}
	if _, ok := doc.Operation("getHealth"); !ok {
		t.Error("the core's operation is not in the merged document")
	}
}

func TestMergeIsTheSameWhateverTheOrderOfTheFragments(t *testing.T) {
	other := contract.Fragment{Name: "other", Data: []byte("paths:\n  /v1/other:\n    get:\n      operationId: other\n")}
	a, err := contract.Merge(core(t), things(t), other)
	if err != nil {
		t.Fatal(err)
	}
	b, err := contract.Merge(core(t), other, things(t))
	if err != nil {
		t.Fatal(err)
	}
	ya, errA := a.YAML()
	yb, errB := b.YAML()
	if errA != nil || errB != nil || string(ya) != string(yb) {
		t.Errorf("the order of the fragments changed the document: %v %v", errA, errB)
	}
}

func TestTheDocumentIsWrittenAndReadBackAsTheSameBytes(t *testing.T) {
	first, err := build(t).YAML()
	if err != nil {
		t.Fatal(err)
	}
	again, err := contract.Parse(first)
	if err != nil {
		t.Fatal(err)
	}
	second, err := again.YAML()
	if err != nil || string(first) != string(second) {
		t.Errorf("a round trip changed the bytes: %v", err)
	}
	if js, jerr := again.JSON(); jerr != nil || !strings.Contains(string(js), `"operationId": "listThings"`) {
		t.Errorf("the JSON form: %v", jerr)
	}
}

func TestMergeRefusesWhatOnlyTheCoreMaySet(t *testing.T) {
	for name, text := range map[string]string{
		"info":            "info:\n  title: mine\n",
		"classes":         "x-launchway-classes:\n  big:\n    max-body-bytes: 1\n    timeout-ms: 1\n",
		"components.resp": "components:\n  responses:\n    X: {}\n",
		"a taken path":    "paths:\n  /v1/health: {}\n",
		"a taken schema":  "components:\n  schemas:\n    Problem: {}\n",
		"a taken code":    "x-launchway-errors:\n  not_found:\n    status: 404\n",
		"not YAML":        "a: [",
		"not an object":   "- 1\n",
	} {
		if _, err := contract.Merge(core(t), contract.Fragment{Name: name, Data: []byte(text)}); err == nil {
			t.Errorf("%s: the fragment was merged", name)
		}
	}
	if _, err := contract.Merge(contract.Fragment{Name: "bad", Data: []byte("a: [")}); err == nil {
		t.Error("a core that is not YAML was merged")
	}
}

func TestParseRefusesWhatTheServerCannotRead(t *testing.T) {
	for name, text := range map[string]string{
		"a class without a limit": "x-launchway-classes:\n  default: {}\n",
		"a class that is a list":  "x-launchway-classes:\n  default: []\n",
		"a code with no status":   "x-launchway-errors:\n  x: {}\n",
		"a path that is a list":   "paths:\n  /x: []\n",
		"a status that is text":   "paths:\n  /x:\n    get:\n      responses:\n        ok: {}\n",
		"a response that is text": "paths:\n  /x:\n    get:\n      responses:\n        \"200\": text\n",
	} {
		if _, err := contract.Parse([]byte(text)); err == nil {
			t.Errorf("%s: the document was read", name)
		}
	}
}

func TestOperationsCarryWhatTheServerNeeds(t *testing.T) {
	doc := build(t)
	op, ok := doc.Operation("createThing")
	if !ok || op.Method != "POST" || op.Success() != 201 || op.Safe() || op.Body == nil || !op.Body.Required {
		t.Fatalf("createThing: %+v", op)
	}
	if _, has := op.Param("header", "Idempotency-Key"); !has || op.Idempotency != "optional" {
		t.Errorf("createThing does not carry its idempotency key: %+v", op.Params)
	}
	list, _ := doc.Operation("listThings")
	if list.List == nil || list.List.MaxLimit != 5 || strings.Join(list.List.Sorts, ",") != "name,created" {
		t.Errorf("the list spec: %+v", list.List)
	}
	if segs := op.Segments(); len(segs) != 4 || !segs[2].Param || segs[2].Text != "organization" {
		t.Errorf("segments: %+v", segs)
	}
}

func TestTheDocumentAnswersWhatItSays(t *testing.T) {
	doc := build(t)
	if c, found := doc.Class("quick"); !found || c.MaxBodyBytes != 0 || c.TimeoutMS != 5000 {
		t.Errorf("class quick: %+v", c)
	}
	if e, found := doc.ErrorCode("not_found"); !found || e.Status != 404 || !e.Universal {
		t.Errorf("error code: %+v", e)
	}
	if n := len(doc.ErrorCodes()); n != 22 {
		t.Errorf("the catalogue has %d codes", n)
	}
	if _, found := doc.Schema("#/components/schemas/Thing"); !found {
		t.Error("a schema cannot be found by its reference")
	}
	if _, found := doc.Operation("nothing"); found {
		t.Error("an operation that does not exist was found")
	}
}

func TestTheFixedHeadersOfADocumentAreReadAndOneThatCouldSplitAnAnswerIsRefused(t *testing.T) {
	data := core(t).Data
	split := strings.Replace(string(data), "  Referrer-Policy: no-referrer\n", "  Referrer-Policy: \"no-referrer\\r\\nSet-Cookie: a=b\"\n", 1)
	if split == string(data) {
		t.Fatal("the core has no Referrer-Policy line to change")
	}
	if _, err := contract.Parse([]byte(split)); !errors.Is(err, contract.ErrDocument) {
		t.Errorf("a header value with a line break: %v", err)
	}
	ok, err := contract.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(ok.ResponseHeaders()) != 6 {
		t.Errorf("%d headers read, want 6", len(ok.ResponseHeaders()))
	}
}
