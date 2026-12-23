// Command shardtest plans and judges a test run split into shards; scripts/ci/shard-test.sh runs the shards.
//
//	shardtest plan DIR SHARDS TIMES      read DIR/list and write DIR/shard-N.run, the pattern of each shard
//	shardtest judge DIR PACKAGE SECONDS  read DIR/list and the logs, statuses and profiles of the shards, and print the report
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/sink"
	"github.com/jk-magic-creations/launchway-kernel/tools/shardtest/shard"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns the exit code: 0 for a plan written and for a run in which every test ran once and passed, 1 for a run that did
// not, 2 on a usage or read error.
func run(args []string, stdout, stderr io.Writer) int {
	out, errOut := sink.New(stdout), sink.New(stderr)
	code := 2
	var err error
	switch {
	case len(args) == 4 && args[0] == "plan":
		code, err = plan(args[1], args[2], args[3], out)
	case len(args) == 4 && args[0] == "judge":
		code, err = judge(args[1], args[2], args[3], out)
	default:
		errOut.Println("usage: shardtest plan DIR SHARDS TIMES | shardtest judge DIR PACKAGE SECONDS")
	}
	if err != nil {
		errOut.Println("shardtest:", err)
		code = 2
	}
	if out.Err() != nil || errOut.Err() != nil {
		return 1
	}
	return code
}

// listed are the tests the binary of the run lists.
func listed(dir *os.Root) (names []string, err error) {
	f, err := dir.Open("list")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return shard.Names(f)
}

func plan(path, shards, timesFile string, out *sink.Sink) (code int, err error) {
	n, err := strconv.Atoi(shards)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("the number of shards is not a positive number: %q", shards)
	}
	dir, err := os.OpenRoot(path)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	names, err := listed(dir)
	if err != nil {
		return 0, err
	}
	times, err := readTimes(timesFile)
	if err != nil {
		return 0, err
	}
	split := shard.Split(names, times, n)
	for i, tests := range split {
		if err = dir.WriteFile(fmt.Sprintf("shard-%d.run", i+1), []byte(shard.Pattern(tests)), 0o600); err != nil {
			return 0, err
		}
	}
	out.Printf("shardtest: %d tests in %d shards\n", len(names), len(split))
	return 0, nil
}

// readTimes reads the measured times; a package with none yet has an empty file or none.
func readTimes(path string) (times map[string]float64, err error) {
	f, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]float64{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return shard.Times(f)
}

// outcome is what the shards of a run did, put together.
type outcome struct {
	ran      []shard.Ran
	profiles []io.Reader
	wrong    []string
}

// gather reads the log, status and cover profile of each shard.
func gather(files fs.FS, plans []string, out *sink.Sink) (outcome, error) {
	var o outcome
	for _, p := range plans {
		id := strings.TrimSuffix(strings.TrimPrefix(p, "shard-"), ".run")
		log, err := fs.ReadFile(files, "log-"+id)
		if err != nil {
			return o, err
		}
		status, err := fs.ReadFile(files, "status-"+id)
		if err != nil {
			return o, fmt.Errorf("shard %s left no status: %w", id, err)
		}
		if s := strings.TrimSpace(string(status)); s != "0" {
			// The whole of what a failed shard printed: the failure, the race report, the panic.
			out.Printf("shardtest: shard %s ended with status %s\n%s\n", id, s, log)
			o.wrong = append(o.wrong, "shard "+id+" ended with status "+s)
		}
		o.ran = append(o.ran, shard.Results(string(log))...)
		profile, err := fs.ReadFile(files, "cover-"+id)
		if err != nil {
			o.wrong = append(o.wrong, "shard "+id+" wrote no cover profile")
			continue
		}
		o.profiles = append(o.profiles, strings.NewReader(string(profile)))
	}
	return o, nil
}

// times writes what each test took, in the form of the file the plan splits by.
func times(dir *os.Root, ran []shard.Ran) error {
	slices.SortStableFunc(ran, func(a, b shard.Ran) int { return strings.Compare(a.Name, b.Name) })
	var b strings.Builder
	for _, r := range ran {
		fmt.Fprintf(&b, "%s %.2f\n", r.Name, r.Seconds)
	}
	return dir.WriteFile("times", []byte(b.String()), 0o600)
}

// shardPlans are the files that say what each shard ran, in the order of their names.
func shardPlans(dir fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(dir, ".")
	var plans []string
	for _, e := range entries {
		if name := e.Name(); strings.HasPrefix(name, "shard-") && strings.HasSuffix(name, ".run") {
			plans = append(plans, name)
		}
	}
	return plans, err
}

func judge(path, pkg, seconds string, out *sink.Sink) (code int, err error) {
	dir, err := os.OpenRoot(path)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	names, err := listed(dir)
	if err != nil {
		return 0, err
	}
	plans, err := shardPlans(dir.FS())
	if err != nil || len(plans) == 0 {
		return 0, fmt.Errorf("there is no shard: %w", err)
	}
	o, err := gather(dir.FS(), plans, out)
	if err != nil {
		return 0, err
	}
	o.wrong = append(o.wrong, shard.Missed(names, o.ran)...)
	for _, r := range o.ran {
		if r.Outcome == "SKIP" {
			out.Println("shardtest: skipped: " + r.Name)
		}
	}
	if err = times(dir, o.ran); err != nil {
		return 0, err
	}
	if len(o.wrong) > 0 {
		for _, w := range o.wrong {
			out.Println("shardtest: " + w)
		}
		out.Printf("FAIL\t%s\t%ss\n", pkg, seconds)
		return 1, nil
	}
	percent, err := shard.Coverage(o.profiles)
	if err != nil {
		return 0, err
	}
	out.Printf("ok  \t%s\t%ss\tcoverage: %.1f%% of statements (%d tests in %d shards)\n", pkg, seconds, percent, len(names), len(plans))
	return 0, nil
}
