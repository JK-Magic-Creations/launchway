package testresults

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// JUnit XML has no single standard; this reader follows what pytest, Maven
// surefire, jest-junit, vitest, gotestsum and friends write.

type encodingKind int

const (
	encUTF8 encodingKind = iota
	encLatin1
)

// encodingOf names the kind of a declared encoding, or says it is not
// supported.
func encodingOf(label string) (encodingKind, bool) {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		// ASCII is a subset of UTF-8, and files labelled ASCII often
		// hold UTF-8 anyway.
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

// charsetReader lets the decoder read the few 8-bit encodings that test
// tools still write. Nothing outside the standard library is needed for
// ISO-8859-1: each byte is the code point of the same number.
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

// prepareXML makes real-world report bytes acceptable to the strict decoder
// without changing what they mean. Test tools often write raw control
// characters, broken UTF-8 and references such as &#27; into captured
// output, and the decoder rejects the whole file for one of them.
//
//   - invalid UTF-8 and characters XML forbids become U+FFFD (UTF-8 input only)
//   - a raw control character c becomes &#xE0cc; (a private-use character
//     that cleanText removes again, after using an escape to strip colours)
//   - a reference to a forbidden character becomes the same, or &#xFFFD;
//   - an & that does not start one of the five predefined entities or a
//     character reference becomes &amp;, so &nbsp; or a DOCTYPE entity
//     shows up as plain text and is never expanded
//
// Text inside CDATA sections and comments is left alone apart from the
// character fixes. It returns nil if the time ran out.
func prepareXML(dl *deadline, src []byte, latin bool) []byte {
	x := &xmlPrep{src: src, out: make([]byte, 0, len(src)+len(src)/32), latin: latin}
	next := 1 << 20
	for i := 0; i < len(src); {
		if i >= next {
			if dl.expired() {
				return nil
			}
			next = i + 1<<20
		}
		if n := plainRun(src[i:]); n > 0 {
			x.out = append(x.out, src[i:i+n]...)
			i += n
			continue
		}
		if n := x.markup(i); n > 0 {
			i += n
			continue
		}
		i += x.char(i)
	}
	return x.out
}

// plainRun is how many bytes at the start of b are copied as they are wherever
// they stand: printable ASCII and white space that cannot start or end a
// section or a reference. It looks at no more than 4 KiB at a time.
func plainRun(b []byte) int {
	n := 0
	for n < len(b) && n < 4096 && isPlainXML(b[n]) {
		n++
	}
	return n
}

func isPlainXML(c byte) bool {
	switch c {
	case '<', '&', ']', '-':
		return false
	case '\t', '\n', '\r':
		return true
	}
	return c >= 0x20 && c < utf8.RuneSelf
}

// xmlPrep is a report being made acceptable to the decoder.
type xmlPrep struct {
	src, out           []byte
	inCDATA, inComment bool
	latin              bool
}

// markup handles what starts or ends a CDATA section or a comment, and an
// & outside them. It returns how many bytes it used, 0 if src[i] is none of
// these.
func (x *xmlPrep) markup(i int) int {
	b := x.src[i]
	switch {
	case x.inCDATA:
		if b == ']' && x.take(i, "]]>") {
			x.inCDATA = false
			return 3
		}
	case x.inComment:
		if b == '-' && x.take(i, "-->") {
			x.inComment = false
			return 3
		}
	case b == '<':
		if x.take(i, "<![CDATA[") {
			x.inCDATA = true
			return 9
		}
		if x.take(i, "<!--") {
			x.inComment = true
			return 4
		}
	case b == '&':
		var n int
		x.out, n = appendRef(x.out, x.src[i:])
		return n
	}
	return 0
}

// take copies mark to the output if it is what comes at i.
func (x *xmlPrep) take(i int, mark string) bool {
	if !bytes.HasPrefix(x.src[i:], []byte(mark)) {
		return false
	}
	x.out = append(x.out, mark...)
	return true
}

// char copies the one character at i and returns how many bytes it used.
func (x *xmlPrep) char(i int) int {
	b := x.src[i]
	switch {
	case b >= 0x20 && b < utf8.RuneSelf, b == '\t', b == '\n', b == '\r':
		x.out = append(x.out, b)
	case b < 0x20:
		x.control(b)
	case x.latin:
		x.out = append(x.out, b)
	default:
		r, size := utf8.DecodeRune(x.src[i:])
		if (r == utf8.RuneError && size <= 1) || !isXMLChar(r) {
			x.out = utf8.AppendRune(x.out, utf8.RuneError)
		} else {
			x.out = append(x.out, x.src[i:i+size]...)
		}
		return max(size, 1)
	}
	return 1
}

func (x *xmlPrep) control(b byte) {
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

// appendCharRef is appendRef for a character reference, &# at the start of s.
func appendCharRef(out, s []byte) ([]byte, int) {
	j, base := 2, rune(10)
	if len(s) > 2 && (s[2] == 'x' || s[2] == 'X') {
		j, base = 3, 16
	}
	v, big, end := refNumber(s, j, base)
	if end == j || end >= len(s) || s[end] != ';' {
		return append(out, "&amp;"...), 1
	}
	end++ // the ;
	switch {
	case !big && isXMLChar(v):
		return append(out, s[:end]...), end
	case !big && v < 0x20:
		return appendCtrlRef(out, int(v)), end
	default:
		return append(out, "&#xFFFD;"...), end
	}
}

// refNumber reads at most 40 digits from s[j:]; big says the number is too
// large to be a character.
func refNumber(s []byte, j int, base rune) (v rune, big bool, end int) {
	for end = j; end < len(s) && end-j < 40; end++ {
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
	return v, big, end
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
