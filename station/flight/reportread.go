package flight

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/reports/testresults"
)

// A test report is read in a process of its own. A report is written by the code of a customer, and the readers of testresults hold
// it whole: a file made for it, or only a very large one, can take many times its size in memory. In the Station's own process that would end
// every other step the Station runs. Here it ends one short-lived process, and the report is said to need too much memory.
//
// The Station streams the file to the process, with the secrets of the step hidden on the way, and never holds
// it whole. The tests come back one line of JSON each and are never held together either.

// ReportCommand is the word that has the Station's program read one report: ServeReport is what runs then.
const ReportCommand = "read-report"

const (
	// maxReportLine is the longest line the process may write: a test with more in its steps is told without them.
	maxReportLine = 1 << 20
	// reportLimit is how long one report may take, its way to the process included; the readers have a shorter limit of their own.
	reportLimit = 30 * time.Second
	// memoryLook is how often the process looks at its memory.
	memoryLook = 2 * time.Millisecond

	exitRead    = 0
	exitNotRead = 1
	exitTooMuch = 3
)

// ReportSize says how large a file is, and whether it is only the start of a larger one.
type ReportSize struct {
	Bytes int64
	Cut   bool
}

// ReportSummary is what a report says of all its tests.
type ReportSummary struct {
	Counts     testresults.Counts `json:"counts"`
	DurationMs int64              `json:"duration_ms"`
	Warning    string             `json:"warning,omitempty"`
	// Refused is why the file is no report, or could not be read as one.
	Refused string `json:"refused,omitempty"`
}

// ReportReader reads a report and gives the time of each package it names to packages, and then each of its tests to each. A file that cannot be read as a report is a ReportSummary that says so in Refused; an
// error is one of each, or of the context.
type ReportReader func(ctx context.Context, in io.Reader, o ReportSize, packages func(testresults.PackageTime), each func(testresults.Case) error) (ReportSummary, error)

// ReadReportHere is the ReportReader that reads in this process.
func ReadReportHere(ctx context.Context, in io.Reader, o ReportSize, packages func(testresults.PackageTime), each func(testresults.Case) error) (ReportSummary, error) {
	data := bytes.NewBuffer(make([]byte, 0, o.Bytes+bytes.MinRead))
	if _, err := data.ReadFrom(in); err != nil {
		return ReportSummary{Refused: "The file could not be read."}, ctx.Err()
	}
	rep, err := testresults.Parse(ctx, data.Bytes(), testresults.Limits{InputCut: o.Cut})
	if err != nil {
		said := ReportSummary{Refused: "The file is not a test report."}
		if e := (*testresults.Error)(nil); errors.As(err, &e) {
			said.Refused = e.Message
		}
		return said, ctx.Err()
	}
	for _, p := range rep.Packages {
		packages(p)
	}
	for i := range rep.Cases {
		if err = each(rep.Cases[i]); err != nil {
			return ReportSummary{}, err
		}
		rep.Cases[i] = testresults.Case{}
	}
	return ReportSummary{Counts: rep.Counts, DurationMs: rep.DurationMs, Warning: rep.Warning}, nil
}

// reportLine is one line the process writes: the time of a package, a test, or at the end what the report says of all of them.
type reportLine struct {
	Package *testresults.PackageTime `json:"package,omitempty"`
	Test    *testresults.Case        `json:"test,omitempty"`
	End     *ReportSummary           `json:"end,omitempty"`
}

// RunReport runs the Station's own program with the arguments, its input and its output, for no longer than the time given, and says how it exited. It
// is made in the program's main package, which alone may start a process whose bytes are streamed.
type RunReport func(ctx context.Context, args []string, in io.Reader, out io.Writer, within time.Duration) (exit int, err error)

// ReportProcess reads each report in a process of its own.
type ReportProcess struct {
	Run RunReport
	// MemoryBytes is the most memory the process may have.
	MemoryBytes int64
}

// Read is a ReportReader.
func (p ReportProcess) Read(ctx context.Context, in io.Reader, o ReportSize, packages func(testresults.PackageTime), each func(testresults.Case) error) (ReportSummary, error) {
	out := &reportLines{packages: packages, each: each}
	exit, err := p.Run(ctx, []string{ReportCommand, strconv.FormatInt(p.MemoryBytes, 10), strconv.FormatInt(o.Bytes, 10), strconv.FormatBool(o.Cut)}, in, out, reportLimit)
	switch {
	case ctx.Err() != nil:
		return ReportSummary{}, ctx.Err()
	case out.failed != nil:
		return ReportSummary{}, out.failed
	case err == nil && exit == exitRead && out.end != nil:
		return *out.end, nil
	case exit == exitTooMuch:
		return ReportSummary{Refused: fmt.Sprintf("The file needs more than the %d MiB of memory the Station gives to the reading of a report (--reports-file-mib gives more).", p.MemoryBytes>>20)}, nil
	default:
		return ReportSummary{Refused: "The file could not be read as a report: its reading was ended."}, nil
	}
}

// reportLines takes the lines the process writes, whole, and gives on the tests.
type reportLines struct {
	packages func(testresults.PackageTime)
	each     func(testresults.Case) error
	rest     []byte
	end      *ReportSummary
	failed   error
}

var errReportLine = errors.New("flight: a line is too long or is not one of a report")

// Write takes the next bytes.
func (l *reportLines) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			if len(l.rest)+len(p) > maxReportLine {
				return 0, errReportLine
			}
			l.rest = append(l.rest, p...)
			break
		}
		whole := p[:i]
		if len(l.rest) > 0 {
			l.rest = append(l.rest, whole...)
			whole = l.rest
		}
		if err := l.take(whole); err != nil {
			return 0, err
		}
		l.rest, p = l.rest[:0], p[i+1:]
	}
	return n, nil
}

func (l *reportLines) take(raw []byte) error {
	var got reportLine
	if len(raw) > maxReportLine || json.Unmarshal(raw, &got) != nil {
		return errReportLine
	}
	if got.End != nil {
		l.end = got.End
	}
	if got.Package != nil {
		l.packages(*got.Package)
	}
	if got.Test != nil {
		l.failed = l.each(*got.Test)
	}
	return l.failed
}

// ServeReport is the process: it reads one report from in and writes its tests to out. args are those ReportProcess gives it, and exit ends the program at
// once. The answer is the program's exit code.
func ServeReport(ctx context.Context, args []string, in io.Reader, out io.Writer, pacer wait.Pacer, exit func(int)) int {
	if len(args) != 3 {
		return exitNotRead
	}
	memory, merr := strconv.ParseInt(args[0], 10, 64)
	size, serr := strconv.ParseInt(args[1], 10, 64)
	cut, cerr := strconv.ParseBool(args[2])
	if errors.Join(merr, serr, cerr) != nil || memory <= 0 || size < 0 || size > memory {
		return exitNotRead
	}
	debug.SetMemoryLimit(memory - memory/8) // the collector works harder from here on, before the end at memory
	watched, stop := context.WithCancel(ctx)
	watcher := spawn.Go(watched, "the memory of the reader", func(c context.Context) error { return watchMemory(c, memory, pacer, exit) })
	code := serveReport(ctx, in, out, ReportSize{Bytes: size, Cut: cut})
	stop()
	if err := watcher.Wait(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return exitNotRead
	}
	return code
}

// serveReport reads the report and writes the lines.
func serveReport(ctx context.Context, in io.Reader, out io.Writer, o ReportSize) int {
	buffered := bufio.NewWriter(out)
	var failed error
	packages := func(p testresults.PackageTime) {
		failed = errors.Join(failed, writeLine(buffered, reportLine{Package: &p}))
	}
	end, err := ReadReportHere(ctx, in, o, packages, func(c testresults.Case) error { return writeLine(buffered, reportLine{Test: &c}) })
	if err != nil || failed != nil {
		return exitNotRead
	}
	if writeLine(buffered, reportLine{End: &end}) != nil || buffered.Flush() != nil {
		return exitNotRead
	}
	return exitRead
}

// writeLine writes a line, without the steps of a test when they make it too long.
func writeLine(w io.Writer, l reportLine) error {
	raw, err := json.Marshal(l)
	if err == nil && len(raw) > maxReportLine && l.Test != nil {
		short := *l.Test
		short.Steps, short.Attachments = nil, nil
		raw, err = json.Marshal(reportLine{Test: &short})
	}
	if err != nil {
		return err
	}
	_, err = w.Write(append(raw, '\n'))
	return err
}

// watchMemory ends the process when it has more than memory. The runtime counts memory when it is taken, before it is written to, so what is too
// much is seen before the machine has given it.
func watchMemory(ctx context.Context, memory int64, pacer wait.Pacer, exit func(int)) error {
	have := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	err := wait.EveryOn(ctx, pacer, memoryLook, func(context.Context) {
		metrics.Read(have)
		if used := have[0].Value.Uint64() - have[1].Value.Uint64(); memory < 0 || used > uint64(memory) {
			exit(exitTooMuch)
		}
	})
	if ctx.Err() == nil {
		exit(exitNotRead) // nobody would look at the memory
	}
	return err
}
