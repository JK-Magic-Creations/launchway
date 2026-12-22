package main

import (
	"errors"
	"testing"
)

func TestTheNetworksOfProvidersAreNamedAndNarrow(t *testing.T) {
	const one, two = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a91", "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a92"
	got, err := parseProviderNetworks("ID.example.internal:443=192.0.2.7/32, id.example.internal:443=2001:db8::7/128,id.example.internal:8443=198.51.100.0/24@" + one + "+" + two)
	if err != nil || len(got) != 2 || got[0].Address != "id.example.internal:443" || len(got[0].Networks) != 2 || len(got[0].Organizations) != 0 ||
		got[1].Address != "id.example.internal:8443" || got[1].Networks[0].String() != "198.51.100.0/24" || len(got[1].Organizations) != 2 || got[1].Organizations[1].String() != two {
		t.Errorf("%v %v", got, err)
	}
	if got, err = parseProviderNetworks(""); err != nil || len(got) != 0 {
		t.Errorf("nothing given: %v %v", got, err)
	}
	for _, bad := range []string{
		"id.example.internal:443", "id.example.internal:443=", ":443=192.0.2.0/24", "192.0.2.0/24", "id.example.internal:443=192.0.2.7", "id.example.internal=192.0.2.7/32",
		"id.example.internal:0=192.0.2.7/32", "id.example.internal:65536=192.0.2.7/32", "id.example.internal:0443=192.0.2.7/32", "id.example.internal:https=192.0.2.7/32",
		"https://id.example.internal:443=192.0.2.7/32", "id.example.internal/x:443=192.0.2.7/32", "id.example.internal:443=10.0.0.0/8", "id.example.internal:443=0.0.0.0/0",
		"id.example.internal:443=127.0.0.1/32", "id.example.internal:443=169.254.169.254/32", "id.example.internal:443=::1/128", "id.example.internal:443=fe80::/112",
		"id.example.internal:443=::ffff:127.0.0.1/128", "id.example.internal:443=192.0.2.7/32@", "id.example.internal:443=192.0.2.7/32@acme", "id.example.internal:443=192.0.2.7/32@" + one + "+",
		"id.example.internal:443=192.0.2.7/32,id.example.internal:443=192.0.2.8/32@" + one,
	} {
		if got, err = parseProviderNetworks(bad); !errors.Is(err, errProviderNetwork) {
			t.Errorf("%q: %v %v", bad, got, err)
		}
	}
}
