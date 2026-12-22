package testresults

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

// Cucumber JSON, as cucumber-js, Cucumber-JVM and Karate write it: an array
// of features, each with elements (scenarios and backgrounds), each with
// steps. A case is one scenario: Suite is the feature's name, File its uri,
// Name the scenario's name. Background steps are put in front of the
// scenario's own (Cucumber-JVM and Karate write the background as an
// element of its own before each scenario). Hooks become steps only when
// they failed or carry attachments. Durations are nanoseconds.
//
// Scenario Outline examples often share a name; to keep their histories
// apart, a scenario whose keyword is an Outline (or Template), or whose
// name was already used in the feature, gets " (line N)" added, N being
// the example row's line.
//
// A scenario's status is the worst of its steps': failed, then undefined
// or ambiguous (Errored, "step is undefined: ..."), then pending (Skipped),
// then skipped (Skipped); with every step passed, or no steps, it passed.

type cukeResult struct {
	Status       jsonText `json:"status"`
	Duration     jsonNum  `json:"duration"`
	ErrorMessage jsonText `json:"error_message"`
}

type cukeEmbedding struct {
	Data     jsonText `json:"data"`
	MimeType jsonText `json:"mime_type"`
	Media    struct {
		Type jsonText `json:"type"`
	} `json:"media"`
	Name jsonText `json:"name"`
}

type cukeStep struct {
	Keyword   jsonText `json:"keyword"`
	Name      jsonText `json:"name"`
	Line      jsonNum  `json:"line"`
	Result    cukeResult
	DocString *struct {
		Value jsonText `json:"value"`
	} `json:"doc_string"`
	Rows []struct {
		Cells []jsonText `json:"cells"`
	} `json:"rows"`
	Embeddings []cukeEmbedding `json:"embeddings"`
	Output     []jsonText      `json:"output"`
	Match      struct {
		Location jsonText `json:"location"`
	} `json:"match"`
	Before []cukeStep `json:"before"`
	After  []cukeStep `json:"after"`
	hook   string
}

type cukeTag struct {
	Name jsonText `json:"name"`
}

type cukeElement struct {
	Keyword jsonText   `json:"keyword"`
	Type    jsonText   `json:"type"`
	Name    jsonText   `json:"name"`
	Line    jsonNum    `json:"line"`
	Tags    []cukeTag  `json:"tags"`
	Before  []cukeStep `json:"before"`
	Steps   []cukeStep `json:"steps"`
	After   []cukeStep `json:"after"`
}

// cukeSlim is what is read of a scenario past MaxCases: its statuses.
type cukeSlim struct {
	Type   jsonText `json:"type"`
	Before []struct{ Result cukeResult }
	Steps  []struct{ Result cukeResult }
	After  []struct{ Result cukeResult }
}

type cukeFeature struct {
	URI         jsonText  `json:"uri"`
	Name        jsonText  `json:"name"`
	Description jsonText  `json:"description"`
	Tags        []cukeTag `json:"tags"`
}

// cukeRank orders step statuses from best to worst.
func cukeRank(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "passed":
		return 0
	case "skipped", "unused", "":
		return 1
	case "pending":
		return 2
	case "undefined", "ambiguous":
		return 3
	case "failed":
		return 4
	}
	return 1
}

func cukeStatus(rank int) Status {
	switch rank {
	case 0:
		return Passed
	case 4:
		return Failed
	case 3:
		return Errored
	}
	return Skipped
}

type cucumberParser struct {
	dl  *deadline
	lim Limits
	col *collector
	ms  int64
}

func parseCucumber(dl *deadline, data []byte, lim Limits) (*Report, error) {
	p := &cucumberParser{dl: dl, lim: lim, col: newCollector(FormatCucumber, lim)}
	stopped := false
	how, _ := jsonElemsPartial(data, lim.MaxDepth, func(f []byte) bool {
		if dl.expired() {
			stopped = true
			return false
		}
		return p.feature(f)
	})
	if stopped || p.dl.expired() {
		if p.col.rep.Counts.Total == 0 {
			return nil, dl.stopError()
		}
		p.col.warn("parsing %s; results after that are missing", dl.what())
	} else if how != jsonOK {
		if p.col.rep.Counts.Total == 0 && how == jsonDeep {
			return nil, jsonEndError(how, lim.MaxDepth)
		}
		p.col.jsonEndWarning(how, lim.MaxDepth)
	}
	r := p.col.finish()
	r.DurationMs = p.ms
	return r, nil
}

// feature reads one feature; it returns false to stop.
func (p *cucumberParser) feature(raw []byte) bool {
	if jsonKind(raw) != '{' {
		p.col.warnOnce("feature", "some features could not be read and were left out")
		return true
	}
	f, elements := p.readFeature(raw)
	if elements == nil {
		return true
	}
	seen := nameSet{}
	var background []cukeStep
	stop := false
	how, _ := jsonElems(elements, p.lim.MaxDepth-2, func(e []byte) bool {
		if p.dl.tick() {
			stop = true
			return false
		}
		background = p.element(&f, e, background, seen)
		return true
	})
	if stop {
		return false
	}
	if how != jsonOK {
		p.col.jsonEndWarning(how, p.lim.MaxDepth)
		return false
	}
	return true
}

// readFeature reads what a feature says of itself, and finds its elements.
func (p *cucumberParser) readFeature(raw []byte) (f cukeFeature, elements []byte) {
	jsonFields(raw, p.lim.MaxDepth-1, func(k string, v []byte, _ jsonEnd) bool {
		switch k {
		case "uri":
			decodeInto(v, &f.URI)
		case "name":
			decodeInto(v, &f.Name)
		case "description":
			decodeInto(v, &f.Description)
		case "tags":
			decodeInto(v, &f.Tags)
		case "elements":
			elements = v
		}
		return true
	})
	// Karate 1.x writes the feature's path as its name and its name as
	// the description.
	if f.Name == f.URI && f.URI != "" {
		if d := strings.TrimSpace(firstLine(string(f.Description))); d != "" {
			f.Name = jsonText(d)
		}
	}
	return f, elements
}

// element reads a scenario or a background, and returns the background steps
// that go in front of the next scenario.
func (p *cucumberParser) element(f *cukeFeature, e []byte, background []cukeStep, seen nameSet) []cukeStep {
	if p.col.full() {
		p.count(e)
		return background
	}
	var el cukeElement
	if !decodeInto(e, &el) {
		p.col.warnOnce("scenario", "some scenarios could not be read and were left out")
		return background
	}
	if strings.EqualFold(string(el.Type), "background") || strings.EqualFold(strings.TrimSpace(string(el.Keyword)), "background") {
		return el.Steps
	}
	p.scenario(f, &el, background, seen)
	return nil
}

// count counts a scenario past MaxCases.
func (p *cucumberParser) count(e []byte) {
	var s cukeSlim
	if !decodeInto(e, &s) || strings.EqualFold(string(s.Type), "background") {
		return
	}
	rank := 0
	for _, l := range [][]struct{ Result cukeResult }{s.Before, s.Steps, s.After} {
		for _, st := range l {
			rank = max(rank, cukeRank(string(st.Result.Status)))
		}
	}
	p.col.add(cukeStatus(rank), false, nil)
}

// nameSet remembers the scenario names of one feature, by their digests.
type nameSet map[[sha256.Size]byte]bool

// add says whether the name was there already, and remembers it.
func (s nameSet) add(name string) bool {
	key := sha256.Sum256([]byte(name))
	had := s[key]
	if len(s) < 100000 {
		s[key] = true
	}
	return had
}

func (p *cucumberParser) scenario(f *cukeFeature, el *cukeElement, background []cukeStep, seen nameSet) {
	all := allSteps(el, background)
	rank, worst, ms := judgeSteps(all)
	p.ms = addMs(p.ms, ms)
	st := cukeStatus(rank)

	name := cleanName(string(el.Name), p.lim.MaxNameBytes)
	kw := strings.ToLower(string(el.Keyword))
	repeated := seen.add(name)
	if strings.Contains(kw, "outline") || strings.Contains(kw, "template") || repeated {
		if line := int64(el.Line); line > 0 {
			name = fmt.Sprintf("%s (line %d)", name, line)
		}
	}

	p.col.add(st, false, func() Case {
		cs := Case{
			Suite:      cleanName(string(f.Name), p.lim.MaxNameBytes),
			Name:       cutHead(name, p.lim.MaxNameBytes, false),
			File:       cleanName(string(f.URI), maxFileBytes),
			DurationMs: ms,
		}
		if cs.Suite == "" {
			cs.Suite = cleanName(string(f.URI), p.lim.MaxNameBytes)
		}
		for _, t := range f.Tags {
			p.col.addTags(&cs, string(t.Name))
		}
		for _, t := range el.Tags {
			p.col.addTags(&cs, string(t.Name))
		}
		if worst != nil {
			p.describeFailure(&cs, worst, rank)
		}
		var out strings.Builder
		for i := range all {
			p.step(&cs, &all[i], 0, &out)
		}
		if st == Failed || st == Errored {
			cs.Output = cleanTail(out.String(), p.lim.MaxOutputBytes, false)
		}
		return cs
	})
}

// allSteps puts every step in order: before hooks, background, steps, after
// hooks.
func allSteps(el *cukeElement, background []cukeStep) []cukeStep {
	var all []cukeStep
	for _, h := range el.Before {
		h.hook = "Before"
		all = append(all, h)
	}
	all = append(all, background...)
	all = append(all, el.Steps...)
	for _, h := range el.After {
		h.hook = "After"
		all = append(all, h)
	}
	return all
}

// judgeSteps returns the worst rank, the first step that has it, and the time
// the steps took.
func judgeSteps(all []cukeStep) (rank int, worst *cukeStep, ms int64) {
	for i := range all {
		s := &all[i]
		r := cukeRank(string(s.Result.Status))
		for _, h := range append(s.Before, s.After...) {
			r = max(r, cukeRank(string(h.Result.Status)))
		}
		if r > rank {
			rank, worst = r, s
		}
		ms = addMs(ms, nsToMs(float64(s.Result.Duration)))
	}
	return rank, worst, ms
}

// describeFailure fills the message and details from the worst step.
func (p *cucumberParser) describeFailure(cs *Case, worst *cukeStep, rank int) {
	label := strings.TrimSpace(string(worst.Keyword)) + " " + strings.TrimSpace(string(worst.Name))
	if worst.hook != "" {
		label = worst.hook + " hook " + string(worst.Match.Location)
	}
	msg := string(worst.Result.ErrorMessage)
	switch rank {
	case 3:
		msg = "step is " + strings.ToLower(strings.TrimSpace(string(worst.Result.Status))) + ": " + strings.TrimSpace(label)
	case 2:
		msg = "step is pending: " + strings.TrimSpace(label)
	}
	if msg == "" {
		return
	}
	cs.Message = cleanMessage(firstLine(cleanText(msg)), p.lim.MaxMessageBytes, false)
	if d := string(worst.Result.ErrorMessage); strings.Contains(strings.TrimSpace(d), "\n") {
		cs.Details = cleanBlock(d, p.lim.MaxDetailsBytes, false)
	}
}

// step adds one step (or hook) and its attachments to the case.
func (p *cucumberParser) step(cs *Case, s *cukeStep, depth int, out *strings.Builder) {
	p.hooks(cs, s.Before, "BeforeStep", depth, out)
	p.ownStep(cs, s, depth, out)
	p.hooks(cs, s.After, "AfterStep", depth, out)
}

// hooks adds the hooks that ran around a step.
func (p *cucumberParser) hooks(cs *Case, hooks []cukeStep, kind string, depth int, out *strings.Builder) {
	for i := range hooks {
		h := hooks[i]
		h.hook = kind
		p.step(cs, &h, depth, out)
	}
}

// ownStep adds the step itself, without its hooks.
func (p *cucumberParser) ownStep(cs *Case, s *cukeStep, depth int, out *strings.Builder) {
	rank := cukeRank(string(s.Result.Status))
	if s.hook != "" && rank < 3 && len(s.Embeddings) == 0 {
		return // a hook that did not fail and attached nothing
	}
	attach, httpLog := p.embeddings(cs, s.Embeddings)
	t := p.stepText(s)
	for _, o := range s.Output {
		if out.Len() < 4*p.lim.MaxOutputBytes {
			out.WriteString(string(o))
			out.WriteByte('\n')
		}
	}
	if httpLog == "" && looksLikeHTTPLog(t) {
		httpLog = t
	}
	var ex *HTTPExchange
	if httpLog != "" {
		ex = parseHTTPLog(httpLog)
		t = hideHTTPLogCredentials(t)
	}
	kw := strings.TrimSpace(string(s.Keyword))
	name := string(s.Name)
	if s.hook != "" {
		kw, name = s.hook, string(s.Match.Location)
	}
	errText := string(s.Result.ErrorMessage)
	if rank == 3 && errText == "" {
		errText = "step is " + strings.ToLower(strings.TrimSpace(string(s.Result.Status)))
	}
	p.col.addStep(cs, stepIn{
		depth:   depth,
		keyword: kw,
		name:    name,
		status:  cukeStatus(rank),
		ms:      nsToMs(float64(s.Result.Duration)),
		err:     errText,
		text:    t,
		http:    ex,
		attach:  attach,
	})
}

// embeddings adds a step's attachments and returns their indexes and the
// first HTTP log among them.
func (p *cucumberParser) embeddings(cs *Case, embeds []cukeEmbedding) (attach []int, httpLog string) {
	for _, e := range embeds {
		ct := string(e.MimeType)
		if ct == "" {
			ct = string(e.Media.Type)
		}
		kind := inlineBase64
		if strings.HasPrefix(strings.ToLower(ct), "text/") {
			kind = inlineMaybe
		}
		i := p.col.addAttachmentData(cs, string(e.Name), ct, string(e.Data), kind)
		if i < 0 {
			continue
		}
		attach = append(attach, i)
		if httpLog == "" {
			httpLog = p.takeHTTPLog(cs, i, ct)
		}
	}
	return attach, httpLog
}

// takeHTTPLog returns attachment i if it is an HTTP log, and keeps it only
// with its credentials hidden.
func (p *cucumberParser) takeHTTPLog(cs *Case, i int, contentType string) string {
	a := cs.Attachments[i]
	if a.Data == nil || !strings.HasPrefix(strings.ToLower(contentType), "text/") || !looksLikeHTTPLog(string(a.Data)) {
		return ""
	}
	log := string(a.Data)
	// "[hidden]" can be longer than what it hides: never let the log grow
	// past the size already counted.
	a.Data = []byte(cutHead(hideHTTPLogCredentials(log), len(a.Data), false))
	p.col.inlineUsed -= a.Size - int64(len(a.Data))
	a.Size = int64(len(a.Data))
	cs.Attachments[i] = a
	return log
}

// stepText is a step's doc string and data table.
func (p *cucumberParser) stepText(s *cukeStep) string {
	var text strings.Builder
	if s.DocString != nil {
		text.WriteString(string(s.DocString.Value))
	}
	for i, r := range s.Rows {
		if i >= 1000 || text.Len() > 4*p.lim.MaxStepTextBytes {
			break
		}
		if text.Len() > 0 {
			text.WriteByte('\n')
		}
		text.WriteString("|")
		for _, c := range r.Cells {
			text.WriteString(" " + string(c) + " |")
		}
	}
	return text.String()
}
