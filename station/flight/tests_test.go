package flight

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/mask"
	"github.com/jk-magic-creations/launchway-kernel/station/reports/testresults"
)

const junitOne = `<testsuite name="api"><testcase classname="api" name="reads" time="0.5"/>` +
	`<testcase classname="api" name="writes" time="1.5"><failure message="want 200, got 500">trace of the failure</failure></testcase>` +
	`<testcase classname="api" name="later"><skipped/></testcase></testsuite>`

// testsRun runs a step that writes the files and ends with the exit code, and answers what the Station reported and sent.
func testsRun(t *testing.T, files map[string]string, exit int, objs *fakeObjects, change func(*stepWork)) (stepResult, *rig) {
	t.Helper()
	r := newRig(t, func(w *stepWork) {
		w.Reports.Tests = []string{"reports/*.xml", "reports/*.json"}
		if change != nil {
			change(w)
		}
	}, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
		writeWorkspace(t, s.Workspace, files)
		return agent.Outcome{Exit: exit}, nil
	})
	r.withObjects(objs)
	w := work(t, 7)
	w.Secrets = r.layer()
	res, report, err := r.handle(w)
	if err != nil || !res.Reported {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
	return report, r
}

// listed are the tests in the list the server holds.
func listed(t *testing.T, objs *fakeObjects) []testresults.Case {
	t.Helper()
	var out []testresults.Case
	for line := range strings.Lines(string(objs.object(testsObject))) {
		var c testresults.Case
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatalf("a line of the list: %v", err)
		}
		out = append(out, c)
	}
	return out
}

// The test results of a step are read whether it passed or failed: the counts of all files and the tests that failed go with the result,
// every test with its details goes in the list, and the outcome is the one of the commands.
func TestTheTestResultsOfAStepAreReadWhenItEnds(t *testing.T) {
	for exit, outcome := range map[int]string{0: outcomeSucceeded, 1: outcomeFailed} {
		objs := newFakeObjects()
		report, _ := testsRun(t, map[string]string{
			"reports/a.xml": junitOne,
			"reports/b.xml": `<testsuite name="web"><testcase classname="web" name="opens" time="1"/></testsuite>`,
			"other/c.xml":   junitOne,
		}, exit, objs, nil)
		got := report.Tests
		if report.Outcome != outcome || got == nil {
			t.Fatalf("a step that ended with %d: %+v", exit, report)
		}
		counts := fmt.Sprint(got.Files, got.Total, got.Passed, got.Failed, got.Skipped, got.Listed, got.DurationMs, len(got.Problems))
		if counts != "2 4 2 1 1 4 3000 0" {
			t.Errorf("the counts: %s of %+v", counts, *got)
		}
		if len(got.Unsuccessful) != 1 || got.Unsuccessful[0] != (sentTest{Suite: "api", Name: "writes", Status: "failed", DurationMs: 1500, Message: "want 200, got 500"}) {
			t.Errorf("the tests that failed: %+v", got.Unsuccessful)
		}
		if all := listed(t, objs); len(all) != 4 || all[1].Name != "writes" || !strings.Contains(all[1].Details, "trace of the failure") {
			t.Errorf("the list: %+v", all)
		}
	}
}

// A step that names no test results reports none, and one whose files are not there says that it read no file.
func TestAStepWithoutTestResultsSaysSo(t *testing.T) {
	if report, _ := testsRun(t, nil, 0, newFakeObjects(), func(w *stepWork) { w.Reports.Tests = nil }); report.Tests != nil {
		t.Errorf("a step that names none: %+v", report.Tests)
	}
	objs := newFakeObjects()
	if report, _ := testsRun(t, nil, 0, objs, nil); report.Tests == nil || report.Tests.Files != 0 || len(objs.object(testsObject)) != 0 {
		t.Errorf("a step whose files are not there: %+v", report.Tests)
	}
}

// A file that is no report, and one that a link of the step points to outside its workspace, are not read, and the others are.
func TestAFileThatIsNoReportIsNamedAndTheOthersAreRead(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.xml")
	if err := os.WriteFile(outside, []byte(junitOne), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, func(w *stepWork) { w.Reports.Tests = []string{"reports/"} }, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
		writeWorkspace(t, s.Workspace, map[string]string{"reports/a.xml": junitOne, "reports/page.html": "<html><body>no</body></html>"})
		return agent.Outcome{}, os.Symlink(outside, filepath.Join(s.Workspace, "reports", "link.xml"))
	})
	_, report, err := r.withObjects(newFakeObjects()).handle(work(t, 7))
	if err != nil || report.Tests == nil {
		t.Fatalf("%+v, %v", report, err)
	}
	if got := report.Tests; got.Files != 1 || got.Total != 3 || len(got.Problems) != 1 || got.Problems[0].Path != "reports/page.html" || got.Problems[0].Text == "" {
		t.Errorf("the tests: %+v", *got)
	}
}

// A secret of the step that a test printed leaves the Station neither with the result nor in the list, however the report writes it: plain, with
// the escapes of its format, encoded, or cut by the reader's limits.
func TestASecretInATestReportIsHidden(t *testing.T) {
	escaped := ""
	for _, c := range fakeValue {
		escaped += "&#" + strconv.Itoa(int(c)) + ";"
	}
	pad := strings.Repeat("x", testresults.DefaultLimits().MaxMessageBytes-len(fakeValue)/2)
	report := `<testsuite name="s"><testcase classname="s" name="plain ` + fakeValue + `"><failure message="` + fakeValue + `">` + fakeValue + `</failure></testcase>` +
		`<testcase classname="s" name="escaped"><failure message="` + escaped + `">` + escaped + `</failure></testcase>` +
		`<testcase classname="s" name="encoded"><failure message="` + base64.StdEncoding.EncodeToString([]byte(fakeValue)) + `"/></testcase>` +
		`<testcase classname="s" name="cut"><failure message="` + pad + fakeValue + `"/></testcase></testsuite>`
	objs := newFakeObjects()
	got, r := testsRun(t, map[string]string{"reports/a.xml": report}, 1, objs, func(w *stepWork) {
		w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "push"
		w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: []string{"refs/heads/main"}}}
	})
	if got.Tests == nil || got.Tests.Failed != 4 || got.Tests.Listed != 4 {
		t.Fatalf("the tests: %+v", got.Tests)
	}
	half := fakeValue[:len(fakeValue)/2]
	for where, text := range map[string]string{"the result": r.m.allBodies(), "the list": string(objs.object(testsObject))} {
		for _, leak := range []string{half, base64.StdEncoding.EncodeToString([]byte(fakeValue))} {
			if strings.Contains(text, leak) {
				t.Errorf("%s holds the value, or a part of it: %q", where, leak)
			}
		}
		if !strings.Contains(text, "***") {
			t.Errorf("%s does not show that something is hidden", where)
		}
	}
}

// A run where everything fails still makes a result the server takes: the tests sent with it are bounded in number and in bytes, the counts and
// the list hold all of them.
func TestTheTestsSentWithAResultAreBounded(t *testing.T) {
	for name, long := range map[string]int{"many": 1, "large": 900} {
		var b strings.Builder
		b.WriteString(`<testsuite name="s">`)
		for i := range 2000 {
			b.WriteString(`<testcase classname="s" name="` + strings.Repeat("n", long) + strconv.Itoa(i) + `"><failure message="` + strings.Repeat("m", 2000) + `"/></testcase>`)
		}
		b.WriteString(`</testsuite>`)
		objs := newFakeObjects()
		report, _ := testsRun(t, map[string]string{"reports/a.xml": b.String()}, 1, objs, nil)
		got := report.Tests
		raw, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if got.Failed != 2000 || got.Listed != 2000 || len(got.Unsuccessful) == 0 || len(got.Unsuccessful) > maxSentTests || len(raw) > maxSentBytes+maxSentBytes/2 || len(got.Unsuccessful[0].Message) != maxSentMessage {
			t.Errorf("%s: %d failed, %d in the list, %d sent in %d bytes", name, got.Failed, got.Listed, len(got.Unsuccessful), len(raw))
		}
	}
}

// A server that does not take the list loses the list only: the counts are reported, and the step's outcome is its own.
func TestAListOfTestsTheServerDoesNotTakeLeavesTheCounts(t *testing.T) {
	objs := newFakeObjects()
	objs.failFor = func(c sent) error {
		if c.name == testsObject {
			return errors.New("refused")
		}
		return nil
	}
	report, _ := testsRun(t, map[string]string{"reports/a.xml": junitOne}, 0, objs, nil)
	if report.Outcome != outcomeSucceeded || report.Tests == nil || report.Tests.Total != 3 || report.Tests.Listed != 0 {
		t.Errorf("%+v, %+v", report, report.Tests)
	}
}

// What is read of the reports of a step has three limits, and a file cut at one of them hides a secret the cut goes through.
func TestTheReportsReadAreBounded(t *testing.T) {
	secret := func(w *stepWork) {
		w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "push"
		w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: []string{"refs/heads/main"}}}
	}
	begun := `<testsuite name="s"><testcase classname="s" name="a"/><testcase classname="s" name="b"><failure message="m">` + fakeValue[:len(fakeValue)-1]
	three := map[string]string{"reports/a.xml": junitOne, "reports/b.xml": junitOne, "reports/c.xml": junitOne}
	one := int64(len(junitOne))
	for name, c := range map[string]struct {
		limits ReportLimits
		files  map[string]string
		read   int
		says   string
	}{
		"files":            {ReportLimits{Files: 2, FileBytes: 1 << 20, TotalBytes: 1 << 20}, three, 2, "More than 2 files match"},
		"all together":     {ReportLimits{Files: 9, FileBytes: 1 << 20, TotalBytes: 2 * one}, three, 2, "--reports-total-mib"},
		"what is left":     {ReportLimits{Files: 9, FileBytes: 1 << 20, TotalBytes: 2*one + 10}, three, 2, ""},
		"at the limit":     {ReportLimits{Files: 3, FileBytes: one, TotalBytes: 3 * one}, three, 3, ""},
		"one file, a part": {ReportLimits{Files: 9, FileBytes: int64(len(begun)), TotalBytes: 1 << 20}, map[string]string{"reports/a.xml": begun + fakeValue[len(fakeValue)-1:] + "</failure></testcase></testsuite>"}, 1, ""},
	} {
		t.Run(name, func(t *testing.T) {
			objs := newFakeObjects()
			r := newRig(t, func(w *stepWork) { w.Reports.Tests = []string{"reports/*.xml"}; secret(w) }, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
				writeWorkspace(t, s.Workspace, c.files)
				return agent.Outcome{}, nil
			})
			r.withObjects(objs).h.Reports = c.limits
			w := work(t, 7)
			w.Secrets = r.layer()
			_, report, err := r.handle(w)
			if err != nil || report.Tests == nil || report.Tests.Files != c.read {
				t.Fatalf("%+v, %v: want %d files read", report.Tests, err, c.read)
			}
			said := ""
			for _, p := range report.Tests.Problems {
				said += p.Text
			}
			if !strings.Contains(said, c.says) {
				t.Errorf("it is said %q", said)
			}
			if text := string(objs.object(testsObject)) + r.m.allBodies(); strings.Contains(text, fakeValue[:len(fakeValue)/2]) {
				t.Errorf("a part of the secret left the Station: %s", text)
			}
		})
	}
}

// A value that begins where a file was cut is hidden with what there is of it; in a whole file the same letters are no value.
func TestTheStartOfASecretAtACutIsHidden(t *testing.T) {
	m, err := mask.New(fakeValue)
	if err != nil {
		t.Fatal(err)
	}
	start := fakeValue[:len(fakeValue)-1]
	for _, cut := range []bool{true, false} {
		got, err := io.ReadAll(newMasked(strings.NewReader("a text "+start), m, cut))
		if err != nil || !strings.HasPrefix(string(got), "a text ") || strings.Contains(string(got), start) == cut {
			t.Errorf("cut %t: %q, %v", cut, got, err)
		}
	}
}

// The reports of two steps are never read at once: each reading is allowed the memory of a reader.
func TestTheReportsOfOneStepAreReadAtATime(t *testing.T) {
	r := newRig(t, func(w *stepWork) { w.Reports.Tests = []string{"reports/*.xml"} }, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
		writeWorkspace(t, s.Workspace, map[string]string{"reports/a.xml": junitOne})
		return agent.Outcome{}, nil
	})
	r.h.reading <- struct{}{} // another step's are being read
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	work := stepWork{}
	work.Reports.Tests = []string{"reports/*.xml"}
	if got, _ := r.h.readTests(ctx, agent.Work{}, t.TempDir(), work, &agent.Step{}, nil); got == nil || got.Files != 0 || len(got.Problems) != 1 || !strings.Contains(got.Problems[0].Text, "before its turn") {
		t.Errorf("beside another step's: %+v", got)
	}
}

// A reader that dies in the middle of a file, or that says at its end that it could not read it, takes nothing with it: the tests it had given are
// gone from the counts, the named tests and the list alike, the file is named, and the files read before and after it stay.
func TestAReaderThatDiesHalfwayTakesBackWhatItGave(t *testing.T) {
	for name, c := range map[string]struct {
		exit int
		end  bool
	}{
		"too much memory": {exit: exitTooMuch},
		"any other end":   {exit: 2},
		"an early end":    {exit: exitRead},
		"refused":         {exit: exitRead, end: true},
	} {
		t.Run(name, func(t *testing.T) {
			objs := newFakeObjects()
			r := partRigWith(t, func(w *stepWork) { w.Reports.Tests = []string{"reports/*.xml"} }, "x/b\nx/g\n", shareBody{Items: []string{"x/b", "x/g"}, DealtBy: "name"}, func(s agent.Step) (agent.Outcome, error) {
				writeWorkspace(t, s.Workspace, map[string]string{"reports/a.xml": "good", "reports/b.xml": "bad, and longer than a good one", "reports/c.xml": "good"})
				return agent.Outcome{}, nil
			})
			run := func(_ context.Context, _ []string, in io.Reader, out io.Writer, _ time.Duration) (int, error) {
				file, err := io.ReadAll(in)
				if err != nil {
					return exitNotRead, err
				}
				one := testresults.Case{Suite: "x/" + string(file[:1]), Name: string(file), Status: testresults.Failed, Message: "no", DurationMs: 7}
				if err = writeLine(out, reportLine{Test: &one}); err != nil {
					return exitNotRead, err
				}
				if string(file) == "good" {
					return exitRead, writeLine(out, reportLine{End: &ReportSummary{Counts: testresults.Counts{Total: 1, Failed: 1}}})
				}
				if c.end {
					return exitRead, writeLine(out, reportLine{End: &ReportSummary{Refused: "The file is not a test report."}})
				}
				return c.exit, nil
			}
			r.withObjects(objs).h.ReadReport = ReportProcess{Run: run, MemoryBytes: 1 << 20}.Read
			_, report, err := r.handle(work(t, 7))
			if err != nil || report.Tests == nil {
				t.Fatalf("%+v, %v", report, err)
			}
			got := report.Tests
			if counts := fmt.Sprint(got.Files, got.Total, got.Failed, got.Listed, len(got.Unsuccessful)); counts != "2 2 2 2 2" || len(got.Problems) != 1 || got.Problems[0].Path != "reports/b.xml" {
				t.Errorf("%+v", got)
			}
			if list := string(objs.object(testsObject)); strings.Count(list, "\n") != 2 || strings.Count(list, "good") != 2 || strings.Contains(list, "bad") {
				t.Errorf("the list: %q", list)
			}
			if !slices.Equal(report.ItemTimes, []int64{-1, 14}) {
				t.Errorf("the items took %v: what a file that was not read whole said of one is no time", report.ItemTimes)
			}
		})
	}
}

// A report of full size with a secret in it is hidden on its way to the reader, and the Station takes no more memory for it than for a small one.
func TestAReportOfFullSizeIsHiddenAsItIsRead(t *testing.T) {
	size := DefaultReportLimits().FileBytes
	piece := strings.Repeat("a line of a report\n", 500) + fakeValue + "\n"
	r := newRig(t, func(w *stepWork) {
		w.Reports.Tests = []string{"big.xml"}
		w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "push"
		w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: []string{"refs/heads/main"}}}
	}, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
		f, err := os.Create(filepath.Join(s.Workspace, "big.xml"))
		if err != nil {
			return agent.Outcome{}, err
		}
		for n := int64(0); err == nil && n < size; n += int64(len(piece)) {
			_, err = f.WriteString(piece)
		}
		return agent.Outcome{}, errors.Join(err, f.Close())
	})
	held := func() float64 {
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		metrics.Read(s)
		return float64(s[0].Value.Uint64())
	}
	var read, hidden int64
	var most float64
	r.withObjects(newFakeObjects()).h.ReadReport = func(_ context.Context, in io.Reader, o ReportSize, _ func(testresults.PackageTime), _ func(testresults.Case) error) (ReportSummary, error) {
		before, buf, kept := held(), make([]byte, 64<<10), ""
		for {
			n, err := in.Read(buf)
			text := kept + string(buf[:n])
			if strings.Contains(text, fakeValue) {
				t.Fatal("the reader was given the secret")
			}
			read, hidden, most = read+int64(n), hidden+int64(strings.Count(string(buf[:n]), "***")), max(most, held()-before)
			kept = text[max(0, len(text)-len(fakeValue)):]
			if err != nil {
				if !o.Cut || !errors.Is(err, io.EOF) {
					t.Errorf("%+v, %v", o, err)
				}
				return ReportSummary{}, nil
			}
		}
	}
	w := work(t, 7)
	w.Secrets = r.layer()
	if _, report, err := r.handle(w); err != nil || report.Tests == nil || report.Tests.Files != 1 {
		t.Fatalf("%+v, %v", report.Tests, err)
	}
	if read < size/2 || hidden < size/int64(len(piece))-1 || most > 16<<20 {
		t.Errorf("%d bytes read, %d values hidden, %.0f MiB of memory at most", read, hidden, most/(1<<20))
	}
}

// A value with characters that XML and JSON escape is hidden as they write it, whole and where the file was cut in the middle of it.
func TestAnEscapedSecretIsHiddenInAReport(t *testing.T) {
	const secret = `test-only & <not> "a" 'secret' value`
	for _, form := range []string{
		`test-only &amp; &lt;not> "a" 'secret' value`, `test-only &amp; &lt;not&gt; &quot;a&quot; 'secret' value`, `test-only &amp; &lt;not&gt; &quot;a&quot; &apos;secret&apos; value`,
		`test-only &amp; &lt;not&gt; &#34;a&#34; &#39;secret&#39; value`, `test-only & <not> \"a\" 'secret' value`, `test-only \u0026 \u003cnot\u003e \"a\" 'secret' value`,
	} {
		for _, cut := range []int{0, 6} {
			r := &testsReader{}
			var err error
			if r.masker, err = mask.New(secret); err != nil {
				t.Fatal(err)
			}
			if r.escaped, err = escapedMaskers([]string{secret}); err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(r.masked(strings.NewReader("before "+form[:len(form)-cut]), cut > 0))
			if err != nil || !strings.HasPrefix(string(got), "before ") || strings.Contains(string(got), "test-only") || strings.Contains(string(got), "secret") {
				t.Errorf("%s, cut by %d: %q, %v", form, cut, got, err)
			}
		}
	}
	long := strings.Repeat(`<"&>`, mask.MaxValueBytes/4)
	many, err := escapedMaskers([]string{long, "plain-and-simple"})
	if err != nil || len(many) < 2 {
		t.Errorf("the longest value a Station takes: %d maskers, %v", len(many), err)
	}
	if none, err := escapedMaskers([]string{"plain-and-simple"}); err != nil || len(none) != 0 {
		t.Errorf("a value nothing escapes has %d maskers, %v", len(none), err)
	}
}
