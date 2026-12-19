// Package mask hides secret values in the text a program writes. A Masker finds each value in a stream, whatever the write boundaries,
// and a Writer replaces it with ***. A value is found as it is, and also when the stream carries it in base64 (the standard and the
// URL-safe alphabet, padded or not, wherever in a group it starts, and wrapped over lines of four or more characters by LF, CR or
// CRLF), as hex (either case, wrapped the same way) or with percent escapes. A value of several lines is hidden as each of its lines,
// taken without indentation or trailing space, so a private key printed line by line is hidden; a line that is shorter than MinMask
// once trimmed is left alone, since hiding it would hide ordinary text.
//
// What is not hidden: a part of a value (a prefix or a suffix) printed alone; a line of a multi-line value under MinMask; a value with
// its characters escaped for JSON or a shell; hex with separators; a value encoded twice or in any other way (hashed, compressed); and
// a value split between two streams, since each stream has its own Writer.
//
// # Limits
//
// A value is at most MaxValueBytes. A step has at most MaxValues values and MaxTotalBytes of them in all; New refuses more, so the
// step fails before it starts and nothing is written unmasked.
//
// # Memory
//
// The matcher is built once for a Masker and shared by its streams: 17 bytes for each byte of the values' distinct lines, so 17.3 MiB
// (measured) for the 1 MiB the limits allow, if no two values share a start; building it needs about three times that for a moment, and
// a few hundred bytes for an ordinary secret. Each stream, on top of that, keeps back only the bytes that could still be the start of a
// match. With L the length of the longest pattern: the text held is at most 3L+16+holdSlack bytes (3L is the widest form: a pattern
// written as percent escapes, or as hex wrapped on lines of four); each of the eight decoding views (four of base64, two of hex, two of percent) remembers where
// its last L+1 bytes began, 8 bytes each, which is 64 bytes for each byte of L; and a pending range costs 16 bytes, at most one for each four bytes held.
// For the largest value, 64 KiB, that is 0.2 MiB of text, 4.0 MiB of positions and up to 0.8 MiB of ranges: under 5.0 MiB for a stream.
// The tests stream several times the bound of the worst text, in each form and wrapped, and check it.
package mask

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// MinMask is the length, in characters, of the shortest value, or line of a value, a Masker hides. A shorter one would turn ordinary
// output into stars without hiding much.
const MinMask = 4

const (
	// MaxValueBytes is the largest value a Masker takes.
	MaxValueBytes = 64 << 10
	// MaxValues is the most values one Masker takes.
	MaxValues = 256
	// MaxTotalBytes is the most bytes of values one Masker takes in all.
	MaxTotalBytes = 1 << 20
	// holdSlack is how much text a stream may hold beyond what a match in progress needs: it releases text in steps of this many bytes.
	holdSlack = 4096
	// minTruncatedPrefix is the fewest decoded bytes of a held prefix of a value that FlushTruncated hides.
	minTruncatedPrefix = 8
	// outChunk is how much masked text is gathered before it is written.
	outChunk = 32 << 10
)

var (
	// ErrTooManyValues means a step has more than MaxValues values.
	ErrTooManyValues = errors.New("mask: more values than a step may have")
	// ErrTooMuchSecret means the values are larger than MaxValueBytes each or MaxTotalBytes in all.
	ErrTooMuchSecret = errors.New("mask: the values are larger than a step may have")
	// ErrLateMatch is what a Writer returns, and all it does from then on, if it finds a value that began before bytes it had already
	// written. That means its hold was wrong; nothing more is written, so no more of the value goes out.
	ErrLateMatch = errors.New("mask: a value was found after part of it was written")
	// ErrClosed is what Write returns after the Writer was flushed: it writes nothing more, so bytes that arrive late (from a log copy
	// that outlived the step) are dropped, never written, and Dropped says how many.
	ErrClosed = errors.New("mask: the writer was flushed, and takes no more")
)

// Maskable says whether a Masker would hide v: it has at least MinMask characters, no NUL byte and at most MaxValueBytes bytes.
func Maskable(v string) bool {
	return utf8.RuneCountInString(v) >= MinMask && len(v) <= MaxValueBytes && !strings.Contains(v, "\x00")
}

// Masker hides a fixed set of values. It is safe for concurrent use: each stream has its own Writer.
type Masker struct {
	a *automaton
}

// New returns a Masker for the values. A value of fewer than MinMask characters is not hidden. More than MaxValues values, more than
// MaxTotalBytes in all, or a value over MaxValueBytes is refused.
func New(values ...string) (*Masker, error) {
	if len(values) > MaxValues {
		return nil, ErrTooManyValues
	}
	total := 0
	var patterns [][]byte
	for _, v := range values {
		total += len(v)
		if total > MaxTotalBytes || len(v) > MaxValueBytes {
			return nil, ErrTooMuchSecret
		}
		if utf8.RuneCountInString(v) < MinMask {
			continue
		}
		for _, p := range patternsOf(v) {
			patterns = append(patterns, []byte(p))
		}
	}
	slices.SortFunc(patterns, bytes.Compare)
	patterns = slices.CompactFunc(patterns, bytes.Equal)
	if len(patterns) == 0 {
		return &Masker{}, nil
	}
	return &Masker{a: newAutomaton(patterns)}, nil
}

// patternsOf is what is looked for in a stream for a value: the value itself, or for a value of several lines each line of MinMask or
// more characters (and the whole value when none is).
func patternsOf(v string) []string {
	if !strings.ContainsAny(v, "\r\n") {
		return []string{v}
	}
	var out []string
	for _, line := range strings.FieldsFunc(v, func(r rune) bool { return r == '\r' || r == '\n' }) {
		// A line is looked for without its indentation or trailing space, so a line of spaces, or a closing brace and the like, does not
		// hide ordinary text, and a real line is hidden whether or not the program printed its indentation.
		if line = strings.TrimSpace(line); utf8.RuneCountInString(line) >= MinMask {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return []string{v}
	}
	return out
}

// holdBound is the most bytes of text a stream may hold for a longest pattern of the given length: a pattern written as percent escapes
// is three bytes for each of its own, and text is released in steps of holdSlack.
func holdBound(longest int) int { return 3*longest + 16 + holdSlack }

// Mask returns s with every value hidden.
func (m *Masker) Mask(s string) string {
	var out strings.Builder
	w := m.Writer(&out)
	// A write to a strings.Builder never fails; if one somehow did, nothing is returned rather than text that may carry a value.
	if _, err := w.Write([]byte(s)); err != nil {
		return ""
	}
	if err := w.Flush(); err != nil {
		return ""
	}
	return out.String()
}

// Writer returns a writer that hides the values in what it is given before it writes to w. Call Flush after the last write.
func (m *Masker) Writer(w io.Writer) *Writer {
	mw := &Writer{m: m, w: w}
	if m.a != nil {
		mw.views = makeViews(m.a.longest)
	}
	return mw
}

// span is a range [s, e) of the stream that is to be hidden.
type span struct{ s, e int64 }

// Writer hides the values in a stream. A byte is written when no match that would cover it can still begin; the text held back is
// bounded as the package says. Whatever the boundaries of the writes, the output is the same.
type Writer struct {
	m     *Masker
	w     io.Writer
	mu    sync.Mutex
	views []view

	pos      int64  // bytes taken so far
	base     int64  // position of the first byte not yet written
	buf      []byte // the bytes from base on that no match covers; a covered byte is not kept, since it will not be written
	pend     []span // ranges to hide that are not yet written, in order and not touching one another
	out      []byte
	err      error
	closed   bool  // Flush or FlushTruncated was called: nothing more is taken
	dropped  int64 // bytes that came after, and were dropped
	peak     int   // the most bytes buf has held, and peakPend the most ranges pend has held, for the tests of the bound
	peakPend int
}

// Write takes p. It reports all of p as taken, since what must wait is kept. A failure of the underlying writer is returned by this call
// or the next.
func (mw *Writer) Write(p []byte) (int, error) {
	mw.mu.Lock()
	defer mw.mu.Unlock()
	if mw.closed {
		mw.dropped += int64(len(p))
		return 0, ErrClosed
	}
	if mw.m.a == nil {
		mw.out = append(mw.out, p...)
		mw.pos += int64(len(p))
		mw.base = mw.pos
		mw.flushOut(true)
		return len(p), mw.err
	}
	for _, c := range p {
		mw.buf = append(mw.buf, c)
		mw.peak = max(mw.peak, len(mw.buf))
		at := mw.pos
		mw.pos++
		for i := range mw.views {
			mw.views[i].feed(mw.m.a, c, at, mw.cover)
		}
		if mw.pos%holdSlack == 0 {
			mw.release(mw.safe())
		}
	}
	mw.release(mw.safe())
	mw.flushOut(true)
	return len(p), mw.err
}

// Flush ends the stream normally and writes what was held back. A held tail is a prefix of a value or of an encoding of one (up to
// the longest value's length less one, and in an encoded form up to three times as many bytes of the stream): it is not the value, so
// it is written as it is. After Flush the Writer takes nothing: a Write writes nothing, returns ErrClosed and is counted by Dropped, so
// a late write cannot complete a match whose start has gone out.
func (mw *Writer) Flush() error {
	mw.mu.Lock()
	defer mw.mu.Unlock()
	if mw.closed {
		return mw.err
	}
	mw.closed = true
	mw.release(mw.pos)
	mw.flushOut(true)
	return mw.err
}

// FlushTruncated ends a stream that was cut short (the step was killed, timed out, cancelled, or its runtime failed) and may have been
// cut in the middle of a value: a held tail that is the first minTruncatedPrefix bytes or more of a value, in any form the views read,
// is hidden along with the rest, since the cut may be all that kept the rest of the value from following. A shorter held tail, and
// tails at a normal end, are written as they are (a prefix of a few bytes is not the value, and hiding it would hide ordinary text).
func (mw *Writer) FlushTruncated() error {
	mw.mu.Lock()
	defer mw.mu.Unlock()
	if mw.closed {
		return mw.err
	}
	mw.closed = true
	if mw.m.a != nil {
		for i := range mw.views {
			v := &mw.views[i]
			if mw.m.a.depth(v.st) >= minTruncatedPrefix {
				mw.cover(max(v.hold(mw.m.a, mw.pos), mw.base), mw.pos)
			}
		}
	}
	mw.release(mw.pos)
	mw.flushOut(true)
	return mw.err
}

// Dropped is how many bytes were written to the Writer after Flush, and not written on.
func (mw *Writer) Dropped() int64 {
	mw.mu.Lock()
	defer mw.mu.Unlock()
	return mw.dropped
}

// safe is the position before which no match can begin any more, in any view.
func (mw *Writer) safe() int64 {
	r := mw.pos
	for i := range mw.views {
		r = min(r, mw.views[i].hold(mw.m.a, mw.pos))
	}
	return max(r, mw.base)
}

// cover records that [s, e) is to be hidden, joining it to any pending range it overlaps, and drops the bytes of the range that are
// still held: they will never be written.
func (mw *Writer) cover(s, e int64) {
	if s < mw.base || e <= s {
		// A match that began before bytes already written means the hold was wrong, and part of a value has gone out. Stop writing, and say so.
		mw.fail(ErrLateMatch)
		return
	}
	lo := len(mw.pend)
	for lo > 0 && mw.pend[lo-1].e > s {
		lo--
	}
	hi := lo
	for hi < len(mw.pend) && mw.pend[hi].s < e {
		hi++
	}
	inside, after := int64(0), int64(0)
	ns, ne := s, e
	for _, r := range mw.pend[lo:hi] {
		inside += r.e - r.s
		ns, ne = min(ns, r.s), max(ne, r.e)
	}
	for _, r := range mw.pend[hi:] {
		after += r.e - r.s
	}
	// The bytes at or after ns that no range covers are the last ones of buf, less those after ne.
	heldFrom := (mw.pos - ns) - inside - after
	cnt := (ne - ns) - inside
	if cnt > 0 {
		idx := int64(len(mw.buf)) - heldFrom
		mw.buf = slices.Delete(mw.buf, int(idx), int(idx+cnt))
	}
	mw.pend = slices.Replace(mw.pend, lo, hi, span{ns, ne})
	mw.peakPend = max(mw.peakPend, len(mw.pend))
}

// fail ends the stream's output with err, if it has not already ended with another.
func (mw *Writer) fail(err error) {
	if mw.err == nil {
		mw.err = err
	}
}

// release writes everything before position upTo that can be written: bytes no pending range covers, and the stars of each range that
// ends by upTo.
func (mw *Writer) release(upTo int64) {
	for len(mw.pend) > 0 && mw.pend[0].e <= upTo {
		r := mw.pend[0]
		n := int(r.s - mw.base)
		mw.out = append(mw.out, mw.buf[:n]...)
		mw.out = append(mw.out, '*', '*', '*')
		mw.buf = mw.buf[n:]
		mw.base = r.e
		mw.pend = mw.pend[1:]
		mw.flushOut(false)
	}
	limit := upTo
	if len(mw.pend) > 0 {
		limit = min(limit, mw.pend[0].s)
	}
	if n := limit - mw.base; n > 0 {
		mw.out = append(mw.out, mw.buf[:n]...)
		mw.buf = mw.buf[n:]
		mw.base = limit
	}
	if len(mw.buf) == 0 {
		mw.buf = nil
	}
	mw.flushOut(false)
}

// flushOut writes the gathered output once it is a chunk, or at once when force is set. A failure is kept and returned by Write and Flush;
// after one, nothing more is written.
func (mw *Writer) flushOut(force bool) {
	if len(mw.out) == 0 || (!force && len(mw.out) < outChunk) {
		return
	}
	if mw.err == nil {
		_, mw.err = mw.w.Write(mw.out)
	}
	mw.out = mw.out[:0]
}
