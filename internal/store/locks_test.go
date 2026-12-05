package store

import "testing"

// Two names, one number, would be one lock: every fixed number is its own, and the keyed class is none of them.
func TestFixedLockNumbersAreUnique(t *testing.T) {
	seen := map[int]string{}
	for name, n := range FixedLocks {
		if other, dup := seen[n]; dup {
			t.Errorf("%s and %s are both advisory lock %d", name, other, n)
		}
		seen[n] = name
	}
	if n := LockScalingLegacy; seen[n] != "LockAudit" {
		t.Errorf("the legacy scaling number %d is the one the audit holds, and no other fixed lock's", n)
	}
	if LockClassKeyed == 0x4C574442 {
		t.Error("the keyed class is the class the database adapter's session lock uses")
	}
	classes := map[string]int{"LockClassKeyed": LockClassKeyed, "LockClassOnline": LockClassOnline, "LockClassTestServer": LockClassTestServer, "the database adapter's session lock": 0x4C574442}
	for a, x := range classes {
		for b, y := range classes {
			if a < b && x == y {
				t.Errorf("the lock classes %s and %s are both %#x", a, b, x)
			}
		}
	}
	if LockClassTestServer == 0x4C574442 || LockClassTestServer == LockClassKeyed {
		t.Error("the test server's class must differ from the keyed class and from the class the database adapter's session lock uses")
	}
}
