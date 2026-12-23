package main

import (
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"
)

// keyringOf writes the setup's keyring with a key of each reference, each made of one letter.
func keyringOf(t *testing.T, s setup, refs map[string]string) {
	t.Helper()
	var keys []string
	for ref, letter := range refs {
		keys = append(keys, `"`+ref+`": "`+hex.EncodeToString([]byte(strings.Repeat(letter, 32)))+`"`)
	}
	if err := os.WriteFile(s.keyring, []byte(`{"keys": {`+strings.Join(keys, ",")+`}}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The root key is changed: rewrap-keys moves the keys of the installation, the peer key among them, and of the Organizations to
// the new one, after which the old one is thrown away and the server starts and uses them.
func TestAfterRewrapKeysTheOldRootKeyCanBeThrownAway(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	if code, _, errOut := createOrganizationOf(t, s, "-slug", "acme", "-name", "Acme", "-reason", "first run", "-no-token"); code != 0 {
		t.Fatalf("create-organization: %d %s", code, errOut)
	}
	if code, _, errOut := hostCommandAs(t, "rotate-peer-key", s.hostArgs()); code != 0 {
		t.Fatalf("rotate-peer-key: %d %s", code, errOut)
	}
	r.stop()
	<-r.done

	ref := slices.Index(s.args, "-key-ref") + 1
	s.args[ref] = "next"
	keyringOf(t, s, map[string]string{keyRef: "r", "next": "n"})
	code, out, errOut := hostCommandAs(t, "rewrap-keys", s.hostArgs())
	// The directory's data key and the peer key, and the data and index keys of the Organization.
	if code != 0 || !strings.HasPrefix(out, "2 keys of the installation and 2 of Organizations are now wrapped under next.") {
		t.Fatalf("rewrap-keys: exit %d, %q, %s", code, out, errOut)
	}

	keyringOf(t, s, map[string]string{"next": "n"})
	if code, out, errOut = hostCommandAs(t, "rewrap-keys", s.hostArgs()); code != 0 || !strings.HasPrefix(out, "0 keys of the installation and 0 ") {
		t.Fatalf("a second run with the old key gone: exit %d, %q, %s", code, out, errOut)
	}
	r = startOn(t, s, wiring{})
	if code, out, errOut = hostCommandAs(t, "setup-code", s.hostArgs()); code != 0 || out == "" {
		t.Errorf("setup-code, which seals under the directory's key: %d %s", code, errOut)
	}
	if code, out, errOut = ownerTokenOf(t, s, "-organization", "acme", "-reason", "after the change"); code != 0 || !strings.HasPrefix(out, "lwp_") {
		t.Errorf("owner-token in the Organization: %d %s", code, errOut)
	}
	r.stop()
	<-r.done
}
