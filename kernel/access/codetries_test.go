package access

import (
	"fmt"
	"testing"
	"time"
)

var triesNow = func() time.Time { return time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC) }

// The memory of code tries is bounded and never shuts a new caller out: when every place is slowed, the oldest is forgotten.
func TestAFullMemoryOfCodeTriesForgetsTheOldestAndRefusesNobodyNew(t *testing.T) {
	a := newAddressTries()
	now := triesNow()
	for i := range codeAddresses + 10 {
		if !a.take(fmt.Sprintf("address %d", i), "", now.Add(time.Duration(i)*time.Microsecond)) {
			t.Fatalf("the first try of address %d", i)
		}
	}
	if len(a.tries) > codeAddresses {
		t.Errorf("the memory holds %d places", len(a.tries))
	}
	if _, held := a.tries["address 0 "]; held {
		t.Error("the oldest place is still held")
	}
}

func TestAnAddressIsSlowedForEachCodeByItself(t *testing.T) {
	a := newAddressTries()
	now := triesNow()
	for range CodeTriesFree {
		if !a.take("192.0.2.1", "one", now) {
			t.Fatal("a free try")
		}
	}
	if a.take("192.0.2.1", "one", now) {
		t.Error("a try beyond the free ones")
	}
	if !a.take("192.0.2.1", "two", now) {
		t.Error("tries at one code shut another behind the same address out")
	}
	if a.take("192.0.2.1", "one", now.Add(-time.Hour)) {
		t.Error("a clock that went back gave a try back")
	}
	if !a.take("192.0.2.1", "one", now.Add(CodeAddressEvery)) {
		t.Error("a try did not come back")
	}
	a.give("192.0.2.1", "one", now.Add(CodeAddressEvery))
	if !a.take("192.0.2.1", "one", now.Add(CodeAddressEvery)) {
		t.Error("a try given back")
	}
}

// One holder of an IPv6 /48 has many /64s: together they have a larger allowance, and no more.
func TestTheNetworksOfOneSiteShareALargerAllowance(t *testing.T) {
	a := newAddressTries()
	now := triesNow()
	took := 0
	for i := range 200 {
		if a.take(fmt.Sprintf("2001:db8:1:%x::/64", i), "", now) {
			took++
		}
	}
	if took != CodeTriesFree*familyShare {
		t.Errorf("one /48 had %d tries, want %d", took, CodeTriesFree*familyShare)
	}
	if !a.take("2001:db8:2::/64", "", now) {
		t.Error("another site was shut out")
	}
}
