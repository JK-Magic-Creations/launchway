// Package check reads the output of `go test -cover` and refuses any
// package whose statement coverage is below the floor. The floor is one number
// for every package; there is no list of exceptions.
package check

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Floor is the least statement coverage, in percent, any package may have.
const Floor = 80.0

var coverageLine = regexp.MustCompile(`^(?:ok\s+|FAIL\s+)?(\S+)\s.*coverage: (\d+(?:\.\d+)?)% of statements`)

// Result is what a report held.
type Result struct {
	// Measured is the number of packages whose coverage was read.
	Measured int
	// Problems lists every package below the floor and every failed package or test.
	Problems []string
}

// Check reads a report and judges it against the floor.
func Check(r io.Reader, floor float64) (Result, error) {
	var res Result
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "FAIL") || strings.HasPrefix(line, "--- FAIL") {
			res.Problems = append(res.Problems, "failed: "+strings.TrimSpace(line))
		}
		match := coverageLine.FindStringSubmatch(line)
		if match == nil {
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
