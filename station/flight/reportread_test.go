package flight

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/reports/testresults"
)

// noPackages is for a test that does not look at the times of the packages.
func noPackages(testresults.PackageTime) {}

const junit = `<testsuite name="s"><testcase classname="s" name="a"/><testcase classname="s" name="b"><failure message="no">trace</failure></testcase></testsuite>`

// within is a process that is a call of Serve in this one.
func within(t *testing.T) RunReport {
	return func(ctx context.Context, args []string, in io.Reader, out io.Writer, _ time.Duration) (int, error) {
		if args[0] != ReportCommand {
			t.Errorf("the program is run with %q", args)
		}
		return ServeReport(ctx, args[1:], in, out, wait.Real(), func(code int) { t.Errorf("the reader was ended with %d", code) }), nil
	}
}

// What a process of its own says of a report is what the readers say of it.
func TestAReportReadApartIsTheSame(t *testing.T) {
	for name, text := range map[string]string{"a report": junit, "no report": "<html></html>", "nothing": "", "the start of one": junit[:len(junit)-40],
		"packages": `{"Action":"pass","Package":"example/c","Test":"TestX","Elapsed":1}` + "\n" + `{"Action":"pass","Package":"example/c","Elapsed":2.25}` + "\n"} {
		t.Run(name, func(t *testing.T) {
			read := func(r ReportReader) (ReportSummary, []string) {
				var tests []string
				got, err := r(t.Context(), strings.NewReader(text), ReportSize{Bytes: int64(len(text)), Cut: true}, func(p testresults.PackageTime) {
					tests = append(tests, p.Name+" "+strconv.FormatInt(p.DurationMs, 10))
				}, func(c testresults.Case) error {
					tests = append(tests, c.Name+" "+string(c.Status)+" "+c.Message+" "+c.Details)
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				return got, tests
			}
			here, one := read(ReadReportHere)
			there, two := read(ReportProcess{Run: within(t), MemoryBytes: 1 << 30}.Read)
			if here != there || strings.Join(one, ";") != strings.Join(two, ";") {
				t.Errorf("here %+v %q, apart %+v %q", here, one, there, two)
			}
			if name == "a report" && (len(one) != 2 || here.Counts.Failed != 1) || name == "no report" && here.Refused == "" || name == "packages" && (len(one) != 2 || one[0] != "example/c 2250") {
				t.Errorf("%+v %q", here, one)
			}
		})
	}
}

// A test whose steps make its line too long is told without them.
func TestATestWithTooMuchInItsStepsIsToldWithoutThem(t *testing.T) {
	c := testresults.Case{Name: "long", Steps: []testresults.Step{{Text: strings.Repeat("x", maxReportLine)}}}
	var out bytes.Buffer
	if err := writeLine(&out, reportLine{Test: &c}); err != nil {
		t.Fatal(err)
	}
	var got []testresults.Case
	l := &reportLines{each: func(c testresults.Case) error { got = append(got, c); return nil }}
	if _, err := l.Write(out.Bytes()); err != nil || len(got) != 1 || got[0].Name != "long" || got[0].Steps != nil {
		t.Errorf("%+v, %v", got, err)
	}
}

// Whatever the process writes and however it ends, the Station holds no more than a line of it, and the report is one that could not be read.
func TestAReaderThatMisbehavesIsOnlyAReportThatWasNotRead(t *testing.T) {
	for name, c := range map[string]struct {
		writes string
		exit   int
		says   string
	}{
		"an endless line": {strings.Repeat("x", 2*maxReportLine), exitRead, "could not be read as a report"},
		"a long line":     {`{"end":{"warning":"` + strings.Repeat("x", maxReportLine) + "\"}}\n", exitRead, "could not be read as a report"},
		"no JSON":         {"panic\n", exitRead, "could not be read as a report"},
		"no end":          {"{}\n", exitRead, "could not be read as a report"},
		"a failure":       {"{\"end\":{}}\n", exitNotRead, "could not be read as a report"},
		"its memory":      {"", exitTooMuch, "more than the 5 MiB of memory"},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(_ context.Context, _ []string, _ io.Reader, out io.Writer, _ time.Duration) (int, error) {
				for piece := []byte(c.writes); len(piece) > 0; {
					n, err := out.Write(piece[:min(len(piece), 32<<10)])
					if err != nil {
						return -1, err
					}
					piece = piece[n:]
				}
				return c.exit, nil
			}
			got, err := ReportProcess{Run: run, MemoryBytes: 5 << 20}.Read(t.Context(), strings.NewReader(""), ReportSize{}, noPackages, func(testresults.Case) error { return nil })
			if err != nil || !strings.Contains(got.Refused, c.says) {
				t.Errorf("%+v, %v", got, err)
			}
		})
	}
}

// A test that cannot be kept ends the reading with that error, and an end of the Station's own is no fault of the report.
func TestTheErrorsOfTheStationAreNotTheReports(t *testing.T) {
	full := errors.New("no space left")
	p := ReportProcess{Run: within(t), MemoryBytes: 1 << 30}
	if _, err := p.Read(t.Context(), strings.NewReader(junit), ReportSize{Bytes: 1}, noPackages, func(testresults.Case) error { return full }); !errors.Is(err, full) {
		t.Errorf("%v: want the error of the list", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Read(ctx, strings.NewReader(junit), ReportSize{Bytes: 1}, noPackages, func(testresults.Case) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("%v: want that the Station stops", err)
	}
}
