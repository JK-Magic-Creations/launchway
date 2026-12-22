package coverage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// parseIstanbul reads Istanbul's json-summary (coverage-summary.json, as
// Jest, Vitest and nyc write it). The format has only counters: each file
// entry's lines, branches and functions {total, covered} are taken as
// they are (clamped), "pct" is ignored, and the "total" entry is ignored
// too — Totals are added up from the files — unless the file lists no
// files at all.
func parseIstanbul(dl *deadline, data []byte, lim Limits) (*Report, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	s := &istanbulSummary{j: &jsonWalker{d: d, dl: dl, max: lim.MaxDepth}, c: newCollector(FormatIstanbul, lim)}
	if tok, err := s.j.token(); err != nil {
		return nil, s.j.notReport(err)
	} else if tok != json.Delim('{') {
		return nil, notReport("the file is not a JSON object; %s", knownFormats)
	}
	for {
		done, err := s.member()
		if err != nil {
			// What was read is kept, once any of it was a file's counts.
			if !s.summary {
				return nil, s.j.notReport(err)
			}
			s.j.partial(s.c, err)
			break
		}
		if done {
			break
		}
	}
	if !s.summary {
		return nil, s.notSummary()
	}
	return s.c.finish(), nil
}

// istanbulSummary reads the members of the top-level object, noting what
// shows which kind of JSON report it is.
type istanbulSummary struct {
	j       *jsonWalker
	c       *collector
	summary bool // an entry held counts
	final   bool // an entry held coverage-final.json's maps
	meta    bool
	files   bool
	totals  bool
}

// member reads one member of the top-level object; done says it was closed.
func (s *istanbulSummary) member() (done bool, err error) {
	tok, err := s.j.token()
	if err != nil {
		return false, err
	}
	if tok == json.Delim('}') {
		return true, nil
	}
	key := tokenString(tok)
	s.note(key)
	tok, err = s.j.token()
	if err != nil {
		return false, err
	}
	if tok != json.Delim('{') {
		return false, s.j.skip(tok)
	}
	e, kind, err := s.j.entry()
	if err != nil {
		return false, err
	}
	s.keep(key, e, kind)
	return false, nil
}

func (s *istanbulSummary) note(key string) {
	switch key {
	case "meta":
		s.meta = true
	case "files":
		s.files = true
	case "totals":
		s.totals = true
	}
}

func (s *istanbulSummary) keep(key string, e Totals, kind entryKind) {
	switch kind {
	case entrySummary:
		s.summary = true
		if key == "total" {
			t := e
			s.c.fallback = &t
			return
		}
		f := s.c.file(key, "")
		f.fb = f.fb.add(e)
	case entryFinal:
		s.final = true
	case entryOther:
	}
}

// notSummary says what the file is instead of a json-summary.
func (s *istanbulSummary) notSummary() error {
	switch {
	case s.final:
		return notReport("the file is Istanbul's detailed coverage-final.json; write the json-summary report instead (coverage-summary.json)")
	case s.meta && s.files && s.totals:
		return notReport("coverage.py's JSON report is not supported; write its XML report instead (coverage xml, or pytest --cov-report=xml)")
	}
	return notReport("the file is JSON, but not an Istanbul json-summary (no entry holds lines, statements, functions or branches counts); %s", knownFormats)
}

// tokenString is the text of a token that is a string, such as a key.
func tokenString(t json.Token) string {
	if s, ok := t.(string); ok {
		return s
	}
	return ""
}

type entryKind int

const (
	entryOther entryKind = iota
	entrySummary
	entryFinal
)

var errTooDeep = errors.New("too deep")

// jsonWalker reads JSON tokens with a bound on nesting and the deadline.
type jsonWalker struct {
	d       *json.Decoder
	dl      *deadline
	max     int
	depth   int
	stopped bool
}

func (j *jsonWalker) token() (json.Token, error) {
	if j.dl.tick() {
		j.stopped = true
		return nil, errStopped
	}
	tok, err := j.d.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('{'), json.Delim('['):
		j.depth++
		if j.depth > j.max {
			return nil, errTooDeep
		}
	case json.Delim('}'), json.Delim(']'):
		j.depth--
	}
	return tok, nil
}

var errStopped = errors.New("stopped")

// skip skips the rest of a value whose first token is tok.
func (j *jsonWalker) skip(tok json.Token) error {
	if tok != json.Delim('{') && tok != json.Delim('[') {
		return nil
	}
	target := j.depth - 1
	for j.depth > target {
		if _, err := j.token(); err != nil {
			return err
		}
	}
	return nil
}

// entry reads one file entry, after its {.
func (j *jsonWalker) entry() (Totals, entryKind, error) {
	var t Totals
	kind := entryOther
	for {
		tok, err := j.token()
		if err != nil {
			return t, kind, err
		}
		if tok == json.Delim('}') {
			return t, kind, nil
		}
		if err := j.entryMember(tokenString(tok), &t, &kind); err != nil {
			return t, kind, err
		}
	}
}

// entryMember reads the value of one member of a file entry.
func (j *jsonWalker) entryMember(key string, t *Totals, kind *entryKind) error {
	tok, err := j.token()
	if err != nil {
		return err
	}
	dst := counterFor(key, t)
	switch key {
	case "statementMap", "fnMap", "branchMap":
		if *kind == entryOther {
			*kind = entryFinal
		}
	}
	// Statements are counted for recognising the entry, not reported.
	if (dst == nil && key != "statements") || tok != json.Delim('{') {
		return j.skip(tok)
	}
	ctr, err := j.counter()
	if err != nil {
		return err
	}
	*kind = entrySummary
	if dst != nil {
		*dst = ctr
	}
	return nil
}

// counterFor is the counter of t that a key of an entry fills, or nil.
func counterFor(key string, t *Totals) *Counter {
	switch key {
	case "lines":
		return &t.Lines
	case "functions":
		return &t.Functions
	case "branches":
		return &t.Branches
	}
	return nil
}

// counter reads {"total":..,"covered":..,..}, after its {.
func (j *jsonWalker) counter() (Counter, error) {
	var c Counter
	for {
		tok, err := j.token()
		if err != nil {
			return c, err
		}
		if tok == json.Delim('}') {
			return c.norm(), nil
		}
		key := tokenString(tok)
		tok, err = j.token()
		if err != nil {
			return c, err
		}
		var v int64
		switch x := tok.(type) {
		case json.Number:
			v = parseCount(string(x))
		case string:
			v = parseCount(x)
		default:
			if err := j.skip(tok); err != nil {
				return c, err
			}
			continue
		}
		switch key {
		case "total":
			c.Total = v
		case "covered":
			c.Covered = v
		}
	}
}

// brokenJSON is what the JSON decoder said where it stopped.
type brokenJSON struct {
	at     int64
	detail string
}

func (b *brokenJSON) Error() string { return b.words() }

func (b *brokenJSON) words() string {
	return fmt.Sprintf("the JSON is broken at byte %d (%s)", b.at, cutHead(cleanName(b.detail, 200), 200, false))
}

func (j *jsonWalker) what(err error) string {
	switch {
	case errors.Is(err, errTooDeep):
		return fmt.Sprintf("the JSON nests more than %d deep", j.max)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Sprintf("the file ends part-way through (at byte %d)", j.d.InputOffset())
	}
	broken := &brokenJSON{at: j.d.InputOffset(), detail: err.Error()}
	return broken.words()
}

func (j *jsonWalker) notReport(err error) error {
	if j.stopped {
		return j.dl.stopError()
	}
	if errors.Is(err, errTooDeep) {
		return notReport("%s", j.what(err))
	}
	return notReport("the JSON could not be read (%s)", j.what(err))
}

func (j *jsonWalker) partial(c *collector, err error) {
	if j.stopped {
		c.warn("parsing %s; coverage after byte %d is missing", j.dl.what(), j.d.InputOffset())
		return
	}
	c.warn("%s; coverage after that is missing", j.what(err))
}
