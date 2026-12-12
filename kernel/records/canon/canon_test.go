package canon_test

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/canon"
)

func TestNumbersAreWrittenAsTheStandardsTableSays(t *testing.T) {
	for _, c := range []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{9007199254740992, "9007199254740992"},
		{-9007199254740992, "-9007199254740992"},
		{295147905179352830000, "295147905179352830000"},
		{9.999999999999997e22, "9.999999999999997e+22"},
		{1e23, "1e+23"},
		{1.7976931348623157e308, "1.7976931348623157e+308"},
		{4.9406564584124654e-324, "5e-324"},
		{1e21, "1e+21"},
		{1e-6, "0.000001"},
		{1e-7, "1e-7"},
		{1.2345678901234568e20, "123456789012345680000"},
		{0.30000000000000004, "0.30000000000000004"},
		{333333333.33333329, "333333333.3333333"},
		{4.50, "4.5"},
		{2e-3, "0.002"},
		{-1.5e-9, "-1.5e-9"},
		{100, "100"},
	} {
		got, err := canon.Marshal(c.in)
		if err != nil || string(got) != c.want {
			t.Errorf("%v: got %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

func TestANumberJSONCannotCarryIsRefused(t *testing.T) {
	for _, v := range []any{math.NaN(), math.Inf(1), math.Inf(-1), int64(canon.MaxSafeInteger) + 1, -int64(canon.MaxSafeInteger) - 1, json.Number("1e999")} {
		if got, err := canon.Marshal(v); !errors.Is(err, canon.ErrNumber) {
			t.Errorf("%v: got %q, %v; want ErrNumber", v, got, err)
		}
	}
	if got, err := canon.Marshal(int64(canon.MaxSafeInteger)); err != nil || string(got) != "9007199254740992" {
		t.Errorf("the largest safe integer: %q, %v", got, err)
	}
}

func TestStringsAreEscapedMinimally(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", `""`},
		{"plain", `"plain"`},
		{"a\"b\\c/d", `"a\"b\\c/d"`},
		{"\b\f\n\r\t", `"\b\f\n\r\t"`},
		{"\x00\x0f\x1f", `"\u0000\u000f\u001f"`},
		{"\x7f", "\"\x7f\""},
		{"€ö😀", "\"€ö😀\""},
		{"\u2028\u2029", "\"\u2028\u2029\""},
	} {
		got, err := canon.Marshal(c.in)
		if err != nil || string(got) != c.want {
			t.Errorf("%q: got %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	if got, err := canon.Marshal("a\xffb"); !errors.Is(err, canon.ErrString) {
		t.Errorf("invalid UTF-8: %q, %v", got, err)
	}
}

func TestKeysAreSortedByUTF16CodeUnits(t *testing.T) {
	in := map[string]any{"\u20ac": 1, "\r": 2, "\ufb33": 3, "1": 4, "\U0001F600": 5, "\u0080": 6, "\u00f6": 7}
	got, err := canon.Marshal(in)
	want := "{\"\\r\":2,\"1\":4,\"\u0080\":6,\"\u00f6\":7,\"\u20ac\":1,\"\U0001F600\":5,\"\ufb33\":3}"
	if err != nil || string(got) != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestTheStandardsOwnExample(t *testing.T) {
	const in = `{"numbers":[333333333.33333329, 1E30, 4.50, 2e-3, 0.000000000000000000000000001],` +
		`"string":"\u20ac$\u000F\u000aA'\u0042\u0022\u005c\\\"/","literals":[null, true, false]}`
	const want = "{\"literals\":[null,true,false],\"numbers\":[333333333.3333333,1e+30,4.5,0.002,1e-27],\"string\":\"€$\\u000f\\nA'B\\\"\\\\\\\\\\\"/\"}"
	got, err := canon.FromJSON([]byte(in))
	if err != nil || string(got) != want {
		t.Errorf("got %q, %v\nwant %q", got, err, want)
	}
}

func TestNestedValuesAndTheRefusalOfWhatHasNoForm(t *testing.T) {
	got, err := canon.Marshal(map[string]any{"b": []any{true, nil, int64(-3)}, "a": map[string]any{"z": "x", "y": 1.5}})
	if err != nil || string(got) != `{"a":{"y":1.5,"z":"x"},"b":[true,null,-3]}` {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err = canon.Marshal(struct{}{}); !errors.Is(err, canon.ErrType) {
		t.Errorf("a struct: %v", err)
	}
	if _, err = canon.FromJSON([]byte(`{"a":1} 2`)); err == nil {
		t.Error("text after the value was accepted")
	}
	if _, err = canon.FromJSON([]byte(`{"a":`)); err == nil {
		t.Error("a broken document was accepted")
	}
}

func TestAFrameIsMagicThenLengthAndBytesOfEachField(t *testing.T) {
	got, err := canon.Frame("X1", []byte("ab"), nil, []byte{0xff})
	want := []byte{'X', '1', 0, 0, 0, 2, 'a', 'b', 0, 0, 0, 0, 0, 0, 0, 1, 0xff}
	if err != nil || string(got) != string(want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
	// Two different splits of the same bytes are different frames.
	a, aerr := canon.Frame("X1", []byte("ab"), []byte("c"))
	b, berr := canon.Frame("X1", []byte("a"), []byte("bc"))
	if aerr != nil || berr != nil {
		t.Fatal(aerr, berr)
	}
	if string(a) == string(b) {
		t.Error("the frame does not tell where a field ends")
	}
}

// What a verifier reads back must be exactly what was hashed, so FromJSON refuses a text that a lenient reader would quietly change:
// a key named twice (one of the two values would be lost), a lone half of a surrogate pair or bytes that are not UTF-8 (both would
// become U+FFFD) and a whole number written beyond MaxSafeInteger (it would be rounded). A float keeps its value and is accepted.
func TestFromJSONRefusesWhatItWouldOtherwiseChange(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want error
	}{
		"a key named twice":                {`{"a":1,"a":2}`, canon.ErrDuplicateKey},
		"a key named twice, deeper":        {`{"x":[{"b":true,"b":true}]}`, canon.ErrDuplicateKey},
		"a key named twice by its escapes": {`{"a":1,"a":2}`, canon.ErrDuplicateKey},
		"a lone high surrogate":            {`{"a":"\ud800"}`, canon.ErrString},
		"a lone low surrogate":             {`{"a":"x\udc00"}`, canon.ErrString},
		"a high surrogate then text":       {`{"a":"\ud800A"}`, canon.ErrString},
		"a lone surrogate in a key":        {`{"\udbff":1}`, canon.ErrString},
		"bytes that are not UTF-8":         {"{\"a\":\"\xff\"}", canon.ErrString},
		"one beyond the largest integer":   {`{"a":9007199254740993}`, canon.ErrNumber},
		"far beyond the largest integer":   {`{"a":123456789012345678901234}`, canon.ErrNumber},
		"far below the smallest integer":   {`[-9007199254740993]`, canon.ErrNumber},
	} {
		if got, err := canon.FromJSON([]byte(c.text)); !errors.Is(err, c.want) {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
	for text, want := range map[string]string{
		`{"b":"😀","a":-9007199254740992}`:          `{"a":-9007199254740992,"b":"😀"}`,
		`{"a":{"a":1},"b":{"a":2}}`:                `{"a":{"a":1},"b":{"a":2}}`,
		`[9007199254740992, 0.5, 1E30, "\\ud800"]`: `[9007199254740992,0.5,1e+30,"\\ud800"]`,
	} {
		if got, err := canon.FromJSON([]byte(text)); err != nil || string(got) != want {
			t.Errorf("%s: got %q, %v; want %q", text, got, err, want)
		}
	}
}
