package pipelines_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// A log the server took no more of is kept as far as it came, is not complete, and ends with a line that says why, in every form it is read in;
// the Flight warns with the same cause. A log of which nothing was taken is only warned of.
func TestALogTheServerTookNoMoreOfIsCutAndSaysWhy(t *testing.T) {
	for cause, says := range map[string]string{
		"quota":    "the storage of the Organization is used up",
		"size":     "it is larger than the Organization allows (the setting pipelines.log_max_bytes)",
		"parts":    "it has as many parts as an object may have",
		"checksum": "a part of it did not arrive as it was sent, twice",
		"other":    "the server refused a part of it",
	} {
		for _, sent := range []string{"line one\nline t", ""} {
			t.Run(cause+" after "+sent, func(t *testing.T) { cutLogSays(t, cause, says, sent) })
		}
	}
}

// cutLogSays ends a step whose log the server refused for the cause after it had taken what was sent, and checks what the Flight and the log say.
func cutLogSays(t *testing.T, cause, says, sent string) {
	t.Helper()
	b := newBytesWorld(t, "refused")
	if sent != "" {
		b.store.put(b.held.item, b.held.fence, "log", newObject(sent, false))
	}
	in := b.result()
	in.LogUnfinished, in.LogRefused = true, cause
	b.mustEnd(t, b.held, in)
	step := b.stepsOf(t, b.flight.ID)["build"]
	if step.LogComplete || step.HasLog != (sent != "") {
		t.Errorf("the step: %+v", step)
	}
	got := b.flightOf(t, b.flight.ID).Problems
	if len(got) != 1 || got[0].Code != "log_not_kept" || !strings.Contains(got[0].Message, says) || !strings.Contains(got[0].Message, "in its work directory, for up to seven days.") {
		t.Errorf("the problems of the Flight: %+v", got)
	}
	if sent == "" {
		return
	}
	want := sent + "\n[the rest of the log was not kept: " + says + "; the Station that ran the step has all of it in its work directory, for up to seven days]\n"
	if step.LogBytes != int64(len(want)) {
		t.Errorf("the log has %d bytes, want %d", step.LogBytes, len(want))
	}
	if text, err := b.askText(t, 0, 0, 0); err != nil || text.Text != want {
		t.Errorf("the log as text: %+v, %v", text, err)
	}
	if file, _, err := b.readLog(t, pipelines.LogRead{Offset: int64(len(sent)) - 2}, api.ByteRange{}); err != nil || file != want[len(sent)-2:] {
		t.Errorf("the end of the log as a file: %q, %v", file, err)
	}
}

// Why a log was refused is one of the words the module knows, of a log that is unfinished.
func TestAResultWithAnotherCauseOfARefusedLogIsRefused(t *testing.T) {
	b := newBytesWorld(t, "badcause")
	for name, change := range map[string]func(*pipelines.StepResult){
		"a word of its own":   func(in *pipelines.StepResult) { in.LogUnfinished, in.LogRefused = true, "tired" },
		"a log that is whole": func(in *pipelines.StepResult) { in.LogRefused = "quota" },
	} {
		in := b.result()
		change(&in)
		if _, err := b.endStep(t, b.held, in); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if step := b.stepsOf(t, b.flight.ID)["build"]; step.HasLog || step.ID == uuid.Nil {
		t.Errorf("the step: %+v", step)
	}
}
