package access

import (
	"fmt"
	"testing"
	"time"
)

// The memory of code tries is bounded: when every place holds an address that is still slowed, a new address is refused (it
// fails closed); once the tries of the held addresses have come back, they are forgotten and a new address gets its free tries.
func TestTheMemoryOfCodeTriesIsBoundedAndFailsClosed(t *testing.T) {
	a := newAddressTries()
	now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	for i := range codeAddresses {
		if !a.take(fmt.Sprintf("address %d", i), now) {
			t.Fatalf("the first try of address %d", i)
		}
	}
	if a.take("a new address", now) {
		t.Error("a new address was let in while every place holds one that is slowed")
	}
	later := now.Add(CodeAddressEvery)
	if !a.take("a new address", later) {
		t.Error("a new address once the others' tries came back")
	}
	if len(a.tries) > codeAddresses {
		t.Errorf("the memory holds %d addresses", len(a.tries))
	}
	for range CodeTriesFree - 1 {
		if !a.take("a new address", later) {
			t.Fatal("a free try")
		}
	}
	if a.take("a new address", later) {
		t.Error("a try beyond the free ones")
	}
	if a.take("a new address", later.Add(-time.Hour)) {
		t.Error("a clock that went back gave a try back")
	}
}
