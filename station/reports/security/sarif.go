package security

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// The structs elements are decoded into. Only the fields used are listed;
// encoding/json skips everything else (snippets included) without keeping
// it. Scalars accept a number or a string (see jsonscan); a value of an
// entirely wrong kind makes the whole element unreadable, and it is
// skipped.

// text is a SARIF message or multiformatMessageString: only "text" is used,
// never "markdown". A plain string is accepted too.
type text struct{ Text string }

func (t *text) UnmarshalJSON(b []byte) error {
	switch {
	case len(b) > 0 && b[0] == '"':
		return jsonDecode(b, &t.Text)
	case string(b) == "null":
		return nil
	}
	var v struct {
		Text jsonStr `json:"text"`
	}
	if err := jsonDecode(b, &v); err != nil {
		return err
	}
	t.Text = string(v.Text)
	return nil
}

// propBag holds what is used from a property bag. Property bags are
// free-form, so nothing in one makes an element unreadable.
type propBag struct {
	score    jsonNum // "security-severity"
	issueSev string  // "issue_severity"
	severity string  // "severity"
	tags     []string
}

func (p *propBag) UnmarshalJSON(b []byte) error {
	jsonMembers(b, func(key string, v []byte) bool {
		switch key {
		case "security-severity":
			if jsonDecode(v, &p.score) != nil {
				p.score = jsonNum{}
			}
		case "issue_severity":
			p.issueSev, _ = jsonString(v)
		case "severity":
			p.severity, _ = jsonString(v)
		case "tags":
			t := jsonStrings{Max: maxTags, Each: 4 * maxTagBytes}
			if jsonDecode(v, &t) == nil {
				p.tags = t.List
			}
		}
		return true
	})
	return nil
}

type sarifRule struct {
	ID                   jsonStr `json:"id"`
	Name                 jsonStr `json:"name"`
	ShortDescription     text    `json:"shortDescription"`
	FullDescription      text    `json:"fullDescription"`
	Help                 text    `json:"help"`
	HelpURI              jsonStr `json:"helpUri"`
	DefaultConfiguration *struct {
		Level jsonStr `json:"level"`
	} `json:"defaultConfiguration"`
	Properties propBag `json:"properties"`
}

type ruleRef struct {
	ID            jsonStr `json:"id"`
	Index         jsonInt `json:"index"`
	ToolComponent *struct {
		Name  jsonStr `json:"name"`
		Index jsonInt `json:"index"`
	} `json:"toolComponent"`
}

// suppressed is true when any suppression is in effect: its status is
// "accepted" or not given. "underReview" and "rejected" leave the result a
// finding.
type suppressed bool

func (s *suppressed) UnmarshalJSON(b []byte) error {
	jsonEach(b, func(e []byte) bool {
		if len(e) == 0 || e[0] != '{' {
			return true
		}
		status := ""
		jsonMembers(e, func(key string, v []byte) bool {
			if key == "status" {
				status, _ = jsonString(v)
				return false
			}
			return true
		})
		if st := toLowerTrim(status); st == "" || st == "accepted" {
			*s = true
			return false
		}
		return true
	})
	return nil
}

// partialFPs keeps up to maxPartialFPs non-empty string entries of a
// partialFingerprints or fingerprints object. The values only ever go into
// a hash.
type partialFPs []fpPair

type fpPair struct{ k, v string }

func (p *partialFPs) UnmarshalJSON(b []byte) error {
	jsonMembers(b, func(key string, v []byte) bool {
		val, ok := jsonString(v)
		if !ok || strings.TrimSpace(val) == "" || key == "" {
			return true
		}
		*p = append(*p, fpPair{cutBytes(key, 100), cutBytes(val, 200)})
		return len(*p) < maxPartialFPs
	})
	return nil
}

type sarifResult struct {
	RuleID              jsonStr      `json:"ruleId"`
	RuleIndex           jsonInt      `json:"ruleIndex"`
	Rule                *ruleRef     `json:"rule"`
	Kind                jsonStr      `json:"kind"`
	Level               jsonStr      `json:"level"`
	Message             text         `json:"message"`
	Locations           jsonRawFirst `json:"locations"`
	BaselineState       jsonStr      `json:"baselineState"`
	Suppressions        suppressed   `json:"suppressions"`
	PartialFingerprints partialFPs   `json:"partialFingerprints"`
	Fingerprints        partialFPs   `json:"fingerprints"`
	Properties          propBag      `json:"properties"`
	Fixes               jsonRawFirst `json:"fixes"`
}

type sarifLocation struct {
	PhysicalLocation *struct {
		ArtifactLocation *struct {
			URI       jsonStr `json:"uri"`
			URIBaseID jsonStr `json:"uriBaseId"`
		} `json:"artifactLocation"`
		Region *struct {
			StartLine   jsonInt `json:"startLine"`
			EndLine     jsonInt `json:"endLine"`
			StartColumn jsonInt `json:"startColumn"`
		} `json:"region"`
	} `json:"physicalLocation"`
	LogicalLocations jsonRawFirst `json:"logicalLocations"`
}

type logicalLocation struct {
	FullyQualifiedName jsonStr `json:"fullyQualifiedName"`
	Name               jsonStr `json:"name"`
}

// The nesting depth, counting from 1 for the top-level object, at which
// each kind of element sits.
const (
	depthResult  = 4 // { runs [ { results [ here
	depthRule    = 6 // { runs [ { tool { driver { rules [ here
	depthExtRule = 7 // { runs [ { tool { extensions [ { rules [ here
)

// ruleEntry is one rule of a run, decoded only when a result uses it.
type ruleEntry struct {
	id      string
	raw     []byte // the element, nil once decoded or when unreadable
	info    *ruleInfo
	decoded bool
}

// ruleInfo is what is known about a rule once decoded.
type ruleInfo struct {
	out     Rule
	level   string // defaultConfiguration.level, if valid
	score   jsonNum
	tagSev  Severity // from a tag that is exactly a severity name
	tagHit  bool
	secret  bool // the rule talks about secrets
	written bool // out has gone into the report's rules
}

type component struct {
	name  string
	rules []*ruleEntry
}

// runCtx is what one run's results need: its tool and rules.
type runCtx struct {
	tool    string
	secret  bool // the tool is a secret scanner
	driver  *component
	exts    []*component
	byID    map[string]*ruleEntry
	stored  int
	dropped bool // more rules than MaxRules
	bases   map[string]string
}

// kept is what the fingerprint needs beyond the finding itself.
type kept struct {
	partial partialFPs
}

// fpStat watches one partialFingerprints key for a value shared by every
// result, which marks it as a placeholder.
type fpStat struct {
	value  string
	count  int
	differ bool
}

type parser struct {
	lim      FindingsLimits
	dl       *jsonDeadline
	s        *jsonScanner
	shrinkAt int // strings longer than this are cut before decoding

	rep      FindingsReport
	kept     []kept
	rules    map[string]*Rule // tool NUL id → rule, for kept findings
	tools    map[string]bool
	fpStats  map[string]*fpStat
	at       int // offset of the last element read
	elements int // results read, readable or not

	badResults, deepResults, badRules, deepRules, badRuns int
	dupRuns, dupResults, rulesDropped                     bool
	runsSeen                                              bool
	warnings                                              []string
}

func newParser(dl *jsonDeadline, lim FindingsLimits) *parser {
	biggest := max(lim.MaxMessageBytes, lim.MaxHelpBytes, lim.MaxPathBytes, lim.MaxNameBytes, maxURIBytes)
	return &parser{
		lim:      lim,
		dl:       dl,
		shrinkAt: max(64<<10, 4*biggest),
		rep:      FindingsReport{Format: FormatSARIF, Tools: []string{}, Findings: []Finding{}, Rules: []Rule{}, ByTool: map[string]Counts{}},
		rules:    map[string]*Rule{},
		tools:    map[string]bool{},
		fpStats:  map[string]*fpStat{},
	}
}

// errFatal stops the parse with p.fatal as the error.
type fatalError struct{ err error }

func (f *fatalError) Error() string { return f.err.Error() }

func (p *parser) parse(body []byte) (*FindingsReport, error) {
	p.s = newJSONScanner(body, p.dl)
	if ended := p.s.Object(p.member); ended != nil {
		if err := p.stopped(ended); err != nil {
			return nil, err
		}
		return p.finish(), nil
	}
	if !p.runsSeen {
		return nil, notSARIF("the JSON object has no \"runs\" list")
	}
	if p.s.Rest() {
		p.warn("there is more data after the end of the report (line %d); it was ignored", p.s.Line(p.s.Pos()))
	}
	return p.finish(), nil
}

// member reads one member of the report's top-level object.
func (p *parser) member(key string) error {
	switch key {
	case "version":
		return p.version()
	case "runs":
		return p.runs()
	}
	return p.s.Skip()
}

func (p *parser) version() error {
	v, info, err := p.s.Value()
	if err != nil {
		return err
	}
	ver, ok := jsonString(jsonShrink(v, info, 100))
	if !ok || v[0] != '"' {
		return &fatalError{notSARIF("its \"version\" is not a string")}
	}
	if ver != "2.1.0" {
		return &fatalError{notSARIF("version %s is not supported; write SARIF 2.1.0", strconv.Quote(textLine(ver, 40)))}
	}
	return nil
}

func (p *parser) runs() error {
	if p.runsSeen {
		p.dupRuns = true
		return p.s.Skip()
	}
	p.runsSeen = true
	switch p.s.Peek() {
	case '[':
		return p.s.Array(p.run)
	case 0:
		return p.s.Skip() // reports the end of the data
	}
	return &fatalError{notSARIF("its \"runs\" is not a list")}
}

// stopped decides what the error that ended the reading means: nil keeps what
// was read, with a warning.
func (p *parser) stopped(err error) error {
	var fe *fatalError
	var se *jsonSyntaxError
	switch {
	case errors.As(err, &fe):
		return fe.err
	case errors.Is(err, errJSONStopped):
		if p.elements == 0 && p.rep.Counts.Total == 0 {
			return p.dl.StopError("results")
		}
		p.warnFirst(fmt.Sprintf("parsing %s; results after line %d are missing", p.dl.What(), p.s.Line(p.at)))
	case errors.As(err, &se):
		return p.broken(se)
	default:
		return err
	}
	return nil
}

func (p *parser) broken(se *jsonSyntaxError) error {
	line := p.s.Line(se.Offset)
	if !p.runsSeen {
		return notSARIF("the JSON could not be read (line %d: %s)", line, se.Msg)
	}
	if se.EOF {
		p.warnFirst("the file ends part-way through; results after that are missing")
	} else {
		p.warnFirst(fmt.Sprintf("the JSON is broken at line %d (%s); results after that are missing", line, se.Msg))
	}
	return nil
}

func (p *parser) warn(format string, args ...any) {
	if len(p.warnings) < 8 {
		p.warnings = append(p.warnings, fmt.Sprintf(format, args...))
	}
}

func (p *parser) warnFirst(w string) {
	p.warnings = append([]string{w}, p.warnings...)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// run reads one element of "runs". Results may come before the tool that
// describes their rules, so the run is read in two steps: first everything
// but the results (which are only checked and skipped), then the results.
func (p *parser) run() error {
	s := p.s
	if s.Peek() != '{' {
		p.badRuns++
		return s.Skip()
	}
	rc := &runCtx{byID: map[string]*ruleEntry{}}
	resultsAt, err := p.outline(rc)
	p.describeRun(rc)
	if errors.Is(err, errJSONStopped) {
		return err
	}
	if resultsAt >= 0 {
		if rerr := p.results(rc, s.At(resultsAt)); rerr != nil {
			return rerr
		}
	}
	return err
}

// outline reads a run but for its results, and says where those start, or -1.
func (p *parser) outline(rc *runCtx) (resultsAt int, err error) {
	s := p.s
	resultsAt = -1
	err = s.Object(func(key string) error {
		switch key {
		case "tool":
			if rc.driver != nil || rc.exts != nil {
				return s.Skip()
			}
			return p.tool(rc)
		case "originalUriBaseIds":
			return p.bases(rc)
		case "results":
			if resultsAt >= 0 {
				p.dupResults = true
				return s.Skip()
			}
			s.Peek()
			resultsAt = s.Pos()
		}
		return s.Skip()
	})
	return resultsAt, err
}

func (p *parser) bases(rc *runCtx) error {
	v, info, err := p.s.Value()
	if err != nil {
		return err
	}
	if 4+info.Depth <= p.lim.MaxDepth && jsonValid(v) {
		rc.bases = readBases(jsonShrink(v, info, p.shrinkAt))
	}
	return nil
}

// describeRun settles the run's tool once its outline has been read.
func (p *parser) describeRun(rc *runCtx) {
	if rc.driver != nil {
		rc.tool = rc.driver.name
	}
	if rc.tool == "" {
		rc.tool = "(unknown tool)"
	}
	rc.secret = isSecretTool(rc.tool)
	if !p.tools[rc.tool] {
		p.tools[rc.tool] = true
		p.rep.Tools = append(p.rep.Tools, rc.tool)
	}
	if rc.dropped {
		p.rulesDropped = true
	}
}

func readBases(v []byte) map[string]string {
	bases := map[string]string{}
	jsonMembers(v, func(key string, b []byte) bool {
		var a struct {
			URI jsonStr `json:"uri"`
		}
		if jsonDecode(b, &a) == nil && a.URI != "" {
			bases[key] = string(a.URI)
		}
		return len(bases) < maxBases
	})
	return bases
}

func (p *parser) tool(rc *runCtx) error {
	s := p.s
	if s.Peek() != '{' {
		return s.Skip()
	}
	return s.Object(func(key string) error {
		switch key {
		case "driver":
			if rc.driver != nil {
				return s.Skip()
			}
			rc.driver = &component{}
			return p.component(rc, rc.driver, depthRule)
		case "extensions":
			if rc.exts != nil || s.Peek() != '[' {
				return s.Skip()
			}
			rc.exts = []*component{}
			return s.Array(func() error {
				if len(rc.exts) >= maxExtensions {
					return s.Skip()
				}
				c := &component{}
				rc.exts = append(rc.exts, c)
				return p.component(rc, c, depthExtRule)
			})
		}
		return s.Skip()
	})
}

// component reads a tool component: the driver or an extension.
func (p *parser) component(rc *runCtx, c *component, depth int) error {
	s := p.s
	if s.Peek() != '{' {
		return s.Skip()
	}
	seenRules := false
	return s.Object(func(key string) error {
		switch key {
		case "name":
			v, info, err := s.Value()
			if err != nil {
				return err
			}
			if name, ok := jsonString(jsonShrink(v, info, 4*p.lim.MaxNameBytes)); ok {
				c.name = textLine(name, p.lim.MaxNameBytes)
			}
			return nil
		case "rules":
			if seenRules || s.Peek() != '[' {
				return s.Skip()
			}
			seenRules = true
			return s.Array(func() error { return p.rule(rc, c, depth) })
		}
		return s.Skip()
	})
}

// ruleIDOf is a rule element's id; false means the element cannot be read.
func ruleIDOf(v []byte) (string, bool) {
	var head struct {
		ID jsonStr `json:"id"`
	}
	ok := jsonDecode(v, &head) == nil
	return string(head.ID), ok
}

// rule reads one rule element. Only its id is decoded now; the rest waits
// until a result uses the rule, since tools such as semgrep describe a
// thousand rules to report eight findings.
func (p *parser) rule(rc *runCtx, c *component, depth int) error {
	v, info, err := p.s.Value()
	if err != nil {
		return err
	}
	if rc.stored >= p.lim.MaxRules {
		rc.dropped = true
		return nil
	}
	e := &ruleEntry{}
	c.rules = append(c.rules, e)
	rc.stored++
	if depth+info.Depth > p.lim.MaxDepth {
		p.deepRules++
		return nil
	}
	if !jsonValid(v) {
		p.badRules++
		return nil
	}
	v = jsonShrink(v, info, p.shrinkAt)
	id, ok := ruleIDOf(v)
	if !ok {
		p.badRules++
		return nil
	}
	e.id = textLine(id, p.lim.MaxNameBytes)
	e.raw = v
	if _, dup := rc.byID[e.id]; e.id != "" && !dup {
		rc.byID[e.id] = e
	}
	return nil
}

// info decodes a rule the first time a result uses it.
func (p *parser) info(rc *runCtx, e *ruleEntry) *ruleInfo {
	if e == nil || e.decoded {
		if e == nil {
			return nil
		}
		return e.info
	}
	e.decoded = true
	raw := e.raw
	e.raw = nil
	if raw == nil || e.id == "" {
		return nil // unreadable, or without the id a rule must have
	}
	var r sarifRule
	if jsonDecode(raw, &r) != nil {
		p.badRules++
		return nil
	}
	in := &ruleInfo{
		out: Rule{
			Tool:    rc.tool,
			ID:      e.id,
			Name:    textLine(string(r.Name), p.lim.MaxNameBytes),
			Short:   textBlock(r.ShortDescription.Text, min(maxDescBytes, p.lim.MaxHelpBytes)),
			Full:    textBlock(r.FullDescription.Text, min(maxDescBytes, p.lim.MaxHelpBytes)),
			Help:    textBlock(r.Help.Text, p.lim.MaxHelpBytes),
			HelpURI: webURL(string(r.HelpURI)),
		},
		score: r.Properties.score,
	}
	for _, t := range r.Properties.tags {
		if t = textLine(t, maxTagBytes); t != "" && len(in.out.Tags) < maxTags {
			in.out.Tags = append(in.out.Tags, t)
		}
	}
	for _, t := range in.out.Tags {
		if sev, ok := tagSeverity(t); ok {
			in.tagSev, in.tagHit = sev, true
			break
		}
	}
	if r.DefaultConfiguration != nil {
		in.level = sarifLevel(string(r.DefaultConfiguration.Level))
	}
	texts := append([]string{in.out.ID, in.out.Name, in.out.Short}, in.out.Tags...)
	in.secret = mentionsSecret(texts...)
	e.info = in
	return in
}

// resolve finds the rule a result refers to, and the rule id to show. An
// index is used only when it is in range and, if the result also gives an
// id, names a rule with that id; otherwise the id is looked up.
func (p *parser) resolve(rc *runCtx, r *sarifResult) (*ruleEntry, string) {
	id := string(r.RuleID)
	idx := r.RuleIndex
	comp := rc.driver
	if ref := r.Rule; ref != nil {
		if id == "" {
			id = string(ref.ID)
		}
		if ref.Index.Set {
			idx = ref.Index
		}
		if tc := ref.ToolComponent; tc != nil {
			switch {
			case tc.Index.Set:
				comp = rc.extension(tc.Index)
			case tc.Name != "":
				comp = rc.named(textLine(string(tc.Name), p.lim.MaxNameBytes))
			}
		}
	}
	id = textLine(id, p.lim.MaxNameBytes)
	e := comp.ruleAt(idx, id)
	if e == nil && id != "" {
		e = rc.lookup(id)
	}
	if id == "" && e != nil {
		id = e.id
	}
	if id == "" {
		id = "(no rule)"
	}
	return e, id
}

func (rc *runCtx) extension(i jsonInt) *component {
	if i.OK && i.V >= 0 && i.V < int64(len(rc.exts)) {
		return rc.exts[i.V]
	}
	return nil
}

// named is the driver or the first extension of that name, or nil.
func (rc *runCtx) named(name string) *component {
	if rc.driver != nil && rc.driver.name == name {
		return rc.driver
	}
	for _, x := range rc.exts {
		if x.name == name {
			return x
		}
	}
	return nil
}

// ruleAt is the rule at idx, or nil if there is none or its id disagrees with
// the result's: the id is then trusted.
func (c *component) ruleAt(idx jsonInt, id string) *ruleEntry {
	if c == nil || !idx.Set || !idx.OK || idx.V < 0 || idx.V >= int64(len(c.rules)) {
		return nil
	}
	e := c.rules[idx.V]
	if e != nil && id != "" && e.id != id && !strings.HasPrefix(id, e.id+"/") {
		return nil
	}
	return e
}

// lookup finds a rule by id. A hierarchical id such as "CA2000/1" names a
// sub-rule of CA2000.
func (rc *runCtx) lookup(id string) *ruleEntry {
	if e := rc.byID[id]; e != nil {
		return e
	}
	i := strings.IndexByte(id, '/')
	if i <= 0 || strings.Count(id, "/") != 1 {
		return nil
	}
	if base := rc.byID[id[:i]]; base != nil && !strings.Contains(base.id, "/") {
		return base
	}
	return nil
}

// results reads a run's results array.
func (p *parser) results(rc *runCtx, s *jsonScanner) error {
	if s.Peek() != '[' {
		return nil // not a list: nothing to read
	}
	return s.Array(func() error {
		v, info, err := s.Value()
		if err != nil {
			return err
		}
		p.at = s.Pos()
		p.elements++
		if depthResult+info.Depth > p.lim.MaxDepth {
			p.deepResults++
			return nil
		}
		if !jsonValid(v) {
			p.badResults++
			return nil
		}
		p.result(rc, jsonShrink(v, info, p.shrinkAt))
		return nil
	})
}

func (p *parser) result(rc *runCtx, v []byte) {
	r, loc, ok := readResult(v)
	if !ok {
		p.badResults++
		return
	}
	if !p.reported(r) {
		return
	}
	e, ruleID := p.resolve(rc, r)
	ri := p.info(rc, e)
	secret := rc.secret || (ri != nil && ri.secret) || (ri == nil && mentionsSecret(ruleID))
	sev, level := severityOf(r, ri, secret)
	p.count(rc.tool, sev)

	ids := r.PartialFingerprints
	for _, kv := range r.Fingerprints {
		ids = append(ids, fpPair{"fingerprints/" + kv.k, kv.v})
	}
	p.watchPartial(ids)
	if len(p.rep.Findings) >= p.lim.MaxFindings {
		p.rep.Truncated = true
		return
	}

	f := Finding{Tool: rc.tool, RuleID: ruleID, Severity: sev, Level: level, Secret: secret}
	f.Message = p.message(r, ri, ruleID, secret)
	f.Fix = p.fixText(r, secret)
	p.location(rc, loc, &f)
	p.rep.Findings = append(p.rep.Findings, f)
	p.kept = append(p.kept, kept{partial: ids})
	p.keepRule(ri)
}

// readResult decodes a result element and its first location; false means it
// cannot be read.
func readResult(v []byte) (*sarifResult, *sarifLocation, bool) {
	r, loc := &sarifResult{}, &sarifLocation{}
	if len(v) == 0 || v[0] != '{' || jsonDecode(v, r) != nil {
		return nil, nil, false
	}
	if r.Locations.V != nil && (r.Locations.V[0] != '{' || jsonDecode(r.Locations.V, loc) != nil) {
		return nil, nil, false
	}
	return r, loc, true
}

// reported says whether a result is a finding now; suppressed ones are
// counted.
func (p *parser) reported(r *sarifResult) bool {
	switch toLowerTrim(string(r.Kind)) {
	case "pass", "notapplicable", "informational":
		return false
	}
	if toLowerTrim(string(r.BaselineState)) == "absent" {
		return false // reported as gone since the baseline
	}
	if r.Suppressions {
		p.rep.Counts.Suppressed++
		return false
	}
	return true
}

func (p *parser) count(tool string, sev Severity) {
	p.rep.Counts.add(sev)
	if _, ok := p.rep.ByTool[tool]; !ok && len(p.rep.ByTool) >= MaxToolCounts {
		tool = OtherTools
	}
	tc := p.rep.ByTool[tool]
	tc.add(sev)
	p.rep.ByTool[tool] = tc
}

// keepRule keeps the description of a rule a kept finding uses.
func (p *parser) keepRule(ri *ruleInfo) {
	if ri == nil || ri.written {
		return
	}
	ri.written = true
	key := ri.out.Tool + "\x00" + ri.out.ID
	if _, ok := p.rules[key]; !ok {
		out := ri.out
		p.rules[key] = &out
	}
}

// scoredSeverity is the severity of the result's own score, else its rule's.
func scoredSeverity(r *sarifResult, ri *ruleInfo) (Severity, bool) {
	sev := Unknown
	if r.Properties.score.OK {
		sev = SeverityFromScore(r.Properties.score.V)
	}
	if sev == Unknown && ri != nil && ri.score.OK {
		sev = SeverityFromScore(ri.score.V)
	}
	return sev, sev != Unknown
}

// severityOf applies the mapping described in the package comment.
func severityOf(r *sarifResult, ri *ruleInfo, secret bool) (Severity, string) {
	level := sarifLevel(string(r.Level))
	if level == "" && ri != nil {
		level = ri.level
	}
	if level == "" {
		level = "warning"
	}
	sev, found := scoredSeverity(r, ri)
	if !found {
		sev, found = severityWord(r.Properties.issueSev)
	}
	if !found {
		sev, found = severityWord(r.Properties.severity)
	}
	if !found && ri != nil && ri.tagHit {
		sev, found = ri.tagSev, true
	}
	if !found {
		sev = levelSeverity(level)
	}
	if secret && sev.rank() < High.rank() {
		sev = High
	}
	return sev, level
}

// message builds a finding's message. A secret finding's message is built
// only from the rule's own description, never from the result.
func (p *parser) message(r *sarifResult, ri *ruleInfo, ruleID string, secret bool) string {
	limit := p.lim.MaxMessageBytes
	if secret {
		label := ruleID
		if ri != nil && ri.out.Short != "" {
			label = ri.out.Short
		} else if ri != nil && ri.out.Name != "" {
			label = ri.out.Name
		}
		label = strings.TrimRight(Mask(textLine(label, 4*limit)), ".:; ")
		return textCut(label+hiddenValueNote, limit)
	}
	raw := r.Message.Text
	if strings.TrimSpace(raw) == "" && ri != nil {
		raw = ri.out.Short
	}
	if strings.TrimSpace(raw) == "" {
		raw = ruleID
	}
	// Clean first (so an escape sequence cannot split a key in two), then
	// mask, then cut (so a cut cannot leave half a key that Mask misses).
	return textCut(Mask(textBlock(boundRaw(raw, 4*limit), noCut)), limit)
}

// boundRaw keeps at most n bytes of s before it is cleaned and masked. When
// it cuts, it also drops a word cut in half, so that the start of a long
// key never survives a cut that left too little of it for Mask to see.
func boundRaw(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := textRuneStart(s, n)
	for i > 0 && isTokenChar(s[i-1]) {
		i--
	}
	return s[:i] + textCutMark
}

func (p *parser) location(rc *runCtx, loc *sarifLocation, f *Finding) {
	if pl := loc.PhysicalLocation; pl != nil {
		if al := pl.ArtifactLocation; al != nil {
			f.File = filePath(string(al.URI), rc.bases, p.lim.MaxPathBytes)
		}
		if rg := pl.Region; rg != nil {
			f.StartLine = lineNumber(rg.StartLine)
			f.EndLine = lineNumber(rg.EndLine)
			f.StartColumn = lineNumber(rg.StartColumn)
		}
	}
	if f.File == "" && loc.LogicalLocations.V != nil {
		var ll logicalLocation
		if jsonDecode(loc.LogicalLocations.V, &ll) == nil {
			name := string(ll.FullyQualifiedName)
			if name == "" {
				name = string(ll.Name)
			}
			f.File = textLine(name, p.lim.MaxPathBytes)
		}
	}
}

// lineNumber keeps positive numbers below 10,000,000; anything else is 0.
func lineNumber(n jsonInt) int {
	if !n.OK || n.V <= 0 || n.V >= 10_000_000 {
		return 0
	}
	return int(n.V)
}

func (p *parser) watchPartial(pf partialFPs) {
	seen := map[string]bool{}
	for _, kv := range pf {
		if seen[kv.k] {
			continue
		}
		seen[kv.k] = true
		st := p.fpStats[kv.k]
		if st == nil {
			if len(p.fpStats) >= maxFPStatsKeys {
				continue
			}
			st = &fpStat{value: kv.v}
			p.fpStats[kv.k] = st
		}
		st.count++
		if kv.v != st.value {
			st.differ = true
		}
	}
}

func (p *parser) finish() *FindingsReport {
	p.fingerprints()
	r := p.rep
	keys := make([]string, 0, len(p.rules))
	for k := range p.rules {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		r.Rules = append(r.Rules, *p.rules[k])
	}
	if p.rulesDropped {
		r.Truncated = true
		p.warn("a run describes more than %d rules; findings of the others are counted but not described", p.lim.MaxRules)
	}
	if p.badResults > 0 {
		p.warn("%s and skipped", plural(p.badResults, "result could not be read", "results could not be read"))
	}
	if p.deepResults > 0 {
		p.warn("%s more than %d deep and skipped", plural(p.deepResults, "result was nested", "results were nested"), p.lim.MaxDepth)
	}
	if n := p.badRules + p.deepRules; n > 0 {
		p.warn("%s; findings of those rules are not described", plural(n, "rule could not be read", "rules could not be read"))
	}
	if p.badRuns > 0 {
		p.warn("%s not an object and skipped", plural(p.badRuns, "run was", "runs were"))
	}
	if p.dupRuns {
		p.warn("the report has a second \"runs\" list, which was ignored")
	}
	if p.dupResults {
		p.warn("a run has a second \"results\" list, which was ignored")
	}
	if len(p.warnings) > 0 {
		r.Warning = textLine(strings.Join(p.warnings, "; "), maxWarnBytes)
	}
	return &r
}

// noCut is a limit no text reaches.
const noCut = math.MaxInt32

func toLowerTrim(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// cutBytes keeps at most n bytes of s, without splitting a character.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:textRuneStart(s, n)]
}

// fixText is the description of the first fix a tool suggested for a result
// ("Split imports"), cleaned and masked like a message. It is only the
// words: the replacement text of a fix is never read. A secret finding has
// none.
func (p *parser) fixText(r *sarifResult, secret bool) string {
	if secret || r.Fixes.V == nil || r.Fixes.V[0] != '{' {
		return ""
	}
	var fx struct {
		Description text `json:"description"`
	}
	if jsonDecode(r.Fixes.V, &fx) != nil {
		return ""
	}
	limit := min(p.lim.MaxMessageBytes, 300)
	return textCut(Mask(textBlock(boundRaw(fx.Description.Text, 4*limit), noCut)), limit)
}
