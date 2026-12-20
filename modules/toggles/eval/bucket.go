package eval

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"strconv"
)

// BucketCount is the number of buckets: weights are in hundredths of a percent.
const BucketCount = 10000

// Bucket returns the bucket, 0 to 9999, of a value for a toggle's salt. The hash, which every SDK repeats exactly:
//
//	SHA-256 of the UTF-8 text  salt + "." + value
//	take the first four bytes as an unsigned 32-bit number, big-endian
//	bucket = that number modulo 10000
//
// The value is the context attribute the rollout buckets by, as text: a string as it is, a whole number without a decimal point,
// any other number as the shortest text that reads back the same, a boolean as true or false. The same salt and value always give
// the same bucket, whatever the server, the language or the day, which is what keeps one person in one bucket as a percentage
// grows. A salt that is changed reshuffles everyone.
func Bucket(salt, value string) int {
	var stack [256]byte
	b := append(stack[:0], salt...)
	b = append(b, '.')
	b = append(b, value...)
	return bucketOfHash(b)
}

func bucketOfHash(text []byte) int {
	sum := sha256.Sum256(text)
	return int(binary.BigEndian.Uint32(sum[:4]) % BucketCount)
}

// bucketOf buckets a context value for a salt. ok is false for a value that cannot name a bucket (a list, a map, nothing, an
// empty string). It does not allocate for texts up to the stack buffer's size.
func bucketOf(salt string, v any) (bucket int, ok bool) {
	var stack [256]byte
	b := append(stack[:0], salt...)
	b = append(b, '.')
	n := len(b)
	switch x := v.(type) {
	case string:
		b = append(b, x...)
	case bool:
		b = strconv.AppendBool(b, x)
	default:
		f, isNum := number(v)
		if !isNum || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		b = appendNumber(b, f)
	}
	if len(b) == n {
		return 0, false
	}
	return bucketOfHash(b), true
}

// appendNumber writes a number as its text, in the one form every implementation uses: the shortest digits that read back as the same
// number, the way JavaScript's String(number) writes them. With k digits and the decimal point n places after the first digit's
// left side (value = 0.DIGITS x 10^n):
//
//	k <= n <= 21     the digits and then n-k zeros                      1e20 is 100000000000000000000
//	0 < n <= 21      the digits with a point inside                     1234567.5
//	-6 < n <= 0      "0." then -n zeros and the digits                  1e-6 is 0.000001
//	otherwise        d, then ".ddd" when k > 1, then "e", a sign and the exponent n-1, with no padding: 1e+21, 1.5e-7
//
// Negative numbers have a minus sign in front and zero, whatever its sign, is "0". A number that is not finite has no text.
func appendNumber(b []byte, f float64) []byte {
	if f == 0 {
		return append(b, '0')
	}
	if f < 0 {
		b = append(b, '-')
		f = -f
	}
	var buf [20]byte
	digits, n := shortestDigits(buf[:0], f)
	return appendDecimal(b, digits, n)
}

// shortestDigits appends the shortest digits that read back as the positive number f, and says where the point goes: f is
// 0.DIGITS x 10^n.
func shortestDigits(dst []byte, f float64) (digits []byte, n int) {
	var buf [32]byte
	e := strconv.AppendFloat(buf[:0], f, 'e', -1, 64) // d.ddde+XX
	i := bytes.IndexByte(e, 'e')
	exp, sign := 0, 1
	for _, c := range e[i+1:] {
		switch c {
		case '-':
			sign = -1
		case '+':
		default:
			exp = exp*10 + int(c-'0')
		}
	}
	for _, c := range e[:i] {
		if c != '.' {
			dst = append(dst, c)
		}
	}
	return dst, sign*exp + 1
}

// appendDecimal writes digits with the point n places in, in the form appendNumber describes.
func appendDecimal(b, digits []byte, n int) []byte {
	k := len(digits)
	switch {
	case k <= n && n <= 21:
		b = append(b, digits...)
		for i := 0; i < n-k; i++ {
			b = append(b, '0')
		}
	case 0 < n && n <= 21:
		b = append(append(append(b, digits[:n]...), '.'), digits[n:]...)
	case -6 < n && n <= 0:
		b = append(b, '0', '.')
		for i := 0; i < -n; i++ {
			b = append(b, '0')
		}
		b = append(b, digits...)
	default:
		b = append(b, digits[0])
		if k > 1 {
			b = append(append(b, '.'), digits[1:]...)
		}
		b = append(b, 'e')
		if n-1 < 0 {
			b = append(b, '-')
		} else {
			b = append(b, '+')
		}
		b = strconv.AppendInt(b, int64(abs(n-1)), 10)
	}
	return b
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// pick returns the index of the share that holds the bucket: shares are laid end to end in the order written. Past the last edge
// (weights that do not add up, which Check refuses) the last share serves.
func (r *Rollout) pick(bucket int) int {
	edge := 0
	for i, b := range r.Buckets {
		edge += b.Weight
		if bucket < edge {
			return i
		}
	}
	return len(r.Buckets) - 1
}
