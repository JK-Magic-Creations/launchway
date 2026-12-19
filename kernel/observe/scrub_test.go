package observe_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/observe"
)

type printed struct{ text string }

func (p printed) String() string { return p.text }

// A line that is written through Scrub holds none of the credentials the platform makes, in a message, an attribute, a group, an
// attribute given to the logger beforehand, an error that quotes one, a value that prints itself, or the headers of a request; and
// the values of the headers that carry a credential are hidden whatever they hold. What is not a credential is written as it was.
func TestScrubHidesEveryCredentialFromTheLine(t *testing.T) {
	const secret = "lwp" + "_0123456789abcdefABCDEF"
	var out bytes.Buffer
	log := slog.New(observe.Scrub(slog.NewJSONHandler(&out, nil))).With("note", "carried "+secret, slog.Group("held", "again", secret)).WithGroup("request")
	log.Info("a message that quotes "+secret,
		"value", secret,
		"plain", "nothing to hide: lwx_ and lwp_short",
		"authorization", "Bearer something that is no token",
		"Cookie", "__Host-lw_session=abc",
		"set-cookie", "a=b",
		slog.Group("inner", slog.String("deep", "x "+secret+" y"), slog.Group("deeper", "Authorization", "Basic abc")),
		"err", fmt.Errorf("could not check %s: %w", secret, errors.New("lws_zyxwvutsrqponm")),
		"printed", printed{text: "it says " + secret},
		"headers", http.Header{"Authorization": {"Bearer " + secret}, "X-Other": {"is " + secret}, "Accept": {"text/plain"}},
		"fields", map[string][]string{"Cookie": {"a=b"}, "Name": {secret}},
		"pairs", map[string]string{"set-cookie": "a=b", "name": secret, "kind": "plain"},
		"number", 42,
	)
	line := out.String()
	for _, hidden := range []string{secret, "lws_zyxwvutsrqponm", "Bearer something", "abc", "a=b", "Basic", "0123456789abcdef"} {
		if strings.Contains(line, hidden) {
			t.Errorf("the line holds %q: %s", hidden, line)
		}
	}
	for _, kept := range []string{"nothing to hide: lwx_ and lwp_short", "text/plain", `"kind":"plain"`, `"number":42`, observe.Redacted} {
		if !strings.Contains(line, kept) {
			t.Errorf("the line lost %q: %s", kept, line)
		}
	}
}

// Scrub passes on what the handler it wraps decides: a level it does not write is not worked on.
func TestScrubAsksTheHandlerItWrapsWhichLevelsItWrites(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(observe.Scrub(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelWarn})))
	log.Info("lwp_0123456789abcdefABCDEF")
	if out.Len() != 0 {
		t.Errorf("a line below the level was written: %s", out.String())
	}
	log.Warn("lwp_0123456789abcdefABCDEF")
	if out.Len() == 0 || strings.Contains(out.String(), "0123456789abcdef") {
		t.Errorf("a line at the level: %q", out.String())
	}
}

type pointerPrinted struct{ text string }

func (p *pointerPrinted) String() string { return p.text }

// A nil pointer that prints itself does not stop the line from being written.
func TestScrubWritesANilPointerThatPrintsItself(t *testing.T) {
	var out bytes.Buffer
	var nothing *pointerPrinted
	slog.New(observe.Scrub(slog.NewJSONHandler(&out, nil))).Info("a nil", "value", nothing)
	if !strings.Contains(out.String(), `"msg":"a nil"`) {
		t.Errorf("the line was not written: %q", out.String())
	}
}

type holder struct {
	Name  string
	Token string
}

type marshals struct{}

func (marshals) MarshalJSON() ([]byte, error) {
	return []byte(`{"code":"lwc_agik-dmwd-3fz2-aaaa-bbbb"}`), nil
}

// A credential is hidden however it is spelled and wherever a value holds it: a recovery or host code typed in capitals, with spaces
// or tabs between its groups; and a value of any kind that holds one (a struct, a slice, a map of any, a value that marshals itself).
func TestScrubHidesACodeInEverySpellingAndInEveryKindOfValue(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(observe.Scrub(slog.NewJSONHandler(&out, nil)))
	log.Info("typed LWC_AGIK-DMWD-3FZ2-AAAA-BBBB and lwc_agik dmwd 3fz2 aaaa bbbb and lwc_agik\tdmwd\t3fz2\taaaa\tbbbb",
		"upper", "LWP_0123456789ABCDEFabcdef",
		"struct", holder{Name: "x", Token: "lws" + "_0123456789abcdefABCDEF"},
		"pointer", &holder{Name: "y", Token: "lwp" + "_0123456789abcdefABCDEF"},
		"slice", []string{"fine", "lwp_0123456789abcdefABCDEF"},
		"any", map[string]any{"deep": []any{"lwi_0123456789abcdefABCDEF"}},
		"marshaler", marshals{},
		"plain", holder{Name: "z", Token: "nothing"},
	)
	line := out.String()
	for _, hidden := range []string{"AGIK", "agik", "dmwd", "DMWD", "0123456789", "bbbb", "BBBB"} {
		if strings.Contains(line, hidden) {
			t.Errorf("the line holds %q: %s", hidden, line)
		}
	}
	if !strings.Contains(line, `"plain":{"Name":"z","Token":"nothing"}`) {
		t.Errorf("what holds no credential was changed: %s", line)
	}
}
