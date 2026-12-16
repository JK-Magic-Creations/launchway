package git

import (
	"bytes"
	"cmp"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// minMask is the length, in characters, of the shortest value that is masked. A shorter value would turn ordinary output into stars
// without hiding much (the old product's secrets.MinMaskLen).
const minMask = 4

// masker replaces credential values in text with ***, longest first, so that where two values overlap the longer one is hidden whole.
type masker struct {
	r      *strings.Replacer
	pieces []string
}

// newMasker returns a masker for the values. A value shorter than minMask, or one with a line break, is not masked.
func newMasker(values ...string) *masker {
	var pieces []string
	for _, v := range values {
		if utf8.RuneCountInString(v) >= minMask && !strings.ContainsAny(v, "\r\n") {
			pieces = append(pieces, v)
		}
	}
	slices.SortFunc(pieces, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	pieces = slices.Compact(pieces)
	pairs := make([]string, 0, 2*len(pieces))
	for _, p := range pieces {
		pairs = append(pairs, p, "***")
	}
	return &masker{r: strings.NewReplacer(pairs...), pieces: pieces}
}

// mask returns s with every value replaced by ***.
func (m *masker) mask(s string) string {
	return m.r.Replace(s)
}

// hold says how many bytes at the end of s could be the start of a value, a whole value included: text that stops there must wait
// for more before it is written, or a value cut in two by a write would escape masking.
func (m *masker) hold(s string) int {
	most := 0
	for _, p := range m.pieces {
		for k := min(len(p), len(s)); k > most; k-- {
			if strings.HasSuffix(s, p[:k]) {
				most = k
				break
			}
		}
	}
	return most
}

// writer returns a writer that masks what it is given before it writes to w. Call Flush after the last write.
func (m *masker) writer(w io.Writer) *maskWriter {
	return &maskWriter{m: m, w: w}
}

// maskWriter masks a stream. A value has no line break, so everything up to the last break is whole and is masked at once; the
// partial line after it is held back for as long as its end could be the start of a value.
type maskWriter struct {
	m       *masker
	w       io.Writer
	pending []byte
}

// Write masks p and writes what can be written now. It reports all of p as written, since the bytes are kept until they can be shown.
func (mw *maskWriter) Write(p []byte) (int, error) {
	mw.pending = append(mw.pending, p...)
	whole := bytes.LastIndexAny(mw.pending, "\r\n") + 1
	safe := len(mw.pending) - mw.m.hold(string(mw.pending[whole:]))
	_, err := io.WriteString(mw.w, mw.m.mask(string(mw.pending[:safe])))
	mw.pending = append([]byte(nil), mw.pending[safe:]...)
	return len(p), err
}

// Flush writes the bytes that were held back. A value at the very end of the stream is masked here.
func (mw *maskWriter) Flush() error {
	_, err := io.WriteString(mw.w, mw.m.mask(string(mw.pending)))
	mw.pending = nil
	return err
}

// capture keeps the bytes written to it. Past limit, a capture that fails returns an error, which stops the command that writes to it,
// and one that does not fail drops the rest. Either way memory stays bounded.
type capture struct {
	limit int
	fail  bool
	buf   bytes.Buffer
}

// Write keeps p, or the part of it that fits.
func (c *capture) Write(p []byte) (int, error) {
	room := c.limit - c.buf.Len()
	if len(p) <= room {
		c.buf.Write(p)
		return len(p), nil
	}
	if c.fail {
		return 0, ErrOutputTooLarge
	}
	c.buf.Write(p[:max(room, 0)])
	return len(p), nil
}
