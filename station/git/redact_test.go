package git

import (
	"net/url"
	"testing"
)

// The cases of the old product's redaction, which this package keeps.
func TestRedactURLs(t *testing.T) {
	for in, want := range map[string]string{
		"https://git.example/a/b.git":                         "https://git.example/a/b.git",
		"https://bot:s3cret@git.example/a/b.git":              "https://***@git.example/a/b.git",
		"fetching https://tok@h/r: fatal: not found":          "fetching https://***@h/r: fatal: not found",
		"ssh://git@host/r and http://u:p@x/y":                 "ssh://***@host/r and http://***@x/y",
		"/var/data/repo":                                      "/var/data/repo",
		"mail someone@example.com about https://example.com/": "mail someone@example.com about https://example.com/",
	} {
		if got := redactURLs(in); got != want {
			t.Errorf("redactURLs(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactURLsHidesTokenQueryParameters(t *testing.T) {
	if got := redactURLs("GET https://h/r.git?token=abc&x=1 failed"); got != "GET https://h/r.git?token=***&x=1 failed" {
		t.Errorf("%q", got)
	}
	u, err := url.Parse("https://h/r.git?Access_Token=abc")
	if err != nil || !hasSecretQuery(u) {
		t.Errorf("a token-named query parameter is a secret, whatever its case")
	}
	u, err = url.Parse("https://h/r.git?ref=main")
	if err != nil {
		t.Fatal(err)
	}
	if hasSecretQuery(u) {
		t.Errorf("a ref is not a secret")
	}
}
