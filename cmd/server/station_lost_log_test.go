package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// logOf is the log of a step as the file and as the text a tool reads.
func (w *stepWorld) logOf(step string) (file, text string, headers http.Header) {
	w.t.Helper()
	at := "/v1/organizations/acme/flights/" + w.flight.ID + "/steps/" + step
	status, file, headers := w.r.call("GET", at+"/log", viewer, "")
	check(w.t, status, []byte(file), 200, "the log")
	status, text, _ = w.r.call("GET", at+"/log-text", viewer, "")
	check(w.t, status, []byte(text), 200, "the log as text")
	return file, text, headers
}

// A Station that is lost in the middle of a step leaves the log it had sent, which says where it ends. When the Station comes back it is told that
// it holds nothing any more: it can neither add to the log, nor end it, nor start it again, nor report a result.
func TestTheLogOfALostStationStaysAndTheStationCannotChangeIt(t *testing.T) {
	const note = "\n[the Station was lost here: the log may be incomplete, and the line before this one may be cut]\n"
	for name, sent := range map[string][]string{"parts": {"a whole line\n", "half a li"}, "one part": {"the last part before it was lost\n"}} {
		t.Run(name, func(t *testing.T) {
			w := planStep(t, stepNothingRepeats)
			w.holdSilent(w.st)
			var log string
			for _, part := range sent {
				status, body := w.appendLog(w.fence, int64(len(log)), []byte(part))
				check(t, status, body, 200, "a part")
				log += part
			}
			if status, answer := w.drops(w.st, map[string]any{}); status != 200 || answer != `{"items":1}` {
				t.Fatalf("the word that the Station started again: %d %s", status, answer)
			}
			eventually(t, "the step to be lost", func() bool {
				w.clk.Advance(100 * time.Millisecond) // the queue looks for its jobs by the server's clock
				return strings.Contains(w.flightText("/steps"), `"cause":"station_lost"`)
			})
			look := func(when string) {
				t.Helper()
				file, text, headers := w.logOf("build")
				if file != log+note || headers.Get("X-Log-Complete") != "true" || !strings.Contains(text, "the Station was lost here") {
					t.Errorf("%s the log is %q (%v), as text %s", when, file, headers, text)
				}
			}
			look("after the loss")
			for what, call := range map[string]func() (int, []byte){
				"a part":       func() (int, []byte) { return w.appendLog(w.fence, int64(len(log)), []byte("late\n")) },
				"a part again": func() (int, []byte) { return w.appendLog(w.fence, 0, []byte(sent[0])) },
				"the end": func() (int, []byte) {
					return w.st.do(w.r, "PUT", w.target+"log/commit", map[string]any{"fence": w.fence, "size": len(log)})
				},
				"a shorter end": func() (int, []byte) {
					return w.st.do(w.r, "PUT", w.target+"log/commit", map[string]any{"fence": w.fence, "size": 1})
				},
				"a new start": func() (int, []byte) { return w.appendLog(w.fence+1, 0, []byte("another log\n")) },
				"the result":  func() (int, []byte) { return w.result(w.st, "succeeded", "ok") },
			} {
				if status, body := call(); status != 409 {
					t.Errorf("%s of the Station that came back: %d %s, want 409", what, status, body)
				}
			}
			look("after the Station came back")
			if steps := w.flightText("/steps"); !strings.Contains(steps, `"has_log":true`) || !strings.Contains(steps, `"log_complete":false`) || !strings.Contains(steps, fmt.Sprintf(`"log_bytes":%d`, len(log+note))) {
				t.Errorf("the step: %s", steps)
			}
		})
	}
}
