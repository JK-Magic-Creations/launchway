package expression

import (
	"context"
	"errors"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strings"
	"testing"
	"time"
)

// These tests time calls against fixed bounds. They do not run under the race detector (or coverage), which slows
// tight loops by about seventy times: the race run checks every other property of the same calls, and this run, on
// the plain build, checks the time.

// callBound is the longest any one call of the library may take, on the biggest input the limits allow, with the
// time of handing the value in taken off. It is far below the shortest timeout a surface is likely to have.
const callBound = 100 * time.Millisecond

// TestNoSingleCallRunsLong: cancellation is checked between steps, not inside a call, so each call must be short on
// its own. Every function that reads or builds text, matches a pattern, parses, or goes over a list is run on the
// biggest input the maximum limits allow, and must finish within callBound (more under the race detector), far below
// the timeout. (The loops that build a list, map and filter, are not single calls: they stop at the timeout, and
// are tested for that.) A call the limits refuse (before or while it runs) counts too: the refusal is as quick.
func TestNoSingleCallRunsLong(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	s, values := biggestSurface(t)
	base, err := bestOf(mustCheck(t, s, "s.size()"), values)
	if err != nil {
		t.Fatal(err)
	}
	bound := callBound
	slow := ""
	for _, text := range []string{
		"s.lower()", "s.upper()", "s.trim()", "s.camelCase()", "s.snakeCase()", "s.kebabCase()", "s.reverse()", "s.replace('a', 'bb')", "s.replace('a', 'b')",
		"s.split(',').size()", "s.contains('zz')", "s.indexOf('zz')", "s.lastIndexOf('zz')", "s.substring(5).size()", "s.startsWith('zz')", "s.endsWith('zz')",
		"s.charAt(100000)", "s.padStart(4000000, 'x').size()", "s.truncate(5)", "strings.quote(s).size()", "string(s).size()", "s.size()", "s == s", "s + s", "s < s",
		"s.matches('zz')", "s.matches('[a-z]+')", "s.matches('(a+)(b+)z')", "s.matches('(a|b|c|d|é|,| ){1,100}z')", "s.matches('(a?){50}a{50}z')",
		"regex.extract(s, 'z+')", "regex.extractAll(s, '[a-z]+').size()", "regex.replace(s, '[a-z]+', 'x').size()", "regex.replace(s, 'z', 'x').size()", "regex.replace(s, '(a|b|c|d|é|,| ){1,100}z', 'x').size()",
		"s.globMatch('*a*b*c*d*e*zz')", "'*a*b*c*d*e*zz'.globMatch(s)", "s.globMatch(s)",
		"json.parse(j).size()", "json.parse(s)", "json.encode(s).size()", "json.encode(n).size()", "json.encode(w).size()", "json.parse(json.encode(n)).size()",
		"base64.encode(bytes(s)).size()", "base64.decode(s)", "base64.encodeUrl(bytes(s)).size()", "base64.decodeUrl(s)", "bytes(s).sha256()", "s.sha256()",
		"shell.quote(s).size()", "url.encode(s).size()", "url.encodePath(s).size()", "url.parse(s)", "path.base(s)", "path.dir(s)", "path.ext(s)", "path.join([s, s])", "path.join(w).size()",
		"semver.parse(s)", "semver.compare(s, s)", "semver.satisfies('1.0.0', s)", "s.parseTime(s)", "timestamp(0).formatTime(s)", "s.format([1])",
		"n.sort().size()", "n.distinct().size()", "n.reverse().size()", "n.sum()", "n.mean()", "n.median()", "n.sortBy(i, i).size()", "n.chunk(1).size()", "n.zip(n).size()",
		"w.join(',')", "w.sort().size()", "w.distinct().size()", "w.flatten().size()", "n.slice(1, 5000).size()", "n.first()", "n.last()",
		"n.exists(i, i < 0)", "n.all(i, i > 0)", "n.fold(a, 0, i, a + i)",
		"sets.contains(n, n)", "sets.equivalent(n, n)", "sets.intersects(n, n)", "n.hasAll(n)", "n.hasAny(n)", "n.hasOnly(n)", "n.indexOf(1)",
	} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			continue // refused when saved: the call never runs
		}
		took, err := bestOf(c, values)
		var ee *EvalError
		if err != nil && !errors.As(err, &ee) {
			t.Errorf("%s: err = %v", text, err)
		}
		if call := took - base; overBound(call, bound) {
			slow += "\n  " + text + ": " + call.String()
		}
		if testing.Verbose() {
			t.Logf("%-70.70s %8.1f ms", text, float64((took-base).Microseconds())/1000)
		}
	}
	if slow != "" {
		t.Errorf("calls over %v (callBound %v), after taking off %v for handing the value in:%s", bound, callBound, base, slow)
	}
	if callBound*40 > MaxLimits().Timeout || callBound*8 > DefaultTimeout {
		t.Errorf("the bound for one call, %v, is not far below the timeouts (%v default, %v highest)", callBound, DefaultTimeout, MaxLimits().Timeout)
	}
}

// TestARegularExpressionRefusesQuickly: a call whose work is over the bound is refused at once, not after the work.
func TestARegularExpressionRefusesQuickly(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	s, values := biggestSurface(t)
	for _, text := range []string{
		"s.matches('(a|b|c|d|é|,| ){1,100}z')", "regex.extractAll(s, '(a|b|c|d|é|,| ){1,100}z')", "s.matches('(a?){50}a{50}z')",
	} {
		took, err := bestOf(mustCheck(t, s, text), values)
		var ee *EvalError
		if !errors.As(err, &ee) {
			t.Errorf("%s: err = %v, want a refusal", text, err)
		}
		if overBound(took, 2*callBound) {
			t.Errorf("%s: took %v to refuse", text, took)
		}
	}
}

// TestAListBuiltInALoopCanBeReadInOneCall: the library joins lists lazily, so a list built one item at a time was a
// chain as deep as the loop, and one call that read it took the square of its length with no way to stop it.
func TestAListBuiltInALoopCanBeReadInOneCall(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	m := MaxLimits()
	s, err := NewSurface("loop", "", ResultAny, nil, m)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"lists.range(1500).fold(a, [], n, a + [n]).sum()", "lists.range(1500).fold(a, [], n, a + [n]).sort().size()",
		"lists.range(1500).fold(a, [], n, [n] + a).median()", "lists.range(1500).fold(a, [], n, a + [n]).reverse().size()", "json.encode(lists.range(1500).fold(a, [], n, a + [n])).size()",
	} {
		c := mustCheck(t, s, text)
		start := time.Now()
		_, err := c.Eval(context.Background(), nil)
		if err != nil {
			t.Errorf("%s: %v", text, err)
		}
		if took := time.Since(start); overBound(took, 20*callBound) {
			t.Errorf("%s: took %v", text, took)
		}
	}
}

// TestARunAllocatesUnderTheCeiling: the memory account is what the calls make; here the Go runtime says how much
// the whole process allocated while the worst runs went on, at the highest limits and at the defaults, and it must be
// no more than three times the most one evaluation can use (Surface.MemoryCeiling), since a call that is stopped has
// also made the temporary data it was working on.
func TestARunAllocatesUnderTheCeiling(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	big, bigValues := biggestSurface(t)
	small, smallValues := memorySurface(t)
	for _, c := range []struct {
		s      *Surface
		values map[string]any
		text   string
	}{
		{big, bigValues, "lists.range(60).fold(a, 'x', n, a + a)"}, {big, bigValues, "lists.range(20000).fold(a, '', n, a + 'xxxxxxxx')"},
		{big, bigValues, "lists.range(20000).fold(a, [], n, a + [n, n])"}, {big, bigValues, "lists.range(1000).map(i, s).size()"},
		{big, bigValues, "lists.range(43).map(i, s.split(''))"}, {big, bigValues, "lists.range(40).map(i, regex.extractAll(s, '.'))"},
		{big, bigValues, "s.split('a').map(x, x + s).size()"}, {big, bigValues, "w.map(x, x + x + x).join(',')"},
		{small, smallValues, "lists.range(300).map(i, s.split(''))"}, {small, smallValues, "lists.range(300).map(i, s.substring(1)).size()"},
		{small, smallValues, "lists.range(1500).map(i, w.sort()).size()"},
	} {
		ck, ps := Check(c.s, c.text)
		if len(ps) > 0 {
			continue // refused when saved
		}
		var use Usage
		var err error
		bytes := allocatedBy(func() { _, use, err = ck.EvalMeasured(context.Background(), c.values) })
		var ee *EvalError
		if err != nil && !errors.As(err, &ee) {
			t.Errorf("%s: err = %v", c.text, err)
		}
		if testing.Verbose() {
			t.Logf("%-52.52s counted %4d MB, allocated %4d MB of a ceiling of %d MB: %v", c.text, use.MemoryBytes>>20, bytes>>20, c.s.MemoryCeiling()>>20, err)
		}
		if bytes > 3*c.s.MemoryCeiling() {
			t.Errorf("%s: allocated %d MB, three times the ceiling is %d MB", c.text, bytes>>20, 3*c.s.MemoryCeiling()>>20)
		}
	}
}

// peakHeapBy runs f and says the most the heap in use grew above what it was before, sampled every millisecond with the
// collector kept eager, so that what is counted is close to what the run holds and not what it has not yet given back.
func peakHeapBy(percent int, f func()) uint64 {
	old := debug.SetGCPercent(percent)
	defer debug.SetGCPercent(old)
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var peak uint64
	stopped, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	// The sampler looks at the heap's live objects without stopping the world (runtime/metrics), and yields between looks: it waits for
	// nothing, so it is not a retry loop that needs a job.
	go func() {
		defer close(done)
		sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		for stopped.Err() == nil {
			metrics.Read(sample)
			peak = max(peak, sample[0].Value.Uint64())
			runtime.Gosched()
		}
	}()
	f()
	stop()
	<-done
	return peak - min(peak, base.HeapAlloc)
}

// TestTheLiveHeapOfARunStaysUnderTheCeiling: the most memory one evaluation can hold at the default limits is
// Surface.MemoryCeiling() (18,612,224 bytes: the 16 MiB the calls may make, the 1 MiB of values, the 256 KiB answer and
// 512 KiB of working space). Here the heap in use is watched while the worst runs that were reported go on, with the
// meter's own account and through dyn, and it is held to twice the ceiling: the meter counts what is made, and
// this says that what is made is what the ceiling says, within the garbage a run leaves for the collector. A server
// admits evaluations by the ceiling.
func TestTheLiveHeapOfARunStaysUnderTheCeiling(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	s, err := NewSurface("heap", "", ResultAny, []Var{
		{Name: "s", Type: StringType()}, {Name: "w", Type: ListOf(StringType()), MaxText: 8},
	}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.MemoryCeiling(), uint64(18_612_224); got != want {
		t.Errorf("the ceiling at the defaults is %d, and the document says %d", got, want)
	}
	values := map[string]any{"s": strings.Repeat("ab cd,é", DefaultStringBytes/8), "w": slices.Repeat([]any{"word"}, 1000)}
	for _, text := range []string{
		"lists.range(60).fold(a, 'x', n, a + a)", "lists.range(20).map(i, regex.extractAll(s, '.'))", "lists.range(100).map(i, regex.replace(s, 'a', 'bb'))",
		"lists.range(3000).map(i, dyn(w).reverse()).size()", "lists.range(100).map(i, s.split('')).size()", "lists.range(100).map(i, bytes(dyn(s))).size()",
		"s.split(' ').map(x, x + s).size()", "lists.range(1500).map(i, w.sort()).size()",
		"lists.range(300).map(i, [w, w].flatten())", "lists.range(400).fold(a, [], n, a + [w, w].flatten())",
		"lists.range(300).map(i, [w, w].flatten().reverse())", "lists.range(500).map(i, w.chunk(3))", "lists.range(500).map(i, w.zip(w))",
		"lists.range(500).map(i, w.distinct())", "lists.range(500).map(i, w.slice(1, 900))", "lists.range(500).map(i, w.group(x, x))",
	} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			t.Logf("%s: refused when saved: %s", text, ps[0].Message)
			continue
		}
		var err, lazyErr error
		peak := peakHeapBy(10, func() { _, _, err = c.EvalMeasured(context.Background(), values) })
		// With the collector at its default setting garbage is left for longer: the heap is up to HeapFactor times what is live.
		if lazy := peakHeapBy(100, func() { _, _, lazyErr = c.EvalMeasured(context.Background(), values) }); lazy > HeapFactor*s.MemoryCeiling() {
			t.Errorf("%s: at the default collector setting the heap grew by %d bytes, and HeapFactor times the ceiling is %d", text, lazy, HeapFactor*s.MemoryCeiling())
		}
		var ee *EvalError
		if err != nil && !errors.As(err, &ee) || lazyErr != nil && !errors.As(lazyErr, &ee) {
			t.Errorf("%s: err = %v, %v", text, err, lazyErr)
		}
		if testing.Verbose() {
			t.Logf("%-58.58s peak heap %5.1f MB of a ceiling of %.1f MB: %v", text, float64(peak)/(1<<20), float64(s.MemoryCeiling())/(1<<20), err)
		}
		if peak > s.MemoryCeiling() {
			t.Errorf("%s: the heap in use grew by %d bytes, and the ceiling is %d", text, peak, s.MemoryCeiling())
		}
	}
}
