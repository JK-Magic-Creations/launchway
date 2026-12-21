//go:build runtime

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const vaultEntries = "/v1/organizations/acme/vault/entries"

// An entry of the vault is made, read, listed, changed and removed through the real server; it names where a value is kept and there is no
// way to send a value: a field the contract does not name is refused, and what was tried is in no table of the database. Another
// Organization does not see the entry; a member without vault.admin cannot make one.
func TestRealVaultAnEntryOfTheVaultHoldsNoValueAndIsWalledPerOrganization(t *testing.T) {
	f := startVaultProof(t)
	const planted = "planted-entry-value-5b1e8c77-aa42"
	body := `{"name":"deploy-token","use":"env","store_kind":"vault","store_name":"corp-vault","key":"apps/payments/deploy","field":"token","description":"Token the payments deploy step uses"}`

	// There is no field for a value, however it is named.
	for _, field := range []string{"value", "secret", "ciphertext", "password"} {
		withValue := strings.Replace(body, "{", `{"`+field+`":"`+planted+`",`, 1)
		if status, text, _ := f.r.call("POST", vaultEntries, alice, withValue, "Idempotency-Key", "try-"+field+"-1"); status != 400 {
			t.Errorf("an entry with a field %s: %d %s", field, status, text)
		}
	}
	// The platform's own store does not exist yet.
	if status, text, _ := f.r.call("POST", vaultEntries, alice, strings.Replace(body, `"vault"`, `"own"`, 1), "Idempotency-Key", "try-own-0001"); status != 400 && status != 422 {
		t.Errorf("an entry in the platform's own store: %d %s", status, text)
	}
	if status, text, _ := f.r.call("POST", vaultEntries, developer, body, "Idempotency-Key", "try-dev-0001"); status != 404 { // a denial is answered as a route that is not there
		t.Errorf("a developer makes an entry: %d %s", status, text)
	}
	status, text, _ := f.r.call("POST", vaultEntries, alice, body, "Idempotency-Key", "make-entry-1")
	if status != 201 {
		t.Fatalf("make the entry: %d %s", status, text)
	}
	var made struct {
		ID, Name, Key string
	}
	if err := json.Unmarshal([]byte(strings.NewReplacer(`"id"`, `"ID"`, `"name"`, `"Name"`, `"key"`, `"Key"`, `"id"`, `"ID"`).Replace(text)), &made); err != nil || made.Name != "deploy-token" {
		t.Fatalf("the entry: %s %v", text, err)
	}
	if status, _, _ = f.r.call("POST", vaultEntries, alice, body, "Idempotency-Key", "make-entry-2"); status != 409 {
		t.Errorf("a second entry of the name: %d", status)
	}
	if status, text, _ = f.r.call("GET", vaultEntries+"/deploy-token", developer, ""); status != 200 || !strings.Contains(text, "apps/payments/deploy") {
		t.Errorf("a developer reads the entry: %d %s", status, text)
	}
	if status, text, _ = f.r.call("GET", vaultEntries, developer, ""); status != 200 || !strings.Contains(text, "deploy-token") {
		t.Errorf("the list: %d %s", status, text)
	}
	if status, text, _ = f.r.call("GET", "/v1/organizations/globex/vault/entries/deploy-token", alice, ""); status != 404 {
		t.Errorf("another Organization reads the entry: %d %s", status, text)
	}
	if status, text, _ = f.r.call("PATCH", vaultEntries+"/deploy-token", alice, `{"key":"apps/payments/deploy-v2"}`, "Idempotency-Key", "change-entry-1"); status != 200 || !strings.Contains(text, "deploy-v2") {
		t.Errorf("change the entry: %d %s", status, text)
	}

	entries, search := databaseOf(t, f.setup.url, f.scopes)
	if got := entries("vault.entry_created"); len(got) != 1 || !strings.Contains(got[0], "deploy-token") {
		t.Errorf("the entries of the making: %v", got)
	}
	if got := entries("vault.entry_changed"); len(got) != 1 || !strings.Contains(got[0], `"changed": "key"`) {
		t.Errorf("the entries of the change: %v", got)
	}
	if hits := search("deploy-token"); len(hits) == 0 {
		t.Error("the search of the database finds nothing it surely holds")
	}
	if hits := search(planted); len(hits) != 0 {
		t.Errorf("a value that was tried is in the database: %v", hits)
	}

	if status, text, _ = f.r.call("DELETE", vaultEntries+"/deploy-token", alice, ""); status != 204 {
		t.Errorf("remove the entry: %d %s", status, text)
	}
	if status, _, _ = f.r.call("GET", vaultEntries+"/deploy-token", alice, ""); status != 404 {
		t.Errorf("the removed entry is read: %d", status)
	}
	if got := entries("vault.entry_removed"); len(got) != 1 {
		t.Errorf("the entries of the removal: %v", got)
	}
}
