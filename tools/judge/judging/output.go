package judging

import (
	"errors"
	"io"
	"log"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/sink"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/gate"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/verdict"
)

// output is where the judge speaks. Every line of the judge starts with "judge: "; every line that comes from the
// change is made visible and starts with "| " (verdict.Prefixed), so no line of the change can pass for one of the
// judge's.
type output struct {
	out, err *sink.Sink
}

func newOutput(stdout, stderr io.Writer) *output {
	return &output{out: sink.New(stdout), err: sink.New(stderr)}
}

// say prints a line of the judge.
func (o *output) say(line string) { o.out.Println("judge: " + line) }

// lines prints text that comes from the change, each line prefixed.
func (o *output) lines(text []byte) { o.out.Printf("%s", verdict.Prefixed(text)) }

// safeWriter writes a logged line made visible, on one line, after "judge: ".
type safeWriter struct{ s *sink.Sink }

func (w safeWriter) Write(b []byte) (int, error) {
	w.s.Println("judge: " + verdict.Safe(strings.TrimSuffix(string(b), "\n")))
	return len(b), w.s.Err()
}

// die reports a failure on the error output, the message and then the error made visible, and returns status 1.
func (o *output) die(message string, err error) int {
	if message != "" {
		o.err.Println("judge: " + verdict.Safe(message))
	}
	if err != nil {
		log.New(safeWriter{o.err}, "", 0).Print(err)
	}
	// A trusted step runs code of the base: its output is shown, prefixed as anything a run printed is.
	if step, ok := errors.AsType[*gate.StepError](err); ok {
		o.err.Printf("%s", verdict.Prefixed(tail(step.Output, 40)))
	}
	return 1
}

// failed says whether the output could not be written: a judge whose output was lost fails.
func (o *output) failed() bool { return o.out.Err() != nil || o.err.Err() != nil }
