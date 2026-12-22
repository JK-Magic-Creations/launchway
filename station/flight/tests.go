package flight

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/mask"
	"github.com/jk-magic-creations/launchway-kernel/station/reports/testresults"
)

// The test results of a step: the files its definition names under reports.tests are read once the step has ended, passed or failed, by the
// readers of station/reports/testresults. The server gets the counts and the tests that did not simply pass with the step's result, and the list of
// every test as one stored object of lines of JSON. What a report says never changes the step's outcome. A report is written by the customer's
// code: it is read within limits of size, number and time, and what cannot be read is said by the file's name.

const (
	// testsObject is the name of the object that holds the list of the tests, one line of JSON for each.
	testsObject = "tests"
	// maxReportFiles is the most files of test results read for a step; maxReportBytes is the most of one file that is read.
	maxReportFiles = 5000
	maxReportBytes = 32 << 20
	// maxTests and maxTestsBytes bound the stored list. The counts are of every test.
	maxTests      = 50000
	maxTestsBytes = 64 << 20
	// maxSentTests, maxSentBytes and maxSentMessage bound the tests sent with the result, and maxReportProblems the files it says could not be read.
	maxSentTests      = 500
	maxSentBytes      = 256 << 10
	maxSentMessage    = 600
	maxReportProblems = 20
	maxProblemBytes   = 300
	// reportsLimit is how long the reading of all files of a step may take.
	reportsLimit = 2 * time.Minute
)

// reportsWork are the files of results a step writes, by what they hold.
type reportsWork struct {
	Tests []string `json:"tests,omitempty"`
}

// testsResult is what the test result files of a step say.
type testsResult struct {
	Files      int   `json:"files"`
	Total      int   `json:"total"`
	Passed     int   `json:"passed"`
	Failed     int   `json:"failed"`
	Errored    int   `json:"errored"`
	Skipped    int   `json:"skipped"`
	Flaky      int   `json:"flaky"`
	DurationMs int64 `json:"duration_ms"`
	// Listed is how many tests the stored list holds; 0 when the server did not take it.
	Listed int `json:"listed"`
	// Unsuccessful are the tests that failed, could not run or passed only when tried again, as far as they fit.
	Unsuccessful []sentTest      `json:"unsuccessful,omitempty"`
	Problems     []reportProblem `json:"problems,omitempty"`
}

// sentTest is a test sent with the result.
type sentTest struct {
	Suite      string `json:"suite"`
	Name       string `json:"name"`
	File       string `json:"file,omitempty"`
	Variant    string `json:"variant,omitempty"`
	Status     string `json:"status"`
	DurationMs int64  `json:"duration_ms"`
	Message    string `json:"message,omitempty"`
}

// reportProblem is a file that could not be read, or not whole, and why.
type reportProblem struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// readTests reads the test result files of a step that ended and sends the list of its tests. It answers nil for a step that names none.
func (h *StepHandler) readTests(ctx context.Context, w agent.Work, workspace string, work stepWork, step *agent.Step) *testsResult {
	if len(work.Reports.Tests) == 0 {
		return nil
	}
	r := &testsReader{hide: func(s string) string { return s }}
	if err := r.read(ctx, h.logDir, workspace, work.Reports.Tests, step.Secrets, func(list *os.File) error {
		obj := h.objectsFor(w)
		if obj == nil {
			return errNoObjects
		}
		_, err := sendWhole(ctx, obj, limited(w, h.SendLimit), testsObject, "the list of tests", list)
		return err
	}); err != nil {
		h.logger().Warn("the list of the tests of a step was not kept", "step", work.Step, "error", masked(step, err))
		r.out.Listed = 0
	}
	return &r.out
}

var errNoObjects = errors.New("the Station has no way to send objects")

// testsReader adds up the files of a step.
type testsReader struct {
	masker   *mask.Masker
	hide     func(string) string
	out      testsResult
	list     *bufio.Writer
	listed   int64
	full     bool
	sentSize int
}

// read reads the files that match and gives the finished list to send.
func (r *testsReader) read(ctx context.Context, dir, workspace string, patterns, secrets []string, send func(*os.File) error) (err error) {
	if len(secrets) > 0 {
		if r.masker, err = mask.New(secrets...); err != nil {
			r.problem("", "The test results were not read: the secrets of the step cannot be hidden in them.")
			return err
		}
		r.hide = r.masker.Mask
	}
	tmp, err := os.CreateTemp(dir, testsList)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tmp.Close(), os.Remove(tmp.Name())) }()
	r.list = bufio.NewWriter(tmp)
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	files, err := filesOf(root, patterns, maxReportFiles)
	if errors.Is(err, errLimit) {
		r.problem("", "More than 5000 files match: only the first of them were read.")
	} else if err != nil {
		return err
	}
	within, cancel := context.WithTimeout(ctx, reportsLimit)
	defer cancel()
	for _, rel := range files {
		if within.Err() != nil {
			r.problem(rel, "This file and those after it were not read: reading the test results took more than two minutes.")
			break
		}
		if err = r.file(within, root, rel); err != nil {
			return err
		}
	}
	if err = r.list.Flush(); err != nil || r.out.Listed == 0 {
		return err
	}
	return send(tmp)
}

// file reads one file. Its error is one of the list; a file that is no report is a problem said with the result.
func (r *testsReader) file(ctx context.Context, root *os.Root, rel string) error {
	data, cut, err := readBounded(root, rel)
	if err != nil {
		r.problem(rel, "The file could not be read.")
		return nil
	}
	if r.masker != nil {
		data = []byte(r.hide(string(data))) // before it is parsed: a parser cuts long text, maybe in the middle of a value
	}
	rep, err := testresults.Parse(ctx, data, testresults.Limits{InputCut: cut})
	if err != nil {
		said := "The file is not a test report."
		if e := (*testresults.Error)(nil); errors.As(err, &e) {
			said = e.Message
		}
		r.problem(rel, said)
		return nil
	}
	r.out.Files++
	if rep.Warning != "" {
		r.problem(rel, rep.Warning)
	}
	r.out.Total += rep.Counts.Total
	r.out.Passed += rep.Counts.Passed
	r.out.Failed += rep.Counts.Failed
	r.out.Errored += rep.Counts.Errored
	r.out.Skipped += rep.Counts.Skipped
	r.out.Flaky += rep.Counts.Flaky
	r.out.DurationMs += max(rep.DurationMs, 0)
	for _, c := range rep.Cases {
		if err = r.test(c); err != nil {
			return err
		}
	}
	return nil
}

// test adds a test to the list, and to those sent with the result when it did not simply pass.
func (r *testsReader) test(c testresults.Case) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if r.masker != nil {
		// Once more on the text as it was meant: in the file a value may have been written with escapes.
		if raw, err = maskJSON(raw, r.hide); err != nil {
			return err
		}
		c = testresults.Case{}
		if err = json.Unmarshal(raw, &c); err != nil {
			return err
		}
	}
	if r.full = r.full || r.out.Listed >= maxTests || r.listed+int64(len(raw))+1 > maxTestsBytes; !r.full {
		if _, err = r.list.Write(append(raw, '\n')); err != nil {
			return err
		}
		r.listed += int64(len(raw)) + 1
		r.out.Listed++
	}
	if c.Status != testresults.Failed && c.Status != testresults.Errored && !c.Flaky {
		return nil
	}
	s := sentTest{Suite: c.Suite, Name: c.Name, File: c.File, Variant: c.Variant, Status: string(c.Status), DurationMs: c.DurationMs, Message: cutText(c.Message, maxSentMessage)}
	size := len(s.Suite) + len(s.Name) + len(s.File) + len(s.Variant) + len(s.Message) + 100
	if len(r.out.Unsuccessful) < maxSentTests && r.sentSize+size <= maxSentBytes {
		r.out.Unsuccessful = append(r.out.Unsuccessful, s)
		r.sentSize += size
	}
	return nil
}

func (r *testsReader) problem(rel, text string) {
	if len(r.out.Problems) < maxReportProblems {
		r.out.Problems = append(r.out.Problems, reportProblem{Path: r.hide(rel), Text: cutText(r.hide(text), maxProblemBytes)})
	}
}

// readBounded reads the start of a regular file of the workspace, and says whether there was more.
func readBounded(root *os.Root, rel string) (data []byte, cut bool, err error) {
	f, err := root.Open(rel)
	if err != nil {
		return nil, false, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if info, serr := f.Stat(); serr != nil || !info.Mode().IsRegular() {
		return nil, false, errors.Join(serr, os.ErrInvalid)
	}
	data, err = io.ReadAll(io.LimitReader(f, maxReportBytes+1))
	if len(data) > maxReportBytes {
		return data[:maxReportBytes], true, err
	}
	return data, false, err
}

// cutText cuts text to at most n bytes, between characters.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// maskJSON is the JSON with every text in it hidden as hide says.
func maskJSON(raw []byte, hide func(string) string) ([]byte, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return json.Marshal(maskValue(v, hide))
}

func maskValue(v any, hide func(string) string) any {
	switch x := v.(type) {
	case string:
		return hide(x)
	case []any:
		for i := range x {
			x[i] = maskValue(x[i], hide)
		}
	case map[string]any:
		for k := range x {
			x[k] = maskValue(x[k], hide)
		}
	}
	return v
}
