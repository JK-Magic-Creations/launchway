package access_test

import (
	"fmt"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
)

// Only a try that names the live code is counted against it: any number of well-formed guesses that do not know its id, from
// any number of addresses, leave the holder all their tries.
func TestTriesThatDoNotNameTheCodeDoNotUseItUp(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	code, err := s.svc.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	other := "lwc_kkkk-aaaa-bbbb-cccc-dddd-eeee-ffff-gggg-kkkk-aaaa-bbbb-cccc-ddda"
	for i := range access.CodeTriesBurst + 10 {
		b := newBrowser(fmt.Sprintf("198.51.%d.%d", i/200+1, i%200+1))
		if got := s.do(b, "POST", "/v1/access/setup/start", map[string]string{"code": other}); got.status != 401 {
			t.Fatalf("a code of another id: %d", got.status)
		}
	}
	if got := s.do(newBrowser("192.0.2.40"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 200 {
		t.Errorf("the right code after the flood: %d %s", got.status, got.body)
	}
}
