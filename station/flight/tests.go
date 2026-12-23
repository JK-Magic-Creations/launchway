package flight

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/mask"
	"github.com/jk-magic-creations/launchway-kernel/station/reports/testresults"
)

// The test results of a step: the files its definition names under reports.tests are read once the step has ended, passed or failed, by the
// readers of station/reports/testresults. The server gets the counts and the tests that did not simply pass with the step's result, and the list of
// every test as one stored object of lines of JSON. What a report says never changes the step's outcome. A report is written by the customer's
// code: it is read within limits of size, number and time, one step's at a time, streamed through the masker to the reader the Station was given
// (a process of its own, so that no file can take the Station's memory), and what cannot be read is said by the file's name.

// ReportLimits is how much of the test reports of one attempt of a step is read.
type ReportLimits struct {
	Files      int
	FileBytes  int64
	TotalBytes int64
}

// DefaultReportLimits is what an operator who says nothing gets.
func DefaultReportLimits() ReportLimits {
	return ReportLimits{Files: 5000, FileBytes: 20 << 20, TotalBytes: 100 << 20}
}

const (
	// testsObject is the name of the object that holds the list of the tests, one line of JSON for each.
	testsObject = "tests"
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

// readTests reads the test result files of a step that ended and sends the list of its tests, and says how long the items of a part of a divided step
// took. It answers nil for a step that names none, and for a part that did not run.
func (h *StepHandler) readTests(ctx context.Context, w agent.Work, workspace string, work stepWork, step *agent.Step, part *share) (*testsResult, []int64) {
	// A part that was given no items did not run: a file of results in its workspace is not of this run.
	if len(work.Reports.Tests) == 0 || part != nil && len(part.items) == 0 {
		return nil, nil
	}
	select { // one step's reports at a time: each is allowed the memory of a reader
	case h.reading <- struct{}{}:
		defer func() { <-h.reading }()
	case <-ctx.Done():
		return &testsResult{Problems: []reportProblem{{Text: "The test results were not read: the step was over before its turn to have them read came."}}}, nil
	}
	r := &testsReader{times: timerOf(part), hide: func(s string) string { return s }, parse: h.ReadReport, limits: h.Reports, left: h.Reports.TotalBytes}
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
	return &r.out, r.times.taken()
}

var errNoObjects = errors.New("the Station has no way to send objects")

// testsReader adds up the files of a step.
type testsReader struct {
	masker   *mask.Masker
	escaped  []*mask.Masker // of the secrets as a file writes them with escapes
	hide     func(string) string
	parse    ReportReader
	limits   ReportLimits
	left     int64 // of limits.TotalBytes
	out      testsResult
	list     *bufio.Writer
	stored   *os.File // what list writes to
	listed   int64
	full     bool
	sentSize int
	times    *itemTimer
}

// read reads the files that match and gives the finished list to send.
func (r *testsReader) read(ctx context.Context, dir, workspace string, patterns, secrets []string, send func(*os.File) error) (err error) {
	if len(secrets) > 0 {
		if r.masker, err = mask.New(secrets...); err != nil {
			r.problem("", "The test results were not read: the secrets of the step cannot be hidden in them.")
			return err
		}
		r.hide = r.masker.Mask
		if r.escaped, err = escapedMaskers(secrets); err != nil {
			r.problem("", "The test results were not read: the secrets of the step cannot be hidden in them.")
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, testsList)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tmp.Close(), os.Remove(tmp.Name())) }()
	r.stored, r.list = tmp, bufio.NewWriter(tmp)
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	files, err := filesOf(root, patterns, int64(r.limits.Files))
	if errors.Is(err, errLimit) {
		r.problem("", fmt.Sprintf("More than %d files match: only the first of them were read (--reports-files).", r.limits.Files))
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
		if r.left <= 0 {
			r.problem(rel, fmt.Sprintf("This file and those after it were not read: the reports of the step have more than %d MiB together (--reports-total-mib).", r.limits.TotalBytes>>20))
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

// file reads one file. Its error is one of the list, or of the context; a file that is no report is a problem said with the result.
func (r *testsReader) file(ctx context.Context, root *os.Root, rel string) error {
	f, size, ok := openReport(root, rel)
	if !ok {
		r.problem(rel, "The file could not be read.")
		return nil
	}
	most := min(r.limits.FileBytes, r.left)
	o := ReportSize{Bytes: min(size, most), Cut: size > most}
	r.left -= o.Bytes
	in := io.LimitReader(f, o.Bytes)
	if r.masker != nil {
		in = r.masked(in, o.Cut) // before it is parsed: a parser cuts long text, maybe in the middle of a value
	}
	before := *r
	r.times.next()
	rep, err := r.parse(ctx, in, o, r.times.packageTime, func(c testresults.Case) error {
		r.times.test(c)
		return r.test(c)
	})
	if err = errors.Join(err, f.Close()); err != nil || rep.Refused != "" {
		// The reader ended before the counts: the tests it had given are taken back, since a result that names more than it counts is refused whole.
		if berr := r.backTo(before); berr != nil {
			return errors.Join(err, berr)
		}
	}
	if err != nil && ctx.Err() != nil {
		rep, err = ReportSummary{Refused: "The file was not read: the time for the test results of the step was over."}, nil
	}
	if err != nil {
		return err
	}
	if rep.Refused != "" {
		r.problem(rel, rep.Refused)
		return nil
	}
	r.times.keep()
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
	return nil
}

// backTo takes back what a file added to the result and to the list.
func (r *testsReader) backTo(before testsReader) error {
	r.out, r.listed, r.full, r.sentSize = before.out, before.listed, before.full, before.sentSize
	if err := r.list.Flush(); err != nil {
		return err
	}
	if err := r.stored.Truncate(r.listed); err != nil {
		return err
	}
	_, err := r.stored.Seek(r.listed, io.SeekStart)
	return err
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

// masked is a file with the secrets of the step hidden, as they are and as the writers of reports escape them.
func (r *testsReader) masked(in io.Reader, cut bool) io.Reader {
	in = newMasked(in, r.masker, cut)
	for _, m := range r.escaped {
		in = newMasked(in, m, cut)
	}
	return in
}

// escapedMaskers hide the secrets as XML and JSON write them. They are for the file alone, whose cut may fall in the middle of such a value; the text a
// reader made of it is hidden once more without its escapes.
func escapedMaskers(secrets []string) ([]*mask.Masker, error) {
	var forms []string
	for _, s := range secrets {
		if !mask.Maskable(s) {
			continue
		}
		for _, form := range escapedForms(s) {
			if form != s && !slices.Contains(forms, form) {
				forms = append(forms, form)
			}
		}
	}
	var out []*mask.Masker
	var some []string
	size := 0
	add := func() error {
		m, err := mask.New(some...)
		if err == nil {
			out, some, size = append(out, m), nil, 0
		}
		return err
	}
	for _, form := range forms {
		for piece := range slices.Chunk([]byte(form), mask.MaxValueBytes) { // a form is longer than its value: a very long one is hidden in pieces
			if size += len(piece); len(some) == mask.MaxValues || size > mask.MaxTotalBytes {
				if err := add(); err != nil {
					return nil, err
				}
				size = len(piece)
			}
			some = append(some, string(piece))
		}
	}
	if len(some) == 0 {
		return out, nil
	}
	return out, add()
}

// escapedForms are the ways the writers of reports escape a value: XML text and attributes, with names or with numbers, and JSON strings.
func escapedForms(s string) []string {
	text := strings.NewReplacer("&", "&amp;", "<", "&lt;")
	more := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	attribute := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	named := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	numbered := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&#34;", "'", "&#39;")
	hexed := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;")
	forms := []string{text.Replace(s), more.Replace(s), attribute.Replace(s), named.Replace(s), numbered.Replace(s), hexed.Replace(s)}
	for _, html := range []bool{false, true} {
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(html)
		if e.Encode(s) == nil {
			forms = append(forms, strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(b.String()), `"`), `"`))
		}
	}
	return forms
}

// openReport opens a regular file of the workspace and says how large it is. ok is false for one that is no regular file or cannot be opened.
func openReport(root *os.Root, rel string) (f *os.File, size int64, ok bool) {
	f, err := root.Open(rel)
	if err != nil {
		return nil, 0, false
	}
	info, err := f.Stat()
	if err == nil && info.Mode().IsRegular() {
		return f, info.Size(), true
	}
	return nil, 0, errors.Join(err, os.ErrInvalid, f.Close()) == nil // never: it is not a file to read
}

// maskedReader gives what in has with the secrets hidden, and holds no more than a piece of it.
type maskedReader struct {
	in    io.Reader
	mask  *mask.Writer
	piece []byte
	ready bytes.Buffer
	cut   bool
	err   error
}

func newMasked(in io.Reader, m *mask.Masker, cut bool) *maskedReader {
	r := &maskedReader{in: in, piece: make([]byte, 64<<10), cut: cut}
	r.mask = m.Writer(&r.ready)
	return r
}

// Read gives the next bytes that are known to be no part of a secret.
func (r *maskedReader) Read(p []byte) (int, error) {
	for r.ready.Len() == 0 {
		if r.err != nil {
			return 0, r.err
		}
		var n int
		n, r.err = r.in.Read(r.piece)
		if _, err := r.mask.Write(r.piece[:n]); err != nil {
			return 0, err
		}
		if r.err == nil {
			continue
		}
		end := r.mask.Flush
		if r.cut {
			end = r.mask.FlushTruncated // the cut may be in the middle of a value
		}
		if err := end(); err != nil {
			return 0, err
		}
	}
	return r.ready.Read(p)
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
