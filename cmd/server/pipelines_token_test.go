package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// An API token reads a pipeline, its Flights and one Flight, as it reads the rest of the pipeline. What the pipeline says the caller
// may run is what the start decides for the same token: with the server's own authenticator, a start that refuses tokens is shown as
// one the caller may not do.
func TestAnAPITokenReadsFlightsAndIsToldWhatItsStartWouldBe(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	operator := map[string]string{}
	r.registerWith(operator, hostCodeOf(t, s))
	anOrganizationWithItsOwner(t, r, operator)
	code, out, errOut := ownerTokenOf(t, s, "-break-glass", "-organization", "acme", "-reason", "first run of automation")
	if code != 0 {
		t.Fatalf("an owner token: %d %s", code, errOut)
	}
	token := strings.TrimSuffix(out, "\n")
	// A pipeline that names no pool runs on the Organization's only one, so there is one to run on.
	if status, body, _ := r.call("POST", "/v1/organizations/acme/station-pools", token, `{"name":"builders"}`, "Idempotency-Key", "make-the-pool-1"); status != 201 {
		t.Fatalf("make the pool: %d %s", status, body)
	}
	if status, body, _ := r.call("POST", pipelinesPath, token, `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git"}`, "Idempotency-Key", "make-payments-key"); status != 201 {
		t.Fatalf("make the pipeline: %d %s", status, body)
	}
	for _, path := range []string{"/payments", "/payments/flights"} {
		if status, body, _ := r.call("GET", pipelinesPath+path, token, ""); status != 200 {
			t.Errorf("GET %s: %d %s", path, status, body)
		}
	}
	for _, path := range []string{"/flights/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a99", "/flights/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a99/steps"} {
		if status, body, _ := r.call("GET", "/v1/organizations/acme"+path, token, ""); status != 404 {
			t.Errorf("GET %s: %d %s", path, status, body)
		}
	}
	status, body, _ := r.call("GET", pipelinesPath+"/payments", token, "")
	var read struct {
		Can struct {
			Run bool `json:"run"`
		} `json:"can"`
	}
	if err := json.Unmarshal([]byte(body), &read); status != 200 || err != nil {
		t.Fatalf("read: %d %s", status, body)
	}
	started, text, _ := r.call("POST", pipelinesPath+"/payments/flights", token, `{}`, "Idempotency-Key", "start-payments-key")
	refused := started == 401 || started == 403 || started == 404
	if read.Can.Run == refused {
		t.Errorf("can.run is %v and the start answered %d %s", read.Can.Run, started, text)
	}
	r.stop()
	<-r.done
}
