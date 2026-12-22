package coverage

import (
	"slices"
	"strconv"
	"strings"
)

// Among counts, of the given line numbers, those the report says code is on
// (Total) and those of them a test ran (Covered): the coverage of a change,
// when lines are the ones it added or altered. Order and repeats do not
// matter. See LinesCut.
func (f File) Among(lines []int64) Counter {
	sorted := slices.Clone(lines)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	ran := among(sorted, f.CoveredLines)
	return Counter{Covered: ran, Total: ran + among(sorted, f.MissedLines)}
}

// among counts the sorted lines that fall in the ranges ("1-5,9").
func among(sorted []int64, ranges string) int64 {
	var n int64
	for piece := range strings.SplitSeq(ranges, ",") {
		from, to, ok := bounds(piece)
		if !ok {
			continue
		}
		start, _ := slices.BinarySearch(sorted, from)
		end, found := slices.BinarySearch(sorted, to)
		if found {
			end++
		}
		n += int64(max(end-start, 0))
	}
	return n
}

// bounds reads "9" or "1-5".
func bounds(piece string) (from, to int64, ok bool) {
	first, last, isRange := strings.Cut(piece, "-")
	if !isRange {
		last = first
	}
	from, errFrom := strconv.ParseInt(first, 10, 64)
	to, errTo := strconv.ParseInt(last, 10, 64)
	return from, to, errFrom == nil && errTo == nil
}
