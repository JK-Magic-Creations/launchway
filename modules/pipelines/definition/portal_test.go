package definition

import (
	"strings"
	"testing"
)

// The portal's home shows these files and says what the server answers to them, so the parser is asked here.
func TestThePortalExamplesAreAnsweredAsThePortalSays(t *testing.T) {
	for _, name := range []string{"build.yaml", "build-test.yaml"} {
		src := readDoc(t, "portal/examples/"+name)
		if r := parseText(src); r.Definition == nil || len(r.Problems) != 0 {
			t.Errorf("%s is refused:\n%s", name, r.Problems.Format([]byte(src)))
		}
		asks := parseText(src + readDoc(t, "portal/examples/approval.yaml"))
		said := strings.TrimSpace(readDoc(t, "portal/examples/refusal.txt"))
		if len(asks.Problems) != 1 || !strings.HasSuffix(asks.Problems[0].String(), ": "+said) {
			t.Errorf("%s with an approval is not refused as the portal says:\n%v", name, asks.Problems)
		}
	}
}
