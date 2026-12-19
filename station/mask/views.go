package mask

// A view reads the stream the way a program might have written a secret and feeds what it reads, as plain bytes, to the shared
// automaton: the stream itself; the stream read as base64 (the standard and the URL-safe alphabet at once, in each of the four ways its
// characters can be grouped); as hex pairs (two ways); and with percent escapes undone. A secret written in any of those forms is a
// pattern in some view, so the patterns are the raw values only and the encoded forms cost no memory. Each view reports a match as the
// range of the original stream it was read from, and says how far back in the original stream an unfinished match could begin.
type view struct {
	kind  viewKind
	phase int // the grouping of a base64 or hex view; for a percent view, 1 when + is read as a space
	st    int32
	n     int64 // bytes this view has fed to the automaton since it was last reset

	// run state of base64 and hex views: where the current run of characters of the alphabet began, and how many it holds.
	inRun    bool
	runStart int64
	runLen   int
	hi       byte // the sextet or the nibble waiting for the rest of its group

	// percent view: the escape being read, and where each decoded byte came from.
	pend    [3]byte
	pendPos [3]int64
	pendN   int
	spanS   []int64
	spanE   []int64
}

type viewKind int

const (
	viewPlain viewKind = iota
	viewBase64
	viewHex
	viewPercent
)

// makeViews returns the views of one stream: plain, base64 in four groupings, hex in two and percent with + as a plus and as a space. cap is the room the percent view
// needs to remember where its last bytes came from, which is the longest pattern and one more.
func makeViews(longest int) []view {
	vs := []view{{kind: viewPlain}}
	for p := range 4 {
		vs = append(vs, view{kind: viewBase64, phase: p})
	}
	for p := range 2 {
		vs = append(vs, view{kind: viewHex, phase: p})
	}
	for plus := range 2 {
		vs = append(vs, view{kind: viewPercent, phase: plus, spanS: make([]int64, longest+1), spanE: make([]int64, longest+1)})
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
	v.st, v.n, v.inRun, v.runLen, v.pendN = 0, 0, false, 0, 0
}

// feed gives the view the byte c found at position p of the stream. found is called with the original range of each match.
func (v *view) feed(a *automaton, c byte, p int64, found func(s, e int64)) {
	switch v.kind {
	case viewPlain:
		v.emit(a, c, found, func(n int64, length int) (int64, int64) { return p + 1 - int64(length), p + 1 })
	case viewBase64:
		v.feedBase64(a, c, p, found)
	case viewHex:
		v.feedHex(a, c, p, found)
	case viewPercent:
		v.feedPercent(a, c, p, found)
	}
}

// emit feeds one decoded byte to the automaton and reports a match, mapping it to the original range with span(n, length), where n is
// the index of the byte just fed and length the length of the match.
func (v *view) emit(a *automaton, b byte, found func(s, e int64), span func(n int64, length int) (int64, int64)) {
	v.st = a.step(v.st, b)
	v.n++
	if l := a.out[v.st]; l > 0 {
		s, e := span(v.n-1, int(l))
		found(s, e)
	}
}

func (v *view) feedBase64(a *automaton, c byte, p int64, found func(s, e int64)) {
	s6, ok := sextet(c)
	if !ok {
		v.reset()
		return
	}
	if !v.inRun {
		v.inRun, v.runStart, v.runLen = true, p, 0
	}
	k := v.runLen
	v.runLen++
	if k < v.phase {
		return
	}
	// origin of decoded byte m: the two characters that carry it.
	origin := func(m int64) int64 { return v.runStart + int64(v.phase) + 4*(m/3) + m%3 }
	span := func(n int64, length int) (int64, int64) { return origin(n - int64(length) + 1), origin(n) + 2 }
	switch (k - v.phase) % 4 {
	case 0:
		v.hi = s6
	case 1:
		v.emit(a, v.hi<<2|s6>>4, found, span)
		v.hi = s6
	case 2:
		v.emit(a, (v.hi&0x0f)<<4|s6>>2, found, span)
		v.hi = s6
	case 3:
		v.emit(a, (v.hi&0x03)<<6|s6, found, span)
	}
}

func (v *view) feedHex(a *automaton, c byte, p int64, found func(s, e int64)) {
	nb, ok := nibble(c)
	if !ok {
		v.reset()
		return
	}
	if !v.inRun {
		v.inRun, v.runStart, v.runLen = true, p, 0
	}
	k := v.runLen
	v.runLen++
	if k < v.phase {
		return
	}
	if (k-v.phase)%2 == 0 {
		v.hi = nb
		return
	}
	origin := func(m int64) int64 { return v.runStart + int64(v.phase) + 2*m }
	v.emit(a, v.hi<<4|nb, found, func(n int64, length int) (int64, int64) {
		return origin(n - int64(length) + 1), origin(n) + 2
	})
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
			v.putPercent(a, v.plusRead(first), v.pendPos[0], v.pendPos[0]+1, found)
			v.shiftPend(1)
		case v.pendN < 3:
			if v.pendN == 2 {
				if _, ok := nibble(v.pend[1]); !ok {
					v.putPercent(a, '%', v.pendPos[0], v.pendPos[0]+1, found)
					v.shiftPend(1)
					continue
				}
			}
			return
		default:
			hi, ok1 := nibble(v.pend[1])
			lo, ok2 := nibble(v.pend[2])
			if !ok1 || !ok2 {
				v.putPercent(a, '%', v.pendPos[0], v.pendPos[0]+1, found)
				v.shiftPend(1)
				continue
			}
			v.putPercent(a, hi<<4|lo, v.pendPos[0], v.pendPos[2]+1, found)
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

// putPercent feeds one decoded byte that came from the original range [s, e).
func (v *view) putPercent(a *automaton, b byte, s, e int64, found func(s, e int64)) {
	ring := int64(len(v.spanS))
	v.spanS[v.n%ring], v.spanE[v.n%ring] = s, e
	v.emit(a, b, found, func(n int64, length int) (int64, int64) {
		return v.spanS[(n-int64(length)+1)%ring], v.spanE[n%ring]
	})
}

// hold is the position in the original stream before which no match of this view can begin: bytes before it may be written. pos is
// the number of bytes the stream has had so far.
func (v *view) hold(a *automaton, pos int64) int64 {
	switch v.kind {
	case viewPlain:
		return pos - int64(a.depth(v.st))
	case viewBase64:
		if !v.inRun || v.runLen < v.phase {
			return pos
		}
		m := v.n - int64(a.depth(v.st))
		return v.runStart + int64(v.phase) + 4*(m/3) + m%3
	case viewHex:
		if !v.inRun || v.runLen < v.phase {
			return pos
		}
		return v.runStart + int64(v.phase) + 2*(v.n-int64(a.depth(v.st)))
	default:
		h := pos
		if d := int64(a.depth(v.st)); d > 0 {
			ring := int64(len(v.spanS))
			h = v.spanS[(v.n-d)%ring]
		}
		if v.pendN > 0 {
			h = min(h, v.pendPos[0])
		}
		return h
	}
}
