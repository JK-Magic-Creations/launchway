package api

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

type secretTarget struct{ Store, Key, Kind string }

// A delegation stands in for a decision about a secret only as far as it names secrets: a listed one passes, its neighbour and a
// wildcard wider than the list do not, and with no list it stands in for none.
func TestADelegationThatNamesSecretsStandsInForThoseOnly(t *testing.T) {
	listed := []SecretName{{Store: "local", Key: "app/deploy"}}
	for name, c := range map[string]struct {
		d      *Delegation
		target secretTarget
		passes bool
	}{
		"none at all":                    {nil, secretTarget{Store: "local", Key: "app/deploy"}, false},
		"not held yet":                   {&Delegation{Secrets: listed}, secretTarget{Store: "local", Key: "app/deploy"}, false},
		"a listed key":                   {&Delegation{Secrets: listed, Bound: true}, secretTarget{Store: "local", Key: "app/deploy"}, true},
		"its neighbour":                  {&Delegation{Secrets: listed, Bound: true}, secretTarget{Store: "local", Key: "app/other"}, false},
		"the same key of another store":  {&Delegation{Secrets: listed, Bound: true}, secretTarget{Store: "vault", Key: "app/deploy"}, false},
		"a wildcard wider than the list": {&Delegation{Secrets: listed, Bound: true}, secretTarget{Store: "local", Key: "app/*"}, false},
		"no list":                        {&Delegation{Bound: true}, secretTarget{Store: "local", Key: "app/other"}, false},
		"a vault entry by its kind":      {&Delegation{Secrets: []SecretName{{Kind: "vault", Store: "prod", Key: "db"}}, Bound: true}, secretTarget{Kind: "vault", Store: "prod", Key: "db"}, true},
		"the other kind of that name":    {&Delegation{Secrets: []SecretName{{Kind: "vault", Store: "prod", Key: "db"}}, Bound: true}, secretTarget{Kind: "kubernetes", Store: "prod", Key: "db"}, false},
		"a vault entry named by no kind": {&Delegation{Secrets: listed, Bound: true}, secretTarget{Kind: "vault", Store: "local", Key: "app/deploy"}, false},
		"a grant named by a kind":        {&Delegation{Secrets: []SecretName{{Kind: "vault", Store: "prod", Key: "db"}}, Bound: true}, secretTarget{Store: "prod", Key: "db"}, false},
	} {
		call := &Call{delegation: c.d, clk: clock.NewFake(time.Time{})}
		if err := call.FreshPasskeyFor(time.Minute, c.target.Kind, c.target.Store, c.target.Key); (err == nil) != c.passes {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A handler that says no target cannot be judged against a list.
	if err := FreshPasskey(&Call{delegation: &Delegation{Secrets: listed, Bound: true}, clk: clock.NewFake(time.Time{})}, time.Minute); err == nil {
		t.Error("a delegation limited to secrets passed a decision that names none")
	}
}

// A route that asks for no passkey of its own, such as revoking a grant, is held to the names only when the request stands on the
// delegation alone.
func TestARouteWithNoPasskeyOfItsOwnIsHeldToTheNamesWhenOnlyTheDelegationLetsItIn(t *testing.T) {
	listed := []SecretName{{Store: "local", Key: "app/deploy"}}
	for name, c := range map[string]struct {
		d      *Delegation
		key    string
		passes bool
	}{
		"no delegation":            {nil, "app/other", true},
		"the caller's own rights":  {&Delegation{Secrets: listed, Bound: true}, "app/other", true},
		"only by it, a listed key": {&Delegation{Secrets: listed, Bound: true, Relied: true}, "app/deploy", true},
		"only by it, another key":  {&Delegation{Secrets: listed, Bound: true, Relied: true}, "app/other", false},
	} {
		if err := (&Call{delegation: c.d}).NamedByDelegation("local", c.key); (err == nil) != c.passes {
			t.Errorf("%s: %v", name, err)
		}
	}
}
