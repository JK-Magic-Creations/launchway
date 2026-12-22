// Package coverage reads the code coverage files that pipeline steps write
// and turns them into per-file and total counters of covered lines,
// branches and functions: Cobertura XML (coverage.py/pytest-cov, Jest and
// Vitest's cobertura reporter, coverlet, gcovr), JaCoCo XML, Clover XML
// (Istanbul, OpenClover, PHPUnit), LCOV tracefiles, Go coverprofiles and
// Istanbul's json-summary.
//
// The files come from whoever can push code, pull-request authors
// included, so they are treated as hostile: memory and nesting are
// bounded, no XML entities are expanded or fetched, percentages and totals
// written inside a file are never trusted when the line or counter data
// they summarise is there (they are computed from it; a file's own totals
// are used only where that is all the format has, such as Istanbul's
// json-summary), every count is clamped (never negative, covered never
// above total, sums stop at math.MaxInt64), strings are cleaned and cut,
// and the whole parse has a time limit. When a file is only partly
// readable, what was read is returned with a Warning instead of an error.
//
// Memory use is proportional to the size of the input: line data is kept
// (compactly) for every file so totals stay right past Limits.MaxFiles and
// so Merge can combine line data.
package coverage

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// The formats Parse understands.
const (
	FormatCobertura = "cobertura"
	FormatJaCoCo    = "jacoco"
	FormatLCOV      = "lcov"
	FormatGo        = "go-coverprofile"
	FormatClover    = "clover"
	FormatIstanbul  = "istanbul-json-summary"
	// FormatMixed is the Format of a Merge of reports in different formats.
	FormatMixed = "mixed"
)

// The units Report.Unit names: what the Lines counters count.
const (
	UnitLines = "lines"
	// UnitStatements is the unit of Go coverprofiles: Go records
	// statements per block, not lines, so for Go the Lines counters count
	// statements (as go tool cover -func does).
	UnitStatements = "statements"
	// UnitMixed is the Unit of a Merge of reports with different units.
	UnitMixed = "mixed"
)

// Counter is how many of one kind of thing were covered, of how many.
type Counter struct {
	Covered int64 `json:"covered"`
	Total   int64 `json:"total"` // 0 means the format or file has none of that kind
}

// Percent is Covered as a percentage of Total; ok is false when Total is 0.
func (c Counter) Percent() (float64, bool) {
	if c.Total <= 0 {
		return 0, false
	}
	return float64(c.Covered) / float64(c.Total) * 100, true
}

func (c Counter) norm() Counter {
	c.Total = max(c.Total, 0)
	c.Covered = min(max(c.Covered, 0), c.Total)
	return c
}

func (c Counter) add(o Counter) Counter {
	return Counter{Covered: addSat(c.Covered, o.Covered), Total: addSat(c.Total, o.Total)}.norm()
}

// File is the coverage of one source file.
type File struct {
	// Path is the file as the report names it, cleaned, at most
	// Limits.MaxPathBytes. For JaCoCo it is the package and the source
	// file joined with /; for Cobertura it is the filename attribute,
	// which may be relative to one of Report.Sources.
	Path string `json:"path"`
	// Package is the Cobertura, JaCoCo or Clover package; for the other
	// formats the directory of Path (for Go, the import path).
	Package   string  `json:"package,omitempty"`
	Lines     Counter `json:"lines"` // statements for Go (see Report.Unit)
	Branches  Counter `json:"branches"`
	Functions Counter `json:"functions"`
	// CoveredLines and MissedLines are the line numbers the report says a
	// test ran, and those it says code is on but nothing ran, as ranges
	// ("1-5,9,12-20"), each cut at MaxLineRangeBytes (a cut is at a range
	// boundary, so every range written is right). A line in neither has no
	// code as far as the report says. Formats with no per-line data (an
	// Istanbul json-summary) leave both empty.
	CoveredLines string `json:"covered_lines,omitempty"`
	MissedLines  string `json:"missed_lines,omitempty"`
	// LinesCut says one of the two was cut: a line past the cut is then in
	// neither, though the report may have code on it.
	LinesCut bool `json:"lines_cut,omitempty"`
}

// MaxLineRangeBytes bounds each of File.CoveredLines and File.MissedLines.
const MaxLineRangeBytes = 6000

// maxBlockSpanLines bounds how many lines one Go block may span; a block
// written with a wildly wrong end line is not expanded.
const maxBlockSpanLines = 5000

// Totals are the counters of a whole report.
type Totals struct {
	Lines     Counter `json:"lines"`
	Branches  Counter `json:"branches"`
	Functions Counter `json:"functions"`
}

func (t Totals) add(o Totals) Totals {
	return Totals{Lines: t.Lines.add(o.Lines), Branches: t.Branches.add(o.Branches), Functions: t.Functions.add(o.Functions)}
}

// Report is the result of parsing one file (or of merging several).
type Report struct {
	Format string `json:"format"`
	// Unit is what the Lines counters count: UnitLines, or
	// UnitStatements for Go coverprofiles.
	Unit string `json:"unit"`
	// Totals add up every file seen, including those beyond MaxFiles.
	// They are computed from the files; a file's own totals are used only
	// when it has no file entries at all (an Istanbul json-summary with
	// just "total").
	Totals Totals `json:"totals"`
	// Files holds at most Limits.MaxFiles files, sorted by Path: the
	// first ones in that order when there are more.
	Files     []File `json:"files"`
	FileCount int    `json:"file_count"`          // every distinct file seen
	Truncated bool   `json:"truncated,omitempty"` // Files holds fewer than FileCount
	Warning   string `json:"warning,omitempty"`   // a problem that did not stop parsing
	// Sources are the Cobertura <source> directories that Paths may be
	// relative to, cleaned; at most MaxSources.
	Sources []string `json:"sources,omitempty"`

	// all is every file seen with its line data, sorted by path, for Merge.
	all []*fileAcc
}

// MaxSources bounds Report.Sources.
const MaxSources = 20

// Limits bounds the work and memory one parse may use. Zero fields are
// taken as the defaults.
type Limits struct {
	MaxFiles     int           // default 20000 files in Report.Files
	MaxDepth     int           // default 64: XML element nesting and JSON nesting
	Timeout      time.Duration // default 10s for the whole parse
	MaxPathBytes int           // default 1000
}

// DefaultLimits returns the default limits.
func DefaultLimits() Limits {
	return Limits{MaxFiles: 20000, MaxDepth: 64, Timeout: 10 * time.Second, MaxPathBytes: 1000}
}

func (l Limits) withDefaults() Limits {
	d := DefaultLimits()
	if l.MaxFiles <= 0 {
		l.MaxFiles = d.MaxFiles
	}
	if l.MaxDepth <= 0 {
		l.MaxDepth = d.MaxDepth
	}
	if l.Timeout <= 0 {
		l.Timeout = d.Timeout
	}
	if l.MaxPathBytes <= 0 {
		l.MaxPathBytes = d.MaxPathBytes
	}
	return l
}

// ErrNotReport is wrapped by errors saying the content is not a coverage
// report. Their text starts "not a coverage report: ".
var ErrNotReport = errors.New("not a coverage report")

const knownFormats = "known coverage formats are Cobertura, JaCoCo and Clover XML, LCOV, Go coverprofiles and Istanbul json-summary"

const utf8BOM = "\xef\xbb\xbf"

// Parse detects the format from the content (never a file name) and
// parses it. A context that is already done, or that ends or passes
// Limits.Timeout before any coverage was read, gives an error (wrapping
// the context's error when there is one); one that ends later gives the
// files read so far and a Warning.
func Parse(ctx context.Context, data []byte, lim Limits) (*Report, error) {
	lim = lim.withDefaults()
	dl, cancel := newDeadline(ctx, lim.Timeout)
	defer cancel()
	if ctx.Err() != nil {
		return nil, dl.stopError()
	}
	if len(data) == 0 {
		return nil, notReport("the file is empty")
	}
	body := bytes.TrimPrefix(data, []byte(utf8BOM))
	i := 0
	for i < len(body) && isSpace(body[i]) {
		i++
	}
	if i == len(body) {
		return nil, notReport("the file holds only white space")
	}
	body = body[i:]
	switch body[0] {
	case '<':
		return parseXML(dl, body, lim)
	case '{':
		return parseIstanbul(dl, body, lim)
	case '[':
		return nil, notReport("the file is a JSON array; %s", knownFormats)
	}
	switch {
	case bytes.HasPrefix(body, []byte("mode:")):
		return parseGo(dl, body, lim)
	case bytes.HasPrefix(body, []byte("TN:")), bytes.HasPrefix(body, []byte("SF:")):
		return parseLCOV(dl, body, lim)
	}
	return nil, notReport("the format is not recognised (it starts with %s); %s", snippet(body), knownFormats)
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }

// The kinds of line data a file can hold.
const (
	hasLines    = 1 << iota // lines: line number and hits
	hasBlocks               // Go blocks: statements and a count
	hasBranches             // branches
	hasFuncs                // functions
)

type lineRec struct{ n, hits int64 }

// brRec is a branch, or (with block and branch -1) the branches of a line
// given as counts (Cobertura condition-coverage, JaCoCo mb/cb, Istanbul's
// clover cond lines).
type brRec struct{ line, block, branch, cov, tot int64 }

type fnRec struct {
	name string
	hits int64
}

type blockRec struct{ sl, sc, el, ec, stmts, count int64 }

// fileAcc gathers what a report says about one file. After finalize its
// slices are sorted and free of duplicates, and it is not changed again.
type fileAcc struct {
	path, pkg string
	has       uint8
	lines     []lineRec
	blocks    []blockRec
	branches  []brRec
	funcs     []fnRec
	fb        Totals // the file's own counters, used for a kind it has no data for
	out       File
}

// finalize sorts and merges the line data and computes the counters.
// Duplicates merge as "covered if covered in any": the highest hit count,
// and for counted branches the highest covered and total.
func (f *fileAcc) finalize() {
	f.sortData()
	out := File{Path: f.path, Package: f.pkg}
	out.Lines = f.lineCounter()
	out.Branches = f.branchCounter()
	out.Functions = f.functionCounter()
	out.CoveredLines, out.MissedLines, out.LinesCut = f.lineRanges()
	f.out = out
}

// sortData puts each kind of data in order and merges its duplicates.
func (f *fileAcc) sortData() {
	f.lines = dedupe(f.lines, func(a, b lineRec) int { return cmp.Compare(a.n, b.n) }, func(a *lineRec, b lineRec) {
		a.hits = max(a.hits, b.hits)
	})
	f.blocks = dedupe(f.blocks, func(a, b blockRec) int {
		return cmp.Or(cmp.Compare(a.sl, b.sl), cmp.Compare(a.sc, b.sc), cmp.Compare(a.el, b.el), cmp.Compare(a.ec, b.ec))
	}, func(a *blockRec, b blockRec) {
		a.stmts, a.count = max(a.stmts, b.stmts), max(a.count, b.count)
	})
	f.branches = dedupe(f.branches, func(a, b brRec) int {
		return cmp.Or(cmp.Compare(a.line, b.line), cmp.Compare(a.block, b.block), cmp.Compare(a.branch, b.branch))
	}, func(a *brRec, b brRec) {
		a.cov, a.tot = max(a.cov, b.cov), max(a.tot, b.tot)
	})
	f.funcs = dedupe(f.funcs, func(a, b fnRec) int { return strings.Compare(a.name, b.name) }, func(a *fnRec, b fnRec) {
		a.hits = max(a.hits, b.hits)
	})
}

// lineCounter counts lines, or statements for Go blocks, falling back to the
// file's own counter when there is no line data.
func (f *fileAcc) lineCounter() Counter {
	var c Counter
	switch {
	case f.has&hasLines != 0:
		for _, l := range f.lines {
			c.Total++
			if l.hits > 0 {
				c.Covered++
			}
		}
	case f.has&hasBlocks != 0:
		for _, b := range f.blocks {
			c.Total = addSat(c.Total, b.stmts)
			if b.count > 0 {
				c.Covered = addSat(c.Covered, b.stmts)
			}
		}
	default:
		c = f.fb.Lines
	}
	return c.norm()
}

func (f *fileAcc) branchCounter() Counter {
	if f.has&hasBranches == 0 {
		return f.fb.Branches.norm()
	}
	var c Counter
	for _, b := range f.branches {
		c = c.add(Counter{Covered: b.cov, Total: b.tot}.norm())
	}
	return c
}

func (f *fileAcc) functionCounter() Counter {
	if f.has&hasFuncs == 0 {
		return f.fb.Functions.norm()
	}
	var c Counter
	for _, fn := range f.funcs {
		c.Total++
		if fn.hits > 0 {
			c.Covered++
		}
	}
	return c
}

// lineRanges encodes which lines were covered and which missed.
func (f *fileAcc) lineRanges() (covered, missed string, cut bool) {
	hit := map[int64]bool{}
	miss := map[int64]bool{}
	switch {
	case f.has&hasLines != 0:
		for _, l := range f.lines {
			if l.n <= 0 {
				continue
			}
			if l.hits > 0 {
				hit[l.n] = true
			} else {
				miss[l.n] = true
			}
		}
	case f.has&hasBlocks != 0:
		for _, b := range f.blocks {
			if b.sl <= 0 || b.el < b.sl || b.el-b.sl > maxBlockSpanLines {
				continue
			}
			for n := b.sl; n <= b.el; n++ {
				if b.count > 0 {
					hit[n] = true
				} else {
					miss[n] = true
				}
			}
		}
	default:
		return "", "", false
	}
	for n := range hit {
		delete(miss, n)
	}
	covered, hitCut := encodeRanges(hit)
	missed, missCut := encodeRanges(miss)
	return covered, missed, hitCut || missCut
}

func encodeRanges(set map[int64]bool) (ranges string, cut bool) {
	if len(set) == 0 {
		return "", false
	}
	ns := make([]int64, 0, len(set))
	for n := range set {
		ns = append(ns, n)
	}
	slices.Sort(ns)
	var b strings.Builder
	emit := func(a, z int64) bool {
		var piece string
		if a == z {
			piece = fmt.Sprint(a)
		} else {
			piece = fmt.Sprintf("%d-%d", a, z)
		}
		if b.Len()+len(piece)+1 > MaxLineRangeBytes {
			return false
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(piece)
		return true
	}
	start, prev := ns[0], ns[0]
	for _, n := range ns[1:] {
		if n == prev+1 {
			prev = n
			continue
		}
		if !emit(start, prev) {
			return b.String(), true
		}
		start, prev = n, n
	}
	whole := emit(start, prev)
	return b.String(), !whole
}

// dedupe sorts s and merges neighbours that compare equal.
func dedupe[T any](s []T, order func(a, b T) int, merge func(a *T, b T)) []T {
	if len(s) < 2 {
		return s
	}
	slices.SortFunc(s, order)
	out := s[:1]
	for _, v := range s[1:] {
		last := &out[len(out)-1]
		if order(*last, v) == 0 {
			merge(last, v)
			continue
		}
		out = append(out, v)
	}
	return out
}

// collector gathers the files of one report.
type collector struct {
	lim      Limits
	format   string
	unit     string
	files    map[string]*fileAcc
	lastRaw  string
	lastAcc  *fileAcc
	warnings []string
	sources  []string
	// fallback is a report's own totals, used only when it lists no files.
	fallback *Totals
}

func newCollector(format string, lim Limits) *collector {
	return &collector{lim: lim, format: format, unit: UnitLines, files: map[string]*fileAcc{}}
}

// file returns the accumulator for a path as the report writes it. pkg is
// the package the report names; when empty, the directory of the path is
// used.
func (c *collector) file(raw, pkg string) *fileAcc {
	if c.lastAcc != nil && raw == c.lastRaw {
		return c.lastAcc
	}
	p := cleanName(rawCut(raw, 4*c.lim.MaxPathBytes), c.lim.MaxPathBytes)
	if p == "" {
		p = "(unnamed)"
	}
	f := c.files[p]
	if f == nil {
		pk := cleanName(rawCut(pkg, 4*c.lim.MaxPathBytes), c.lim.MaxPathBytes)
		if pk == "" && pkg == "" {
			pk = dirOf(p)
		}
		f = &fileAcc{path: p, pkg: pk}
		c.files[p] = f
	}
	c.lastRaw, c.lastAcc = strings.Clone(raw), f
	return f
}

func (c *collector) any() bool { return len(c.files) > 0 }

func (c *collector) warn(format string, args ...any) {
	if len(c.warnings) < 5 {
		c.warnings = append(c.warnings, fmt.Sprintf(format, args...))
	}
}

func (c *collector) addSource(s string) {
	s = cleanName(s, c.lim.MaxPathBytes)
	if s == "" || len(c.sources) >= MaxSources {
		return
	}
	c.sources = append(c.sources, s)
}

func (c *collector) finish() *Report {
	all := make([]*fileAcc, 0, len(c.files))
	for _, f := range c.files {
		f.finalize()
		all = append(all, f)
	}
	r := buildReport(c.format, c.unit, all, c.lim)
	r.Sources = c.sources
	if len(all) == 0 && c.fallback != nil {
		r.Totals = Totals{Lines: c.fallback.Lines.norm(), Branches: c.fallback.Branches.norm(), Functions: c.fallback.Functions.norm()}
	}
	r.Warning = joinWarnings(c.warnings)
	return r
}

func joinWarnings(w []string) string {
	if len(w) == 0 {
		return ""
	}
	return cutHead(cleanName(strings.Join(w, "; "), 2000), 2000, false)
}

// buildReport sorts finalized files by path and fills in a report.
func buildReport(format, unit string, all []*fileAcc, lim Limits) *Report {
	sort.Slice(all, func(i, j int) bool { return all[i].path < all[j].path })
	r := &Report{Format: format, Unit: unit, Files: make([]File, 0, min(len(all), lim.MaxFiles)), FileCount: len(all), all: all}
	for _, f := range all {
		r.Totals = r.Totals.add(Totals{Lines: f.out.Lines, Branches: f.out.Branches, Functions: f.out.Functions})
		if len(r.Files) < lim.MaxFiles {
			r.Files = append(r.Files, f.out)
		} else {
			r.Truncated = true
		}
	}
	return r
}
