package eval

import (
	"crypto/sha256"
	"encoding/binary"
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
		if !isNum {
			return 0, false
		}
		b = appendNumber(b, f)
	}
	if len(b) == n {
		return 0, false
	}
	return bucketOfHash(b), true
}

// appendNumber writes a number as its bucketing text: whole numbers without a decimal point, others as the shortest text that reads
// back the same.
func appendNumber(b []byte, f float64) []byte {
	if f == float64(int64(f)) && f > -1e15 && f < 1e15 {
		return strconv.AppendInt(b, int64(f), 10)
	}
	return strconv.AppendFloat(b, f, 'g', -1, 64)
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
