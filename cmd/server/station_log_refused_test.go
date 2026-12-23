package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// writingExecutor is an executor whose steps write a text and end well.
type writingExecutor struct {
	watchingExecutor
	text string
}

func (e *writingExecutor) Run(_ context.Context, stdout, _ io.Writer, _ agent.Step) (agent.Outcome, error) {
	_, err := io.WriteString(stdout, e.text)
	return agent.Outcome{}, err
}

// A log the server took no more of is never shown as whole, and never lost: a real Station keeps its file, the Flight warns with the cause and
// says where the log is, and what the server had taken ends with a line that says that the rest is missing.
func TestALogTheServerTakesNoMoreOfIsKeptByTheStation(t *testing.T) {
	const line = "0123456789abcdefghijklmnopqrstuv\n"
	output := strings.Repeat(line, 5<<19/len(line)) // two and a half MiB: three parts
	for name, c := range map[string]refusedLog{
		"the log is larger than the Organization allows": {setting: "pipelines.log_max_bytes=2097152", says: "larger than the Organization allows", isPart: true},
		"the storage is used up from the start":          {room: 1, says: "the storage of the Organization is used up"},
		"the storage is used up on the way":              {room: blob.DefaultReserveStep, says: "the storage of the Organization is used up", isPart: true},
	} {
		t.Run(name, func(t *testing.T) { c.run(t, output) })
	}
}

// refusedLog is a way in which the server takes no more of a log.
type refusedLog struct {
	setting string
	room    int64 // of the Organization's storage; zero for the default
	says    string
	isPart  bool // the server had taken a part before it refused one
}

func (c refusedLog) run(t *testing.T, output string) {
	t.Helper()
	s := newSetup(t)
	var extra []string
	if c.setting != "" {
		extra = []string{"-setting", c.setting}
	}
	w := newCloneWorldOn(t, s, extra...)
	if c.room > 0 {
		if err := w.p.cell.SetLimit(t.Context(), w.acme.Organization(), tenancy.LimitStorageBytes, c.room); err != nil {
			t.Fatal(err)
		}
	}
	repository := w.hosted(t, "payments", "steps:\n  build:\n    image: registry.example/tool:1\n    run: make\n")
	cl, _ := w.station(t, "")
	w.register(t, repository)
	text := output
	if c.room > 1 {
		text = strings.Repeat(output, 1+int(2*c.room/int64(len(output))))
	}
	logs, stationLog := w.runStationWith(t, cl, &stationGit{}, &writingExecutor{text: text})
	id := w.start(t)
	ended := w.ended(t, w.owner.Text, id)
	kept := c.onTheStation(t, logs, text, stationLog.String())
	c.onTheFlight(t, ended)
	c.asTheServerShowsIt(t, w, id, kept)
}

// onTheStation checks that the Station has the whole log and says why, and returns the file.
func (c refusedLog) onTheStation(t *testing.T, logs, text, said string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(logs, "*.log"))
	if err != nil || len(files) != 1 {
		t.Fatalf("the files of the logs on the Station: %v, %v", files, err)
	}
	kept, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(kept), text) || !strings.Contains(said, c.says) {
		t.Errorf("the Station holds %d bytes of a log of %d, and says %s", len(kept), len(text), said)
	}
	return string(kept)
}

// onTheFlight checks that the step's outcome is its own and that the Flight warns.
func (c refusedLog) onTheFlight(t *testing.T, ended map[string]any) {
	t.Helper()
	problems, err := json.Marshal(ended["problems"])
	if err != nil {
		t.Fatal(err)
	}
	if ended["status"] != "succeeded" || !strings.Contains(string(problems), `"log_not_kept"`) || !strings.Contains(string(problems), c.says) {
		t.Errorf("the Flight is %v with the problems %s", ended["status"], problems)
	}
}

// asTheServerShowsIt checks that what the server had taken is the start of the log, marked at its end and not complete.
func (c refusedLog) asTheServerShowsIt(t *testing.T, w *cloneWorld, id, kept string) {
	t.Helper()
	got := w.stepLog(t, id, "build")
	taken, marker, isMarked := strings.Cut(got, "\n[the rest of the log was not kept: ")
	if isMarked != c.isPart || c.isPart && (!strings.Contains(marker, c.says) || !strings.HasPrefix(kept, taken) || taken == "") {
		t.Errorf("the server shows %d bytes that end %q", len(got), got[max(0, len(got)-200):])
	}
	_, steps := w.callAs(t, w.owner.Text, "GET", flightsOfAcme+id+"/steps", "", "")
	raw, err := json.Marshal(steps)
	if err != nil || strings.Contains(string(raw), `"log_complete":true`) || strings.Contains(string(raw), `"has_log":true`) != c.isPart {
		t.Errorf("the step: %s, %v", raw, err)
	}
}
