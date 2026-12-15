package main

import (
	"slices"
	"strings"
	"testing"
)

// owner is the caller of the device module's tests who holds every permission of the module.
const owner = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a65"

// A role that does not hold the permission an operation of the device module declares is refused that operation by the real
// server's door: a viewer sees no device at all, a maintainer reads and cannot change, and only an owner changes devices; a
// refusal leaves the devices as they were.
func TestTheRealServerRefusesADeviceOperationToARoleWithoutItsPermission(t *testing.T) {
	var asked []string
	r := start(t, wiring{authenticator: bearer{}, authorizer: holds{asked: &asked, byCaller: map[string][]string{
		viewer:     {"git.read"},
		maintainer: {"devices.read"},
		owner:      {"devices.read", "devices.manage"},
	}}})
	const path = "/v1/organizations/acme/devices"
	newDevice := func(who, serial string) int {
		body := `{"name":"front-desk","platform":"desktop-os","form":"laptop","identifiers":[{"scheme":"serial","value":"` + serial + `"}]}`
		status, _, _ := r.call("POST", path, who, body, "Idempotency-Key", "key-"+serial+"-"+who[len(who)-2:])
		return status
	}
	if status := newDevice(owner, "S1"); status != 201 {
		t.Fatalf("an owner makes a device: %d", status)
	}
	for who, want := range map[string]int{viewer: 404, maintainer: 200, owner: 200} {
		if status, body, _ := r.call("GET", path, who, ""); status != want {
			t.Errorf("the list of devices for %s: %d %s, want %d", who, status, body, want)
		}
	}
	for _, who := range []string{viewer, maintainer} {
		if status := newDevice(who, "S2"); status != 404 {
			t.Errorf("a device made by %s: %d", who, status)
		}
	}
	status, body, _ := r.call("GET", path, owner, "")
	if status != 200 || strings.Contains(body, "S2") || !strings.Contains(body, "S1") {
		t.Errorf("the devices after the refusals: %d %s", status, body)
	}
	for _, want := range []string{"devicesListDevices devices.read", "devicesCreateDevice devices.manage"} {
		if !slices.Contains(asked, want) {
			t.Errorf("the authorizer was never asked %q; it was asked %q", want, asked)
		}
	}
	r.stop()
	<-r.done
}
