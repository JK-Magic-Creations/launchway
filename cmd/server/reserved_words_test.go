package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// topLevelWords are the first words of the addresses the product answers or will answer on a host, apart from the interface's
// own routes, which the test reads from the contract: the Git transport's prefix, the probe port, the web interface and the
// well-known paths. An address whose first word an Organization could take would be shadowed by that Organization's own
// addresses, so every word here must be one no Organization can hold. Add the word here when a part starts to answer at it, and
// reserve it in the kernel's list (kernel/tenancy/internal/core/state.go).
func topLevelWords() []string {
	return []string{
		"git",                        // the Git transport's old prefix (-git-address-prefix)
		"ready", "health", "metrics", // the probe port and what a monitor asks for
		"well-known", "robots", "favicon", "sitemap", // the paths a browser or a crawler asks for
		"login", "logout", "signin", "signout", "signup", "register", "settings", "dashboard", "console", "admin", "account",
		"organizations", "new", "docs", "help", "assets", "static", // the web interface
	}
}

// Every first word of an address the product answers is a word no Organization can hold: the committed contract's top-level
// routes and the planned words. Adding a route, or a word to the list above, without reserving it fails here.
func TestEveryTopLevelWordOfTheProductsAddressesIsOneNoOrganizationCanHold(t *testing.T) {
	doc, err := contract.Parse(repoFile(t, "api/openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	words := topLevelWords()
	for _, op := range doc.Operations() {
		first, _, _ := strings.Cut(strings.TrimPrefix(op.Path, "/"), "/")
		if first != "" && !slices.Contains(words, first) {
			words = append(words, first)
		}
	}
	if !slices.Contains(words, "v1") {
		t.Fatal("the contract has no /v1 route: the test reads nothing")
	}
	for _, w := range words {
		if !admin.CannotBeSlug(w) {
			t.Errorf("an Organization may take %q, the first word of an address the product answers: reserve it in kernel/tenancy/internal/core/state.go", w)
		}
	}
}
