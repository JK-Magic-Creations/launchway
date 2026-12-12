package expression

import (
	"context"
	"os"
	"runtime"
	"testing"
)

// What a call may allocate, per what it is charged. The memory a call allocates is what the meter counts, within a small
// factor, plus a few bytes for each step. A call that fails may also write what it was given into its message, once, so it
// is allowed a small multiple of its inputs as well. Time is held against the charge by a test of its own, which
// is not a gate (see table_timing_test.go), because time on a loaded machine is not a number a gate can be built on;
// allocation is the same at every run.
//
// allocPerChargedByte is 3, the tightest that holds (2 fails, and only for regex.replace and regex.extractAll: for each match
// they allocate its bounds, the piece cut out and a share of the answer, about three times the 96 bytes charged for a match).
// What a call may allocate besides is what it reads: four bytes for each byte of the values it is given (a text read as
// runes), about a hundred bytes for each item of a list it reads (converted once to the library's own kind of value), and
// thirty-two bytes for each step it is charged for working through them. The last is not allowed to the runs with big
// numbers, whose values are small: what such a run allocates beyond its charge is the number's doing, so a function that
// takes a width, a count or a position and is charged too little for it is found there.
const (
	allocPerChargedByte = 3
	baseAlloc           = 64 << 10 // what starting a run, a pooled matcher and the explaining of a failure allocate
	// A call may copy what it reads into working space: a text into runes (four bytes for each byte), or into the
	// message of its own failure. The values a call is given pay for that, and only those it is given.
	workingCopyPerInputByte = 4
	// Text functions that read a text take working space as they go (the words of camelCase, the pieces of a path, the quoted
	// copy), at most about thirty bytes for each step they are charged for reading. The runs with big numbers do not get
	// this: their values are small, so whatever they allocate beyond the charge is the number's doing.
	workingPerStep = 32
	// A call that reads an item of a list or map handed in converts it once, to the library's own kind of value, which
	// is about a hundred bytes for an item (a text is boxed and wrapped); the value limit pays for that, not the call.
	conversionPerItem = 96
)

// measured is what one run of a call cost in allocation, and what it was charged.
type measured struct {
	alloc        uint64
	steps, bytes uint64
	err          error
}

// measureAlloc runs the call twice and says the least it allocated: the same every time, but for what the runtime
// itself allocates meanwhile.
func measureAlloc(c Checked, values map[string]any) measured {
	best := measured{alloc: ^uint64(0)}
	for i := 0; i < 2; i++ {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, u, err := c.EvalMeasured(context.Background(), values)
		runtime.ReadMemStats(&after)
		best.alloc = min(best.alloc, after.TotalAlloc-before.TotalAlloc)
		best.steps, best.bytes, best.err = u.Steps, u.MemoryBytes, err
	}
	return best
}

// inputBytes is the bytes of text the values hold.
func inputBytes(v any) uint64 {
	switch x := v.(type) {
	case string:
		return uint64(len(x))
	case []byte:
		return uint64(len(x))
	case []any:
		var n uint64
		for _, e := range x {
			n += inputBytes(e)
		}
		return n
	case map[string]any:
		var n uint64
		for k, e := range x {
			n += uint64(len(k)) + inputBytes(e)
		}
		return n
	}
	return 0
}

// inputItems is the number of scalars and keys the values hold.
func inputItems(v any) uint64 {
	switch x := v.(type) {
	case []any:
		var n uint64
		for _, e := range x {
			n += inputItems(e)
		}
		return n
	case map[string]any:
		var n uint64
		for _, e := range x {
			n += 1 + inputItems(e)
		}
		return n
	}
	return 1
}

// allocationAllowed is what a call charged this much may allocate.
func allocationAllowed(r measured, values map[string]any, numbers bool) uint64 {
	allowed := baseAlloc + allocPerChargedByte*r.bytes
	if !numbers {
		allowed += workingPerStep * r.steps
	}
	for _, v := range values {
		allowed += conversionPerItem*inputItems(v) + workingCopyPerInputByte*inputBytes(v)
	}
	return allowed
}

// ratioCase is one call to hold against its charge: where it came from, the text, and the values.
type ratioCase struct {
	name, id, text string
	values         map[string]any
	numbers        bool // a run with big numbers and small values
}

// ratioCases are the calls of every overload that can be written, at each size, and every overload that takes a whole number
// again with the biggest number a limit allows (as the value, and written out in the expression, the first number big
// and the others 3), so the work that grows with a number is held to its charge as much as the work that grows with a
// size.
func ratioCases(t *testing.T) (map[*Surface][]ratioCase, int) {
	t.Helper()
	cases := map[*Surface][]ratioCase{}
	total := 0
	for name, sizes := range map[string]struct {
		limits Limits
		z      sizing
	}{
		"the largest a surface allows": {MaxLimits(), sizing{text: MaxLimits().StringBytes, entries: 5000}},
		"the defaults":                 {DefaultLimits(), sizing{text: DefaultStringBytes, entries: DefaultVarSize}},
		"a small surface":              {MaxLimits(), sizing{text: 3000, entries: 100}},
		"big numbers":                  {MaxLimits(), numberSizing},
		"big numbers, the defaults":    {DefaultLimits(), numberSizing},
	} {
		h, _, err := newHarness(sizes.limits, sizes.z)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range h.probes {
			text, values := h.call(p, false, sizes.z)
			cases[h.s] = append(cases[h.s], ratioCase{name, p.id, text, values, sizes.z.number != 0})
			total++
			if p.takesNumber() {
				text, values = h.callWithNumber(p, sizes.z, bigNumber)
				cases[h.s] = append(cases[h.s], ratioCase{name + ", a number written big", p.id, text, values, sizes.z.number != 0})
				total++
			}
		}
	}
	return cases, total
}

// TestNoCallAllocatesMoreThanItIsCharged: every overload of the table that a call can be written for is run with the
// largest arguments a surface allows (as far as a test can make them: see maxSampleLeaves), with the arguments of the
// default surface, and, for each that takes a whole number, with the biggest number a limit allows, and what it allocated
// is held against what it was charged in steps and bytes. A call that is charged too little for its work fails here,
// whoever wrote it and whatever it does, and the same for a function added to the table later.
func TestNoCallAllocatesMoreThanItIsCharged(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	cases, total := ratioCases(t)
	ran, worst := 0, 0.0
	var worstID string
	for s, list := range cases {
		one := mustCheck(t, s, "1")
		for _, rc := range list {
			c, ps := Check(s, rc.text)
			if len(ps) > 0 {
				continue // refused when saved: the worst case it was priced at is over the ceiling
			}
			r := measureAlloc(c, rc.values)
			r.alloc -= min(r.alloc, measureAlloc(one, rc.values).alloc) // handing the values in is paid for by their own limit
			ran++
			allowed := allocationAllowed(r, rc.values, rc.numbers)
			if r.alloc > allowed {
				t.Errorf("%s: %s (%s): %d bytes allocated, for %d steps and %d bytes charged (allowed %d; failed: %v)",
					rc.name, rc.id, rc.text, r.alloc, r.steps, r.bytes, allowed, r.err != nil)
			}
			if r.err == nil && r.bytes > 1<<15 && float64(r.alloc) > 1.5*float64(r.bytes) && os.Getenv("RATIOS") != "" {
				t.Logf("RATIO %.2f %s %s", float64(r.alloc)/float64(r.bytes), rc.id, rc.name)
			}
			if r.err == nil && r.bytes > 1<<16 {
				if ratio := float64(r.alloc) / float64(r.bytes); ratio > worst {
					worst, worstID = ratio, rc.id
				}
			}
		}
	}
	t.Logf("%d of %d calls run; the most allocated for a byte charged (above 64 KiB charged) is %.2f, by %s", ran, total, worst, worstID)
	if ran < 500 {
		t.Errorf("only %d calls could be run", ran)
	}
}

// TestAnUnderChargedNumberDrivenEntryIsFound: the check above is only worth having if it fails for an entry that is charged
// too little for the number it is given, so here the table of a surface is changed for two such entries (padStart and
// range are said to make nothing that has to be counted) and each is run with the big number: both must be found.
func TestAnUnderChargedNumberDrivenEntryIsFound(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	h, _, err := newHarness(MaxLimits(), numberSizing)
	if err != nil {
		t.Fatal(err)
	}
	table := h.s.langs[LibraryVersion].table
	for id, number := range map[string]int64{"string_padStart_int_string": bigNumber, "lists_range": 100_000} {
		kind := table[id]
		table[id] = madeFixed
		found := false
		for _, p := range h.probes {
			if p.id != id {
				continue
			}
			text, values := h.callWithNumber(p, numberSizing, number)
			c, ps := Check(h.s, text)
			if len(ps) > 0 {
				continue
			}
			r := measureAlloc(c, values)
			found = r.alloc > allocationAllowed(r, values, true)
		}
		table[id] = kind
		if !found {
			t.Errorf("%s charged as nothing was not found by the check", id)
		}
	}
}
