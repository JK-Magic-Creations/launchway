package coverage

import (
	"fmt"
	"strings"
	"testing"
)

func TestTheCoverageOfChangedLinesIsCounted(t *testing.T) {
	r := mustParse(t, "SF:a.go\nDA:1,1\nDA:2,1\nDA:3,0\nDA:5,0\nDA:9,4\nend_of_record\n", Limits{})
	f := r.Files[0]
	// Line 4 and line 100 have no code; a line given twice counts once.
	if got := f.Among([]int64{9, 2, 3, 4, 5, 3, 100}); got != c(2, 4) {
		t.Errorf("among = %+v", got)
	}
	if got := f.Among(nil); got != c(0, 0) {
		t.Errorf("among nothing = %+v", got)
	}
	if f.LinesCut {
		t.Error("a short list is marked cut")
	}
}

func TestACutListOfLinesSaysSo(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("SF:a.go\n")
	for n := 1; n < 20000; n += 2 {
		fmt.Fprintf(&sb, "DA:%d,0\n", n)
	}
	sb.WriteString("end_of_record\n")
	f := mustParse(t, sb.String(), Limits{}).Files[0]
	if !f.LinesCut {
		t.Fatalf("%d bytes of missed lines, not marked cut", len(f.MissedLines))
	}
	if got := f.Among([]int64{1, 19999}); got != c(0, 1) {
		t.Errorf("among = %+v, the line past the cut is unknown", got)
	}
}
