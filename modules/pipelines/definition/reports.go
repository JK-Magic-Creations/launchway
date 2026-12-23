package definition

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Reports are files a step writes that the platform reads once the step ends, passed or failed.
type Reports struct {
	Tests    *TestReports     `json:"tests,omitempty"`
	Findings []string         `json:"findings,omitempty"`
	SBOM     []string         `json:"sbom,omitempty"`
	Coverage *CoverageReports `json:"coverage,omitempty"`
	HTML     []HTMLReport     `json:"html,omitempty"`
}

// held says that the reports name something that is not read yet: only the paths of test results are.
func (r *Reports) held() bool {
	return r != nil && (len(r.Findings) > 0 || len(r.SBOM) > 0 || r.Coverage != nil || len(r.HTML) > 0 || r.Tests != nil && r.Tests.Attachments != "")
}

// TestReports are the files of test results, and the directory of the screenshots, videos and traces they name.
type TestReports struct {
	Paths       []string `json:"paths"`
	Attachments string   `json:"attachments,omitempty"`
}

// CoverageReports are the coverage files and the least coverage the step passes with.
type CoverageReports struct {
	Paths     []string   `json:"paths"`
	FailUnder *FailUnder `json:"fail_under,omitempty"`
}

// FailUnder are percentages; 0 is not written.
type FailUnder struct {
	Lines     float64 `json:"lines,omitempty"`
	Branches  float64 `json:"branches,omitempty"`
	Functions float64 `json:"functions,omitempty"`
}

// HTMLReport is a directory of HTML a tool wrote, hosted sandboxed.
type HTMLReport struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Index string `json:"index"`
}

var percentRe = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?)%?$`)

func (p *parser) parseReports(n *yaml.Node, at string) *Reports {
	if isNull(n) {
		p.fail(n, at, CodeRequired, "reports is empty", "write reports: { tests: reports/junit.xml }")
		return nil
	}
	r := &Reports{}
	if !p.object(n, at, p.g.reports, func(name string, _, v *yaml.Node) {
		kp := at + "." + name
		switch name {
		case "tests":
			r.Tests = p.testReports(v, kp)
		case "findings":
			r.Findings = p.reportPaths(v, kp)
		case "sbom":
			r.SBOM = p.reportPaths(v, kp)
		case "coverage":
			r.Coverage = p.coverageReports(v, kp)
		case "html":
			r.HTML = p.htmlReports(v, kp)
		}
	}) {
		return nil
	}
	return r
}

// reportPaths reads the paths of one kind of report: at least one.
func (p *parser) reportPaths(n *yaml.Node, at string) []string {
	if emptyList(n) {
		p.fail(n, at, CodeRequired, "a report needs at least one path", "write the files the step writes: reports/junit.xml")
		return nil
	}
	paths := p.patterns(n, at, true)
	if len(paths) == 0 {
		return nil
	}
	return paths
}

func (p *parser) testReports(n *yaml.Node, at string) *TestReports {
	if n.Kind != yaml.MappingNode {
		if paths := p.reportPaths(n, at); paths != nil {
			return &TestReports{Paths: paths}
		}
		return nil
	}
	t := &TestReports{}
	good := true
	p.object(n, at, p.g.reportsTests, func(name string, _, v *yaml.Node) {
		switch name {
		case "paths":
			t.Paths = p.reportPaths(v, at+".paths")
			good = good && t.Paths != nil
		case "attachments":
			if dir, ok := p.directory(v, at+".attachments"); ok {
				t.Attachments = dir
			} else {
				good = false
			}
		}
	})
	if good && t.Paths == nil {
		p.fail(n, at+".paths", CodeRequired, "tests needs paths", "write tests: { paths: [reports/junit.xml], attachments: reports/media }")
		return nil
	}
	if !good {
		return nil
	}
	return t
}

// directory reads a directory below the workspace; the workspace itself is refused.
func (p *parser) directory(n *yaml.Node, at string) (string, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return "", false
	}
	text = strings.TrimSuffix(text, "/")
	if !p.pattern(listItem{value: text, node: n, path: at}, true) {
		return "", false
	}
	if text == "." || text == "" || strings.ContainsAny(text, "*?[") {
		p.fail(n, at, CodeValue, "this must be a directory below the workspace, not the workspace itself or a pattern", "")
		return "", false
	}
	return text, true
}

func (p *parser) coverageReports(n *yaml.Node, at string) *CoverageReports {
	if n.Kind != yaml.MappingNode {
		if paths := p.reportPaths(n, at); paths != nil {
			return &CoverageReports{Paths: paths}
		}
		return nil
	}
	c := &CoverageReports{}
	good := true
	p.object(n, at, p.g.reportsCoverage, func(name string, _, v *yaml.Node) {
		switch name {
		case "paths":
			c.Paths = p.reportPaths(v, at+".paths")
			good = good && c.Paths != nil
		case "fail_under":
			c.FailUnder = p.failUnder(v, at+".fail_under")
			good = good && c.FailUnder != nil
		}
	})
	if good && c.Paths == nil {
		p.fail(n, at+".paths", CodeRequired, "coverage needs paths", "write coverage: { paths: [coverage.out], fail_under: 80 }")
		return nil
	}
	if !good {
		return nil
	}
	return c
}

func (p *parser) failUnder(n *yaml.Node, at string) *FailUnder {
	f := &FailUnder{}
	if n.Kind == yaml.ScalarNode {
		f.Lines = p.percent(n, at)
		if f.Lines == 0 {
			return nil
		}
		return f
	}
	good := true
	p.object(n, at, p.g.reportsFailUnder, func(name string, _, v *yaml.Node) {
		pc := p.percent(v, at+"."+name)
		good = good && pc != 0
		switch name {
		case "lines":
			f.Lines = pc
		case "branches":
			f.Branches = pc
		case "functions":
			f.Functions = pc
		}
	})
	if good && *f == (FailUnder{}) {
		p.fail(n, at, CodeRequired, "fail_under names no percentage", "write fail_under: { lines: 80 }")
		return nil
	}
	if !good {
		return nil
	}
	return f
}

// percent reads 80, 72.5 or "80%": above 0 and at most 100. It returns 0 for a refusal.
func (p *parser) percent(n *yaml.Node, at string) float64 {
	text, ok := p.text(n, at)
	if !ok {
		return 0
	}
	m := percentRe.FindStringSubmatch(text)
	if m == nil {
		p.fail(n, at, CodeValue, fmt.Sprintf("%q is not a percentage", text), "write 80, 72.5 or \"80%\"")
		return 0
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v <= 0 || v > 100 {
		p.fail(n, at, CodeValue, fmt.Sprintf("a percentage is above 0 and at most 100, not %s", text), "")
		return 0
	}
	return v
}

func (p *parser) htmlReports(n *yaml.Node, at string) []HTMLReport {
	items := []*yaml.Node{n}
	paths := []string{at}
	if n.Kind == yaml.SequenceNode {
		items, paths = n.Content, nil
		for i := range n.Content {
			paths = append(paths, index(at, i))
		}
		if len(items) > maxHTMLReports {
			p.failLimit(n, at, "html_reports", fmt.Sprintf("the step has %d HTML reports and the most allowed is %d", len(items), maxHTMLReports), "")
			return nil
		}
	}
	var out []HTMLReport
	names := map[string]bool{}
	for i, item := range items {
		h, ok := p.htmlReport(item, paths[i])
		if !ok {
			continue
		}
		if names[h.Name] {
			p.fail(item, paths[i], CodeDuplicateKey, fmt.Sprintf("the report name %q is used twice in this step", h.Name), "give each report a name")
			continue
		}
		names[h.Name] = true
		out = append(out, h)
	}
	return out
}

// htmlReport reads one report: the directory the tool wrote, its name and the page it opens at.
func (p *parser) htmlReport(item *yaml.Node, at string) (HTMLReport, bool) {
	h := HTMLReport{Index: "index.html"}
	var hasPath bool
	ok := p.object(item, at, p.g.reportsHTML, func(name string, _, v *yaml.Node) {
		kp := at + "." + name
		switch name {
		case "name":
			p.htmlName(&h, v, kp)
		case "path":
			h.Path, hasPath = p.directory(v, kp)
		case "index":
			p.htmlIndex(&h, v, kp)
		}
	})
	if !ok {
		return h, false
	}
	if !hasPath {
		if item.Kind == yaml.MappingNode && !wroteKey(item, "path") {
			p.fail(item, at+".path", CodeRequired, "an HTML report needs a path", "write html: { path: playwright-report }")
		}
		return h, false
	}
	if h.Name == "" {
		h.Name = strings.ToLower(h.Path[strings.LastIndex(h.Path, "/")+1:])
	}
	return h, true
}

func (p *parser) htmlName(h *HTMLReport, v *yaml.Node, at string) {
	text, ok := p.text(v, at)
	if !ok {
		return
	}
	if !htmlNameRe.MatchString(text) {
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not a valid report name", text), "use lower-case letters, digits, dots, hyphens and underscores")
		return
	}
	h.Name = text
}

func (p *parser) htmlIndex(h *HTMLReport, v *yaml.Node, at string) {
	text, ok := p.text(v, at)
	if !ok {
		return
	}
	if strings.HasPrefix(text, "/") || strings.Contains(text, "..") || text == "" {
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not a file inside the report's directory", text), "")
		return
	}
	h.Index = text
}
