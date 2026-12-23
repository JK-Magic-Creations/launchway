package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/reports/testresults"
)

// noPackages is for a test that does not look at the times of the packages.
func noPackages(testresults.PackageTime) {}

// moduleRoot is the root of the repository, seen from this package.
const moduleRoot = "../.."

// chartLimit finds the limit of the memory in the values of the chart.
var chartLimit = regexp.MustCompile(`(?m)^resources:\n.*\n  limits: \{.*memory: (\d+)Mi\}`)

// chartMemoryMiB is the memory the chart gives the Station's container, which it shares with the process that reads a report.
func chartMemoryMiB(t *testing.T) int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "deploy", "chart", "charts", "station", "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	found := chartLimit.FindSubmatch(raw)
	if found == nil {
		t.Fatal("the chart's values name no limit of the Station's memory")
	}
	n, err := strconv.Atoi(string(found[1]))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// readerOf is the reader the Station uses with its default flags, by the program built from this source.
func readerOf(t *testing.T) (p flight.ReportProcess, fileBytes int64) {
	t.Helper()
	program := filepath.Join(t.TempDir(), "station")
	env := []string{}
	for _, name := range []string{"PATH", "HOME", "TMPDIR", "GOCACHE", "GOMODCACHE", "GOPATH", "GOPROXY", "GOFLAGS", "GOTMPDIR"} {
		if v, ok := lookupEnv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	res, err := proc.Run(t.Context(), proc.Command{Program: "go", Args: []string{"build", "-buildvcs=false", "-o", program, "./cmd/station"}, Env: env, Dir: moduleRoot, Timeout: 5 * time.Minute})
	if err != nil {
		t.Fatalf("building the Station: %v\n%s", err, res.Stderr)
	}
	fileBytes = flight.DefaultReportLimits().FileBytes
	return flight.ReportProcess{Run: reportRunner{program}.run, MemoryBytes: readerMemory(int(fileBytes >> 20))}, fileBytes
}

// repeated gives head, then piece again and again, to n bytes in all.
type repeated struct {
	next, piece []byte
	left        int64
}

func (r *repeated) Read(p []byte) (int, error) {
	if r.left == 0 {
		return 0, io.EOF
	}
	if len(r.next) == 0 {
		r.next = r.piece
	}
	n := copy(p[:min(int64(len(p)), r.left)], r.next)
	r.next, r.left = r.next[n:], r.left-int64(n)
	return n, nil
}

// peakOf is the most memory any process this one started has had, in MiB; zero when there is none now.
func peakOf(t *testing.T) (peak int) {
	t.Helper()
	procfs := os.DirFS("/proc")
	tasks, err := fs.Glob(procfs, "self/task/*/children")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		pids, err := fs.ReadFile(procfs, task)
		if err != nil {
			continue // a thread that has ended
		}
		for _, pid := range strings.Fields(string(pids)) {
			if status, err := fs.ReadFile(procfs, pid+"/status"); err == nil {
				peak = max(peak, peakIn(t, string(status)))
			}
		}
	}
	return peak
}

// peakIn is the most memory the status of a process says it has had, in MiB.
func peakIn(t *testing.T, status string) int {
	t.Helper()
	for l := range strings.Lines(status) {
		if rest, ok := strings.CutPrefix(l, "VmHWM:"); ok {
			kib, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(rest), " kB"))
			if err != nil {
				t.Fatal(err)
			}
			return kib >> 10
		}
	}
	return 0
}

// held is the memory this process needs of the machine, in MiB: what is garbage at that moment is collected and given back first, since how much
// of it there is depends on the number of processors and on the race detector, and not on the size of the file.
func held() int {
	debug.FreeOSMemory()
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(s)
	return int((s[0].Value.Uint64() - s[1].Value.Uint64()) >> 20)
}

// A report as large as the Station reads is read within the memory the chart gives the Station, which the process that reads it shares: what the
// Station itself takes for it does not grow with the file.
func TestAReportOfFullSizeFitsTheMemoryOfTheChart(t *testing.T) {
	p, size := readerOf(t)
	const station = 64 // what is left for the Station itself, in MiB
	if most := int(p.MemoryBytes>>20) + station; most > chartMemoryMiB(t) {
		t.Fatalf("the reading of a report and the Station may have %d MiB, and the chart gives %d", most, chartMemoryMiB(t))
	}
	head := []byte(`<testsuite name="s">`)
	one := []byte(`<testcase classname="pkg" name="reads" time="0.5"><failure message="want 200, got 500">` + strings.Repeat("a line of a trace\n", 100) + `</failure></testcase>`)
	before, tests, child, own := held(), 0, 0, 0
	got, err := p.Read(t.Context(), &repeated{next: head, piece: one, left: size}, flight.ReportSize{Bytes: size, Cut: true}, noPackages, func(testresults.Case) error {
		if tests%1000 == 0 {
			child, own = max(child, peakOf(t)), max(own, held()-before)
		}
		tests++
		return nil
	})
	if want := int(size) / (len(one) + 1); err != nil || got.Refused != "" || got.Counts.Failed < want-1 || tests < want-1 {
		t.Fatalf("%d tests, %+v, %v: want %d", tests, got, err, want)
	}
	t.Logf("the reader had %d MiB, the Station %d MiB more", child, own)
	if child == 0 || child > int(p.MemoryBytes>>20)+24 || own > 32 { // 24: the program itself, which the runtime does not count
		t.Errorf("the reader had %d MiB of %d, the Station %d MiB more", child, p.MemoryBytes>>20, own)
	}
}

// A file made to take the memory of its reader ends that reader and nothing else, and is said to need too much; one that is a single endless piece
// is read, or refused, within the same memory.
func TestAFileMadeToFillTheMemoryEndsItsReaderAlone(t *testing.T) {
	p, size := readerOf(t)
	for name, c := range map[string]struct {
		head, piece string
		tooMuch     bool
	}{
		"an endless attribute":     {`<testsuite name="s"><testcase name="`, "a", false},
		"an endless element":       {`<testsuite name="s"><testcase name="a"><failure>`, "a", false},
		"an element of attributes": {`<testsuite name="s"><testcase `, `a="" `, true},
		"a list of empty objects":  {`{"stats":{"suites":1},"results":[{"suites":[{"tests":[`, `{},`, false},
	} {
		t.Run(name, func(t *testing.T) {
			before := held()
			got, err := p.Read(t.Context(), &repeated{next: []byte(c.head), piece: bytes.Repeat([]byte(c.piece), 4096), left: size}, flight.ReportSize{Bytes: size}, noPackages, func(testresults.Case) error { return nil })
			if err != nil || got.Refused == "" && c.tooMuch {
				t.Errorf("%+v, %v", got, err)
			}
			t.Logf("%+v", got)
			if c.tooMuch && !strings.Contains(got.Refused, fmt.Sprintf("more than the %d MiB of memory", p.MemoryBytes>>20)) {
				t.Errorf("it is said %q", got.Refused)
			}
			if own := held() - before; own > 32 {
				t.Errorf("the Station has %d MiB more", own)
			}
		})
	}
}

// The word of the reader is no command for people: without what the Station gives it, it does nothing.
func TestTheReaderRefusesOtherArguments(t *testing.T) {
	for _, args := range [][]string{{}, {"1"}, {"x", "1", "true"}, {"100", "200", "true"}, {"0", "0", "true"}, {"100", "1", "perhaps"}} {
		if code := flight.ServeReport(context.Background(), args, strings.NewReader(""), io.Discard, nil, nil); code == 0 {
			t.Errorf("%q: want a refusal", args)
		}
	}
}
