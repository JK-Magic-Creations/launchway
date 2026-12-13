package api_test

import (
	"strings"
	"testing"
)

// The response is checked against the contract on every request, and the contract's response schemas are closed: a handler that
// answers with a field the contract does not have is an internal error, the answer is not sent, and the change is rolled back.
func TestAResponseWithAFieldTheContractLacksIsRefusedAndTheChangeIsRolledBack(t *testing.T) {
	w := newWalledWorld(t, nil)
	id := w.acmeIDs[0]
	got := w.do("PUT", acmeWidgets+"/"+id, "alice", `{"name":"leak"}`)
	if got.status != 500 || got.code(t) != "internal_error" || strings.Contains(string(got.body), "s3cret") {
		t.Fatalf("a response with an undeclared field: %d %s", got.status, got.body)
	}
	if again := w.do("GET", acmeWidgets+"/"+id, "alice", ""); !strings.Contains(string(again.body), "acme-one") {
		t.Errorf("the change of a refused response was kept: %s", again.body)
	}
	if ok := w.do("PUT", acmeWidgets+"/"+id, "alice", `{"name":"fine"}`); ok.status != 200 || strings.Contains(string(ok.body), "secret") {
		t.Errorf("a response that fits: %d %s", ok.status, ok.body)
	}
}
