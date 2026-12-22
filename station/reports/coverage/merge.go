package coverage

import "fmt"

// Merge adds up the reports of one step (several coverage files, such as
// one LCOV file per package) into one report. Files with the same Path
// are combined:
//
//   - where every report that has the file has line data of the same kind
//     for a counter (LCOV/Cobertura/JaCoCo/Clover lines, Go blocks,
//     branches, functions), the data is united: a line, block, branch or
//     function counts once and is covered when any report covers it;
//   - otherwise (Istanbul json-summary, a file's own counters, line data of
//     different kinds, or reports that came back from JSON without their
//     line data) that counter is summed, and the Warning says how many
//     files were summed.
//
// Totals add up every file, including those beyond MaxFiles; Files holds at
// most lim.MaxFiles files, sorted by Path. Format and Unit are the reports'
// common ones, or FormatMixed and UnitMixed. Nil reports are skipped.
func Merge(reports []*Report, lim Limits) *Report {
	lim = lim.withDefaults()
	m := &merger{byPath: map[string][]*fileAcc{}, formats: map[string]bool{}, units: map[string]bool{}, srcSeen: map[string]bool{}}
	for i, r := range reports {
		if r == nil {
			continue
		}
		m.note(i, r)
		m.take(r)
	}
	return m.result(lim)
}

// merger gathers the files of several reports by path, and what cannot be
// told apart by file in extra.
type merger struct {
	byPath            map[string][]*fileAcc
	order             []string
	formats, units    map[string]bool
	warnings, sources []string
	extra             Totals
	extraFiles        int
	srcSeen           map[string]bool
}

// note keeps what report i says about itself.
func (m *merger) note(i int, r *Report) {
	m.formats[r.Format] = true
	m.units[r.Unit] = true
	if r.Warning != "" && len(m.warnings) < 5 {
		m.warnings = append(m.warnings, fmt.Sprintf("report %d: %s", i+1, r.Warning))
	}
	for _, s := range r.Sources {
		if !m.srcSeen[s] && len(m.sources) < MaxSources {
			m.srcSeen[s] = true
			m.sources = append(m.sources, s)
		}
	}
}

func (m *merger) add(f *fileAcc) {
	if _, ok := m.byPath[f.path]; !ok {
		m.order = append(m.order, f.path)
	}
	m.byPath[f.path] = append(m.byPath[f.path], f)
}

// take adds the files of one report.
func (m *merger) take(r *Report) {
	switch {
	case r.FileCount == 0 && len(r.Files) == 0:
		// No files, perhaps a json-summary with only its "total".
		m.extra = m.extra.add(r.Totals)
	case r.all != nil:
		for _, f := range r.all {
			m.add(f)
		}
	default:
		m.takeListed(r)
	}
}

// takeListed adds a report without its line data (decoded from JSON, say):
// only its listed files' counters are known, and the rest of its totals.
func (m *merger) takeListed(r *Report) {
	var listed Totals
	for _, f := range r.Files {
		t := Totals{Lines: f.Lines.norm(), Branches: f.Branches.norm(), Functions: f.Functions.norm()}
		listed = listed.add(t)
		a := &fileAcc{path: f.Path, pkg: f.Package, fb: t}
		a.finalize()
		m.add(a)
	}
	if n := r.FileCount - len(r.Files); n > 0 {
		m.extraFiles += n
		m.extra = m.extra.add(Totals{
			Lines:     minus(r.Totals.Lines, listed.Lines),
			Branches:  minus(r.Totals.Branches, listed.Branches),
			Functions: minus(r.Totals.Functions, listed.Functions),
		})
	}
}

func (m *merger) result(lim Limits) *Report {
	all := make([]*fileAcc, 0, len(m.order))
	summed := 0
	for _, p := range m.order {
		parts := m.byPath[p]
		if len(parts) == 1 {
			all = append(all, parts[0])
			continue
		}
		f, didSum := combine(parts)
		if didSum {
			summed++
		}
		all = append(all, f)
	}
	r := buildReport(common(m.formats, FormatMixed), common(m.units, UnitMixed), all, lim)
	r.Totals = r.Totals.add(m.extra)
	if m.extraFiles > 0 {
		r.FileCount += m.extraFiles
		r.Truncated = true
	}
	if summed > 0 {
		m.warnings = append(m.warnings, fmt.Sprintf("%d files appear in several reports without line data to combine; their counters were added together", summed))
	}
	if len(m.units) > 1 {
		m.warnings = append(m.warnings, "the reports count different units (Go counts statements, the others lines); the line totals mix them")
	}
	r.Warning = joinWarnings(m.warnings)
	if len(m.sources) > 0 {
		r.Sources = m.sources
	}
	return r
}

func minus(a, b Counter) Counter {
	return Counter{Covered: max(a.Covered-b.Covered, 0), Total: max(a.Total-b.Total, 0)}.norm()
}

func common(set map[string]bool, mixed string) string {
	if len(set) == 1 {
		for k := range set {
			return k
		}
	}
	if len(set) == 0 {
		return ""
	}
	return mixed
}

// combine puts several reports' data for one file together; it says
// whether any counter had to be summed.
func combine(parts []*fileAcc) (*fileAcc, bool) {
	m := &fileAcc{path: parts[0].path}
	for _, p := range parts {
		if m.pkg == "" {
			m.pkg = p.pkg
		}
	}
	lines := combineLines(m, parts)
	branches := !unite(m, parts, hasBranches, func(p *fileAcc) { m.branches = append(m.branches, p.branches...) }) &&
		sumCounters(parts, &m.fb.Branches, func(f *File) Counter { return f.Branches })
	funcs := !unite(m, parts, hasFuncs, func(p *fileAcc) { m.funcs = append(m.funcs, p.funcs...) }) &&
		sumCounters(parts, &m.fb.Functions, func(f *File) Counter { return f.Functions })
	m.finalize()
	return m, lines || branches || funcs
}

// combineLines unites line or block data, or sums the line counters.
func combineLines(m *fileAcc, parts []*fileAcc) bool {
	if unite(m, parts, hasLines, func(p *fileAcc) { m.lines = append(m.lines, p.lines...) }) {
		return false
	}
	if unite(m, parts, hasBlocks, func(p *fileAcc) { m.blocks = append(m.blocks, p.blocks...) }) {
		return false
	}
	return sumCounters(parts, &m.fb.Lines, func(f *File) Counter { return f.Lines })
}

// unite takes each part's data of one kind, when every part has that kind.
func unite(m *fileAcc, parts []*fileAcc, kind uint8, take func(*fileAcc)) bool {
	for _, p := range parts {
		if p.has&kind == 0 {
			return false
		}
	}
	m.has |= kind
	for _, p := range parts {
		take(p)
	}
	return true
}

// sumCounters adds one counter of the parts into dst; it says whether more
// than one part had any of it.
func sumCounters(parts []*fileAcc, dst *Counter, of func(*File) Counter) bool {
	n := 0
	for _, p := range parts {
		c := of(&p.out)
		*dst = dst.add(c)
		if c.Total > 0 {
			n++
		}
	}
	return n > 1
}
