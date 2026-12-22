package testresults

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// The JUnit reader proper: Maven Surefire and Failsafe (flaky and rerun
// elements), Gradle, pytest (xunit1 and xunit2, with record_property),
// Jest, Vitest, PHPUnit, RSpec, Playwright, Cypress (mocha-junit-reporter),
// .NET JunitXml.TestLogger, gotestsum and others.

// The kinds of element the reader keeps track of.
type jkind uint8

const (
	kOther jkind = iota
	kSuites
	kSuite
	kCase
	kResult
	kOutput
	kProps
	kProp
)

// The result elements a testcase may hold.
const (
	rFailure = iota
	rError
	rSkipped
	rFlakyFailure
	rFlakyError
	rRerunFailure
	rRerunError
	nResults
)

// resultElement says which result element a name is.
func resultElement(name string) (int, bool) {
	switch name {
	case "failure":
		return rFailure, true
	case "error":
		return rError, true
	case "skipped":
		return rSkipped, true
	case "flakyFailure":
		return rFlakyFailure, true
	case "flakyError":
		return rFlakyError, true
	case "rerunFailure":
		return rRerunFailure, true
	case "rerunError":
		return rRerunError, true
	}
	return 0, false
}

type textSink interface{ write([]byte) }

type jframe struct {
	kind    jkind
	name    string // testsuite name
	capture textSink
	suite   *jsuite // a testsuite's own properties
	prop    *jprop  // a <property> whose value is its text
}

// rawProp is a property as read, before cleaning.
type rawProp struct{ name, value string }

type jsuite struct {
	props []rawProp
	n     int  // properties seen
	jvm   bool // the properties are a JVM's system properties (Surefire, Gradle, Ant)
}

type jprop struct {
	name  string
	value headBuf
}

type jresult struct {
	msg    string
	hasMsg bool
	msgCut bool
	body   headBuf
}

// jrerun is one flaky or rerun element: an extra run of the case.
type jrerun struct {
	st  Status
	msg string
}

type jcase struct {
	name, classname, file string
	ms                    int64
	results               [nResults]*jresult
	stdout, stderr        tailBuf
	props                 []rawProp
	attach                []string
	reruns                []jrerun
	nReruns               int
}

type junitParser struct {
	lim   Limits
	dl    *deadline
	col   *collector
	stack []jframe
	cur   *jcase
	ms    int64
}

func parseJUnit(dl *deadline, d *xml.Decoder, root xml.StartElement, lim Limits) (*Report, error) {
	p := &junitParser{lim: lim, dl: dl, col: newCollector(FormatJUnit, lim)}
	return p.run(d, root)
}

func (p *junitParser) run(d *xml.Decoder, root xml.StartElement) (*Report, error) {
	p.stack = append(p.stack, p.start(root))
	for {
		if p.dl.tick() {
			return p.stopped(d)
		}
		tok, err := d.Token()
		if err != nil {
			if !errors.Is(err, io.EOF) || len(p.stack) != 0 {
				warnXMLError(p.col, d, err)
			}
			break
		}
		if !p.token(d, tok) {
			break
		}
	}
	return p.finish(), nil
}

// stopped ends a parse whose time ran out.
func (p *junitParser) stopped(d *xml.Decoder) (*Report, error) {
	line, _ := d.InputPos()
	if p.col.rep.Counts.Total == 0 {
		return nil, p.dl.stopError()
	}
	p.col.warn("parsing %s; results after line %d are missing", p.dl.what(), line)
	return p.finish(), nil
}

// token reads one token; it returns false when the XML nests too deep.
func (p *junitParser) token(d *xml.Decoder, tok xml.Token) bool {
	switch t := tok.(type) {
	case xml.StartElement:
		if len(p.stack) >= p.lim.MaxDepth {
			line, _ := d.InputPos()
			p.col.warn("the XML nests elements more than %d deep at line %d; results after that are missing", p.lim.MaxDepth, line)
			return false
		}
		p.stack = append(p.stack, p.start(t))
	case xml.EndElement:
		p.end()
	case xml.CharData:
		if n := len(p.stack); n > 0 && p.stack[n-1].capture != nil {
			p.stack[n-1].capture.write(t)
		}
	}
	return true
}

func (p *junitParser) end() {
	if len(p.stack) == 0 {
		return
	}
	f := p.stack[len(p.stack)-1]
	p.stack = p.stack[:len(p.stack)-1]
	switch f.kind {
	case kCase:
		p.finishCase()
	case kProp:
		if f.prop != nil {
			p.addProp(f.prop.name, string(f.prop.value.b))
		}
	}
}

func (p *junitParser) finish() *Report {
	r := p.col.finish()
	r.DurationMs = p.ms
	return r
}

func xmlErrorText(d *xml.Decoder, err error) (int, string) {
	fault := readFault(d, err)
	return fault.line, cutHead(cleanName(fault.words, 200), 200, false)
}

// xmlFault is why the XML could not be read, and where.
type xmlFault struct {
	line  int
	words string
	cause error
}

func (f *xmlFault) Error() string { return f.words }

// Unwrap gives the decoder's error.
func (f *xmlFault) Unwrap() error { return f.cause }

func readFault(d *xml.Decoder, err error) *xmlFault {
	var se *xml.SyntaxError
	if errors.As(err, &se) {
		return &xmlFault{line: se.Line, words: se.Msg, cause: err}
	}
	line, _ := d.InputPos()
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return &xmlFault{line: line, words: "unexpected EOF", cause: err}
	}
	// The decoder's other complaints (an XML version or an encoding it does
	// not read) have no type: their words are all there is to show.
	return &xmlFault{line: line, words: err.Error(), cause: err}
}

// warnXMLError notes that the XML could not be read to its end.
func warnXMLError(col *collector, d *xml.Decoder, err error) {
	line, msg := xmlErrorText(d, err)
	if strings.Contains(msg, "unexpected EOF") {
		col.warn("the file ends part-way through (XML error at line %d: %s); results after that are missing", line, msg)
	} else {
		col.warn("the XML is broken at line %d (%s); results after that are missing", line, msg)
	}
}

func attr(t xml.StartElement, name string) (string, bool) {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}

// addProp files a property with the case being read, or else with the
// innermost suite.
func (p *junitParser) addProp(name, value string) {
	name, _ = rawCut(name, 4*MaxPropertyName)
	value, _ = rawCut(value, 4*MaxPropertyText)
	if p.cur != nil {
		if len(p.cur.props) <= MaxProperties {
			p.cur.props = append(p.cur.props, rawProp{name, value})
		}
		return
	}
	for i := len(p.stack) - 1; i >= 0; i-- {
		if s := p.stack[i].suite; s != nil {
			s.n++
			if strings.HasPrefix(name, "java.") || strings.HasPrefix(name, "os.") {
				s.jvm = true
			}
			if len(s.props) <= MaxProperties {
				s.props = append(s.props, rawProp{name, value})
			}
			return
		}
	}
}

// attachSink keeps a case's output and picks out the attachments it names
// the plain-text way many report writers use: [[ATTACHMENT|path]].
type attachSink struct {
	out *tailBuf
	c   *jcase
	max int
}

const attachMark = "[[ATTACHMENT|"

func (s *attachSink) write(b []byte) {
	s.out.write(b)
	for {
		i := bytes.Index(b, []byte(attachMark))
		if i < 0 {
			return
		}
		b = b[i+len(attachMark):]
		j := bytes.Index(b, []byte("]]"))
		if j < 0 {
			return
		}
		if j <= 4*MaxPathBytes && len(s.c.attach) < s.max {
			s.c.attach = append(s.c.attach, string(b[:j]))
		}
		b = b[j+2:]
	}
}

// start decides what a new element is and where its text goes.
func (p *junitParser) start(t xml.StartElement) jframe {
	local := t.Name.Local
	var parent jframe
	if n := len(p.stack); n > 0 {
		parent = p.stack[n-1]
	}
	switch {
	case local == "properties" && (parent.kind == kSuite || parent.kind == kCase):
		return jframe{kind: kProps}
	case local == "property" && parent.kind == kProps:
		return p.property(t)
	case p.cur == nil:
		return p.outsideCase(t)
	case parent.kind == kCase:
		return p.caseChild(t)
	}
	// Inside a result (for example surefire's <stackTrace>): the text
	// belongs to the result, but a rerun's own output does not.
	if local == "system-out" || local == "system-err" {
		return jframe{kind: kOther}
	}
	return jframe{kind: kOther, capture: parent.capture}
}

func (p *junitParser) property(t xml.StartElement) jframe {
	name, _ := attr(t, "name")
	if v, ok := attr(t, "value"); ok {
		p.addProp(name, v)
		return jframe{kind: kOther}
	}
	pr := &jprop{name: name, value: headBuf{max: 4 * MaxPropertyText}}
	return jframe{kind: kProp, prop: pr, capture: &pr.value}
}

// outsideCase starts an element that is in no testcase.
func (p *junitParser) outsideCase(t xml.StartElement) jframe {
	switch t.Name.Local {
	case "testsuites":
		return jframe{kind: kSuites}
	case "testsuite":
		name, _ := attr(t, "name")
		name, _ = rawCut(name, 4*p.lim.MaxNameBytes)
		return jframe{kind: kSuite, name: name, suite: &jsuite{}}
	case "testcase":
		p.cur = p.newCase(t)
		return jframe{kind: kCase}
	}
	return jframe{kind: kOther}
}

func (p *junitParser) newCase(t xml.StartElement) *jcase {
	c := &jcase{
		stdout: tailBuf{max: 4 * p.lim.MaxOutputBytes},
		stderr: tailBuf{max: 4 * p.lim.MaxOutputBytes},
	}
	v, _ := attr(t, "name")
	c.name, _ = rawCut(v, 4*p.lim.MaxNameBytes)
	v, _ = attr(t, "classname")
	c.classname, _ = rawCut(v, 4*p.lim.MaxNameBytes)
	v, _ = attr(t, "file")
	c.file, _ = rawCut(v, 4*maxFileBytes)
	v, _ = attr(t, "time")
	c.ms = secondsToMs(parseSeconds(v))
	return c
}

// caseChild starts a direct child of a testcase.
func (p *junitParser) caseChild(t xml.StartElement) jframe {
	if r, ok := resultElement(t.Name.Local); ok {
		return p.result(t, r)
	}
	switch t.Name.Local {
	case "system-out":
		return jframe{kind: kOutput, capture: &attachSink{out: &p.cur.stdout, c: p.cur, max: p.lim.MaxAttachments}}
	case "system-err":
		return jframe{kind: kOutput, capture: &attachSink{out: &p.cur.stderr, c: p.cur, max: p.lim.MaxAttachments}}
	}
	return jframe{kind: kOther}
}

func (p *junitParser) result(t xml.StartElement, r int) jframe {
	if r >= rFlakyFailure {
		p.rerun(t, r)
	}
	if p.cur.results[r] != nil {
		return jframe{kind: kResult} // only the first of each kind is kept
	}
	res := &jresult{body: headBuf{max: 4 * max(p.lim.MaxDetailsBytes, p.lim.MaxMessageBytes)}}
	if m, ok := attr(t, "message"); ok {
		res.hasMsg = true
		res.msg, res.msgCut = rawCut(m, 4*p.lim.MaxMessageBytes)
	}
	p.cur.results[r] = res
	return jframe{kind: kResult, capture: &res.body}
}

// rerun records one flaky or rerun element as an extra run of the case.
func (p *junitParser) rerun(t xml.StartElement, r int) {
	p.cur.nReruns++
	if len(p.cur.reruns) > MaxAttempts {
		return
	}
	st := Failed
	if r == rFlakyError || r == rRerunError {
		st = Errored
	}
	m, _ := attr(t, "message")
	m, _ = rawCut(m, 4*p.lim.MaxMessageBytes)
	p.cur.reruns = append(p.cur.reruns, jrerun{st: st, msg: m})
}

func (p *junitParser) suiteNames() string {
	var names []string
	for _, f := range p.stack {
		if f.kind == kSuite {
			if n := cleanName(f.name, p.lim.MaxNameBytes); n != "" {
				names = append(names, n)
			}
		}
	}
	return strings.Join(names, " / ")
}

// attachmentProperty says whether a property names a file the case
// attaches (a screenshot, a video).
func attachmentProperty(name, value string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "attachment", "screenshot", "video", "trace":
		v := strings.TrimSpace(value)
		return v != "" && !strings.Contains(v, "://") && !strings.ContainsAny(v, "\n")
	}
	return false
}

func (p *junitParser) finishCase() {
	c := p.cur
	p.cur = nil
	if c == nil {
		return
	}
	p.ms = addMs(p.ms, c.ms)
	v := verdictOf(&c.results)
	suiteProps := p.suiteProps()
	p.col.add(v.st, v.flaky, func() Case {
		cs := p.caseHeader(c)
		if v.main != nil {
			p.describeResult(&cs, c.name, v)
		}
		if v.st == Failed || v.st == Errored {
			out, cut1 := c.stdout.text()
			errOut, cut2 := c.stderr.text()
			cs.Output = cleanTail(joinOutput(out, errOut), p.lim.MaxOutputBytes, cut1 || cut2)
		}
		if c.nReruns > 0 {
			p.addReruns(&cs, c, v)
		}
		p.addCaseExtras(&cs, c, suiteProps)
		return cs
	})
}

// jverdict is how a case ended and the result elements that say why.
type jverdict struct {
	st          Status
	flaky       bool
	main, extra *jresult
}

func verdictOf(r *[nResults]*jresult) jverdict {
	switch {
	case r[rError] != nil || r[rRerunError] != nil:
		return badVerdict(Errored, r[rError], r[rRerunError])
	case r[rFailure] != nil || r[rRerunFailure] != nil:
		return badVerdict(Failed, r[rFailure], r[rRerunFailure])
	case r[rSkipped] != nil:
		return jverdict{st: Skipped, main: r[rSkipped]}
	case r[rFlakyFailure] != nil:
		return jverdict{st: Passed, flaky: true, main: r[rFlakyFailure]}
	case r[rFlakyError] != nil:
		return jverdict{st: Passed, flaky: true, main: r[rFlakyError]}
	}
	return jverdict{st: Passed}
}

func badVerdict(st Status, main, rerun *jresult) jverdict {
	if main == nil {
		main, rerun = rerun, nil
	}
	return jverdict{st: st, main: main, extra: rerun}
}

// suiteProps returns the suite properties given to each case: all but a
// JVM's system properties and sets too large to be about the tests.
func (p *junitParser) suiteProps() []rawProp {
	var props []rawProp
	for i := len(p.stack) - 1; i >= 0; i-- {
		if s := p.stack[i].suite; s != nil && !s.jvm && s.n <= MaxProperties {
			props = append(props, s.props...)
		}
	}
	return props
}

func (p *junitParser) caseHeader(c *jcase) Case {
	cs := Case{
		Name:       cleanName(c.name, p.lim.MaxNameBytes),
		File:       cleanName(c.file, maxFileBytes),
		DurationMs: c.ms,
	}
	if cs.Suite = cleanName(c.classname, p.lim.MaxNameBytes); cs.Suite == "" {
		cs.Suite = cutHead(p.suiteNames(), p.lim.MaxNameBytes, false)
	}
	return cs
}

// describeResult fills the message and details from the result elements.
func (p *junitParser) describeResult(cs *Case, name string, v jverdict) {
	body := string(v.main.body.b)
	msg, msgCut := v.main.msg, v.main.msgCut
	if !v.main.hasMsg || strings.TrimSpace(msg) == "" {
		msg, msgCut = bodyMessage(body, name), false
	}
	cs.Message = cleanMessage(msg, p.lim.MaxMessageBytes, msgCut)
	details := body
	if strings.TrimSpace(cleanText(body)) == strings.TrimSpace(cleanText(msg)) {
		details = ""
	}
	if v.extra != nil {
		more := "rerun: " + v.extra.msg
		if b := strings.TrimSpace(string(v.extra.body.b)); b != "" {
			more += "\n" + b
		}
		details = joinOutput(details, "\n"+more)
	}
	cs.Details = cleanBlock(details, p.lim.MaxDetailsBytes, v.main.body.over)
}

// bodyMessage is the message of a result that only has a body: its first
// line, or the second when PHPUnit starts the body with "Class::test".
func bodyMessage(body, name string) string {
	msg := firstLine(body)
	if name != "" && strings.HasSuffix(msg, "::"+name) {
		if _, rest, ok := strings.Cut(strings.TrimLeft(body, " \t\r\n"), "\n"); ok && firstLine(rest) != "" {
			return firstLine(rest)
		}
	}
	return msg
}

// addReruns records the tries: a flaky case's earlier ones are its flaky
// elements; a failing case ran first as its <failure> or <error> and then
// once per rerun element, the last of which is its final result.
func (p *junitParser) addReruns(cs *Case, c *jcase, v jverdict) {
	setRetries(cs, c.nReruns)
	if v.flaky {
		for _, a := range c.reruns {
			p.col.addAttempt(cs, a.st, 0, a.msg)
		}
		return
	}
	if v.st != Failed && v.st != Errored {
		return
	}
	first := c.results[rFailure]
	if v.st == Errored {
		first = c.results[rError]
	}
	if first != nil {
		p.col.addAttempt(cs, v.st, 0, first.msg)
	}
	for i, a := range c.reruns {
		if i == c.nReruns-1 {
			break
		}
		p.col.addAttempt(cs, a.st, 0, a.msg)
	}
}

// addCaseExtras adds the properties and attachments.
func (p *junitParser) addCaseExtras(cs *Case, c *jcase, suiteProps []rawProp) {
	for _, pr := range c.props {
		p.col.addProperty(cs, pr.name, pr.value)
		if attachmentProperty(pr.name, pr.value) {
			p.col.addAttachmentPath(cs, pr.name, "", pr.value)
		}
	}
	for _, pr := range suiteProps {
		p.col.addProperty(cs, pr.name, pr.value)
	}
	for _, a := range c.attach {
		p.col.addAttachmentPath(cs, "", "", a)
	}
}
