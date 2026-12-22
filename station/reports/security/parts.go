package security

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// FormatCycloneDX names the one format ParsePartsList reads.
const FormatCycloneDX = "cyclonedx-json"

// ErrNotSBOM is wrapped by errors saying the content is not a CycloneDX SBOM.
var ErrNotSBOM = errors.New("not a CycloneDX SBOM")

// Component is one component of the SBOM.
type Component struct {
	Name     string   `json:"name"`              // "group/name" when the component has a group (an npm scope, a Maven group id)
	Version  string   `json:"version,omitempty"` // as written
	Type     string   `json:"type,omitempty"`    // library, application, framework, container, operating-system, ...
	PURL     string   `json:"purl,omitempty"`
	Licenses []string `json:"licenses,omitempty"` // for each licence entry: its SPDX id, else its name, else the expression
}

// PartsList is the result of parsing one file.
type PartsList struct {
	Format      string         // FormatCycloneDX
	SpecVersion string         // e.g. "1.5"
	Components  []Component    // at most Limits.MaxComponents, nested ones flattened, in file order (a component before those inside it)
	Total       int            // every component found, including any beyond MaxComponents
	Licenses    map[string]int // licence → number of components that have it, over all components; see NoLicence and OtherLicences
	Truncated   bool           // fewer Components than Total
	Warning     string         // a problem that did not stop parsing
}

// Special keys in PartsList.Licenses.
const (
	NoLicence     = "(none)"  // components that name no licence
	OtherLicences = "(other)" // components whose licence came after MaxLicenceKeys others
)

// PartsLimits bounds the work and memory one parse may use.
type PartsLimits struct {
	MaxComponents int           // default 20000
	MaxDepth      int           // default 64: JSON nesting accepted
	MaxNameBytes  int           // default 300, for Name
	Timeout       time.Duration // default 10s for the whole parse
}

// Fixed limits for the smaller fields.
const (
	MaxLicenceKeys  = 200 // distinct licences counted in PartsList.Licenses
	maxLicences     = 10  // Component.Licenses
	maxLicenceBytes = 200
	maxVersionBytes = 200
	maxTypeBytes    = 50
	maxPURLBytes    = 1000
)

// DefaultPartsLimits returns the default limits. Zero fields in a Limits passed
// to Parse are taken as the defaults.
func DefaultPartsLimits() PartsLimits {
	return PartsLimits{MaxComponents: 20000, MaxDepth: 64, MaxNameBytes: 300, Timeout: 10 * time.Second}
}

func (l PartsLimits) withDefaults() PartsLimits {
	d := DefaultPartsLimits()
	if l.MaxComponents <= 0 {
		l.MaxComponents = d.MaxComponents
	}
	if l.MaxDepth <= 0 {
		l.MaxDepth = d.MaxDepth
	}
	if l.MaxNameBytes <= 0 {
		l.MaxNameBytes = d.MaxNameBytes
	}
	if l.Timeout <= 0 {
		l.Timeout = d.Timeout
	}
	return l
}

func partsRefusal() jsonRefusal {
	return jsonRefusal{
		refuse: notSBOM,
		markup: "it is XML or HTML (it starts with %s); only CycloneDX JSON is read",
		list:   "the JSON is a list; a CycloneDX SBOM is an object",
	}
}

type partsParser struct {
	lim       PartsLimits
	dl        *jsonDeadline
	s         *jsonScanner
	shrinkAt  int
	rep       PartsList
	other     int // components counted under OtherLicences
	at        int // offset of the last component read
	elements  int
	bad, deep int

	formatSeen, compsSeen, specSeen bool
	warnings                        []string
}

// ParsePartsList reads a CycloneDX JSON SBOM.
func ParsePartsList(ctx context.Context, data []byte, lim PartsLimits) (*PartsList, error) {
	lim = lim.withDefaults()
	dl, cancel := newJSONDeadline(ctx, lim.Timeout)
	defer cancel()
	body, err := startOfJSON(data, partsRefusal())
	if err != nil {
		return nil, err
	}
	if dl.Expired() {
		return nil, dl.StopError("components")
	}
	p := &partsParser{
		lim:      lim,
		dl:       dl,
		shrinkAt: max(4*lim.MaxNameBytes, 4*maxPURLBytes, 16<<10),
		rep:      PartsList{Format: FormatCycloneDX, Components: []Component{}, Licenses: map[string]int{}},
	}
	return p.parse(body)
}

func (p *partsParser) parse(body []byte) (*PartsList, error) {
	p.s = newJSONScanner(body, p.dl)
	if ended := p.s.Object(p.member); ended != nil {
		if err := p.stopped(ended); err != nil {
			return nil, err
		}
	} else {
		if !p.formatSeen {
			return nil, notSBOM("the JSON object has no bomFormat \"CycloneDX\"")
		}
		if p.s.Rest() {
			p.warn("there is more data after the end of the SBOM (line %d); it was ignored", p.s.Line(p.s.Pos()))
		}
		// Only said of a whole file: a cut one may have had it further on.
		if !p.specSeen {
			p.warn("the SBOM does not give its specVersion; it was read as CycloneDX 1.7")
		}
	}
	if p.specSeen && !knownSpec(p.rep.SpecVersion) {
		p.warn("specVersion %s is not one this reader knows (1.2 to 1.7); it was read anyway", strconv.Quote(p.rep.SpecVersion))
	}
	return p.finish(), nil
}

// member reads one member of the SBOM's top-level object.
func (p *partsParser) member(key string) error {
	switch key {
	case "spdxVersion":
		return &fatalError{notSBOM("this is an SPDX document; only CycloneDX JSON is read")}
	case "bomFormat":
		return p.bomFormat()
	case "specVersion":
		return p.specVersion()
	case "components":
		if p.compsSeen || p.s.Peek() != '[' {
			return p.s.Skip()
		}
		p.compsSeen = true
		return p.s.Array(p.element)
	}
	return p.s.Skip()
}

func (p *partsParser) bomFormat() error {
	v, info, err := p.s.Value()
	if err != nil {
		return err
	}
	p.formatSeen = true
	format, ok := jsonString(jsonShrink(v, info, 100))
	if !ok || !strings.EqualFold(strings.TrimSpace(format), "CycloneDX") {
		return &fatalError{notSBOM("its bomFormat is %s, not \"CycloneDX\"", strconv.Quote(textLine(format, 40)))}
	}
	return nil
}

func (p *partsParser) specVersion() error {
	v, info, err := p.s.Value()
	if err != nil {
		return err
	}
	p.specSeen = true
	ver, ok := jsonString(jsonShrink(v, info, 100))
	if !ok {
		ver = ""
	}
	p.rep.SpecVersion = textLine(ver, 20)
	return nil
}

// stopped decides what the error that ended the reading means: nil keeps what
// was read, with a warning.
func (p *partsParser) stopped(err error) error {
	var fe *fatalError
	var se *jsonSyntaxError
	switch {
	case errors.As(err, &fe):
		return fe.err
	case errors.Is(err, errJSONStopped):
		if p.elements == 0 {
			return p.dl.StopError("components")
		}
		p.warnFirst(fmt.Sprintf("parsing %s; components after line %d are missing", p.dl.What(), p.s.Line(p.at)))
	case errors.As(err, &se):
		return p.broken(se)
	default:
		return err
	}
	return nil
}

func (p *partsParser) broken(se *jsonSyntaxError) error {
	line := p.s.Line(se.Offset)
	switch {
	case !p.formatSeen && se.EOF:
		return notSBOM("the file ends before it says it is CycloneDX (it has no bomFormat)")
	case !p.formatSeen:
		return notSBOM("the JSON could not be read (line %d: %s)", line, se.Msg)
	case se.EOF:
		p.warnFirst("the file ends part-way through; components after that are missing")
	default:
		p.warnFirst(fmt.Sprintf("the JSON is broken at line %d (%s); components after that are missing", line, se.Msg))
	}
	return nil
}

func knownSpec(v string) bool {
	switch v {
	case "1.2", "1.3", "1.4", "1.5", "1.6", "1.7":
		return true
	}
	return false
}

func (p *partsParser) warn(format string, args ...any) {
	if len(p.warnings) < 8 {
		p.warnings = append(p.warnings, fmt.Sprintf(format, args...))
	}
}

func (p *partsParser) warnFirst(w string) { p.warnings = append([]string{w}, p.warnings...) }

// The nesting depth of a top-level component: { components [ here.
const depthComponent = 2

// element reads one element of the top-level components list.
func (p *partsParser) element() error {
	s := p.s
	s.Peek()
	start := s.Pos()
	v, info, err := s.Value()
	if err != nil {
		return err
	}
	p.at = s.Pos()
	p.elements++
	if depthComponent+info.Depth > p.lim.MaxDepth {
		p.deep++
		return nil
	}
	if !jsonValid(v) {
		p.bad++
		return nil
	}
	// The element is well-formed and within the depth limit; walk it again
	// to pick out its fields and the components nested inside it.
	if err := p.component(s.At(start)); err != nil {
		if errors.Is(err, errJSONStopped) {
			return err
		}
		p.bad++
	}
	return nil
}

// component reads a component object and, after it, the components nested
// in it. Nesting is bounded because the top-level element was checked
// against MaxDepth before this is called.
func (p *partsParser) component(s *jsonScanner) error {
	if s.Peek() != '{' {
		p.bad++
		return s.Skip()
	}
	c := componentFields{nested: -1}
	if err := s.Object(func(key string) error { return p.field(s, &c, key) }); err != nil {
		return err
	}
	p.add(c)
	if c.nested >= 0 {
		ns := s.At(c.nested)
		return ns.Array(func() error { return p.component(ns) })
	}
	return nil
}

// componentFields is what is read of a component object.
type componentFields struct {
	name, group, version, typ, purl string
	licences                        []string
	nested                          int // where its components start, or -1
}

// text is the field a key of text fills, or nil.
func (c *componentFields) text(key string) *string {
	switch key {
	case "name":
		return &c.name
	case "group":
		return &c.group
	case "version":
		return &c.version
	case "type":
		return &c.typ
	case "purl":
		return &c.purl
	}
	return nil
}

func (p *partsParser) field(s *jsonScanner, c *componentFields, key string) error {
	dst := c.text(key)
	switch {
	case dst != nil || key == "licenses":
		v, info, err := s.Value()
		if err != nil {
			return err
		}
		if dst == nil {
			c.licences = readLicences(jsonShrink(v, info, p.shrinkAt))
		} else if str, ok := jsonString(jsonShrink(v, info, p.shrinkAt)); ok {
			*dst = str
		} else {
			*dst = ""
		}
		return nil
	case key == "components" && c.nested < 0 && s.Peek() == '[':
		c.nested = s.Pos()
	}
	return s.Skip()
}

// readLicences reads a CycloneDX licenses list: each entry gives a licence
// object with an SPDX id or a name, or an SPDX expression.
func readLicences(v []byte) []string {
	var out []string
	jsonEach(v, func(e []byte) bool {
		var id, name, expr string
		jsonMembers(e, func(key string, val []byte) bool {
			switch key {
			case "license":
				jsonMembers(val, func(k string, x []byte) bool {
					switch k {
					case "id":
						id, _ = jsonString(x)
					case "name":
						name, _ = jsonString(x)
					}
					return true
				})
			case "expression":
				expr, _ = jsonString(val)
			}
			return true
		})
		l := id
		if strings.TrimSpace(l) == "" {
			l = name
		}
		if strings.TrimSpace(l) == "" {
			l = expr
		}
		if l = textLine(l, maxLicenceBytes); l != "" && !contains(out, l) {
			out = append(out, l)
		}
		return len(out) < maxLicences
	})
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// add counts a component and keeps it while there is room. Components
// without a name are not counted.
func (p *partsParser) add(c componentFields) {
	name, group, version, typ, purl, licences := c.name, c.group, c.version, c.typ, c.purl, c.licences
	name = textLine(name, 4*p.lim.MaxNameBytes)
	if name == "" {
		return
	}
	if g := textLine(group, 4*p.lim.MaxNameBytes); g != "" {
		name = g + "/" + name
	}
	p.rep.Total++
	if len(licences) == 0 {
		p.rep.Licenses[NoLicence]++
	}
	for _, l := range licences {
		if _, ok := p.rep.Licenses[l]; ok || len(p.rep.Licenses)-p.specialKeys() < MaxLicenceKeys {
			p.rep.Licenses[l]++
		} else {
			p.other++
		}
	}
	if len(p.rep.Components) >= p.lim.MaxComponents {
		p.rep.Truncated = true
		return
	}
	p.rep.Components = append(p.rep.Components, Component{
		Name:     textCut(name, p.lim.MaxNameBytes),
		Version:  textLine(version, maxVersionBytes),
		Type:     textLine(typ, maxTypeBytes),
		PURL:     textLine(purl, maxPURLBytes),
		Licenses: licences,
	})
}

// specialKeys counts the keys of Licenses that are not licences.
func (p *partsParser) specialKeys() int {
	n := 0
	for _, k := range []string{NoLicence, OtherLicences} {
		if _, ok := p.rep.Licenses[k]; ok {
			n++
		}
	}
	return n
}

func (p *partsParser) finish() *PartsList {
	if p.other > 0 {
		p.rep.Licenses[OtherLicences] += p.other
		p.warn("more than %d different licences; the rest are counted as %s", MaxLicenceKeys, OtherLicences)
	}
	if p.bad > 0 {
		p.warn("%d components could not be read and were skipped", p.bad)
	}
	if p.deep > 0 {
		p.warn("%d components were nested more than %d deep and skipped", p.deep, p.lim.MaxDepth)
	}
	if len(p.warnings) > 0 {
		p.rep.Warning = textLine(strings.Join(p.warnings, "; "), maxWarnBytes)
	}
	r := p.rep
	return &r
}
