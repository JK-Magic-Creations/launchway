package mask

// A view reads the stream the way a program might have written a secret and feeds what it reads, as plain bytes, to the shared
// automaton: the stream itself; the stream read as base64 (the standard and the URL-safe alphabet at once, in each of the four ways its
// characters can be grouped); as hex pairs (two ways); and with percent escapes undone. A secret written in any of those forms is a
// pattern in some view, so the patterns are the raw values only and the encoded forms cost no memory. Each view reports a match as the
// range of the original stream it was read from, and says how far back in the original stream an unfinished match could begin.
//
// A base64 or hex text that a program wrapped over several lines (GNU base64 wraps at 76 characters, openssl and PEM at 64) is read as
// one run: a line break of one or two bytes (LF, CR, CRLF) that follows at least minSegment characters of the run on its line does not
// end the run. The break bytes are not part of the text read, and a match that spans them is hidden with them.
type view struct {
	kind  viewKind
	phase int // the grouping of a base64 or hex view; for a percent view, 1 when + is read as a space
	st    int32
	n     int64 // bytes this view has fed to the automaton since it was last reset

	// ring[i % len(ring)] is where in the stream the i-th byte this view fed to the automaton began, for the last len(ring) bytes. A
	// match ends where the character that completed it ends, so only its start is kept. The plain view has no ring: its bytes are the
	// stream's own.
	ring []int64

	// run state of base64 and hex views: whether a run is under way, how many characters of the alphabet it holds, how many of them are on
	// the current line, how many break bytes have followed the last of them, the sextet or nibble waiting for the rest of its group and
	// where it was, and whether one is waiting.
	inRun  bool
	runLen int
	seg    int
	brk    int
	hi     byte
	hiPos  int64
	open   bool

	// percent view: the escape being read, and where each of its bytes was.
	pend    [3]byte
	pendPos [3]int64
	pendN   int
}

// minSegment is the fewest characters of a run on a line for a line break after them not to end the run. Shorter lines than this are
// not how an encoder wraps, and a smaller number would let a stream made only of breaks stretch a match far beyond the bound.
const minSegment = 4

type viewKind int

const (
	viewPlain viewKind = iota
	viewBase64
	viewHex
	viewPercent
)

// makeViews returns the views of one stream: plain, base64 in four groupings, hex in two and percent with + as a plus and as a space. The
// ring of each view but the first is the longest pattern and one more, which is as far back as a match can begin.
func makeViews(longest int) []view {
	ring := func() []int64 { return make([]int64, longest+1) }
	vs := []view{{kind: viewPlain}}
	for p := range 4 {
		vs = append(vs, view{kind: viewBase64, phase: p, ring: ring()})
	}
	for p := range 2 {
		vs = append(vs, view{kind: viewHex, phase: p, ring: ring()})
	}
	for plus := range 2 {
		vs = append(vs, view{kind: viewPercent, phase: plus, ring: ring()})
	}
	return vs
}

// sextet returns the value of a base64 character of either alphabet, and whether it is one.
func sextet(c byte) (byte, bool) {
	switch {
	case c >= 'A' && c <= 'Z':
		return c - 'A', true
	case c >= 'a' && c <= 'z':
		return c - 'a' + 26, true
	case c >= '0' && c <= '9':
		return c - '0' + 52, true
	case c == '+' || c == '-':
		return 62, true
	case c == '/' || c == '_':
		return 63, true
	}
	return 0, false
}

// nibble returns the value of a hex digit, and whether it is one.
func nibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// reset forgets what the view had read: a character outside its alphabet ends a run, and no pattern spans it.
func (v *view) reset() {
	v.st, v.n, v.inRun, v.runLen, v.seg, v.brk, v.open, v.pendN = 0, 0, false, 0, 0, 0, false, 0
}

// feed gives the view the byte c found at position p of the stream. found is called with the original range of each match.
func (v *view) feed(a *automaton, c byte, p int64, found func(s, e int64)) {
	switch v.kind {
	case viewPlain:
		v.emit(a, c, p, p+1, found)
	case viewBase64:
		v.feedBase64(a, c, p, found)
	case viewHex:
		v.feedHex(a, c, p, found)
	case viewPercent:
		v.feedPercent(a, c, p, found)
	}
}

// emit feeds one decoded byte, which was read from the original range [start, end), to the automaton and reports a match, which ends
// at end.
func (v *view) emit(a *automaton, b byte, start, end int64, found func(s, e int64)) {
	if v.ring != nil {
		v.ring[v.n%int64(len(v.ring))] = start
	}
	v.st = a.step(v.st, b)
	v.n++
	if l := int64(a.out[v.st]); l > 0 {
		s := end - l
		if v.ring != nil {
			s = v.ring[(v.n-l)%int64(len(v.ring))]
		}
		found(s, end)
	}
}

// lineBreak reads a CR or LF in a base64 or hex view: it does not end a run that has at least minSegment characters on its line, and
// at most two such bytes in a row (CRLF) are let through.
func (v *view) lineBreak() {
	if !v.inRun {
		return
	}
	if v.brk == 0 {
		if v.seg < minSegment {
			v.reset()
			return
		}
		v.seg = 0
	}
	v.brk++
	if v.brk > 2 {
		v.reset()
	}
}

// take notes that a character of the alphabet is the next of the run, and returns its index in the run.
func (v *view) take() int {
	if !v.inRun {
		v.inRun, v.runLen, v.seg = true, 0, 0
	}
	v.brk = 0
	k := v.runLen
	v.runLen++
	v.seg++
	return k
}

func (v *view) feedBase64(a *automaton, c byte, p int64, found func(s, e int64)) {
	if c == '\r' || c == '\n' {
		v.lineBreak()
		return
	}
	s6, ok := sextet(c)
	if !ok {
		v.reset()
		return
	}
	k := v.take()
	if k < v.phase {
		return
	}
	switch (k - v.phase) % 4 {
	case 0:
		v.hi, v.hiPos, v.open = s6, p, true
	case 1:
		v.emit(a, v.hi<<2|s6>>4, v.hiPos, p+1, found)
		v.hi, v.hiPos = s6, p
	case 2:
		v.emit(a, (v.hi&0x0f)<<4|s6>>2, v.hiPos, p+1, found)
		v.hi, v.hiPos = s6, p
	case 3:
		v.emit(a, (v.hi&0x03)<<6|s6, v.hiPos, p+1, found)
		v.open = false
	}
}

func (v *view) feedHex(a *automaton, c byte, p int64, found func(s, e int64)) {
	if c == '\r' || c == '\n' {
		v.lineBreak()
		return
	}
	nb, ok := nibble(c)
	if !ok {
		v.reset()
		return
	}
	k := v.take()
	if k < v.phase {
		return
	}
	if (k-v.phase)%2 == 0 {
		v.hi, v.hiPos, v.open = nb, p, true
		return
	}
	v.emit(a, v.hi<<4|nb, v.hiPos, p+1, found)
	v.open = false
}

// feedPercent reads c with percent escapes undone: %41 is A, and in one of the two views + is a space. An escape that is not two hex digits is read as the
// characters it is. The view remembers where each of its last bytes came from.
func (v *view) feedPercent(a *automaton, c byte, p int64, found func(s, e int64)) {
	v.pend[v.pendN], v.pendPos[v.pendN] = c, p
	v.pendN++
	for v.pendN > 0 {
		first := v.pend[0]
		switch {
		case first != '%':
			v.emit(a, v.plusRead(first), v.pendPos[0], v.pendPos[0]+1, found)
			v.shiftPend(1)
		case v.pendN < 3:
			if v.pendN == 2 {
				if _, ok := nibble(v.pend[1]); !ok {
					v.emit(a, '%', v.pendPos[0], v.pendPos[0]+1, found)
					v.shiftPend(1)
					continue
				}
			}
			return
		default:
			hi, ok1 := nibble(v.pend[1])
			lo, ok2 := nibble(v.pend[2])
			if !ok1 || !ok2 {
				v.emit(a, '%', v.pendPos[0], v.pendPos[0]+1, found)
				v.shiftPend(1)
				continue
			}
			v.emit(a, hi<<4|lo, v.pendPos[0], v.pendPos[2]+1, found)
			v.shiftPend(3)
		}
	}
}

// plusRead is how the view reads a character that is not part of an escape: a + is a space in the view that reads it so.
func (v *view) plusRead(c byte) byte {
	if c == '+' && v.phase == 1 {
		return ' '
	}
	return c
}

// shiftPend drops the first k pending characters.
func (v *view) shiftPend(k int) {
	copy(v.pend[:], v.pend[k:v.pendN])
	copy(v.pendPos[:], v.pendPos[k:v.pendN])
	v.pendN -= k
}

// hold is the position in the original stream before which no match of this view can begin: bytes before it may be written. pos is
// the number of bytes the stream has had so far.
func (v *view) hold(a *automaton, pos int64) int64 {
	if v.kind == viewPlain {
		return pos - int64(a.depth(v.st))
	}
	h := pos
	if d := int64(a.depth(v.st)); d > 0 {
		h = v.ring[(v.n-d)%int64(len(v.ring))]
	}
	switch v.kind {
	case viewPercent:
		if v.pendN > 0 {
			h = min(h, v.pendPos[0])
		}
	default:
		// The next byte of a group that is half read begins at the character already taken.
		if v.inRun && v.open {
			h = min(h, v.hiPos)
		}
	}
	return h
}
