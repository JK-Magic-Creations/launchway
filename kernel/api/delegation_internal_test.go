package api

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

type secretTarget struct {
	Store, Key string
	First      bool
}

// A delegation stands in for a decision about a secret only as far as it names secrets: a listed one passes, its neighbour and a
// wildcard wider than the list do not, and with no list the first grant of a target is not made.
func TestADelegationThatNamesSecretsStandsInForThoseOnly(t *testing.T) {
	listed := []SecretName{{Store: "local", Key: "app/deploy"}}
	for name, c := range map[string]struct {
		d      *Delegation
		target secretTarget
		passes bool
	}{
		"none at all":                    {nil, secretTarget{Store: "local", Key: "app/deploy"}, false},
		"not held yet":                   {&Delegation{Secrets: listed}, secretTarget{Store: "local", Key: "app/deploy"}, false},
		"a listed key":                   {&Delegation{Secrets: listed, Bound: true}, secretTarget{Store: "local", Key: "app/deploy", First: true}, true},
		"its neighbour":                  {&Delegation{Secrets: listed, Bound: true}, secretTarget{Store: "local", Key: "app/other"}, false},
		"the same key of another store":  {&Delegation{Secrets: listed, Bound: true}, secretTarget{Store: "vault", Key: "app/deploy"}, false},
		"a wildcard wider than the list": {&Delegation{Secrets: listed, Bound: true}, secretTarget{Store: "local", Key: "app/*"}, false},
		"no list, a target with grants":  {&Delegation{Bound: true}, secretTarget{Store: "local", Key: "app/other"}, true},
		"no list, the first grant":       {&Delegation{Bound: true}, secretTarget{Store: "local", Key: "app/other", First: true}, false},
	} {
		call := &Call{delegation: c.d, clk: clock.NewFake(time.Time{})}
		if err := call.FreshPasskeyFor(time.Minute, c.target.Store, c.target.Key, c.target.First); (err == nil) != c.passes {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A handler that says no target cannot be judged against a list.
	if err := FreshPasskey(&Call{delegation: &Delegation{Secrets: listed, Bound: true}, clk: clock.NewFake(time.Time{})}, time.Minute); err == nil {
		t.Error("a delegation limited to secrets passed a decision that names none")
	}
}
