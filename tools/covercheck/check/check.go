// Package check reads the output of `go test -cover` and refuses any
// package whose statement coverage is below the floor, which quality/rules.json states. The floor is
// one number for every package; there is no list of exceptions.
package check

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// FloorFromRules reads the coverage floor, in percent, from the rules file (quality/rules.json). It is the
// least statement coverage any package may have, one number for every package.
func FloorFromRules(r io.Reader) (float64, error) {
	var rules struct {
		CoverageFloor float64 `json:"coverage_floor"`
	}
	if err := json.NewDecoder(r).Decode(&rules); err != nil {
		return 0, fmt.Errorf("read the rules file: %w", err)
	}
	if rules.CoverageFloor <= 0 || rules.CoverageFloor > 100 {
		return 0, fmt.Errorf("the rules file holds no coverage floor between 0 and 100")
	}
	return rules.CoverageFloor, nil
}

func coverageLine() *regexp.Regexp {
	return regexp.MustCompile(`^(?:ok\s+|FAIL\s+)?(\S+)\s.*coverage: (\d+(?:\.\d+)?)% of statements`)
}

// Result is what a report held.
type Result struct {
	// Measured is the number of packages whose coverage was read.
	Measured int
	// Problems lists every package below the floor and every failed package or test.
	Problems []string
}

// Check reads a report and judges it against the floor. A package whose path ends with one of the generated directories
// (the output directories of sqlc, which hold generated files only and are exercised by the tests of their callers) is not
// judged.
func Check(r io.Reader, floor float64, generated ...string) (Result, error) {
	var res Result
	pattern := coverageLine()
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "FAIL") || strings.HasPrefix(line, "--- FAIL") {
			res.Problems = append(res.Problems, "failed: "+strings.TrimSpace(line))
		}
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			if f := strings.Fields(line); len(f) >= 3 && f[0] == "ok" && !strings.Contains(line, "coverage:") {
				res.Problems = append(res.Problems, f[1]+": its tests passed but printed no coverage line (a test main that skips the run?)")
			}
			continue
		}
		if slices.ContainsFunc(generated, func(g string) bool { return strings.HasSuffix(match[1], "/"+g) }) {
			continue
		}
		percent, err := strconv.ParseFloat(match[2], 64)
		if err != nil {
			return res, fmt.Errorf("read coverage of %s: %w", match[1], err)
		}
		res.Measured++
		if percent < floor {
			res.Problems = append(res.Problems, fmt.Sprintf("%s: coverage %.1f%% is below the floor of %.0f%%", match[1], percent, floor))
		}
	}
	if err := scanner.Err(); err != nil {
		return res, fmt.Errorf("read report: %w", err)
	}
	if res.Measured == 0 {
		res.Problems = append(res.Problems, "the report holds no coverage at all: a check that sees nothing passes nothing")
	}
	return res, nil
}
