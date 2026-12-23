package flight

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// sent is one request a Station made to write an object.
type sent struct {
	kind   string // append, start, part, commit
	name   string
	fence  int64
	offset int64
	n      int
	data   []byte
	sum    string
}

// fakeObjects is the server's objects as a Station meets them: a growing object that takes a part at the offset it ends at and keeps a part it
// holds once, and objects sent whole.
type fakeObjects struct {
	mu      sync.Mutex
	calls   []sent
	logs    map[string][]byte // by name: what the object holds
	whole   map[string][][]byte
	failFor func(call sent) error
	// ended are the objects that take nothing more.
	ended map[string]bool
	// partSize is the size of the parts of an object sent whole.
	partSize int64
	// loseOnce is in the next part that the server keeps and whose answer does not arrive.
	loseOnce string
}

func newFakeObjects() *fakeObjects {
	return &fakeObjects{logs: map[string][]byte{}, whole: map[string][][]byte{}, ended: map[string]bool{}, partSize: 512}
}

func (f *fakeObjects) note(c sent) error {
	f.calls = append(f.calls, c)
	if f.failFor != nil {
		return f.failFor(c)
	}
	return nil
}

func (f *fakeObjects) AppendObject(_ context.Context, _ uuid.UUID, name string, fence, offset int64, data []byte) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.note(sent{kind: "append", name: name, fence: fence, offset: offset, data: bytes.Clone(data)}); err != nil {
		return 0, err
	}
	if f.ended[name] {
		return 0, &client.Error{Status: http.StatusConflict}
	}
	have := int64(len(f.logs[name]))
	switch {
	case offset+int64(len(data)) <= have: // a part the object holds already is kept once
	case offset == have:
		f.logs[name] = append(f.logs[name], data...)
	default:
		return have, &client.Error{Status: http.StatusConflict}
	}
	if f.loseOnce != "" && bytes.Contains(data, []byte(f.loseOnce)) {
		f.loseOnce = ""
		return 0, errors.New("the answer was lost")
	}
	return int64(len(f.logs[name])), nil
}

func (f *fakeObjects) StartObject(_ context.Context, _ uuid.UUID, name string, fence, size int64) (int64, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.note(sent{kind: "start", name: name, fence: fence, offset: size}); err != nil {
		return 0, 0, err
	}
	if !f.ended[name] {
		f.whole[name] = nil
	}
	return f.partSize, int((size + f.partSize - 1) / f.partSize), nil
}

func (f *fakeObjects) UploadObjectPart(_ context.Context, _ uuid.UUID, name string, fence int64, n int, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.note(sent{kind: "part", name: name, fence: fence, n: n, data: bytes.Clone(data)}); err != nil {
		return err
	}
	if f.ended[name] {
		return &client.Error{Status: http.StatusConflict}
	}
	for len(f.whole[name]) < n {
		f.whole[name] = append(f.whole[name], nil)
	}
	f.whole[name][n-1] = bytes.Clone(data)
	return nil
}

func (f *fakeObjects) CommitObject(_ context.Context, _ uuid.UUID, name string, fence, size int64, sum string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.note(sent{kind: "commit", name: name, fence: fence, offset: size, sum: sum}); err != nil {
		return 0, err
	}
	f.ended[name] = true
	return size, nil
}

func (f *fakeObjects) callsOf(kind string) []sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sent
	for _, c := range f.calls {
		if c.kind == kind {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeObjects) object(name string) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	if parts, ok := f.whole[name]; ok {
		return bytes.Join(parts, nil)
	}
	return f.logs[name]
}

func (r *rig) withObjects(f *fakeObjects) *rig {
	r.h.Objects = func(agent.Work) Objects { return f }
	return r
}

func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// logRun runs a step that prints a value and then a long log, with the Station able to send, and answers the objects the server saw and the
// work of the item.
func logRun(t *testing.T) (*rig, *fakeObjects, agent.Work) {
	t.Helper()
	out := strings.Repeat("a line of the log that is long enough to fill the parts\n", 50000) // 2.7 MiB
	r := newRig(t, func(w *stepWork) {
		w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "push"
		w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: []string{"refs/heads/main"}}}
	}, func(w io.Writer, _ agent.Step) (agent.Outcome, error) {
		if _, err := io.WriteString(w, "the key is "+fakeValue+"\n"); err != nil {
			return agent.Outcome{}, err
		}
		_, err := io.WriteString(w, out)
		return agent.Outcome{}, err
	})
	objs := newFakeObjects()
	r.withObjects(objs)
	w := work(t, 7)
	w.Secrets = r.layer()
	if res, report, err := r.handle(w); err != nil || !res.Reported || report.Outcome != "succeeded" {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
	return r, objs, w
}

// The log of a step is sent to the server in parts of at most the bound, in order, under the fence of the claim.
func TestTheLogOfAStepIsSentInPartsInOrder(t *testing.T) {
	_, objs, _ := logRun(t)
	appends := objs.callsOf("append")
	if len(appends) < 3 {
		t.Fatalf("a log of 2.7 MiB went in %d parts, want at least three", len(appends))
	}
	var offset int64
	for i, c := range appends {
		if c.name != "log" || c.fence != 7 || c.offset != offset || len(c.data) > LogChunk || len(c.data) == 0 {
			t.Fatalf("part %d: %s at %d under %d of %d bytes, want the log in order under the fence within %d", i, c.name, c.offset, c.fence, len(c.data), LogChunk)
		}
		offset += int64(len(c.data))
	}
	commits := objs.callsOf("commit")
	if log := objs.object("log"); len(commits) != 1 || commits[0].name != "log" || commits[0].fence != 7 || commits[0].offset != offset || commits[0].sum != sumHex(log) {
		t.Errorf("the end of the log: %+v, want one commit of %d bytes with their SHA-256", commits, offset)
	}
}

// A value the step prints never leaves the Station: the log the server holds is masked, the Station's own file of it is gone once the server has it, and no
// request to the module's routes carries the value.
func TestTheLogOfAStepIsSentMasked(t *testing.T) {
	r, objs, w := logRun(t)
	log := objs.object("log")
	if strings.Contains(string(log), fakeValue) || !strings.Contains(string(log), "the key is ***") {
		t.Errorf("the log the server holds (%d bytes) shows a value or lost the mask", len(log))
	}
	if left := leftIn(t, r.dirs.logs); len(left) != 0 {
		t.Errorf("the server took the log, and the Station of item %s still has %v", w.Item, left)
	}
	if strings.Contains(r.m.allBodies(), fakeValue) {
		t.Error("the value reached the module's routes")
	}
}

// A server that cannot be reached for a while loses no byte of the log and keeps none twice: what was not taken is read from the file again
// at the same place, and a part the server did take in an answer that was lost is kept once.
func TestAServerThatCannotBeReachedLosesNoLineAndDuplicatesNone(t *testing.T) {
	r := newRig(t, nil, func(w io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(w, strings.Repeat("0123456789\n", 400000)) // 4.4 MiB
		return agent.Outcome{}, err
	})
	objs := newFakeObjects()
	calls := 0
	objs.failFor = func(c sent) error {
		if c.kind != "append" {
			return nil
		}
		calls++
		if calls == 2 || calls == 3 { // the server is gone for two parts
			return errors.New("the server did not answer")
		}
		return nil
	}
	r.withObjects(objs)
	w := work(t, 3)
	w.Retry = func(ctx context.Context, _ string, call func(context.Context) error) error {
		for range 5 {
			if err := call(ctx); err == nil {
				return nil
			}
		}
		return errors.New("the server stayed away")
	}
	if _, report, err := r.handle(w); err != nil || report.Outcome != "succeeded" {
		t.Fatalf("%+v, %v", report, err)
	}
	got := objs.object("log")
	if !bytes.HasSuffix(got, []byte(strings.Repeat("0123456789\n", 400000))) || bytes.Count(got, []byte("0123456789\n")) != 400000 {
		t.Fatalf("the server's log has %d bytes: one was lost or kept twice", len(got))
	}
	if c := objs.callsOf("commit"); len(c) != 1 || c[0].sum != sumHex(got) || c[0].offset != int64(len(got)) {
		t.Errorf("the end of the log: %+v", c)
	}
}

// A part whose answer was lost is sent again as it was before what the step wrote since: the server holds it, and would refuse a longer part at
// the same place. Nothing of the log is lost or kept twice, also when the lost answer was that of the line that says that the limit was reached.
func TestAPartWhoseAnswerWasLostIsSentAgainAsItWas(t *testing.T) {
	for name, limit := range map[string]int64{"a part": 0, "the line at the limit": 100} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			objs := newFakeObjects()
			l := newLogStream(objs, work(t, 1), filepath.Join(dir, "log"), limit, slog.New(slog.DiscardHandler))
			text := "one\n"
			if limit > 0 {
				text += strings.Repeat("x", 200)
			}
			writeWorkspace(t, dir, map[string]string{"log": text})
			objs.loseOnce = "one"
			if limit > 0 {
				objs.loseOnce = "the rest of the log"
			}
			if err := l.pump(t.Context(), false); err == nil {
				t.Fatal("a lost answer is an error")
			}
			text += "two\n"
			writeWorkspace(t, dir, map[string]string{"log": text})
			if err := l.finish(t.Context()); err != nil {
				t.Fatal(err)
			}
			want := []byte(text)
			if limit > 0 {
				want = append(want[:limit-int64(len(logMarker))], logMarker...)
			}
			if got := objs.object("log"); !bytes.Equal(got, want) {
				t.Errorf("the server holds %q, want %q", got, want)
			}
			if c := objs.callsOf("commit"); len(c) != 1 || c[0].offset != int64(len(want)) || c[0].sum != sumHex(want) {
				t.Errorf("the end of the log: %+v", c)
			}
		})
	}
}

// A log past the limit stops growing: the last part is the line that says so, nothing follows it, the log is ended, and the step goes on to
// its own result: a step is slowed, never stopped, for its log.
func TestALogPastItsLimitStopsGrowingAndTheStepGoesOn(t *testing.T) {
	r := newRig(t, nil, func(w io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(w, strings.Repeat("x", 100)+"\n"+strings.Repeat("y\n", 5000))
		return agent.Outcome{}, err
	})
	objs := newFakeObjects()
	r.withObjects(objs)
	r.h.LogMax = 1000
	if res, report, err := r.handle(work(t, 1)); err != nil || !res.Reported || report.Outcome != "succeeded" {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
	log := string(objs.object("log"))
	if len(log) > 1000 || !strings.HasSuffix(log, logMarker) || strings.Count(log, "y\n") >= 5000 {
		t.Errorf("the log the server holds is %d bytes and ends %q", len(log), log[max(0, len(log)-100):])
	}
	if c := objs.callsOf("commit"); len(c) != 1 || c[0].offset != int64(len(log)) {
		t.Errorf("the end of the log: %+v", c)
	}
}

// A server that no longer lets the Station write (it lost its hold of the item) is not the step's failure: the log is left as it is, never
// ended, and the step's result is reported as it was.
func TestALogTheServerWillNotTakeIsNotTheStepsFailure(t *testing.T) {
	for name, status := range map[string]int{"the hold was lost": http.StatusConflict, "the item is gone": http.StatusNotFound} {
		r := newRig(t, nil, func(w io.Writer, _ agent.Step) (agent.Outcome, error) {
			_, err := io.WriteString(w, "output of the step\n")
			return agent.Outcome{}, err
		})
		objs := newFakeObjects()
		objs.failFor = func(sent) error { return &client.Error{Status: status} }
		r.withObjects(objs)
		var logged bytes.Buffer
		r.h.Log = slog.New(slog.NewTextHandler(&logged, nil))
		res, report, err := r.handle(work(t, 1))
		if err != nil || !res.Reported || report.Outcome != "succeeded" {
			t.Errorf("%s: %+v, %+v, %v", name, res, report, err)
		}
		if !strings.Contains(logged.String(), "no longer holds it") || strings.Contains(logged.String(), "was not kept") {
			t.Errorf("%s: the Station's log says %s, want the loss of the hold named once and no failure to end the log", name, logged.String())
		}
		if c := objs.callsOf("commit"); len(c) != 0 {
			t.Errorf("%s: the Station ended a log it no longer held: %+v", name, c)
		}
	}
}

// A Station with no way to send, or a step that wrote nothing, keeps its own file and reports as it always did.
func TestAStationWithNoWayToSendKeepsTheLogInItsOwnFile(t *testing.T) {
	r := newRig(t, nil, func(w io.Writer, _ agent.Step) (agent.Outcome, error) {
		_, err := io.WriteString(w, "only in the file\n")
		return agent.Outcome{}, err
	})
	w := work(t, 1)
	if res, report, err := r.handle(w); err != nil || !res.Reported || report.Outcome != "succeeded" || len(report.Artifacts) != 0 {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
	log, err := os.ReadFile(filepath.Join(r.dirs.logs, w.Item.String()+".log"))
	if err != nil || !strings.Contains(string(log), "only in the file") {
		t.Errorf("the file: %q, %v", log, err)
	}
}

// writeWorkspace makes files in the step's workspace; a name ending in -> is a link to the text after it.
func writeWorkspace(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if target, ok := strings.CutPrefix(text, "link:"); ok {
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// entriesOfTar reads the tar file the Station sent: the files in it, by path.
func entriesOfTar(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	tr := tar.NewReader(bytes.NewReader(raw))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name] = string(data)
	}
}

// packRun runs a step that names two sets of files in a workspace with files in and out of them, a link out of it among them.
func packRun(t *testing.T) (*fakeObjects, stepResult) {
	t.Helper()
	r := newRig(t, func(w *stepWork) {
		w.Artifacts = []artifactWork{{Name: "dist", Paths: []string{"dist/"}}, {Name: "reports", Paths: []string{"reports/*.txt", "notes.md"}}}
	}, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
		writeWorkspace(t, s.Workspace, map[string]string{
			"dist/app.bin": strings.Repeat("b", 1300), "dist/sub/deep.txt": "deep\n", "dist/escape": "link:/etc/hostname", "dist/up": "link:../outside",
			"reports/a.txt": "report a\n", "reports/b.log": "not named\n", "notes.md": "notes\n", "other/c.txt": "not named\n",
		})
		return agent.Outcome{}, nil
	})
	objs := newFakeObjects()
	r.withObjects(objs)
	res, report, err := r.handle(work(t, 4))
	if err != nil || !res.Reported || report.Outcome != "succeeded" || len(report.Artifacts) != 2 {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
	return objs, report
}

// The files a step names are packed from its workspace into one tar file for each named set: a link out of the workspace, a directory and a
// file no pattern names are not in it.
func TestAStepsNamedFilesArePackedIntoOneTarFileEach(t *testing.T) {
	objs, _ := packRun(t)
	dist := entriesOfTar(t, objs.object("artifact-1"))
	if len(dist) != 2 || dist["dist/app.bin"] != strings.Repeat("b", 1300) || dist["dist/sub/deep.txt"] != "deep\n" {
		t.Errorf("the first artifact holds %v, want dist/app.bin and dist/sub/deep.txt and no link", keysOf(dist))
	}
	reports := entriesOfTar(t, objs.object("artifact-2"))
	if len(reports) != 2 || reports["reports/a.txt"] != "report a\n" || reports["notes.md"] != "notes\n" {
		t.Errorf("the second artifact holds %v", keysOf(reports))
	}
}

// Each set is sent whole in the parts the server says, to the slot the set's place in the list gives it, ended with its size and SHA-256 under
// the fence, and listed with each file's path, size, SHA-256 and mode in the result.
func TestAStepsNamedFilesAreSentWholeEndedAndListed(t *testing.T) {
	objs, report := packRun(t)
	m := report.Artifacts[0].Manifest
	if report.Artifacts[0].Name != "dist" || len(m) != 2 || m[0].Path != "dist/app.bin" || m[0].Size != 1300 || m[0].SHA256 != sumHex([]byte(strings.Repeat("b", 1300))) || m[0].Mode != 0o600 {
		t.Errorf("the manifest of the first artifact: %+v", report.Artifacts[0])
	}
	commits := map[string]sent{}
	for _, c := range objs.callsOf("commit") {
		commits[c.name] = c
	}
	for _, name := range []string{"artifact-1", "artifact-2"} {
		raw := objs.object(name)
		if c := commits[name]; c.fence != 4 || c.offset != int64(len(raw)) || c.sum != sumHex(raw) {
			t.Errorf("the end of %s: %+v for %d bytes", name, c, len(raw))
		}
	}
	if parts := objs.callsOf("part"); len(parts) < 3 {
		t.Errorf("the first artifact went in %d parts of %d bytes: it is sent in the parts the server says", len(parts), objs.partSize)
	}
}

func keysOf(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// An artifact that cannot be kept (more files than the Station's bound, a file that is too large, a set the server refuses) is left out and
// said in the Station's log, and the step's outcome and the other artifacts are as they were.
func TestAnArtifactThatCannotBeKeptNeverChangesTheStepsOutcome(t *testing.T) {
	r := newRig(t, func(w *stepWork) {
		w.Artifacts = []artifactWork{{Name: "big", Paths: []string{"big/"}}, {Name: "many", Paths: []string{"many/"}}, {Name: "ok", Paths: []string{"ok/"}}, {Name: "refused", Paths: []string{"ok/"}}}
	}, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
		files := map[string]string{"big/file": strings.Repeat("z", 4096), "ok/file": "fine\n"}
		for i := range 5 {
			files["many/f"+string(rune('a'+i))] = "x"
		}
		writeWorkspace(t, s.Workspace, files)
		return agent.Outcome{}, nil
	})
	objs := newFakeObjects()
	objs.failFor = func(c sent) error {
		if c.kind == "start" && c.name == "artifact-4" {
			return &client.Error{Status: http.StatusUnprocessableEntity}
		}
		return nil
	}
	r.withObjects(objs)
	r.h.ArtifactFileBytes, r.h.ArtifactFiles = 1024, 3
	var logged bytes.Buffer
	r.h.Log = slog.New(slog.NewTextHandler(&logged, nil))
	res, report, err := r.handle(work(t, 1))
	if err != nil || !res.Reported || report.Outcome != "succeeded" || len(report.Artifacts) != 1 || report.Artifacts[0].Name != "ok" {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
	for _, name := range []string{"big", "many", "refused"} {
		if !strings.Contains(logged.String(), "artifact="+name) {
			t.Errorf("the Station's log does not say the artifact %s was left out: %s", name, logged.String())
		}
	}
}

// A step that ended with its context ended (its lease was lost, or the Station is stopping) sends nothing more: no part, no end of the log,
// no artifact and no result.
func TestAStepWhoseHoldWasLostSendsNothingMore(t *testing.T) {
	r := newRig(t, nil, nil)
	objs := newFakeObjects()
	r.withObjects(objs)
	ctx, cancel := context.WithCancel(t.Context())
	r.e.run = func(io.Writer, agent.Step) (agent.Outcome, error) {
		cancel()
		return agent.Outcome{}, ctx.Err()
	}
	if _, err := r.h.Handle(ctx, work(t, 1)); err == nil {
		t.Fatal("the handler gave no error for a step whose context ended")
	}
	if c := objs.callsOf("commit"); len(c) != 0 {
		t.Errorf("a log was ended after the hold was lost: %+v", c)
	}
	if got := r.m.parts(); len(got) != 1 || got[0] != "step" {
		t.Errorf("the calls were %v, want the read of the step and no result", got)
	}
}

// A step the server asked to be stopped is reported as canceled, after its log and its artifacts were sent: what it did until then, and what
// it printed while it ended, is kept.
func TestAStoppedStepSendsItsLogAndArtifactsAndIsReportedAsCanceled(t *testing.T) {
	stop := make(chan struct{})
	r := newRig(t, func(w *stepWork) {
		w.Artifacts = []artifactWork{{Name: "reports", Paths: []string{"reports/*.txt"}}}
	}, func(w io.Writer, s agent.Step) (agent.Outcome, error) {
		close(stop)
		<-s.Stop
		writeWorkspace(t, s.Workspace, map[string]string{"reports/a.txt": "report a\n"})
		_, err := io.WriteString(w, "cleaned up\n")
		return agent.Outcome{Canceled: true, Exit: 143}, err
	})
	objs := newFakeObjects()
	r.withObjects(objs)
	w := work(t, 4)
	w.Stopped = stop
	res, report, err := r.handle(w)
	if err != nil || !res.Reported || report.Outcome != "failed" || report.Code != "canceled" || report.ImageDigest == "" || report.ExitCode == nil || *report.ExitCode != 143 || report.LogUnfinished {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
	if log := string(objs.object("log")); !strings.Contains(log, "cleaned up") {
		t.Errorf("the log the server holds is %q", log)
	}
	if len(report.Artifacts) != 1 || report.Artifacts[0].Name != "reports" {
		t.Errorf("the artifacts %+v, want the reports", report.Artifacts)
	}
}

// A step that is stopped before it runs is not run, and is reported as canceled.
func TestAStepStoppedBeforeItRunsIsNotRun(t *testing.T) {
	r := newRig(t, nil, func(io.Writer, agent.Step) (agent.Outcome, error) {
		t.Error("the step ran")
		return agent.Outcome{}, nil
	})
	stop := make(chan struct{})
	close(stop)
	w := work(t, 4)
	w.Stopped = stop
	if res, report, err := r.handle(w); err != nil || !res.Reported || report.Outcome != "failed" || report.Code != "canceled" || report.ExitCode != nil {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
}

// A clone that is under way when the step is stopped is ended at once, however long it would have taken.
func TestACloneIsEndedWhenItsStepIsStopped(t *testing.T) {
	r := newRig(t, nil, func(io.Writer, agent.Step) (agent.Outcome, error) {
		t.Error("the step ran")
		return agent.Outcome{}, nil
	})
	stop, limit := make(chan struct{}), 20*time.Second
	r.g.cloning = func(ctx context.Context) error {
		close(stop)
		late, end := context.WithTimeout(t.Context(), limit)
		defer end()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-late.Done():
			t.Errorf("the clone was not ended in %s", limit)
			return late.Err()
		}
	}
	w := work(t, 4)
	w.Stopped = stop
	if res, report, err := r.handle(w); err != nil || !res.Reported || report.Code != "canceled" {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
}
