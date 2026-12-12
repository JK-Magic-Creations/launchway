// Package canon writes the two canonical forms the records part hashes: JSON as RFC 8785 describes it (sorted keys, the
// shortest number text, minimal string escapes), and a sequence of fields each preceded by its length. Only the standard
// library is used, so a verifier outside the kernel can copy the file as it is.
package canon

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// MaxSafeInteger is the largest whole number a JSON number carries without losing a digit (2^53).
const MaxSafeInteger = 1 << 53

// The errors of the encoder.
var (
	// ErrNumber means a number that JSON cannot carry: not a number, infinite, or a whole number beyond MaxSafeInteger.
	ErrNumber = errors.New("canon: a number JSON cannot carry exactly")
	// ErrString means text that is not valid UTF-8.
	ErrString = errors.New("canon: a string that is not valid UTF-8")
	// ErrType means a value that has no JSON form here.
	ErrType = errors.New("canon: a value with no canonical JSON form")
	// ErrTooLong means a field of a frame that is longer than four bytes can say.
	ErrTooLong = errors.New("canon: a field longer than 4 GiB")
	// ErrDuplicateKey means a JSON object that names a key twice.
	ErrDuplicateKey = errors.New("canon: a key named twice in one object")
)

// Marshal returns the canonical JSON text of v. v is built of nil, bool, string, the integer types, float64,
// json.Number, []any and map[string]any.
func Marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	if err := write(&b, v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// FromJSON reads a JSON text and writes it canonically: what a database that stores jsonb gives back is brought to the
// bytes the writer hashed. It refuses what a lenient reader would change without a word, so that what it writes is what the
// text says: a key named twice in one object (ErrDuplicateKey), bytes that are not UTF-8 or an escape that is half of a
// surrogate pair (ErrString), and a whole number written beyond MaxSafeInteger (ErrNumber).
func FromJSON(text []byte) ([]byte, error) {
	if !utf8.Valid(text) {
		return nil, ErrString
	}
	if err := checkEscapes(text); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()
	v, err := readValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: text after the value", ErrType)
	}
	return Marshal(v)
}

// readValue reads one value token by token, so that an object that names a key twice is seen, and checks every number.
func readValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch x := tok.(type) {
	case json.Delim:
		switch x {
		case '{':
			return readObject(dec)
		case '[':
			return readArray(dec)
		}
		return nil, fmt.Errorf("%w: %q where a value belongs", ErrType, x)
	case json.Number:
		return x, checkNumber(x)
	}
	return tok, nil
}

func readObject(dec *json.Decoder) (any, error) {
	out := map[string]any{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("%w: a key that is not text", ErrType)
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateKey, key)
		}
		if out[key], err = readValue(dec); err != nil {
			return nil, err
		}
	}
	_, err := dec.Token() // the closing brace
	return out, err
}

func readArray(dec *json.Decoder) (any, error) {
	out := []any{}
	for dec.More() {
		v, err := readValue(dec)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	_, err := dec.Token() // the closing bracket
	return out, err
}

// checkNumber refuses a whole number written as one (no fraction, no exponent) beyond MaxSafeInteger: it would be read as the
// nearest number JSON carries, which is not the number written. A number with a fraction or an exponent is a float as written and
// keeps its value.
func checkNumber(n json.Number) error {
	s := string(n)
	if strings.ContainsAny(s, ".eE") {
		return nil
	}
	if i, err := strconv.ParseInt(s, 10, 64); err != nil || i > MaxSafeInteger || i < -MaxSafeInteger {
		return fmt.Errorf("%w: %s", ErrNumber, s)
	}
	return nil
}

// checkEscapes refuses a \u escape inside a string that is half of a surrogate pair: a high half not followed at once by a low
// half, or a low half not preceded by a high one. The standard library would read either as U+FFFD.
func checkEscapes(text []byte) error {
	inString, highPending := false, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case !inString:
			inString = c == '"'
			continue
		case c == '"':
			inString = false
		case c == '\\' && i+1 < len(text) && text[i+1] == 'u' && i+5 < len(text):
			u, err := strconv.ParseUint(string(text[i+2:i+6]), 16, 16)
			if err != nil {
				return fmt.Errorf("%w: a broken escape", ErrString)
			}
			low := u >= 0xdc00 && u <= 0xdfff
			if highPending != low {
				return fmt.Errorf("%w: half of a surrogate pair", ErrString)
			}
			highPending = u >= 0xd800 && u <= 0xdbff
			i += 5
			continue
		case c == '\\':
			i++ // the escaped character, which cannot end the string
		}
		if highPending {
			return fmt.Errorf("%w: half of a surrogate pair", ErrString)
		}
	}
	return nil
}

func write(b *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case string:
		return writeString(b, x)
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			return fmt.Errorf("%w: %q", ErrNumber, string(x))
		}
		return writeFloat(b, f)
	case float64:
		return writeFloat(b, x)
	case []any:
		return writeArray(b, x)
	case map[string]any:
		return writeObject(b, x)
	default:
		return writeInteger(b, v)
	}
	return nil
}

func writeInteger(b *bytes.Buffer, v any) error {
	var n int64
	switch x := v.(type) {
	case int:
		n = int64(x)
	case int32:
		n = int64(x)
	case int64:
		n = x
	case uint32:
		n = int64(x)
	default:
		return fmt.Errorf("%w: %T", ErrType, v)
	}
	if n > MaxSafeInteger || n < -MaxSafeInteger {
		return fmt.Errorf("%w: %d", ErrNumber, n)
	}
	b.WriteString(strconv.FormatInt(n, 10))
	return nil
}

func writeArray(b *bytes.Buffer, a []any) error {
	b.WriteByte('[')
	for i, e := range a {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := write(b, e); err != nil {
			return err
		}
	}
	b.WriteByte(']')
	return nil
}

// writeObject sorts the keys by their UTF-16 code units, as the standard says (which differs from byte order for text
// beyond the first plane).
func writeObject(b *bytes.Buffer, m map[string]any) error {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return lessUTF16(keys[i], keys[j]) })
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := writeString(b, k); err != nil {
			return err
		}
		b.WriteByte(':')
		if err := write(b, m[k]); err != nil {
			return err
		}
	}
	b.WriteByte('}')
	return nil
}

func lessUTF16(a, b string) bool {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

// writeString escapes what JSON requires and nothing else: the quote, the backslash and the control characters (the short
// forms for backspace, form feed, newline, return and tab, the lower-case four-digit form for the rest).
func writeString(b *bytes.Buffer, s string) error {
	if !utf8.ValidString(s) {
		return ErrString
	}
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20:
			fmt.Fprintf(b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return nil
}

// writeFloat writes a number the way ECMAScript's Number.prototype.toString does, which is what the standard names.
func writeFloat(b *bytes.Buffer, f float64) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("%w: %v", ErrNumber, f)
	}
	if f == 0 {
		b.WriteByte('0')
		return nil
	}
	if f < 0 {
		b.WriteByte('-')
		f = -f
	}
	// The digits and the exponent of the shortest text that reads back as f, from d.ddde+XX.
	mant, exp, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
	digits := strings.Replace(mant, ".", "", 1)
	x, err := strconv.Atoi(exp)
	if err != nil {
		return err
	}
	k, n := len(digits), x+1 // the value is 0.digits * 10^n
	switch {
	case k <= n && n <= 21:
		b.WriteString(digits + strings.Repeat("0", n-k))
	case 0 < n && n <= 21:
		b.WriteString(digits[:n] + "." + digits[n:])
	case -6 < n && n <= 0:
		b.WriteString("0." + strings.Repeat("0", -n) + digits)
	default:
		writeExponent(b, digits, n-1)
	}
	return nil
}

// writeExponent writes d[.ddd]e+X or e-X.
func writeExponent(b *bytes.Buffer, digits string, exp int) {
	sign := "+"
	if exp < 0 {
		sign, exp = "-", -exp
	}
	b.WriteString(digits[:1])
	if len(digits) > 1 {
		b.WriteString("." + digits[1:])
	}
	b.WriteString("e" + sign + strconv.Itoa(exp))
}

// Frame joins fields into one byte string: the magic text, then each field as its length (four bytes, big-endian) and its
// bytes. A field that is absent is the empty one.
func Frame(magic string, fields ...[]byte) ([]byte, error) {
	size := len(magic)
	for _, f := range fields {
		if uint64(len(f)) > math.MaxUint32 {
			return nil, ErrTooLong
		}
		size += 4 + len(f)
	}
	out := make([]byte, 0, size)
	out = append(out, magic...)
	for _, f := range fields {
		n := len(f) // at most MaxUint32, checked above
		out = append(out, byte(n>>24&0xff), byte(n>>16&0xff), byte(n>>8&0xff), byte(n&0xff))
		out = append(out, f...)
	}
	return out, nil
}
