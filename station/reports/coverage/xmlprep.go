package coverage

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// The XML preparation below is the test result reader's: coverage files come
// from the same untrusted places, and get the same treatment.

type encodingKind int

const (
	encUTF8 encodingKind = iota
	encLatin1
)

func encodingOf(label string) (encodingKind, bool) {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		return encUTF8, true
	case "iso-8859-1", "iso8859-1", "iso_8859-1", "latin1", "latin-1", "l1":
		return encLatin1, true
	}
	return encUTF8, false
}

// declaredEncoding reads the encoding from the XML declaration, if any.
func declaredEncoding(data []byte) (encodingKind, error) {
	if !bytes.HasPrefix(data, []byte("<?xml")) {
		return encUTF8, nil
	}
	head := data[:min(len(data), 4096)]
	end := bytes.Index(head, []byte("?>"))
	if end < 0 {
		return encUTF8, nil // the decoder will say what is wrong
	}
	label := declParam(string(head[5:end]), "encoding")
	kind, ok := encodingOf(label)
	if !ok {
		return 0, notReport("the XML is in encoding %s, which is not supported; write it as UTF-8", cleanName(label, 40))
	}
	return kind, nil
}

// declParam finds name="value" or name='value' in an XML declaration.
func declParam(decl, name string) string {
	i := strings.Index(decl, name)
	if i < 0 {
		return ""
	}
	s := strings.TrimLeft(decl[i+len(name):], " \t\r\n")
	if !strings.HasPrefix(s, "=") {
		return ""
	}
	s = strings.TrimLeft(s[1:], " \t\r\n")
	if s == "" || (s[0] != '"' && s[0] != '\'') {
		return ""
	}
	q := s[0]
	j := strings.IndexByte(s[1:], q)
	if j < 0 {
		return ""
	}
	return s[1 : 1+j]
}

// charsetReader lets the decoder read ISO-8859-1 as well as UTF-8.
func charsetReader(label string, input io.Reader) (io.Reader, error) {
	kind, ok := encodingOf(label)
	if !ok {
		return nil, fmt.Errorf("encoding %s is not supported", cleanName(label, 40))
	}
	if kind == encUTF8 {
		return input, nil
	}
	return &latin1Reader{r: input}, nil
}

type latin1Reader struct {
	r       io.Reader
	in, out []byte
	pending []byte
	err     error
}

func (l *latin1Reader) Read(p []byte) (int, error) {
	for len(l.pending) == 0 {
		if l.err != nil {
			return 0, l.err
		}
		if l.in == nil {
			l.in = make([]byte, 4096)
		}
		n, err := l.r.Read(l.in)
		l.err = err
		out := l.out[:0]
		for _, b := range l.in[:n] {
			if b < utf8.RuneSelf {
				out = append(out, b)
			} else {
				out = utf8.AppendRune(out, rune(b))
			}
		}
		l.out = out
		l.pending = out
		if n == 0 && err == nil {
			return 0, nil
		}
	}
	n := copy(p, l.pending)
	l.pending = l.pending[n:]
	return n, nil
}

// prepareXML makes report bytes acceptable to the strict decoder without
// changing what they mean, and makes sure no entity is ever expanded:
//
//   - invalid UTF-8 and characters XML forbids become U+FFFD (UTF-8 input only)
//   - a raw control character c becomes &#xE0cc; (a private-use character
//     that cleanText removes again)
//   - a reference to a forbidden character becomes the same, or &#xFFFD;
//   - an & that does not start one of the five predefined entities or a
//     character reference becomes &amp;, so a DOCTYPE entity (billion
//     laughs, an external SYSTEM entity) shows up as plain text and is
//     never expanded or fetched. encoding/xml itself never fetches a DTD.
//
// It returns nil if the time ran out.
func prepareXML(dl *deadline, src []byte, latin bool) []byte {
	x := &xmlCleaner{src: src, out: make([]byte, 0, len(src)+len(src)/32), latin: latin}
	next := 1 << 20
	for x.i < len(src) {
		if x.i >= next {
			if dl.expired() {
				return nil
			}
			next = x.i + 1<<20
		}
		if !x.markup() {
			x.char()
		}
	}
	return x.out
}

// xmlCleaner copies src to out; i is how far it has come.
type xmlCleaner struct {
	src, out  []byte
	i         int
	latin     bool
	inCDATA   bool
	inComment bool
}

// take copies the literal s when the input holds it here.
func (x *xmlCleaner) take(s string) bool {
	if !bytes.HasPrefix(x.src[x.i:], []byte(s)) {
		return false
	}
	x.out = append(x.out, s...)
	x.i += len(s)
	return true
}

// markup handles the openings and ends of CDATA and comments, and references.
func (x *xmlCleaner) markup() bool {
	b := x.src[x.i]
	switch {
	case x.inCDATA:
		if b == ']' && x.take("]]>") {
			x.inCDATA = false
			return true
		}
	case x.inComment:
		if b == '-' && x.take("-->") {
			x.inComment = false
			return true
		}
	case b == '<':
		if x.take("<![CDATA[") {
			x.inCDATA = true
			return true
		}
		if x.take("<!--") {
			x.inComment = true
			return true
		}
	case b == '&':
		out, n := appendRef(x.out, x.src[x.i:])
		x.out, x.i = out, x.i+n
		return true
	}
	return false
}

// char copies the next character, replaced if the decoder would refuse it.
func (x *xmlCleaner) char() {
	b := x.src[x.i]
	switch {
	case b >= 0x20 && b < utf8.RuneSelf, b == '\t', b == '\n', b == '\r':
		x.out = append(x.out, b)
	case b < 0x20:
		x.control(b)
	case x.latin:
		x.out = append(x.out, b)
	default:
		x.rune()
		return
	}
	x.i++
}

// rune copies a character of more than one byte.
func (x *xmlCleaner) rune() {
	r, size := utf8.DecodeRune(x.src[x.i:])
	if (r == utf8.RuneError && size <= 1) || !isXMLChar(r) {
		x.out = utf8.AppendRune(x.out, utf8.RuneError)
	} else {
		x.out = append(x.out, x.src[x.i:x.i+size]...)
	}
	x.i += max(size, 1)
}

// control writes a raw control character so that it survives the decoder.
func (x *xmlCleaner) control(b byte) {
	switch {
	case !x.inCDATA && !x.inComment:
		x.out = appendCtrlRef(x.out, int(b))
	case x.latin:
		x.out = append(x.out, '?')
	default:
		x.out = utf8.AppendRune(x.out, ctrlBase+rune(b))
	}
}

const hexDigits = "0123456789ABCDEF"

func appendCtrlRef(out []byte, c int) []byte {
	return append(out, '&', '#', 'x', 'E', '0', hexDigits[c>>4], hexDigits[c&15], ';')
}

func isXMLChar(r rune) bool {
	return r == 0x09 || r == 0x0A || r == 0x0D ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
}

// appendRef handles an & at the start of s and says how many bytes of s it
// used.
func appendRef(out, s []byte) ([]byte, int) {
	if len(s) > 1 && s[1] == '#' {
		return appendCharRef(out, s)
	}
	for _, name := range [...]string{"&amp;", "&lt;", "&gt;", "&quot;", "&apos;"} {
		if bytes.HasPrefix(s, []byte(name)) {
			return append(out, name...), len(name)
		}
	}
	return append(out, "&amp;"...), 1
}

// appendCharRef is appendRef for a reference that starts "&#".
func appendCharRef(out, s []byte) ([]byte, int) {
	j, base := 2, rune(10)
	if len(s) > 2 && (s[2] == 'x' || s[2] == 'X') {
		j, base = 3, 16
	}
	v, end, big := readRefNumber(s, j, base)
	if end == j || end >= len(s) || s[end] != ';' {
		return append(out, "&amp;"...), 1
	}
	end++
	switch {
	case !big && isXMLChar(v):
		return append(out, s[:end]...), end
	case !big && v < 0x20:
		return appendCtrlRef(out, int(v)), end
	default:
		return append(out, "&#xFFFD;"...), end
	}
}

// readRefNumber reads up to 40 digits of base from s[start:]; big says the
// value passed every code point.
func readRefNumber(s []byte, start int, base rune) (v rune, end int, big bool) {
	for end = start; end < len(s) && end-start < 40; end++ {
		d := digitValue(s[end], base)
		if d < 0 {
			break
		}
		if v > 0x10FFFF {
			big = true
		} else {
			v = v*base + d
		}
	}
	return v, end, big
}

func digitValue(c byte, base rune) rune {
	switch {
	case c >= '0' && c <= '9':
		return rune(c - '0')
	case base == 16 && c >= 'a' && c <= 'f':
		return rune(c-'a') + 10
	case base == 16 && c >= 'A' && c <= 'F':
		return rune(c-'A') + 10
	}
	return -1
}

// xmlFailure is what the XML decoder said where it stopped.
type xmlFailure struct {
	line int
	msg  string
}

func (f *xmlFailure) Error() string { return f.msg }

func xmlErrorText(d *xml.Decoder, err error) *xmlFailure {
	var se *xml.SyntaxError
	if errors.As(err, &se) {
		return &xmlFailure{line: se.Line, msg: cutHead(cleanName(se.Msg, 200), 200, false)}
	}
	line, _ := d.InputPos()
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return &xmlFailure{line: line, msg: "unexpected EOF"}
	}
	f := &xmlFailure{line: line, msg: err.Error()}
	f.msg = cutHead(cleanName(f.msg, 200), 200, false)
	return f
}

func attr(t xml.StartElement, name string) (string, bool) {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}

func attrv(t xml.StartElement, name string) string {
	v, _ := attr(t, name)
	return v
}
