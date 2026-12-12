package judging

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/verdict"
)

// tail is the last n lines of text.
func tail(text []byte, n int) []byte {
	lines := bytes.Split(bytes.TrimRight(text, "\n"), []byte("\n"))
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return append(bytes.Join(lines, []byte("\n")), '\n')
}

// failedGates is the list of the base's gates that failed, by the statuses the judge observed, and the end of each one's
// output.
func (j *judgement) failedGates() (names string, report string) {
	var b strings.Builder
	for _, res := range j.report {
		names += " " + res.Gate
		b.WriteString("  gate " + verdict.Safe(res.Gate) + " failed:\n")
		b.WriteString(verdict.Prefixed(tail(res.Output, 30)))
	}
	return names, b.String()
}

// finish decides, says why, writes bin/judge-summary.json and the owner view, and returns the exit status.
func (j *judgement) finish() int {
	d := verdict.Decide(j.outcome)
	names, report := j.failedGates()
	switch d.Status {
	case verdict.ApproveDespite:
		for _, l := range []string{"================================================================================",
			"OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING",
			"never merge this automatically: it needs an explicit approve-despite action by the owner",
			"================================================================================",
			"the gates of the base that failed (their exit statuses were observed by the judge), with the end of each output:" + verdict.Safe(names)} {
			j.o.say(l)
		}
		j.o.out.Printf("%s", report)
		j.o.out.Printf("%s", j.view.Render())
		j.o.say(d.Message)
	case verdict.Fail:
		if names != "" && !j.outcome.Verdict && j.outcome.FailKind == verdict.Gates {
			j.o.err.Println("judge: the gates of the base that failed, by the exit statuses the judge observed:" + verdict.Safe(names))
			j.o.err.Printf("%s", report)
		}
		j.o.err.Println("judge: " + verdict.Safe(d.Message))
	case verdict.Approve:
		j.o.out.Printf("%s", j.view.Render())
		j.o.say(d.Message)
	default:
		j.o.say(d.Message)
	}
	if err := j.write(d); err != nil {
		return j.o.die("the summary or the owner view could not be written", err)
	}
	return int(d.Status)
}

// write writes bin/judge-summary.json and, when a protected path changed, bin/judge-owner-view.diff in the checkout.
func (j *judgement) write(d verdict.Decision) error {
	bin := filepath.Join(j.c.Dir, "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		return err
	}
	if len(j.changed) > 0 {
		if err := os.WriteFile(filepath.Join(bin, "judge-owner-view.diff"), []byte(j.view.DiffText()+"\n"), 0o600); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(bin, "judge-summary.json"), verdict.Summary(j.outcome, d, j.base, j.head), 0o600)
}
