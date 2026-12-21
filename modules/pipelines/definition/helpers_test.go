package definition

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

// marker is put in a test source just before the place a problem must point at. The tests strip the markers
// and compare each problem's line and column with the marker's, so the expected positions are written where
// a person can see them.
const marker = "‹"

func stripMarkers(src string) (string, [][2]int) {
	var at [][2]int
	var out strings.Builder
	for i, line := range strings.Split(src, "\n") {
		if i > 0 {
			out.WriteByte('\n')
		}
		col := 1
		for _, r := range line {
			if string(r) == marker {
				at = append(at, [2]int{i + 1, col})
				continue
			}
			out.WriteRune(r)
			col++
		}
	}
	return out.String(), at
}

// want is one expected problem. Positions come from the markers, in order; a problem about the file as a whole
// (nopos) has none.
type want struct {
	code  Code
	path  string
	msg   string
	warn  bool
	nopos bool
}

func parseText(src string) Result {
	return Parse([]byte(src), Options{File: DefaultPath})
}

// expect parses src and compares every problem with the wants: how many, their codes, key paths, positions
// (from the markers) and a part of each message.
func expect(t *testing.T, src string, wants ...want) Result {
	t.Helper()
	return expectBy(t, parseText, src, wants...)
}

func expectBy(t *testing.T, parse func(string) Result, src string, wants ...want) Result {
	t.Helper()
	clean, marks := stripMarkers(src)
	r := parse(clean)
	if len(r.Problems) != len(wants) {
		t.Fatalf("got %d problems, want %d:\n%s", len(r.Problems), len(wants), r.Problems.Format([]byte(clean)))
	}
	next := 0
	for i, w := range wants {
		p := r.Problems[i]
		line, col := 0, 0
		if !w.nopos {
			if next >= len(marks) {
				t.Fatalf("problem %d: the source has too few markers", i)
			}
			line, col = marks[next][0], marks[next][1]
			next++
		}
		sev := SeverityError
		if w.warn {
			sev = SeverityWarning
		}
		if p.Code != w.code || p.Path != w.path || p.Line != line || p.Column != col || p.Severity != sev || !strings.Contains(p.Message+" "+p.Suggestion, w.msg) {
			t.Errorf("problem %d:\n got  %s %s at %d:%d path %q: %s (%s)\n want %s %s at %d:%d path %q containing %q", i,
				p.Severity, p.Code, p.Line, p.Column, p.Path, p.Message, p.Suggestion, sev, w.code, line, col, w.path, w.msg)
		}
		if p.File != DefaultPath {
			t.Errorf("problem %d names the file %q", i, p.File)
		}
	}
	return r
}

// valid parses src, which must be accepted without any problem, and returns the definition.
func valid(t *testing.T, src string) *Definition {
	t.Helper()
	r := parseText(src)
	if len(r.Problems) != 0 || r.Definition == nil {
		t.Fatalf("expected a valid definition, got:\n%s", r.Problems.Format([]byte(src)))
	}
	return r.Definition
}

// step wraps a step body in a valid pipeline, so a case states only what it tests. The body is indented under
// a step named s.
func step(body string) string {
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	var b strings.Builder
	b.WriteString("pipeline: p\nsteps:\n  s:\n")
	for _, l := range lines {
		b.WriteString("    " + l + "\n")
	}
	return b.String()
}

const okImage = "registry.example/team/tool:1.2"

func containsText(s, part string) bool { return strings.Contains(s, part) }

// openRoot opens a directory so that files are read and written through it and nowhere else.
func openRoot(t testing.TB, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	return root
}

// readFixture reads a file of the package directory.
func readFixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := openRoot(t, ".").ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// fixtureNames lists the files of the package directory that match a pattern.
func fixtureNames(t testing.TB, pattern string) []string {
	t.Helper()
	names, err := fs.Glob(openRoot(t, ".").FS(), pattern)
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// mustJSON is the stable JSON form of a definition.
func mustJSON(t testing.TB, d *Definition) []byte {
	t.Helper()
	out, err := d.JSON()
	if err != nil {
		t.Fatal(err)
	}
	return out
}
