package main

import (
	"errors"
	"testing"
)

func TestTheNetworksOfProvidersAreNamedAndNarrow(t *testing.T) {
	got, err := parseProviderNetworks("ID.example.internal=192.0.2.7/32, id.example.internal=2001:db8::7/128,other.example.internal=198.51.100.0/24")
	if err != nil || len(got) != 2 || len(got["id.example.internal"]) != 2 || got["other.example.internal"][0].String() != "198.51.100.0/24" {
		t.Errorf("%v %v", got, err)
	}
	if got, err = parseProviderNetworks(""); err != nil || len(got) != 0 {
		t.Errorf("nothing given: %v %v", got, err)
	}
	for _, bad := range []string{
		"id.example.internal", "id.example.internal=", "=192.0.2.0/24", "192.0.2.0/24", "id.example.internal=192.0.2.7", "id.example.internal:443=192.0.2.7/32",
		"https://id.example.internal=192.0.2.7/32", "id.example.internal/x=192.0.2.7/32", "id.example.internal=10.0.0.0/8", "id.example.internal=0.0.0.0/0",
		"id.example.internal=127.0.0.1/32", "id.example.internal=169.254.169.254/32", "id.example.internal=::1/128", "id.example.internal=fe80::/112",
		"id.example.internal=::ffff:127.0.0.1/128",
	} {
		if got, err = parseProviderNetworks(bad); !errors.Is(err, errProviderNetwork) {
			t.Errorf("%q: %v %v", bad, got, err)
		}
	}
}
