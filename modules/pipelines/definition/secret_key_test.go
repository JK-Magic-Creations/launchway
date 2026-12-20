package definition

import "testing"

// A secret's key is written as plain segments between slashes: a Station's store resolves "." and "..", so a key that holds one is a
// different key from the one a grant was made for, and an empty segment is no key at all. The file is refused with a pointer to the key.
func TestASecretKeyHoldsOnlyPlainSegments(t *testing.T) {
	for _, key := range []string{"prod/../shared/db", "prod//x", "prod/./x", "./x", "../x", "prod/", "/prod", "prod/x/.."} {
		src := step("image: " + okImage + "\nrun: x\nsecrets: { T: { store: vault, key: '" + key + "' } }")
		r := parseText(src)
		found := false
		for _, p := range r.Problems {
			if p.Code == CodeValue && p.Path == "steps.s.secrets.T.key" {
				found = true
			}
		}
		if !found {
			t.Errorf("the key %q was accepted: %v", key, r.Problems)
		}
	}
	for _, key := range []string{"prod/db", "apps/payments/robot", "a.b/c.d", "k"} {
		valid(t, step("image: "+okImage+"\nrun: x\nsecrets: { T: { store: vault, key: "+key+" } }"))
	}
}
