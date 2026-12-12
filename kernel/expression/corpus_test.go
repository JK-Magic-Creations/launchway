package expression

import (
	"errors"
	"flag"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var updateCorpus = flag.Bool("update", false, "fill in the results of corpus lines that have none")

const corpusFile = "kernel/expression/testdata/corpus_v1.txt"

// corpusResult is the result of an expression the way the corpus writes it.
func corpusResult(s *Surface, text string) string {
	v, err := evalText2(s, text)
	var ee *EvalError
	switch {
	case errors.As(err, &ee):
		return "!" + ee.Message
	case err != nil:
		return "!an error that is not an EvalError"
	}
	return v.String()
}

// corpusLimits are the limits the corpus runs under. They are written out, not taken from the defaults, so that
// changing a default does not change what an expression of the corpus answers.
func corpusLimits() Limits {
	return Limits{
		CheckCost: 20_000_000, RunCost: 20_000_000, MemoryBytes: 64 << 20, StringBytes: 1 << 20, TextBytes: 1 << 20,
		ResultBytes: 256 << 10, Timeout: 5 * time.Second,
	}
}

// estimateMark separates the result of a corpus line from the cost estimate stored with it.
const estimateMark = " @est="

// corpusEstimate is the static estimate of an expression at save time, as the corpus writes it: the worst case in steps, or
// "-" for text that is refused when saved. The estimate decides what the limits at save time accept, so a change in it
// changes which expressions may be saved.
func corpusEstimate(s *Surface, text string) string {
	c, ps := Check(s, text)
	if len(ps) > 0 {
		return "-"
	}
	return strconv.FormatUint(c.c.estimate, 10)
}

// checkCorpusLine checks the result and the stored estimate of one line, and gives the line with its estimate
// filled in when the update flag is on and it had none (or "" when the line stays as it is).
func checkCorpusLine(t *testing.T, s *Surface, number int, line, text, want, wantEstimate string, hasEstimate bool) string {
	t.Helper()
	if got := corpusResult(s, text); got != want {
		t.Errorf("line %d: %s\n  gives %s\n  corpus has %s\n  (a changed result needs a new LibraryVersion)", number, text, got, want)
	}
	got := corpusEstimate(s, text)
	switch {
	case !hasEstimate && *updateCorpus:
		return line + estimateMark + got
	case !hasEstimate:
		t.Errorf("line %d has no stored estimate: %s", number, text)
	case wantEstimate != got:
		t.Errorf("line %d: %s\n  is estimated at %s steps at save time; the corpus has %s\n  (the estimate is part of what an expression means: a changed estimate needs a new LibraryVersion)", number, text, got, wantEstimate)
	}
	return ""
}

// TestGoldenCorpus holds the language still: every line that has a result must still give exactly it. The file
// is for LibraryVersion 1; a line is never changed under that version (add lines, or raise LibraryVersion). The
// -update flag only fills in lines that have no result yet.
func TestGoldenCorpus(t *testing.T) {
	root := docRoot(t)
	raw, err := root.ReadFile(corpusFile)
	if err != nil {
		t.Fatal(err)
	}
	s := newSurface(t, ResultAny, corpusLimits())
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	count, filled := 0, false
	for i, line := range lines {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		text, rest, has := strings.Cut(line, " => ")
		want, wantEstimate, hasEstimate := strings.Cut(rest, estimateMark)
		if !has {
			if !*updateCorpus {
				t.Errorf("line %d has no result: %s", i+1, line)
				continue
			}
			lines[i], filled = text+" => "+corpusResult(s, text)+estimateMark+corpusEstimate(s, text), true
			continue
		}
		count++
		if fixed := checkCorpusLine(t, s, i+1, line, text, want, wantEstimate, hasEstimate); fixed != "" {
			lines[i], filled = fixed, true
		}
	}
	if filled {
		if err := root.WriteFile(corpusFile, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if !filled && count < 150 {
		t.Errorf("the corpus has %d expressions, want at least 150", count)
	}
}

// TestCorpusCoversEveryFunction: every function a surface offers is used in the corpus.
func TestCorpusCoversEveryFunction(t *testing.T) {
	raw, err := docRoot(t).ReadFile(corpusFile)
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, f := range newSurface(t, ResultAny, corpusLimits()).Describe().Functions {
		if !strings.Contains(string(raw), f.Name+"(") && !strings.Contains(string(raw), "."+f.Name) {
			missing = append(missing, f.Name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("functions with no line in the corpus: %v", missing)
	}
}

// TestTheRuleIsWrittenDown: the document states the version, the rule and where the corpus is.
func TestTheRuleIsWrittenDown(t *testing.T) {
	raw, err := docRoot(t).ReadFile(docFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Versions of the language", "LibraryVersion", "testdata/corpus_v1.txt", "nothing that an expression written under an existing version means or gives may change"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("docs/reference/expressions.md does not say %q", want)
		}
	}
}
