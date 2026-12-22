package pipelines

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
)

// Each value is checked by the rule its field has: a name, an address, a reference, a branch, a path and the settings. A value that
// fails is refused with ErrInvalid, and the value the rule takes is accepted.
func TestTheValuesOfAPipelineAreChecked(t *testing.T) {
	long := strings.Repeat("a", 101)
	cases := []struct {
		name  string
		check func(string) error
		good  []string
		bad   []string
	}{
		{"name", validName,
			[]string{"payments", "Pay-Ments.v2", "a"},
			[]string{"", "-leading", "has space", "a..b", "ends.", "x.git", "x.lock", "trash", long}},
		{"repository address", validURL,
			[]string{"https://git.example.com/acme/payments.git", "ssh://git@git.example.com/acme/payments.git", "git@git.example.com:acme/payments.git"},
			[]string{"", "http://git.example.com/a", "file:///tmp/a", "https://token@git.example.com/a", "https://user:pw@git.example.com/a",
				"ssh://git:pw@git.example.com/a", "https://", "https://git.example.com/a b", "https://git.example.com/a\n",
				"https://git.example.com/a?private_token=x", "https://git.example.com/a#token", "http://git.example.com/a?x=1",
				"ssh://git@git.example.com/a.git?private_token=x", "ssh://git@git.example.com/a.git#token",
				"git@git.example.com:acme/payments.git?private_token=x", "git@git.example.com:acme/payments.git#token",
				"bob@git.example.com:acme/payments.git", "git:pw@git.example.com:acme/payments.git"}},
		{"branch", validBranch,
			[]string{"main", "release/1.2", "feature-x", "feature/x.y", "@", "a@b", "fix{1}", "a/-b", "_x", strings.Repeat("0a", 20)[1:], strings.Repeat("0A", 20)},
			[]string{"", "a..b", "a//b", "release/", "x.lock", "-x", "has space", "a/.b", "HEAD", "refs/heads/main", "a\x01b", "a/b.lock", "a.", "a/.",
				"a@{b", "a~b", "a^b", "a:b", "a?b", "a*b", "a[b", "a\\b", "a;b", "fix#12", "größe", "+x", strings.Repeat("0a", 20), strings.Repeat("0a", 32)}},
		{"definition path", validPath,
			[]string{".launchway/pipeline.yaml", ".launchway/pipelines/build.yaml"},
			[]string{"", "/etc/pipeline.yaml", "../pipeline.yaml", ".launchway/../x.yaml", "a//b", "./pipeline.yaml", "has space.yaml",
				".", "./", "a/", ".launchway/", "a/."}},
	}
	for _, c := range cases {
		for _, v := range c.good {
			if err := c.check(v); err != nil {
				t.Errorf("%s %q is refused: %v", c.name, v, err)
			}
		}
		for _, v := range c.bad {
			if err := c.check(v); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s %q is accepted", c.name, v)
			}
		}
	}
}

// A default branch no Flight can run at is refused with the character that is in the way, and so is a ref given at a start.
func TestABranchNoFlightCanRunAtIsRefusedByTheCharacterInTheWay(t *testing.T) {
	for name, c := range map[string]string{"a;b": ";", "fix#12": "#", "größe": "ö", "x/日本": "日", "a,b": ","} {
		for what, err := range map[string]error{"the default branch": validBranch(name), "a ref": validRef(name)} {
			var refusal *Refusal
			if !errors.As(err, &refusal) || !errors.Is(err, ErrInvalid) || !strings.Contains(refusal.Detail, fmt.Sprintf("holds %q", c)) || !strings.Contains(refusal.Detail, what) {
				t.Errorf("%s %q: %v", what, name, err)
			}
		}
	}
}

// A credential is a reference: a store and a key, with an optional field. A reference with no store or no key is refused, and the
// reference type has no value to hold.
func TestACredentialIsAReferenceNeverAValue(t *testing.T) {
	for _, ok := range []keys.SecretRef{{}, {Store: "vault", Key: "apps/git/robot"}, {Store: "kube", Key: "pkg", Field: "token"}} {
		if err := validCredential(ok); err != nil {
			t.Errorf("reference %+v refused: %v", ok, err)
		}
	}
	for _, bad := range []keys.SecretRef{{Store: "vault"}, {Key: "apps/git"}, {Field: "token"}, {Store: "Vault", Key: "k"},
		{Store: "vault", Key: "has space"}, {Store: "vault", Key: "k", Field: "f g"}} {
		if err := validCredential(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("reference %+v accepted", bad)
		}
	}
	// The value of a secret has no field to go in: the wire form of a reference names three things only.
	b, err := json.Marshal(keys.SecretRef{Store: "vault", Key: "k", Field: "f"})
	if err != nil || string(b) != `{"store":"vault","key":"k","field":"f"}` {
		t.Errorf("a reference's form: %s, %v", b, err)
	}
}

// No settings are defined yet, so the settings are the empty object and anything else is refused.
func TestTheSettingsAreTheEmptyObject(t *testing.T) {
	if got, err := validSettings(json.RawMessage(`{ }`)); err != nil || string(got) != "{}" {
		t.Errorf("an empty object: %s, %v", got, err)
	}
	if got, err := validSettings(nil); err != nil || string(got) != "{}" {
		t.Errorf("no settings: %s, %v", got, err)
	}
	for _, bad := range []string{`{"a":1}`, `[1]`, `"x"`, `null`, `{`} {
		if _, err := validSettings(json.RawMessage(bad)); !errors.Is(err, ErrInvalid) {
			t.Errorf("settings %.20q accepted", bad)
		}
	}
}
