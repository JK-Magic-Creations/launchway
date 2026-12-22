package security

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// jsonSyntaxError says where and why the JSON could not be read. EOF is true
// when the data ends part-way through a value, which usually means the file
// was cut short.
type jsonSyntaxError struct {
	Offset int
	Msg    string
	EOF    bool
}

func (e *jsonSyntaxError) Error() string { return e.Msg }

// errJSONStopped is returned when the time limit passes or the context ends.
var errJSONStopped = errors.New("parsing stopped")

// jsonInfo describes a value the Scanner skipped over.
type jsonInfo struct {
	Depth         int // nesting inside the value: 0 for a string or number, 1 for [] or {"a":1}, 2 for [[]]
	LongestString int // bytes in the longest string (key or value), escapes counted as written
}

// jsonScanner reads JSON from a byte slice. It never copies the data.
type jsonScanner struct {
	data  []byte
	pos   int
	dl    *jsonDeadline
	stack []uint64 // one bit per open container: 1 for an object, 0 for an array
}

// newJSONScanner returns a Scanner at the start of data. dl may be nil.
func newJSONScanner(data []byte, dl *jsonDeadline) *jsonScanner {
	return &jsonScanner{data: data, dl: dl}
}

// At returns a second Scanner over the same data, starting at pos.
func (s *jsonScanner) At(pos int) *jsonScanner {
	return &jsonScanner{data: s.data, pos: pos, dl: s.dl}
}

// Pos is the offset of the next byte to read.
func (s *jsonScanner) Pos() int { return s.pos }

// Line is the 1-based line number of a byte offset.
func (s *jsonScanner) Line(off int) int {
	off = min(max(off, 0), len(s.data))
	n := 1
	for _, c := range s.data[:off] {
		if c == '\n' {
			n++
		}
	}
	return n
}

// Peek skips white space and returns the next byte, or 0 at the end. A NUL
// byte in the data (never valid JSON outside a string) is returned as 0x01,
// which is not valid either, so that 0 always means the end and callers
// report the NUL as the syntax error it is; error messages read the data
// itself (see found), so they still name byte 0x00.
func (s *jsonScanner) Peek() byte {
	s.ws()
	if s.pos >= len(s.data) {
		return 0
	}
	if c := s.data[s.pos]; c != 0 {
		return c
	}
	return 0x01
}

// Rest says whether anything other than white space is left.
func (s *jsonScanner) Rest() bool {
	s.ws()
	return s.pos < len(s.data)
}

func (s *jsonScanner) ws() {
	for s.pos < len(s.data) {
		switch s.data[s.pos] {
		case ' ', '\t', '\n', '\r':
			s.pos++
		default:
			return
		}
	}
}

func (*jsonScanner) errAt(off int, format string, args ...any) error {
	return &jsonSyntaxError{Offset: off, Msg: fmt.Sprintf(format, args...)}
}

func (s *jsonScanner) eof() error {
	return &jsonSyntaxError{Offset: len(s.data), Msg: "the data ends part-way through a value", EOF: true}
}

// found describes the byte at off for an error message.
func (s *jsonScanner) found(off int) string {
	if off >= len(s.data) {
		return "the end of the data"
	}
	c := s.data[off]
	if c >= 0x21 && c < 0x7f {
		return strconv.QuoteRune(rune(c))
	}
	return fmt.Sprintf("byte 0x%02x", c)
}

func (s *jsonScanner) tick() error {
	if s.dl != nil && s.dl.Tick() {
		return errJSONStopped
	}
	return nil
}

// Expired checks the clock and the context now.
func (s *jsonScanner) Expired() bool { return s.dl != nil && s.dl.Expired() }

// Value reads the value at the current position (after white space) and
// returns its bytes, which are part of the data and must not be changed.
// The whole value is checked to be well-formed JSON, apart from duplicate
// object keys and invalid UTF-8, which Valid looks at.
func (s *jsonScanner) Value() ([]byte, jsonInfo, error) {
	s.ws()
	start := s.pos
	var info jsonInfo
	open := &jsonNest{bits: s.stack[:0]}
	defer func() { s.stack = open.bits[:0] }()
	for {
		again, err := s.begin(open, &info)
		if err == nil && !again {
			again, err = s.after(open, &info)
			if err == nil && !again {
				return s.data[start:s.pos], info, nil
			}
		}
		if err != nil {
			return nil, info, err
		}
	}
}

// jsonNest is the containers open around a value: n of them, one bit each, 1
// for an object and 0 for an array.
type jsonNest struct {
	bits []uint64
	n    int
}

func (o *jsonNest) push(object bool) {
	w, b := o.n/64, o.n%64
	for len(o.bits) <= w {
		o.bits = append(o.bits, 0)
	}
	if object {
		o.bits[w] |= 1 << b
	} else {
		o.bits[w] &^= 1 << b
	}
	o.n++
}

func (o *jsonNest) topIsObject() bool { return o.bits[(o.n-1)/64]&(1<<((o.n-1)%64)) != 0 }

func closer(object bool) byte {
	if object {
		return '}'
	}
	return ']'
}

// begin reads the value that starts here; again says it opened a container
// whose first value is now due.
func (s *jsonScanner) begin(open *jsonNest, info *jsonInfo) (again bool, err error) {
	if err := s.tick(); err != nil {
		return false, err
	}
	s.ws()
	if s.pos >= len(s.data) {
		return false, s.eof()
	}
	switch s.data[s.pos] {
	case '{':
		return s.enter(open, info, true)
	case '[':
		return s.enter(open, info, false)
	}
	return false, s.scalar(info)
}

// enter opens a container, and closes it again if it is empty.
func (s *jsonScanner) enter(open *jsonNest, info *jsonInfo, object bool) (again bool, err error) {
	s.pos++
	open.push(object)
	info.Depth = max(info.Depth, open.n)
	s.ws()
	if s.pos < len(s.data) && s.data[s.pos] == closer(object) {
		s.pos++
		open.n--
		return false, nil
	}
	if object {
		return true, s.memberKey(info)
	}
	return true, nil
}

// scalar reads a string, a number, true, false or null.
func (s *jsonScanner) scalar(info *jsonInfo) error {
	switch c := s.data[s.pos]; {
	case c == '"':
		l, err := s.skipString()
		info.LongestString = max(info.LongestString, l)
		return err
	case c == '-' || isDigit(c):
		return s.skipNumber()
	case c == 't':
		return s.literal("true")
	case c == 'f':
		return s.literal("false")
	case c == 'n':
		return s.literal("null")
	}
	return s.errAt(s.pos, "expected a JSON value, found %s", s.found(s.pos))
}

// after closes containers once a value has ended, until another value is
// due; again is false when the outermost value has ended.
func (s *jsonScanner) after(open *jsonNest, info *jsonInfo) (again bool, err error) {
	for open.n > 0 {
		s.ws()
		if s.pos >= len(s.data) {
			return false, s.eof()
		}
		c, object := s.data[s.pos], open.topIsObject()
		switch {
		case c == closer(object):
			s.pos++
			open.n--
		case c != ',' && object:
			return false, s.errAt(s.pos, "expected ',' or '}' after an object member, found %s", s.found(s.pos))
		case c != ',':
			return false, s.errAt(s.pos, "expected ',' or ']' after an array element, found %s", s.found(s.pos))
		default:
			s.pos++
			if object {
				return true, s.memberKey(info)
			}
			return true, nil
		}
	}
	return false, nil
}

// memberKey reads `"key" :` inside an object.
func (s *jsonScanner) memberKey(info *jsonInfo) error {
	s.ws()
	if s.pos >= len(s.data) {
		return s.eof()
	}
	if s.data[s.pos] != '"' {
		return s.errAt(s.pos, "expected a quoted object key, found %s", s.found(s.pos))
	}
	l, err := s.skipString()
	if err != nil {
		return err
	}
	info.LongestString = max(info.LongestString, l)
	s.ws()
	if s.pos >= len(s.data) {
		return s.eof()
	}
	if s.data[s.pos] != ':' {
		return s.errAt(s.pos, "expected ':' after an object key, found %s", s.found(s.pos))
	}
	s.pos++
	return nil
}

// skipString moves past the string starting at pos and returns the length
// of its content in bytes.
func (s *jsonScanner) skipString() (int, error) {
	start := s.pos
	i := s.pos + 1
	d := s.data
	for i < len(d) {
		c := d[i]
		switch {
		case c == '"':
			s.pos = i + 1
			return i - start - 1, nil
		case c == '\\':
			if i+1 >= len(d) {
				return 0, s.eof()
			}
			switch d[i+1] {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				i += 2
			case 'u':
				if i+6 > len(d) {
					return 0, s.eof()
				}
				for _, h := range d[i+2 : i+6] {
					if !isHex(h) {
						return 0, s.errAt(i, "a \\u escape in a string is not followed by four hex digits")
					}
				}
				i += 6
			default:
				return 0, s.errAt(i, "a string holds an unknown escape \\%s", printable(d[i+1]))
			}
		case c < 0x20:
			return 0, s.errAt(i, "a string holds a raw control character (byte 0x%02x)", c)
		default:
			i++
		}
	}
	return 0, s.eof()
}

func printable(c byte) string {
	if c >= 0x21 && c < 0x7f {
		return string(rune(c))
	}
	return fmt.Sprintf("(byte 0x%02x)", c)
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// skipNumber checks -?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)? .
func (s *jsonScanner) skipNumber() error {
	start := s.pos
	s.accept("-")
	ok := s.accept("0") || s.digits()
	if ok && s.accept(".") {
		ok = s.digits()
	}
	if ok && s.accept("eE") {
		s.accept("+-")
		ok = s.digits()
	}
	if ok {
		return nil
	}
	short := s.pos >= len(s.data)
	s.pos = start
	if short {
		return s.eof()
	}
	return s.errAt(start, "a number is not written the way JSON allows")
}

// accept moves past the next byte if it is one of set.
func (s *jsonScanner) accept(set string) bool {
	if s.pos >= len(s.data) || strings.IndexByte(set, s.data[s.pos]) < 0 {
		return false
	}
	s.pos++
	return true
}

// digits moves past the digits here; false means there were none.
func (s *jsonScanner) digits() bool {
	start := s.pos
	for s.pos < len(s.data) && isDigit(s.data[s.pos]) {
		s.pos++
	}
	return s.pos > start
}

func (s *jsonScanner) literal(word string) error {
	d := s.data[s.pos:]
	for i := 0; i < len(word); i++ {
		if i >= len(d) {
			return s.eof()
		}
		if d[i] != word[i] {
			return s.errAt(s.pos, "expected %s, found something else", word)
		}
	}
	s.pos += len(word)
	return nil
}

// Skip reads and ignores the value at the current position.
func (s *jsonScanner) Skip() error {
	_, _, err := s.Value()
	return err
}

// maxKeyBytes is the longest raw object key that Object decodes; longer
// keys are passed on as "" (no key the parsers look for is that long).
const maxKeyBytes = 256

// Object reads the object at the current position, calling fn once per
// member with its key. fn must read the member's value with Value, Skip,
// Object or Array. An error from fn stops the reading and is returned as is.
func (s *jsonScanner) Object(fn func(key string) error) error {
	if err := s.expect('{', "an object"); err != nil {
		return err
	}
	if s.Peek() == '}' {
		s.pos++
		return nil
	}
	for {
		if err := s.tick(); err != nil {
			return err
		}
		if s.Peek() != '"' {
			if s.pos >= len(s.data) {
				return s.eof()
			}
			return s.errAt(s.pos, "expected a quoted object key, found %s", s.found(s.pos))
		}
		kstart := s.pos
		if _, err := s.skipString(); err != nil {
			return err
		}
		key := decodeKey(s.data[kstart:s.pos])
		if err := s.expect(':', "':' after an object key"); err != nil {
			return err
		}
		before := s.pos
		if err := fn(key); err != nil {
			return err
		}
		if s.pos == before {
			// fn did not read the value; read it here so the structure
			// stays in step.
			if err := s.Skip(); err != nil {
				return err
			}
		}
		switch s.Peek() {
		case ',':
			s.pos++
		case '}':
			s.pos++
			return nil
		case 0:
			return s.eof()
		default:
			return s.errAt(s.pos, "expected ',' or '}' after an object member, found %s", s.found(s.pos))
		}
	}
}

// Array reads the array at the current position, calling fn once per
// element. fn must read the element as Object does.
func (s *jsonScanner) Array(fn func() error) error {
	if err := s.expect('[', "an array"); err != nil {
		return err
	}
	if s.Peek() == ']' {
		s.pos++
		return nil
	}
	for {
		if err := s.tick(); err != nil {
			return err
		}
		s.ws()
		before := s.pos
		if err := fn(); err != nil {
			return err
		}
		if s.pos == before {
			if err := s.Skip(); err != nil {
				return err
			}
		}
		switch s.Peek() {
		case ',':
			s.pos++
		case ']':
			s.pos++
			return nil
		case 0:
			return s.eof()
		default:
			return s.errAt(s.pos, "expected ',' or ']' after an array element, found %s", s.found(s.pos))
		}
	}
}

func (s *jsonScanner) expect(c byte, what string) error {
	switch s.Peek() {
	case c:
		s.pos++
		return nil
	case 0:
		return s.eof()
	}
	return s.errAt(s.pos, "expected %s, found %s", what, s.found(s.pos))
}

// decodeKey turns a raw quoted key into its text. Keys with escapes are
// decoded properly; very long keys become "".
func decodeKey(raw []byte) string {
	if len(raw) > maxKeyBytes+2 {
		return ""
	}
	inner := raw[1 : len(raw)-1]
	plain := true
	for _, c := range inner {
		if c == '\\' || c >= utf8.RuneSelf {
			plain = false
			break
		}
	}
	if plain {
		return string(inner)
	}
	var k string
	if json.Unmarshal(raw, &k) != nil {
		return ""
	}
	return k
}

// jsonValid reports whether a value already read by Value has no duplicate keys
// in any of its objects. Duplicate keys are a way to make two readers see
// different content, so elements holding them are not used. Invalid UTF-8
// is allowed here; the text cleaners replace it.
func jsonValid(v []byte) bool {
	return jsontext.Value(v).IsValid(jsontext.AllowInvalidUTF8(true))
}

// jsonString decodes a JSON string value. Numbers are given as written; any
// other kind of value gives ok=false.
func jsonString(v []byte) (string, bool) {
	if len(v) == 0 {
		return "", false
	}
	switch c := v[0]; {
	case c == '"':
		var s string
		if json.Unmarshal(v, &s) != nil {
			return "", false
		}
		return s, true
	case c == '-' || isDigit(c):
		return string(v), true
	}
	return "", false
}
