package cli_test

import (
	"net/url"
	"strings"
	"testing"
)

// "delegate" makes nothing: it prints the address of the page where a person decides, which carries what was asked and no token.
func TestDelegatePrintsTheAddressOfWhatWasAsked(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	asked := len(f.requests())
	code, out, errOut := w.run("", "delegate", "--token-id", "tok-1", "--area", "secrets", "--area", "stations",
		"--secret", "env:TOKEN", "--secret", "vault/main:key", "--network", "192.0.2.0/24", "--irreversible", "--days", "7")
	if code != 0 || errOut != "" {
		t.Fatalf("delegate: %d %q", code, errOut)
	}
	if len(f.requests()) != asked || strings.Contains(out, f.token) {
		t.Errorf("delegate called the server or said the token: %q", out)
	}
	_, after, ok := strings.Cut(out, f.srv.URL+"/delegate?")
	if !ok {
		t.Fatalf("no address in %q", out)
	}
	line, _, _ := strings.Cut(after, "\n")
	got, err := url.ParseQuery(line)
	if err != nil {
		t.Fatal(err)
	}
	want := url.Values{"area": {"secrets", "stations"}, "secret": {"env:TOKEN", "vault/main:key"}, "network": {"192.0.2.0/24"},
		"organization": {"acme"}, "token_id": {"tok-1"}, "days": {"7"}, "irreversible": {"1"}}
	if got.Encode() != want.Encode() {
		t.Errorf("the address asks for %q, want %q", got.Encode(), want.Encode())
	}
	if !strings.Contains(out, "env:TOKEN, vault/main:key") || !strings.Contains(out, "7 days") {
		t.Errorf("what is said: %q", out)
	}
	code, out, _ = w.run("", "delegate", "--token-id", "tok-1", "--area", "stations", "--anywhere")
	if code != 0 || !strings.Contains(out, "anywhere=1") || !strings.Contains(out, "every pipeline of the Organization") {
		t.Errorf("stations from anywhere: %d %q", code, out)
	}
}

// What a delegation must say is said before an address is made, and nothing is printed to open when it is not.
func TestDelegateRefusesWhatDoesNotSayEnough(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	whole := []string{"--token-id", "t", "--area", "stations", "--anywhere"}
	for name, args := range map[string][]string{
		"no token":                        {"--area", "stations", "--anywhere"},
		"no area":                         {"--token-id", "t", "--anywhere"},
		"everything and an area":          append([]string{"--everything"}, whole...),
		"no network":                      {"--token-id", "t", "--area", "stations"},
		"a network and anywhere":          append([]string{"--network", "192.0.2.0/24"}, whole...),
		"a word that is no flag":          append([]string{"extra"}, whole...),
		"a flag there is none of":         append([]string{"--nonsense"}, whole...),
		"secrets with none named":         {"--token-id", "t", "--area", "secrets", "--anywhere"},
		"everything with no secret named": {"--token-id", "t", "--everything", "--anywhere"},
		"a secret with no key":            append([]string{"--secret", "env"}, whole...),
		"a secret with no store":          append([]string{"--secret", ":key"}, whole...),
		"a kind there is none of":         append([]string{"--secret", "other/env:key"}, whole...),
		"a secret with a star":            append([]string{"--secret", "env:*"}, whole...),
	} {
		code, out, errOut := w.run("", append([]string{"delegate"}, args...)...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%s: %d %q %q", name, code, out, errOut)
		}
	}
	if code, _, errOut := newWorld(t).run("", append([]string{"delegate"}, whole...)...); code == 0 || errOut == "" {
		t.Errorf("signed in nowhere: %d %q", code, errOut)
	}
}
