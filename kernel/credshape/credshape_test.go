package credshape_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/credshape"
)

func TestEveryShapeIsFoundAndRedacted(t *testing.T) {
	for _, s := range credshape.Shapes() {
		text := "value " + s.Sample + " end"
		if kind, at := credshape.Find(text); kind != s.Kind || at < len("value ")-1 {
			t.Errorf("%s: found %q at %d", s.Kind, kind, at)
		}
		if got := credshape.Redact(text); !strings.Contains(got, "[redacted]") || credshape.Looks(got) {
			t.Errorf("%s: redacted to %q", s.Kind, got)
		}
	}
}

func TestWhatIsNotACredentialIsLetThrough(t *testing.T) {
	for _, text := range []string{"eu-west-1", "postgres://app:$PASSWORD@db/x", "https://user@host/path", "release-2", "task-" + strings.Repeat("a", 45)} {
		if kind, _ := credshape.Find(text); kind != "" {
			t.Errorf("%q is taken for %s", text, kind)
		}
	}
}
