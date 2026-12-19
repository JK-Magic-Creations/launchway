// Package mask hides secret values in the text a program writes. A Masker replaces each value with *** in what a Writer passes on, so
// a value that a command prints never reaches a log or an error unmasked, whatever the write boundaries of the stream.
package mask

import (
	"bytes"
	"cmp"
	"io"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// MinMask is the length, in characters, of the shortest value a Masker masks. A shorter value would turn ordinary output into stars
// without hiding much (the old product's secrets.MinMaskLen).
const MinMask = 4

// Maskable says whether a Masker would hide v: it has at least MinMask characters and no line break or NUL byte. Whoever hands a value to a Masker
// asks this rather than keeping a copy of the rule.
func Maskable(v string) bool {
	return utf8.RuneCountInString(v) >= MinMask && !strings.ContainsAny(v, "\r\n\x00")
}

// Masker replaces values in text with ***, longest first, so that where two values overlap the longer one is hidden whole.
type Masker struct {
	r      *strings.Replacer
	pieces []string
}

// New returns a Masker for the values. A value shorter than MinMask, or one with a line break, is not masked.
func New(values ...string) *Masker {
	var pieces []string
	for _, v := range values {
		if Maskable(v) {
			pieces = append(pieces, v)
		}
	}
	slices.SortFunc(pieces, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	pieces = slices.Compact(pieces)
	pairs := make([]string, 0, 2*len(pieces))
	for _, p := range pieces {
		pairs = append(pairs, p, "***")
	}
	return &Masker{r: strings.NewReplacer(pairs...), pieces: pieces}
}

// Mask returns s with every value replaced by ***.
func (m *Masker) Mask(s string) string {
	return m.r.Replace(s)
}

// hold says how many bytes at the end of s could be the start of a value, a whole value included: text that stops there must wait
// for more before it is written, or a value cut in two by a write would escape masking.
func (m *Masker) hold(s string) int {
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

// Writer returns a writer that masks what it is given before it writes to w. Call Flush after the last write.
func (m *Masker) Writer(w io.Writer) *Writer {
	return &Writer{m: m, w: w}
}

// Writer masks a stream. A value has no line break, so everything up to the last break is whole and is masked at once; the partial
// line after it is held back for as long as its end could be the start of a value.
type Writer struct {
	m       *Masker
	w       io.Writer
	mu      sync.Mutex
	pending []byte
}

// Write masks p and writes what can be written now. It reports all of p as written, since the bytes are kept until they can be shown.
// Write and Flush may be called from several goroutines: the streams of one command share a Writer.
func (mw *Writer) Write(p []byte) (int, error) {
	mw.mu.Lock()
	defer mw.mu.Unlock()
	mw.pending = append(mw.pending, p...)
	whole := bytes.LastIndexAny(mw.pending, "\r\n") + 1
	safe := len(mw.pending) - mw.m.hold(string(mw.pending[whole:]))
	_, err := io.WriteString(mw.w, mw.m.Mask(string(mw.pending[:safe])))
	mw.pending = append([]byte(nil), mw.pending[safe:]...)
	return len(p), err
}

// Flush writes the bytes that were held back. A value at the very end of the stream is masked here.
func (mw *Writer) Flush() error {
	mw.mu.Lock()
	defer mw.mu.Unlock()
	_, err := io.WriteString(mw.w, mw.m.Mask(string(mw.pending)))
	mw.pending = nil
	return err
}
