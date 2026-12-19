package mask

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

// linesOf returns the lines of wrapped text, which the wrapped value's output must not carry any part of.
func linesOf(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '\r' || r == '\n' })
}

// leaks reports a line of the encoded text whose first characters are still in the output.
func leaks(out, encoded string) (string, bool) {
	for _, line := range linesOf(encoded) {
		if len(line) >= 12 && strings.Contains(out, line[:12]) {
			return line[:12], true
		}
	}
	return "", false
}

func TestAWrappedEncodingOfAValueIsHiddenAtEverySplit(t *testing.T) {
	v := long(300)
	m := must(t, v)
	for _, tc := range []struct {
		name string
		enc  func([]byte) string
	}{
		{"base64", base64.StdEncoding.EncodeToString},
		{"base64 of the URL alphabet", base64.RawURLEncoding.EncodeToString},
		{"hex", hex.EncodeToString},
	} {
		for _, width := range []int{76, 64} {
			for _, nl := range []string{"\n", "\r\n"} {
				name := tc.name + " wrapped at " + string(rune('0'+width/10)) + string(rune('0'+width%10)) + " by " + map[string]string{"\n": "LF", "\r\n": "CRLF"}[nl]
				t.Run(name, func(t *testing.T) {
					encoded := wrap(tc.enc([]byte("k"+v)), width, nl)
					text := "kubeconfig: " + encoded + nl + "done"
					want := through(t, m, text)
					if l, bad := leaks(want, encoded); bad {
						t.Fatalf("%q of the value is still in the output", l)
					}
					if !strings.HasPrefix(want, "kubeconfig: ") || !strings.HasSuffix(want, "done") {
						t.Fatalf("the words around it are kept: %q", want)
					}
					for i := 0; i <= len(text); i++ {
						if got := through(t, m, text, i); got != want {
							t.Fatalf("split at %d:\n got %q\nwant %q", i, got, want)
						}
					}
					if got := byteByByte(t, m, text); got != want {
						t.Fatal("byte by byte")
					}
				})
			}
		}
	}
}

func TestAWrappedEncodingOfALongValueIsHiddenWhereverItIsCut(t *testing.T) {
	v := long(4096)
	m := must(t, v)
	for _, width := range []int{76, 64} {
		for _, nl := range []string{"\n", "\r\n"} {
			for name, enc := range map[string]string{"base64": base64.StdEncoding.EncodeToString([]byte(v)), "hex": hex.EncodeToString([]byte(v))} {
				encoded := wrap(enc, width, nl)
				text := "cfg=" + encoded + nl + "end"
				want := through(t, m, text)
				if l, bad := leaks(want, encoded); bad {
					t.Fatalf("%s at %d: %q of the value is still in the output", name, width, l)
				}
				cuts := []int{1, width, width + 1, width + 2, 2 * (width + len(nl)), holdSlack - 1, holdSlack, holdSlack + 1, len(text) - 1, len(text) - holdSlack}
				r := newRNG(uint64(width + len(nl)))
				for range 10 {
					cuts = append(cuts, 1+r.IntN(len(text)-1))
				}
				for _, c := range cuts {
					if got := through(t, m, text, c); got != want {
						t.Fatalf("%s at %d, cut at %d differs", name, width, c)
					}
				}
				if got := byteByByte(t, m, text); got != want {
					t.Fatalf("%s at %d, byte by byte differs", name, width)
				}
			}
		}
	}
}

// TestALineBreakEndsARunUnlessALineHasEnoughOfIt: a break after fewer than minSegment characters, or more than two break bytes, is the end of the text read.
func TestALineBreakEndsARunUnlessALineHasEnoughOfIt(t *testing.T) {
	v := "abcdefghijklmnop"
	enc := hex.EncodeToString([]byte(v))
	m := must(t, v)
	if got := through(t, m, wrap(enc, minSegment, "\n")); got != "***" {
		t.Fatalf("a line of the least length: %q", got)
	}
	if got := through(t, m, wrap(enc, minSegment-1, "\n")); got == "***" || !strings.Contains(got, enc[:minSegment-1]) {
		t.Fatalf("a line that is too short ends the run, and the text is left: %q", got)
	}
	if got := through(t, m, wrap(enc, 8, "\n\n\n")); strings.Contains(got, "***") {
		t.Fatalf("three break bytes end the run: %q", got)
	}
	if got := through(t, m, wrap(enc, 8, " ")); strings.Contains(got, "***") {
		t.Fatalf("a space ends the run: %q", got)
	}
}

func TestAMultiLineValueIsHiddenLineByLineWithOrWithoutItsIndentation(t *testing.T) {
	v := "{\n    \"token\": \"test-only-not-a-secret\",\n    }\n    \n}\n"
	m := must(t, v)
	log := "start\n    }\n   \n}\n{ ok }\nend\n"
	if got := through(t, m, log); got != log {
		t.Fatalf("lines of space and braces of the value must not hide other text: %q", got)
	}
	for _, text := range []string{
		"x \"token\": \"test-only-not-a-secret\", y",
		"x     \"token\": \"test-only-not-a-secret\",\n",
		"x\"token\": \"test-only-not-a-secret\",x",
	} {
		got := through(t, m, text)
		if strings.Contains(got, "test-only") || !strings.Contains(got, "***") {
			t.Fatalf("the line of the value is hidden: %q gives %q", text, got)
		}
	}
	everySplit(t, m, "log:     \"token\": \"test-only-not-a-secret\",\n", "log:     ***\n")
}
