// Package shard splits the tests of one test binary into shards that run side by side, and judges what the shards did: every
// test the binary lists ran in exactly one of them, each shard ended well, and their coverage joined is the package's.
package shard

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Names reads what a test binary prints for -test.list: the tests, fuzz targets and examples, one to a line. Benchmarks are
// left out, as a run of the tests leaves them out. An empty list is an error: a run of nothing proves nothing.
func Names(r io.Reader) ([]string, error) {
	var out []string
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		name := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Fuzz") || strings.HasPrefix(name, "Example") {
			out = append(out, name)
		}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("read the list of tests: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the test binary lists no test")
	}
	return out, nil
}

// Times reads measured times, one "NAME SECONDS" to a line; a line that starts with # is a comment.
func Times(r io.Reader) (map[string]float64, error) {
	out := map[string]float64{}
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		text := strings.TrimSpace(lines.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		name, value, ok := strings.Cut(text, " ")
		seconds, err := strconv.ParseFloat(value, 64)
		if !ok || err != nil || seconds < 0 {
			return nil, fmt.Errorf("not a line of times: %q", text)
		}
		out[name] = seconds
	}
	return out, lines.Err()
}

// Split deals the tests into at most n shards of about the same time: the longest first, each to the shard that has the least. A
// test with no measured time counts as one second. No shard is empty, and every test is in exactly one.
func Split(names []string, times map[string]float64, n int) [][]string {
	weight := func(name string) float64 {
		if s, ok := times[name]; ok {
			return s
		}
		return 1
	}
	order := slices.Clone(names)
	slices.SortStableFunc(order, func(a, b string) int { return cmp.Or(cmp.Compare(weight(b), weight(a)), cmp.Compare(a, b)) })
	shards := make([][]string, max(1, min(n, len(order))))
	loads := make([]float64, len(shards))
	for _, name := range order {
		i := 0
		for j := range loads {
			if loads[j] < loads[i] {
				i = j
			}
		}
		shards[i] = append(shards[i], name)
		loads[i] += weight(name) + 0.001
	}
	return shards
}

// Pattern is the -test.run pattern that runs exactly the tests of one shard.
func Pattern(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = regexp.QuoteMeta(name)
	}
	return "^(" + strings.Join(quoted, "|") + ")$"
}

// Ran is what one top-level test of a shard did.
type Ran struct {
	Name    string
	Outcome string // PASS, FAIL or SKIP
	Seconds float64
}

// Results reads the lines a verbose run prints when a top-level test ends. A subtest's name holds a slash and is left out. The
// line is looked for anywhere, since what a server under test logs may come before it on the same line.
func Results(log string) []Ran {
	ended := regexp.MustCompile(`--- (PASS|FAIL|SKIP): ((?:Test|Fuzz|Example)[^ /]*) \(([0-9.]+)s\)`)
	var out []Ran
	for _, m := range ended.FindAllStringSubmatch(log, -1) {
		seconds, err := strconv.ParseFloat(m[3], 64)
		if err != nil {
			seconds = 0
		}
		out = append(out, Ran{Name: m[2], Outcome: m[1], Seconds: seconds})
	}
	return out
}

// Missed says what is wrong with what ran, against what the binary lists: a test that no shard ran, one that ran twice, one the
// binary does not list, and one that failed.
func Missed(names []string, ran []Ran) []string {
	times := map[string]int{}
	var out []string
	for _, r := range ran {
		times[r.Name]++
		if r.Outcome == "FAIL" {
			out = append(out, r.Name+" failed")
		}
	}
	listed := map[string]bool{}
	for _, name := range names {
		listed[name] = true
		switch n := times[name]; {
		case n == 0:
			out = append(out, name+" is listed and no shard ran it to its end")
		case n > 1:
			out = append(out, fmt.Sprintf("%s ran %d times", name, n))
		}
	}
	for name := range times {
		if !listed[name] {
			out = append(out, name+" ran and the binary does not list it")
		}
	}
	slices.Sort(out)
	return out
}

// Coverage joins cover profiles of one build and returns the share of statements that any of them ran, in percent.
func Coverage(profiles []io.Reader) (float64, error) {
	statements, hit := map[string]int{}, map[string]bool{}
	for _, p := range profiles {
		lines := bufio.NewScanner(p)
		for lines.Scan() {
			text := lines.Text()
			if strings.HasPrefix(text, "mode:") {
				continue
			}
			fields := strings.Fields(text)
			if len(fields) != 3 {
				return 0, fmt.Errorf("not a line of a cover profile: %q", text)
			}
			n, nerr := strconv.Atoi(fields[1])
			count, cerr := strconv.Atoi(fields[2])
			if nerr != nil || cerr != nil {
				return 0, fmt.Errorf("not a line of a cover profile: %q", text)
			}
			statements[fields[0]] = n
			hit[fields[0]] = hit[fields[0]] || count > 0
		}
		if err := lines.Err(); err != nil {
			return 0, fmt.Errorf("read a cover profile: %w", err)
		}
	}
	all, run := 0, 0
	for block, n := range statements {
		all += n
		if hit[block] {
			run += n
		}
	}
	if all == 0 {
		return 0, fmt.Errorf("the cover profiles hold no statement")
	}
	return 100 * float64(run) / float64(all), nil
}
