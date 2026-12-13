package webauthn

import (
	"bytes"
	"encoding/binary"
	"errors"
	"unicode/utf8"
)

// ErrCBOR means bytes are not the one form of CBOR this package reads: the canonical form of CTAP2 (RFC 8949 §4.2 as CTAP2
// orders map keys), with no tags, no floating-point numbers, no indefinite lengths and nothing after the item.
var ErrCBOR = errors.New("webauthn: not canonical CBOR")

// The bounds of what is read: a WebAuthn structure is small and shallow, so anything deeper or larger is refused before it is
// walked.
const (
	maxDepth = 6
	maxItems = 64
	maxBytes = 16 << 10
)

// kind is the major type of a CBOR item that this package reads.
type kind byte

const (
	kindUint   kind = 0
	kindNeg    kind = 1
	kindBytes  kind = 2
	kindText   kind = 3
	kindArray  kind = 4
	kindMap    kind = 5
	kindSimple kind = 7
)

// value is one CBOR item: an integer (uint or negative), a byte string, a text string, an array, a map or a boolean or null.
type value struct {
	kind kind
	// num is the value of an unsigned integer; for a negative integer it is n, where the integer is -1 - n.
	num   uint64
	bytes []byte
	text  string
	items []value
	// keys and vals are the entries of a map, in the order of the encoding (which is the canonical order).
	keys, vals []value
	// simple is 20 (false), 21 (true) or 22 (null).
	simple byte
	// raw is the encoding of the item as it was read.
	raw []byte
}

// int64Of returns an integer item as an int64, and false for anything else or an integer out of range.
func (v value) int64Of() (int64, bool) {
	switch {
	case v.kind == kindUint && v.num <= 1<<63-1:
		return int64(v.num), true
	case v.kind == kindNeg && v.num <= 1<<63-1:
		return -1 - int64(v.num), true
	}
	return 0, false
}

// get returns the value of a map entry whose key is the integer or the text given, and false when the map has none.
func (v value) get(key any) (value, bool) {
	for i, k := range v.keys {
		switch want := key.(type) {
		case int:
			if n, ok := k.int64Of(); ok && n == int64(want) {
				return v.vals[i], true
			}
		case string:
			if k.kind == kindText && k.text == want {
				return v.vals[i], true
			}
		}
	}
	return value{}, false
}

// decodeAll reads one item that is all of in.
func decodeAll(in []byte) (value, error) {
	v, rest, err := decodeFirst(in)
	if err != nil {
		return value{}, err
	}
	if len(rest) != 0 {
		return value{}, ErrCBOR
	}
	return v, nil
}

// decodeFirst reads one item from the start of in and returns it with what follows it.
func decodeFirst(in []byte) (value, []byte, error) {
	if len(in) > maxBytes {
		return value{}, nil, ErrCBOR
	}
	d := decoder{in: in}
	v, err := d.item(0)
	if err != nil {
		return value{}, nil, err
	}
	return v, in[d.at:], nil
}

type decoder struct {
	in    []byte
	at    int
	items int
}

// head reads the first byte of an item and its argument, refusing an argument that is not in its shortest form and an
// indefinite length.
func (d *decoder) head() (kind, byte, uint64, error) {
	if d.at >= len(d.in) {
		return 0, 0, 0, ErrCBOR
	}
	b := d.in[d.at]
	d.at++
	major, info := kind(b>>5), b&0x1f
	var n uint64
	// size is the length of the argument, and shortest the least value that needs it: a value that fits in a shorter argument
	// must use it.
	var size int
	var shortest uint64
	switch {
	case info < 24:
		return major, info, uint64(info), nil
	case info == 24:
		size, shortest = 1, 24
	case info == 25:
		size, shortest = 2, 1<<8
	case info == 26:
		size, shortest = 4, 1<<16
	case info == 27:
		size, shortest = 8, 1<<32
	default:
		return 0, 0, 0, ErrCBOR
	}
	if len(d.in)-d.at < size {
		return 0, 0, 0, ErrCBOR
	}
	buf := d.in[d.at : d.at+size]
	d.at += size
	switch size {
	case 1:
		n = uint64(buf[0])
	case 2:
		n = uint64(binary.BigEndian.Uint16(buf))
	case 4:
		n = uint64(binary.BigEndian.Uint32(buf))
	default:
		n = binary.BigEndian.Uint64(buf)
	}
	if n < shortest {
		return 0, 0, 0, ErrCBOR
	}
	return major, info, n, nil
}

func (d *decoder) item(depth int) (value, error) {
	d.items++
	if depth > maxDepth || d.items > maxItems {
		return value{}, ErrCBOR
	}
	start := d.at
	major, info, n, err := d.head()
	if err != nil {
		return value{}, err
	}
	v := value{kind: major}
	switch major {
	case kindUint, kindNeg:
		v.num = n
	case kindBytes, kindText:
		if err = d.str(&v, major, n); err != nil {
			return value{}, err
		}
	case kindArray:
		if err = d.array(&v, n, depth); err != nil {
			return value{}, err
		}
	case kindMap:
		if err = d.entries(&v, n, depth); err != nil {
			return value{}, err
		}
	case kindSimple:
		// false, true and null; no other simple value, no floating-point number.
		if info < 20 || info > 22 {
			return value{}, ErrCBOR
		}
		v.simple = info
	default:
		// a tag
		return value{}, ErrCBOR
	}
	v.raw = d.in[start:d.at]
	return v, nil
}

// str reads a byte or text string of n bytes; a text must be UTF-8.
func (d *decoder) str(v *value, major kind, n uint64) error {
	if n > maxBytes {
		return ErrCBOR
	}
	size := int(n)
	if size > len(d.in)-d.at {
		return ErrCBOR
	}
	b := d.in[d.at : d.at+size]
	d.at += size
	if major != kindText {
		v.bytes = b
		return nil
	}
	if !utf8.Valid(b) {
		return ErrCBOR
	}
	v.text = string(b)
	return nil
}

// array reads the n items of an array.
func (d *decoder) array(v *value, n uint64, depth int) error {
	if n > maxItems {
		return ErrCBOR
	}
	for range n {
		e, err := d.item(depth + 1)
		if err != nil {
			return err
		}
		v.items = append(v.items, e)
	}
	return nil
}

// entries reads the n entries of a map. Its keys are integers or texts, each greater than the one before in the canonical order,
// which also refuses a key that is repeated.
func (d *decoder) entries(v *value, n uint64, depth int) error {
	if n > maxItems {
		return ErrCBOR
	}
	for range n {
		k, err := d.item(depth + 1)
		if err != nil {
			return err
		}
		if k.kind != kindUint && k.kind != kindNeg && k.kind != kindText {
			return ErrCBOR
		}
		if len(v.keys) > 0 && !canonicalLess(v.keys[len(v.keys)-1].raw, k.raw) {
			return ErrCBOR
		}
		e, err := d.item(depth + 1)
		if err != nil {
			return err
		}
		v.keys, v.vals = append(v.keys, k), append(v.vals, e)
	}
	return nil
}

// canonicalLess is the order of CTAP2's canonical CBOR for map keys: the lower major type first; within a major type the shorter
// encoding first; then the lower bytes.
func canonicalLess(a, b []byte) bool {
	if ma, mb := a[0]>>5, b[0]>>5; ma != mb {
		return ma < mb
	}
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return bytes.Compare(a, b) < 0
}
