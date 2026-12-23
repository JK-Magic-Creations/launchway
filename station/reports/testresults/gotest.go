package testresults

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// maxGoLine is the longest go test -json line that is read; longer lines
// are skipped.
const maxGoLine = 1 << 20

// goEvent is one line of go test -json output.
type goEvent struct {
	Action      string
	Package     string
	ImportPath  string // build-output and build-fail events (Go 1.24 and later)
	Test        string
	Elapsed     json.RawMessage
	Output      string
	FailedBuild string
}

// lineFacts remembers the most useful lines seen in some output, to pick a
// message from later.
type lineFacts struct {
	fileLine string // "x_test.go:12: msg" or "./x.go:3:5: undefined: y"
	first    string // the first line that is not a framework line
	limit    int
}

func (f *lineFacts) see(trimmed string) {
	if f.fileLine == "" && looksLikeFileLine(trimmed) {
		f.fileLine, _ = rawCut(trimmed, f.limit)
	}
	if f.first == "" && trimmed != "" {
		f.first, _ = rawCut(trimmed, f.limit)
	}
}

type goTest struct {
	name  string
	out   tailBuf
	facts lineFacts
	done  bool
	// loose is what the package printed, with no test named, while this test ran:
	// the output of a subprocess or a goroutine that outlived its test, which go test
	// cannot tie to a test. It is shown for a failed test that printed nothing itself.
	loose      tailBuf
	looseFacts lineFacts
}

type goPkg struct {
	name      string
	tests     map[string]*goTest
	order     []*goTest // tests in the order they started
	out       tailBuf
	facts     lineFacts // package-level output, framework lines left out
	panicLine string
	panicRest headBuf
	inPanic   bool
	active    []*goTest         // tests that started and have not finished
	kids      map[string]*goKid // failed subtests, by the name of the test that ran them
	buildText bool              // the output says [build failed] or [setup failed]
	badTests  bool              // a test failed or did not finish
	finished  bool
}

// goKid is what a parent test says about its failed subtests.
type goKid struct {
	n     int
	lines []string
}

// maxLooseTests is how many tests may run at once for package output to be
// shown with them: with more, it cannot be said which one printed it.
const maxLooseTests = 4

type goBuild struct {
	out    tailBuf
	facts  lineFacts
	failed bool
	used   bool
}

type goParser struct {
	lim      Limits
	col      *collector
	pkgs     map[string]*goPkg
	pkgOrder []*goPkg
	builds   map[string]*goBuild
	buildOrd []string
	live     int // tests and packages being tracked
	maxLive  int
	full     bool
	pkgMs    int64
	pkgTimed bool
	topMs    int64
	packages []PackageTime
}

func parseGoTest(dl *deadline, data []byte, lim Limits) (*Report, error) {
	g := &goParser{
		lim:     lim,
		col:     newCollector(FormatGoTest, lim),
		pkgs:    map[string]*goPkg{},
		builds:  map[string]*goBuild{},
		maxLive: 4 * lim.MaxCases,
	}
	var seen goTally
	for pos := 0; pos < len(data); {
		if dl.tick() {
			if seen.events == 0 {
				return nil, dl.stopError()
			}
			g.col.warn("parsing %s; results after line %d are missing", dl.what(), seen.lineNo)
			break
		}
		var line []byte
		var last bool
		line, pos, last = splitLine(data, pos)
		g.readLine(&seen, line, last)
	}
	if seen.events == 0 {
		return nil, notReport("the file is JSON, but no go test -json events were found")
	}
	if seen.long == 1 {
		g.col.warn("line %d is longer than 1 MiB and was skipped", seen.firstLong)
	} else if seen.long > 1 {
		g.col.warn("%d lines longer than 1 MiB were skipped (the first at line %d)", seen.long, seen.firstLong)
	}
	g.finishAll()
	r := g.col.finish()
	r.Packages = g.packages
	if g.pkgTimed {
		r.DurationMs = g.pkgMs
	} else {
		r.DurationMs = g.topMs
	}
	return r, nil
}

// goTally counts the lines of a stream.
type goTally struct {
	lineNo, events, long, firstLong int
}

// readLine handles one line; last says the file ends without a newline there.
func (g *goParser) readLine(seen *goTally, line []byte, last bool) {
	seen.lineNo++
	if len(line) > maxGoLine {
		if seen.long == 0 {
			seen.firstLong = seen.lineNo
		}
		seen.long++
		return
	}
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return
	}
	var ev goEvent
	if err := json.Unmarshal(line, &ev); err != nil {
		if last {
			g.col.warn("the file ends part-way through line %d, which was ignored; results after it are missing", seen.lineNo)
		}
		return
	}
	if ev.Action == "" {
		return
	}
	seen.events++
	g.handle(&ev)
}

// stripBuildSuffix turns "example.com/x [example.com/x.test]" into
// "example.com/x".
func stripBuildSuffix(p string) string {
	if i := strings.IndexByte(p, ' '); i >= 0 {
		p = p[:i]
	}
	return p
}

func (g *goParser) handle(ev *goEvent) {
	if ev.Action == "build-output" || ev.Action == "build-fail" {
		g.buildEvent(ev)
		return
	}
	if ev.Package == "" {
		return
	}
	p := g.pkg(ev.Package)
	if p == nil {
		return
	}
	switch ev.Action {
	case "run", "pause", "cont":
		if ev.Test != "" {
			g.test(p, ev.Test)
		}
	case "output":
		g.output(p, ev)
	case "pass", "fail", "skip":
		el, timed := secondsToMs(parseSeconds(strings.Trim(string(ev.Elapsed), `"`))), len(ev.Elapsed) > 0
		if ev.Test != "" {
			g.finishTest(p, ev.Test, ev.Action, el)
		} else {
			g.finishPkg(p, ev.Action, el, timed, ev.FailedBuild)
		}
	}
}

func (g *goParser) buildEvent(ev *goEvent) {
	path := stripBuildSuffix(ev.ImportPath)
	if path == "" {
		path = ev.Package
	}
	b := g.build(path)
	if b == nil {
		return
	}
	if ev.Action == "build-fail" {
		b.failed = true
		return
	}
	b.out.writeString(ev.Output)
	forLines(ev.Output, func(line string) {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "# ") {
			b.facts.see(t)
		}
	})
}

func (g *goParser) output(p *goPkg, ev *goEvent) {
	if ev.Test == "" {
		p.addOutput(ev.Output)
		return
	}
	if t := g.test(p, ev.Test); t != nil {
		t.addOutput(ev.Output)
	}
	p.scanPanic(ev.Output)
}

func (g *goParser) tooMany() bool {
	if g.live < g.maxLive {
		return false
	}
	if !g.full {
		g.full = true
		g.col.warn("more than %d tests and packages were open at once; later ones were not tracked", g.maxLive)
	}
	return true
}

func (g *goParser) build(path string) *goBuild {
	if b, ok := g.builds[path]; ok {
		return b
	}
	if path == "" || g.tooMany() {
		return nil
	}
	b := &goBuild{
		out:   tailBuf{max: 4 * g.lim.MaxOutputBytes},
		facts: lineFacts{limit: 4 * g.lim.MaxMessageBytes},
	}
	g.builds[path] = b
	g.buildOrd = append(g.buildOrd, path)
	g.live++
	return b
}

func (g *goParser) pkg(name string) *goPkg {
	if p, ok := g.pkgs[name]; ok {
		return p
	}
	if g.tooMany() {
		return nil
	}
	p := &goPkg{
		name:      name,
		tests:     map[string]*goTest{},
		kids:      map[string]*goKid{},
		out:       tailBuf{max: 4 * g.lim.MaxOutputBytes},
		facts:     lineFacts{limit: 4 * g.lim.MaxMessageBytes},
		panicRest: headBuf{max: 4 * g.lim.MaxDetailsBytes},
	}
	g.pkgs[name] = p
	g.pkgOrder = append(g.pkgOrder, p)
	g.live++
	return p
}

func (g *goParser) newTest(name string) *goTest {
	return &goTest{
		name:       name,
		out:        tailBuf{max: 4 * g.lim.MaxOutputBytes},
		facts:      lineFacts{limit: 4 * g.lim.MaxMessageBytes},
		loose:      tailBuf{max: g.lim.MaxOutputBytes},
		looseFacts: lineFacts{limit: 4 * g.lim.MaxMessageBytes},
	}
}

func (g *goParser) test(p *goPkg, name string) *goTest {
	if t, ok := p.tests[name]; ok {
		return t
	}
	if g.tooMany() {
		return nil
	}
	t := g.newTest(name)
	p.tests[name] = t
	p.order = append(p.order, t)
	p.active = append(p.active, t)
	g.live++
	return t
}

// forLines calls fn for each line of s, newline included.
func forLines(s string, fn func(string)) {
	for s != "" {
		line := s
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			line, s = s[:i+1], s[i+1:]
		} else {
			s = ""
		}
		fn(line)
	}
}

// isFrameworkLine says whether a trimmed output line was written by the
// test framework rather than the test.
func isFrameworkLine(trimmed, test string) bool {
	for _, p := range [...]string{"=== RUN", "=== PAUSE", "=== CONT", "=== NAME"} {
		if strings.HasPrefix(trimmed, p) {
			return true
		}
	}
	for _, p := range [...]string{"--- PASS: ", "--- FAIL: ", "--- SKIP: "} {
		if rest, ok := strings.CutPrefix(trimmed, p); ok && strings.HasPrefix(rest, test) {
			if len(rest) == len(test) || rest[len(test)] == ' ' {
				return true
			}
		}
	}
	return false
}

// looksLikeFileLine matches "x_test.go:12: msg" and "./x.go:3:5: msg", but
// not stack trace lines such as "/src/x.go:12 +0x1d".
func looksLikeFileLine(s string) bool {
	i := strings.Index(s, ".go:")
	if i <= 0 || strings.ContainsAny(s[:i], " \t") {
		return false
	}
	j := i + 4
	k := j
	for k < len(s) && s[k] >= '0' && s[k] <= '9' {
		k++
	}
	return k > j && k < len(s) && s[k] == ':'
}

func (t *goTest) addOutput(out string) {
	forLines(out, func(line string) {
		trimmed := strings.TrimSpace(line)
		if isFrameworkLine(trimmed, t.name) {
			return
		}
		t.facts.see(trimmed)
		t.out.writeString(line)
	})
}

func (p *goPkg) scanPanic(out string) {
	forLines(out, func(line string) { p.panicLine1(line) })
}

func (p *goPkg) panicLine1(line string) {
	trimmed := strings.TrimSpace(line)
	if p.panicLine == "" && strings.HasPrefix(trimmed, "panic:") {
		p.panicLine, _ = rawCut(trimmed, p.facts.limit)
		p.inPanic = true
		return
	}
	if p.inPanic {
		p.panicRest.writeString(line)
	}
}

func (p *goPkg) addOutput(out string) {
	p.out.writeString(out)
	forLines(out, func(line string) {
		p.panicLine1(line)
		t := strings.TrimSpace(line)
		if strings.Contains(t, "[build failed]") || strings.Contains(t, "[setup failed]") {
			p.buildText = true
		}
		if !isPackageNoise(t) {
			p.facts.see(t)
		}
	})
	p.attributeLoose(out)
}

// attributeLoose gives package-level output to the tests running just now, when
// there are few enough for that to mean something.
func (p *goPkg) attributeLoose(out string) {
	if len(p.active) == 0 || len(p.active) > maxLooseTests {
		return
	}
	forLines(out, func(line string) {
		t := strings.TrimSpace(line)
		if t == "" || isPackageNoise(t) {
			return
		}
		for _, at := range p.active {
			at.looseFacts.see(t)
			at.loose.writeString(line)
		}
	})
}

// dropActive forgets a test that finished.
func (p *goPkg) dropActive(t *goTest) {
	for i, a := range p.active {
		if a == t {
			p.active = append(p.active[:i], p.active[i+1:]...)
			return
		}
	}
}

// isPackageNoise says whether a package-level output line is just the
// summary go test always prints.
func isPackageNoise(t string) bool {
	for _, p := range [...]string{"FAIL", "PASS", "ok ", "ok\t", "?", "exit status", "# ", "=== ", "--- ", "coverage:", "testing: warning: no tests to run"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return t == "ok"
}

func (g *goParser) finishTest(p *goPkg, name, action string, ms int64) {
	t, ok := p.tests[name]
	if ok {
		delete(p.tests, name)
		g.live--
	} else {
		t = g.newTest(name)
	}
	t.done = true
	if !strings.Contains(name, "/") {
		g.topMs = addMs(g.topMs, ms)
	}
	st := goStatus(action)
	if st == Failed {
		p.badTests = true
	}
	p.dropActive(t)
	var msg, outText string
	var outCut bool
	if st != Passed {
		msg = t.facts.best()
	}
	if st == Failed {
		msg, outText, outCut = p.failureText(t, msg)
		p.noteKid(name, msg)
	}
	g.col.add(st, false, func() Case {
		cs := Case{
			Suite:      cleanName(p.name, g.lim.MaxNameBytes),
			Name:       cleanName(name, g.lim.MaxNameBytes),
			DurationMs: ms,
		}
		if st != Passed {
			cs.Message = cleanMessage(msg, g.lim.MaxMessageBytes, false)
		}
		if st == Failed {
			cs.Output = cleanTail(outText, g.lim.MaxOutputBytes, outCut)
		}
		return cs
	})
	delete(p.kids, name)
	t.loose = tailBuf{}
	t.out = tailBuf{}
}

// goStatus maps the action that ends a test.
func goStatus(action string) Status {
	switch action {
	case "pass":
		return Passed
	case "fail":
		return Failed
	}
	return Skipped
}

// best is the line a message is taken from.
func (f *lineFacts) best() string {
	if f.fileLine != "" {
		return f.fileLine
	}
	return f.first
}

// failureText returns the message and output of a failed test.
func (p *goPkg) failureText(t *goTest, msg string) (message, out string, cut bool) {
	out, cut = t.out.text()
	if strings.TrimSpace(out) == "" {
		// It printed nothing itself: what the package printed meanwhile, a
		// subprocess's output for instance, is the best there is to show.
		out, cut = t.loose.text()
		if strings.TrimSpace(out) != "" && msg == "" {
			msg = t.looseFacts.best()
		}
	}
	if kids := p.kids[t.name]; kids != nil {
		// A parent test fails because a subtest did; say which ones, and why.
		head := fmt.Sprintf("%d subtest%s failed", kids.n, plural(kids.n))
		if msg == "" {
			msg = head + ": " + kids.lines[0]
		}
		out = head + ":\n" + strings.Join(kids.lines, "\n") + "\n" + out
	}
	return msg, out, cut
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// maxKidLines is how many failed subtests a parent test names.
const maxKidLines = 10

// maxKidParents bounds the parents remembered at once.
const maxKidParents = 1000

// noteKid records a failed test with each test above it in the name (go test
// reports "A/b/c" without an event for "A/b" when b only groups c).
func (p *goPkg) noteKid(name, msg string) {
	for i := 0; i < len(name); i++ {
		if name[i] != '/' {
			continue
		}
		parent := name[:i]
		k := p.kids[parent]
		if k == nil {
			if len(p.kids) >= maxKidParents {
				continue
			}
			k = &goKid{}
			p.kids[parent] = k
		}
		k.n++
		if len(k.lines) < maxKidLines {
			line := name[i+1:]
			if msg != "" {
				line += ": " + firstLine(msg)
			}
			k.lines = append(k.lines, line)
		}
	}
}

const notFinished = "the test did not finish: the test binary stopped (a panic, a timeout or a crash)"

func (g *goParser) finishPkg(p *goPkg, action string, ms int64, timed bool, failedBuild string) {
	if p.finished {
		return
	}
	if timed && len(g.packages) < g.lim.MaxCases { // one with no tests is skipped, and took what it took
		g.packages = append(g.packages, PackageTime{Name: cleanName(p.name, g.lim.MaxNameBytes), DurationMs: ms})
	}
	if timed && (action == "pass" || action == "fail") {
		g.pkgMs = addMs(g.pkgMs, ms)
		g.pkgTimed = true
	}
	g.closePkg(p, action == "fail", failedBuild)
	p.release()
	// A package can show up again (go test run twice into one file).
	delete(g.pkgs, p.name)
	g.live--
}

// closePkg reports the tests that never finished and, if the package
// failed with no failing test to show for it, the package itself.
func (g *goParser) closePkg(p *goPkg, failed bool, failedBuild string) {
	p.finished = true
	g.closeUnfinished(p)
	p.order = nil
	if !failed || p.badTests {
		return
	}
	g.packageFailure(p, failedBuild)
}

func (g *goParser) closeUnfinished(p *goPkg) {
	for _, t := range p.order {
		if t.done {
			continue
		}
		t.done = true
		delete(p.tests, t.name)
		g.live--
		p.badTests = true
		g.col.add(Errored, false, func() Case { return g.unfinishedCase(p, t) })
	}
}

func (g *goParser) unfinishedCase(p *goPkg, t *goTest) Case {
	cs := Case{
		Suite:   cleanName(p.name, g.lim.MaxNameBytes),
		Name:    cleanName(t.name, g.lim.MaxNameBytes),
		Message: notFinished,
	}
	if p.panicLine != "" {
		cs.Message = cleanMessage(notFinished+"\n"+p.panicLine, g.lim.MaxMessageBytes, false)
		cs.Details = cleanBlock(string(p.panicRest.b), g.lim.MaxDetailsBytes, p.panicRest.over)
	}
	out, cut := t.out.text()
	if strings.TrimSpace(out) == "" {
		out, cut = t.loose.text()
	}
	cs.Output = cleanTail(out, g.lim.MaxOutputBytes, cut)
	return cs
}

// packageFailure reports a package that failed with no failing test.
func (g *goParser) packageFailure(p *goPkg, failedBuild string) {
	b := g.buildOf(p, failedBuild)
	name := "[package failed]"
	if b != nil || failedBuild != "" || p.buildText {
		name = "[build failed]"
	}
	if b != nil {
		b.used = true
	}
	g.col.add(Errored, false, func() Case { return g.packageCase(p, b, name) })
}

// buildOf finds the failed build that made a package fail, if there is one.
func (g *goParser) buildOf(p *goPkg, failedBuild string) *goBuild {
	if failedBuild != "" {
		if b := g.builds[stripBuildSuffix(failedBuild)]; b != nil {
			return b
		}
	}
	if b := g.builds[p.name]; b != nil && b.failed {
		return b
	}
	return nil
}

func (g *goParser) packageCase(p *goPkg, b *goBuild, name string) Case {
	cs := Case{
		Suite: cleanName(p.name, g.lim.MaxNameBytes),
		Name:  name,
	}
	var msg string
	var bOut string
	var bCut bool
	if b != nil {
		msg = b.facts.best()
		bOut, bCut = b.out.text()
	}
	for _, m := range []string{p.facts.fileLine, p.panicLine, p.facts.first} {
		if msg == "" {
			msg = m
		}
	}
	if msg == "" {
		msg = "the package failed, and no test result says why"
	}
	cs.Message = cleanMessage(msg, g.lim.MaxMessageBytes, false)
	out, cut := p.out.text()
	cs.Output = cleanTail(joinOutput(bOut, out), g.lim.MaxOutputBytes, cut || bCut)
	return cs
}

// release lets go of a closed package's buffers.
func (p *goPkg) release() {
	p.tests, p.order = nil, nil
	p.out, p.panicRest = tailBuf{}, headBuf{}
}

// finishAll closes everything still open when the stream ends.
func (g *goParser) finishAll() {
	for _, p := range g.pkgOrder {
		if p.finished {
			continue
		}
		if g.lim.InputCut {
			// The stream was cut at a size limit: a test that began and has no result here may well have
			// passed in the part that was never read. It is missing, not errored.
			p.finished = true
		} else {
			g.closePkg(p, false, "")
		}
		p.release()
	}
	for _, path := range g.buildOrd {
		b := g.builds[path]
		if !b.failed || b.used {
			continue
		}
		g.col.add(Errored, false, func() Case { return g.buildCase(path, b) })
	}
}

// buildCase reports a build that failed with no package result.
func (g *goParser) buildCase(path string, b *goBuild) Case {
	msg := b.facts.best()
	if msg == "" {
		msg = "the package failed to build"
	}
	out, cut := b.out.text()
	return Case{
		Suite:   cleanName(path, g.lim.MaxNameBytes),
		Name:    "[build failed]",
		Message: cleanMessage(msg, g.lim.MaxMessageBytes, false),
		Output:  cleanTail(out, g.lim.MaxOutputBytes, cut),
	}
}
