package mask

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"testing"
)

// testSecret is a value the masker hides in the tests. It is not a credential.
const testSecret = "test-only-not-a-secret"

func must(t *testing.T, values ...string) *Masker {
	t.Helper()
	m, err := New(values...)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// through writes text in the pieces cuts says (positions in text, in order) and returns what came out.
func through(t *testing.T, m *Masker, text string, cuts ...int) string {
	t.Helper()
	var out bytes.Buffer
	w := m.Writer(&out)
	prev := 0
	for _, c := range append(cuts, len(text)) {
		if _, err := w.Write([]byte(text[prev:c])); err != nil {
			t.Fatal(err)
		}
		prev = c
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// byteByByte writes text one byte at a time.
func byteByByte(t *testing.T, m *Masker, text string) string {
	t.Helper()
	cuts := make([]int, 0, len(text))
	for i := 1; i < len(text); i++ {
		cuts = append(cuts, i)
	}
	return through(t, m, text, cuts...)
}

// everySplit checks that text comes out as want however it is cut: in one piece, in two at every position, in three at every pair of
// positions (for a short text) and a byte at a time.
func everySplit(t *testing.T, m *Masker, text, want string) {
	t.Helper()
	if got := through(t, m, text); got != want {
		t.Fatalf("in one piece: got %q, want %q", got, want)
	}
	for i := 0; i <= len(text); i++ {
		if got := through(t, m, text, i); got != want {
			t.Fatalf("split at %d: got %q, want %q", i, got, want)
		}
	}
	if len(text) <= 70 {
		for i := 0; i <= len(text); i++ {
			for j := i; j <= len(text); j++ {
				if got := through(t, m, text, i, j); got != want {
					t.Fatalf("splits at %d and %d: got %q, want %q", i, j, got, want)
				}
			}
		}
	}
	if got := byteByByte(t, m, text); got != want {
		t.Fatalf("byte by byte: got %q, want %q", got, want)
	}
}

func TestAValueIsHiddenWhateverTheWriteBoundaries(t *testing.T) {
	multi := "line-one-aaaa\r\nline-two-bbbb\nline-three-cc\rend"
	for _, tc := range []struct {
		name   string
		values []string
		text   string
		want   string
	}{
		{"one value", []string{testSecret}, "before " + testSecret + " after\n", "before *** after\n"},
		{"at the start and the end", []string{testSecret}, testSecret + testSecret, "******"},
		{"a value of several lines, written with the same breaks", []string{multi}, multi, "***\r\n***\n***\rend"},
		{"a value of several lines, written with other breaks", []string{multi}, "line-one-aaaa\nline-two-bbbb\r\nline-three-cc\n", "***\n***\r\n***\n"},
		{"one line of the value alone", []string{multi}, "x line-two-bbbb y", "x *** y"},
		{"a short line of the value is not hidden", []string{"abcdefgh\nij\nklmnopqr"}, "abcdefgh ij klmnopqr", "*** ij ***"},
		{"short values are left alone", []string{"abc", testSecret}, "abc " + testSecret + "\n", "abc ***\n"},
		{"the longer of two overlapping values", []string{"abcd", "abcdefgh"}, "abcdefgh\n", "***\n"},
		{"a value that is the prefix of another, alone", []string{"abcd", "abcdefgh"}, "abcdXY", "***XY"},
		{"a value that starts inside another and ends first", []string{"bcde", "abcdef"}, "abcdef", "***"},
		{"two values that overlap each other", []string{"abcdef", "defghi"}, "abcdefghi", "***"},
		{"a value inside another", []string{"cdef", "abcdefgh"}, "abcdefgh", "***"},
		{"a value that starts inside another, in text no encoding reads", []string{"!bcd!", "a!bcd!ef"}, "a!bcd!ef", "***"},
		{"two values that overlap, in text no encoding reads", []string{"!bcd!e", "d!ef.!g"}, "a!bcd!ef.!g", "a***"},
		{"a value with something that looks like an escape, written as it is", []string{"x%41yzw+q"}, "x%41yzw+q", "***"},
		{"a chain of overlapping matches", []string{"aaaa"}, "aaaaaaaaaaaa", "***"},
		{"two matches that touch", []string{"abcd"}, "abcdabcd", "******"},
		{"a value broken by one byte is not one", []string{"abcdef"}, "abcdXef abcde", "abcdXef abcde"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			everySplit(t, must(t, tc.values...), tc.text, tc.want)
		})
	}
}

// b64Parts are the pieces of a value that a base64 text can carry: the bytes before it in its group, the encoding without the part that
// depends on its neighbors (what must be hidden whatever surrounds it) and the alphabet.
func b64Oracle(pattern string) []string {
	var out []string
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		for k := range 3 {
			s := enc.EncodeToString(append(make([]byte, k), pattern...))
			lead := []int{0, 2, 3}[k]
			if (k+len(pattern))%3 != 0 {
				s = s[:len(s)-1]
			}
			out = append(out, s[lead:])
		}
	}
	return out
}

// forms returns text that carries a value in every form the masker knows, each between ordinary words, and the strings that none of
// the output may contain.
func forms(v string) (text string, banned []string) {
	var b strings.Builder
	banned = append(banned, v)
	b.WriteString("plain=" + v + " ")
	for k := range 3 {
		for tail := range 3 {
			raw := append(append([]byte("xyz")[:k], v...), "uvw"[:tail]...)
			for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
				b.WriteString("b64 " + enc.EncodeToString(raw) + " ")
			}
		}
	}
	// A text that is encoded with a few characters before it, in the same run, is read from some other character than the first.
	for lead := 1; lead < 4; lead++ {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
			b.WriteString("run " + "Zq9X"[:lead] + enc.EncodeToString([]byte(v)) + " ")
		}
		b.WriteString("hexrun " + "fe0"[:min(lead, 3)] + hex.EncodeToString([]byte(v)) + " ")
	}
	banned = append(banned, b64Oracle(v)...)
	for _, h := range []string{hex.EncodeToString([]byte(v)), strings.ToUpper(hex.EncodeToString([]byte(v)))} {
		b.WriteString("hex " + h + " ")
		banned = append(banned, h)
	}
	for _, e := range []string{url.QueryEscape(v), url.PathEscape(v)} {
		b.WriteString("pct " + e + " ")
		banned = append(banned, e)
	}
	b.WriteString("end")
	return b.String(), banned
}

func TestAValueIsHiddenInEveryFormItCanBeWritten(t *testing.T) {
	for _, v := range []string{testSecret, "p@ss w/rd+x%y=z", "ab\ncd-line-two\nef-line-three!", "?>?>?>~~xyzz ü", "ab-_cd?>?>?>?>"} {
		m := must(t, v)
		text, banned := forms(v)
		want := through(t, m, text)
		for _, b := range banned {
			for _, line := range patternsOf(b) {
				if strings.Contains(want, line) && len(line) >= MinMask {
					t.Fatalf("value %q: %q is still in the output %q", v, line, want)
				}
			}
		}
		if !strings.HasPrefix(want, "plain=") || strings.Contains(want, v) || !strings.HasSuffix(want, " end") {
			t.Fatalf("value %q: the text around the forms is kept: %q", v, want)
		}
		// However the text is cut, the output is the same: at every position for the first value, every few positions for the others (the
		// forms text is long, and a run under the race detector and coverage is slow).
		stride := 1
		if v != testSecret {
			stride = 61
		}
		for i := 0; i <= len(text); i += stride {
			if got := through(t, m, text, i); got != want {
				t.Fatalf("value %q, split at %d:\n got %q\nwant %q", v, i, got, want)
			}
		}
		if got := byteByByte(t, m, text); got != want {
			t.Fatalf("value %q, byte by byte:\n got %q\nwant %q", v, got, want)
		}
	}
}

func TestAMultiLineValueIsHiddenInBase64AsAWhole(t *testing.T) {
	pem := "-----BEGIN TEST KEY-----\nQWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXo=\nMDEyMzQ1Njc4OWFiY2RlZg==\n-----END TEST KEY-----\n"
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding} {
		for k := range 3 {
			text := "kubeconfig: " + enc.EncodeToString(append([]byte("..."[:k]), pem...)) + "\n"
			got := byteByByte(t, must(t, pem), text)
			for _, line := range patternsOf(pem) {
				for _, b := range b64Oracle(line) {
					if strings.Contains(got, b) {
						t.Fatalf("alignment %d: %q of the key is in %q", k, b, got)
					}
				}
			}
			if !strings.HasPrefix(got, "kubeconfig: ") || !strings.HasSuffix(got, "\n") {
				t.Fatalf("the words around it are kept: %q", got)
			}
		}
	}
}

// rng is a small deterministic generator for the tests, so a failure can be run again.
type rng struct{ s uint64 }

func newRNG(seed uint64) *rng { return &rng{s: seed*2654435761 + 88172645463325252} }

// IntN returns a number in [0, n).
func (r *rng) IntN(n int) int {
	r.s ^= r.s << 13
	r.s ^= r.s >> 7
	r.s ^= r.s << 17
	return int(r.s>>11) % n
}

// long returns n bytes of letters and digits that do not repeat soon, so no part of it is a value of its own.
func long(n int) string { return longFrom(n, 1) }

// longFrom is long for a seed, so two values of it do not share a start.
func longFrom(n int, seed uint64) string {
	r := newRNG(seed)
	b := make([]byte, n)
	for i := range b {
		b[i] = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"[r.IntN(62)]
	}
	return string(b)
}

func TestAValueLongerThanTheReleaseStepIsHiddenWhateverTheBoundaries(t *testing.T) {
	v := long(3*holdSlack + 123)
	text := strings.Repeat("x", holdSlack-1) + v + strings.Repeat("y", 2*holdSlack+1)
	want := strings.Repeat("x", holdSlack-1) + "***" + strings.Repeat("y", 2*holdSlack+1)
	m := must(t, v)
	for _, cuts := range [][]int{nil, {1}, {holdSlack - 1}, {holdSlack}, {holdSlack + 1}, {2 * holdSlack}, {len(text) - holdSlack}, {len(text) - 1}, {holdSlack, 2 * holdSlack, 3 * holdSlack}, {holdSlack - 1, len(text) - holdSlack - 1}} {
		if got := through(t, m, text, cuts...); got != want {
			t.Fatalf("cuts %v: got %d bytes, want %d", cuts, len(got), len(want))
		}
	}
	if got := byteByByte(t, m, text); got != want {
		t.Fatal("byte by byte")
	}
	r := newRNG(3)
	for range 8 {
		a, b := r.IntN(len(text)), r.IntN(len(text))
		if a > b {
			a, b = b, a
		}
		if got := through(t, m, text, a, b); got != want {
			t.Fatalf("cuts %d and %d", a, b)
		}
	}
}

func TestAnEncodedLongValueIsHidden(t *testing.T) {
	v := long(2*holdSlack + 17)
	text := "k=" + base64.StdEncoding.EncodeToString([]byte("q"+v)) + ";h=" + hex.EncodeToString([]byte(v)) + ";p=" + url.QueryEscape(v) + "."
	m := must(t, v)
	want := through(t, m, text)
	if strings.Contains(want, v[:40]) || strings.Contains(want, hex.EncodeToString([]byte(v[:20]))) || len(want) > 40 {
		t.Fatalf("what is left of the encoded forms: %d bytes", len(want))
	}
	for _, cuts := range [][]int{{1}, {holdSlack}, {len(text) / 2}, {len(text) - 1}, {holdSlack, len(text) - holdSlack}} {
		if got := through(t, m, text, cuts...); got != want {
			t.Fatalf("cuts %v differ", cuts)
		}
	}
}

// reference hides every occurrence of the patterns in text by the plain rule: the union of the occurrences, each run of overlapping
// ones as one ***. It is slow and obvious.
func reference(text string, patterns []string) string {
	covered := make([]bool, len(text))
	for _, p := range patterns {
		for i := 0; i+len(p) <= len(text); i++ {
			if text[i:i+len(p)] == p {
				for j := i; j < i+len(p); j++ {
					covered[j] = true
				}
			}
		}
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if !covered[i] {
			b.WriteByte(text[i])
			continue
		}
		// a covered run is one range unless two ranges only touch
		j := i
		for j < len(text) && covered[j] {
			j++
		}
		b.WriteString(starsFor(text, i, j, patterns))
		i = j - 1
	}
	return b.String()
}

// starsFor writes one *** for each separate range in the covered run [i, j): ranges that overlap are one, ranges that only touch two.
func starsFor(text string, i, j int, patterns []string) string {
	reach := i
	n := 0
	for k := i; k < j; k++ {
		for _, p := range patterns {
			if k+len(p) <= len(text) && text[k:k+len(p)] == p {
				if k >= reach {
					n++
				}
				reach = max(reach, k+len(p))
			}
		}
	}
	return strings.Repeat("***", n)
}

func TestTheWriterAgreesWithASlowReferenceOnRandomText(t *testing.T) {
	r := newRNG(5)
	// The letters g and h and the dot are in no encoding the masker reads, so only the plain rule applies to them.
	pick := func(alphabet string, n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		return string(b)
	}
	for range 400 {
		var patterns []string
		for range 1 + r.IntN(3) {
			patterns = append(patterns, pick("gh.", 4+r.IntN(3)))
		}
		text := pick("gh.\n ", r.IntN(70))
		m := must(t, patterns...)
		want := reference(text, patterns)
		if got := through(t, m, text); got != want {
			t.Fatalf("patterns %q text %q:\n got %q\nwant %q", patterns, text, got, want)
		}
		if got := byteByByte(t, m, text); got != want {
			t.Fatalf("byte by byte, patterns %q text %q:\n got %q\nwant %q", patterns, text, got, want)
		}
		a, b := r.IntN(len(text)+1), r.IntN(len(text)+1)
		if a > b {
			a, b = b, a
		}
		if got := through(t, m, text, a, b); got != want {
			t.Fatalf("cuts %d,%d, patterns %q text %q:\n got %q\nwant %q", a, b, patterns, text, got, want)
		}
	}
}

func TestMaskerWritesWhatCannotBeAMatchAtOnce(t *testing.T) {
	var out bytes.Buffer
	w := must(t, testSecret).Writer(&out)
	if _, err := w.Write([]byte("first line\n")); err != nil {
		t.Fatal(err)
	}
	if out.String() != "first line\n" {
		t.Fatalf("text that cannot start a match is written at once: %q", out.String())
	}
	if _, err := w.Write([]byte("end " + testSecret[:6])); err != nil {
		t.Fatal(err)
	}
	if out.String() != "first line\nend " {
		t.Fatalf("what may start a match is held, the rest written: %q", out.String())
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "first line\nend "+testSecret[:6] {
		t.Fatalf("the held part is written at the end, not hidden since it is no match: %q", out.String())
	}
}

func TestTheLimitsOfAStepAreRefused(t *testing.T) {
	many := make([]string, MaxValues+1)
	for i := range many {
		many[i] = "value-" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	if _, err := New(many[:MaxValues]...); err != nil {
		t.Fatalf("%d values are taken: %v", MaxValues, err)
	}
	if _, err := New(many...); !errors.Is(err, ErrTooManyValues) {
		t.Fatalf("one value too many: %v", err)
	}
	big := strings.Repeat("a", MaxValueBytes)
	if _, err := New(big + "b"); !errors.Is(err, ErrTooMuchSecret) {
		t.Fatalf("a value over the bound: %v", err)
	}
	sixteen := make([]string, MaxTotalBytes/MaxValueBytes)
	for i := range sixteen {
		sixteen[i] = longFrom(MaxValueBytes, uint64(i+10))
	}
	if _, err := New(sixteen...); err != nil {
		t.Fatalf("a megabyte in all is taken: %v", err)
	}
	if _, err := New(append(sixteen, "abcd")...); !errors.Is(err, ErrTooMuchSecret) {
		t.Fatalf("a byte over the total: %v", err)
	}
}

func TestAMaskerWithNothingToHidePassesTextOn(t *testing.T) {
	m := must(t, "abc", "")
	if got := byteByByte(t, m, "abc def\n"); got != "abc def\n" {
		t.Fatalf("got %q", got)
	}
	if got := m.Mask("x"); got != "x" {
		t.Fatalf("got %q", got)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestAFailureOfTheUnderlyingWriterIsReturned(t *testing.T) {
	w := must(t, testSecret).Writer(failingWriter{})
	_, err := w.Write([]byte("some text that is written\n"))
	if err == nil {
		err = w.Flush()
	}
	if err == nil {
		t.Fatal("the failure of the writer under the masker is reported")
	}
}

func TestMaskableIsWhatItSays(t *testing.T) {
	for v, want := range map[string]bool{
		"abc": false, "abcd": true, "界界界界": true, "界界界": false, "a\nbcdef": true, "ab\x00cdef": false,
		strings.Repeat("x", MaxValueBytes): true, strings.Repeat("x", MaxValueBytes+1): false,
	} {
		if Maskable(v) != want {
			t.Errorf("%.12q: Maskable is %v, want %v", v, !want, want)
		}
	}
}

func TestMaskableSaysWhatNewHides(t *testing.T) {
	for _, v := range []string{"abc", "abcd", "界界界界", "界界界", "a\nbcdef", "a\rbcdef", "ab\x00cdef", strings.Repeat("x", 3*holdSlack)} {
		if Maskable(v) {
			// whatever Maskable accepts, a stream written one byte at a time hides
			out := byteByByte(t, must(t, v), "<"+v+">")
			if strings.Contains(out, v) || !strings.HasPrefix(out, "<") || !strings.HasSuffix(out, ">") {
				t.Fatalf("%.20q is maskable and is not hidden: %.40q", v, out)
			}
		}
	}
}
