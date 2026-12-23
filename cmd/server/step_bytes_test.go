package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// stepWorld is a Flight of one step, planned, whose step item a Station of acme holds under a fence and has read: the step has begun, and
// the Station may write its log and its artifacts.
type stepWorld struct {
	flightsWorld
	st     *program
	pool   uuid.UUID
	flight flightOf
	item   uuid.UUID
	fence  int64
	target string
}

// stepDefinition names two artifacts. The definition sorts them by name, so dist is the first slot and reports the second.
const stepDefinition = "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build:\n    run: make\n    artifacts:\n      - {name: reports, paths: [reports/]}\n      - {name: dist, paths: [dist/]}\n"

// startStepBytes is a world whose Station holds the step and has read it, which begins the step.
func startStepBytes(t *testing.T, settings ...string) *stepWorld {
	t.Helper()
	w := planStepBytes(t, settings...)
	w.hold(w.st)
	return w
}

// planStepBytes starts the server (with settings of the module, when given), and takes a Flight of acme as far as a step item that waits for a Station of its pool.
func planStepBytes(t *testing.T, settings ...string) *stepWorld {
	t.Helper()
	return planStep(t, stepDefinition, settings...)
}

// planStep is planStepBytes for a definition whose first step is build.
func planStep(t *testing.T, source string, settings ...string) *stepWorld {
	t.Helper()
	f := startFlightsWith(t, settings...)
	st, pool := f.joined(f.r, "acme")
	f.makePipeline(pool)
	_, text := f.start(developer, "start-bytes-1", ``)
	w := &stepWorld{flightsWorld: f, st: st, pool: pool, flight: f.decode(text)}
	status, claimed := st.claim(f.r, "?wait=0")
	if status != 200 || len(claimed) != 1 {
		t.Fatalf("claim the plan: %d %+v", status, claimed)
	}
	base := "/v1/organizations/acme/flight-work/" + claimed[0].Item.String()
	if status, body := st.do(f.r, "PUT", base+"/plan-result", map[string]any{"fence": claimed[0].Fence, "outcome": "succeeded", "code": "read",
		"commit": strings.Repeat("ef", 20), "ref_kind": "branch", "definition": source}); status != 200 {
		t.Fatalf("plan: %d %s", status, body)
	}
	return w
}

// hold has the Station claim the step item and read it, which begins the step: a begun step is never handed to another Station by itself, one
// that was only claimed is.
func (w *stepWorld) hold(st *program) {
	w.t.Helper()
	status, claimed := st.claim(w.r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Kind != "pipelines.step" {
		w.t.Fatalf("claim the step: %d %+v", status, claimed)
	}
	w.item, w.fence = claimed[0].Item, claimed[0].Fence
	w.target = "/v1/organizations/acme/station-items/" + w.item.String() + "/objects/"
	w.st = st
	if status, held := st.do(w.r, "PUT", "/v1/organizations/acme/flight-work/"+w.item.String()+"/step", map[string]int64{"fence": w.fence}); status != 200 {
		w.t.Fatalf("read the step: %d %s", status, held)
	}
}

func (w *stepWorld) appendLog(fence, offset int64, data []byte) (int, []byte) {
	w.t.Helper()
	return w.st.bytesCall(w.r, "PUT", fmt.Sprintf("%slog/parts?fence=%d&offset=%d", w.target, fence, offset), data, sumOf(data))
}

func (w *stepWorld) commitLog(fence, size int64) {
	w.t.Helper()
	status, body := w.st.do(w.r, "PUT", w.target+"log/commit", access.StationObjectCommit{Fence: fence, Size: size})
	check(w.t, status, body, 200, "commit the log")
}

// sendWhole sends an object whole for the step item the world holds.
func (w *stepWorld) sendWhole(fence int64, name string, data []byte) (int, []byte) {
	w.t.Helper()
	return sendWholeObject(w.t, w.st, w.r, w.target, fence, name, data, false)
}

// finish reports the step's result as the Station of the world holds it.
func (w *stepWorld) finish(fence int64, artifacts ...map[string]any) {
	w.t.Helper()
	result := map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok", "image_digest": "sha256:" + strings.Repeat("0a", 32)}
	if len(artifacts) > 0 {
		result["artifacts"] = artifacts
	}
	if status, body := w.st.do(w.r, "PUT", "/v1/organizations/acme/flight-work/"+w.item.String()+"/step-result", result); status != 200 {
		w.t.Fatalf("report the step: %d %s", status, body)
	}
}

func (w *stepWorld) logPath() string {
	return "/v1/organizations/acme/flights/" + w.flight.ID + "/steps/build/log"
}

// getBytes reads a route of the API as a viewer of acme and answers the status, the body and the headers.
func (w *stepWorld) getBytes(path string, headers ...string) (int, []byte, http.Header) {
	w.t.Helper()
	status, text, head := w.r.call("GET", path, viewer, "", headers...)
	return status, []byte(text), head
}

// tarOf makes a tar file of the files given, in the order of their names, and the manifest the Station would list for them.
func tarOf(t *testing.T, files map[string]string, names ...string) ([]byte, []map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	var manifest []map[string]any
	for _, name := range names {
		data := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(data))
		manifest = append(manifest, map[string]any{"path": name, "size": len(data), "sha256": hex.EncodeToString(sum[:]), "mode": 0o644})
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), manifest
}

// A step's log is read while the step runs, from the object its Station is writing: what is durable when the read begins, as plain text that
// is never an attachment, and a read that waits for bytes past the end of it is answered when they come.
func TestAStepsLogIsReadableWhileItRuns(t *testing.T) {
	w := startStepBytes(t)
	first, second := []byte("line one of the log\n"), []byte("line two\n")
	if status, body := w.appendLog(w.fence, 0, first); status != 200 {
		t.Fatalf("part one: %d %s", status, body)
	}
	status, body, head := w.getBytes(w.logPath())
	if status != 200 || !bytes.Equal(body, first) || head.Get("X-Log-Size") != strconv.Itoa(len(first)) || head.Get("X-Log-Complete") != "false" {
		t.Fatalf("the log while the step runs: %d %q %v", status, body, head)
	}
	if got := head.Get("Content-Type"); got != "text/plain; charset=utf-8" || head.Get("X-Content-Type-Options") != "nosniff" || head.Get("Content-Disposition") != "" {
		t.Errorf("the log is given as %q with nosniff %q and disposition %q", got, head.Get("X-Content-Type-Options"), head.Get("Content-Disposition"))
	}
	w.waitForBytes(len(first), second)
}

// waitForBytes reads the log past an offset with a wait, has the Station write more after a moment, and checks the answer holds it.
func (w *stepWorld) waitForBytes(offset int, more []byte) {
	t := w.t
	t.Helper()
	type read struct {
		status int
		body   []byte
	}
	got := make(chan read, 1)
	go func() {
		s, b, _ := w.getBytes(w.logPath() + "?offset=" + strconv.Itoa(offset) + "&wait_ms=15000")
		got <- read{s, b}
	}()
	if status, body := w.appendLog(w.fence, int64(offset), more); status != 200 {
		t.Fatalf("the part that is waited for: %d %s", status, body)
	}
	waited, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	select {
	case r := <-got:
		if r.status != 206 || !bytes.Equal(r.body, more) {
			t.Errorf("the read that waited: %d %q, want the part that came", r.status, r.body)
		}
	case <-waited.Done():
		t.Fatal("a read that waits for bytes was not answered when they came")
	}
}

// After the step has ended its log is read whole, from an offset, as its last bytes and as a range; an offset at the end is an empty answer
// and one past it is refused with the length of the log; the step lists its log; the reads are recorded and walled.
func TestAStepsLogIsReadInPartsAfterItEnded(t *testing.T) {
	w := startStepBytes(t)
	whole := "line one of the log\nline two\n"
	size := len(whole)
	if status, body := w.appendLog(w.fence, 0, []byte(whole)); status != 200 {
		t.Fatalf("the log: %d %s", status, body)
	}
	w.commitLog(w.fence, int64(size))
	w.finish(w.fence)
	for name, c := range map[string]struct {
		query, rng string
		status     int
		want, from string
	}{
		"the whole log":                    {"", "", 200, whole, ""},
		"the last bytes":                   {"?tail=9", "", 206, whole[size-9:], fmt.Sprintf("bytes %d-%d/%d", size-9, size-1, size)},
		"a part from an offset":            {"?offset=5&length=4", "", 206, whole[5:9], fmt.Sprintf("bytes 5-8/%d", size)},
		"a range":                          {"", "bytes=0-3", 206, whole[:4], fmt.Sprintf("bytes 0-3/%d", size)},
		"an offset at the end":             {"?offset=" + strconv.Itoa(size), "", 200, "", ""},
		"the attempt named":                {"?attempt=1", "", 200, whole, ""},
		"an offset past the end":           {"?offset=" + strconv.Itoa(size+1), "", 416, "", fmt.Sprintf("bytes */%d", size)},
		"a range that starts past the end": {"", fmt.Sprintf("bytes=%d-", size+5), 416, "", fmt.Sprintf("bytes */%d", size)},
	} {
		var headers []string
		if c.rng != "" {
			headers = []string{"Range", c.rng}
		}
		status, body, head := w.getBytes(w.logPath()+c.query, headers...)
		if status != c.status || (status < 400 && string(body) != c.want) || head.Get("Content-Range") != c.from {
			t.Errorf("%s: %d %q range %q, want %d %q range %q", name, status, body, head.Get("Content-Range"), c.status, c.want, c.from)
		}
	}
	if _, _, head := w.getBytes(w.logPath()); head.Get("X-Log-Complete") != "true" || head.Get("X-Log-Size") != strconv.Itoa(size) {
		t.Errorf("the log after the step ended says %v", head)
	}
	w.stepIsListedWithItsLog(size)
	w.logReadsAreRecordedAndWalled()
}

// stepIsListedWithItsLog says the list of the Flight's steps shows what the run page needs: that the attempt kept a log, how long it is and
// that the Station ended it.
func (w *stepWorld) stepIsListedWithItsLog(size int) {
	w.t.Helper()
	_, text, _ := w.r.call("GET", "/v1/organizations/acme/flights/"+w.flight.ID+"/steps", viewer, "")
	var list struct {
		Items []struct {
			Step        string `json:"step"`
			LogBytes    int64  `json:"log_bytes"`
			HasLog      bool   `json:"has_log"`
			LogComplete bool   `json:"log_complete"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(text), &list); err != nil || len(list.Items) != 1 || !list.Items[0].HasLog || !list.Items[0].LogComplete || list.Items[0].LogBytes != int64(size) {
		w.t.Errorf("the steps: %v %s", err, text)
	}
}

// logReadsAreRecordedAndWalled says the reads of a log are recorded as reads (the caller and the Flight, never what was read), that the text
// form answers a bounded piece with the offset to ask for next, and that another Organization and a caller who may not read are told what
// they are told for a log that is not there.
func (w *stepWorld) logReadsAreRecordedAndWalled() {
	t := w.t
	t.Helper()
	if n := w.entriesOf("acme", api.KindRead) + w.entriesOf("acme", api.KindReadCount); n == 0 {
		t.Errorf("the reads of the log were not recorded")
	}
	status, text, _ := w.r.call("GET", w.logPath()+"-text?length=5", viewer, "")
	var piece struct {
		Offset, NextOffset, Size int64
		Complete                 bool
		Text                     string
	}
	if err := json.Unmarshal([]byte(strings.NewReplacer(`"next_offset"`, `"nextoffset"`).Replace(text)), &piece); err != nil || status != 200 {
		t.Fatalf("the text of the log: %d %s %v", status, text, err)
	}
	if piece.Text != "line " || piece.NextOffset != 5 || !piece.Complete {
		t.Errorf("the text of the log: %+v", piece)
	}
	if status, text, _ = w.r.call("GET", w.logPath()+"-text?length=70000", viewer, ""); status != 400 {
		t.Errorf("a text read of more than the bound: %d %s", status, text)
	}
	other, otherBody, _ := w.r.call("GET", "/v1/organizations/globex/flights/"+w.flight.ID+"/steps/build/log", alice, "")
	absent, absentBody, _ := w.r.call("GET", "/v1/organizations/globex/flights/"+uuid.NewString()+"/steps/build/log", alice, "")
	sameProblem(t, "the log of a Flight of another Organization", other, []byte(otherBody), absent, []byte(absentBody))
	if other != 404 {
		t.Errorf("another Organization's log: %d", other)
	}
	if status, _, _ = w.r.call("GET", w.logPath(), outsider, ""); status != 404 {
		t.Errorf("a caller who may not read: %d", status)
	}
	if status, _, _ = w.r.call("GET", "/v1/organizations/acme/flights/"+w.flight.ID+"/steps/missing/log", viewer, ""); status != 404 {
		t.Errorf("the log of a step that is not there: %d", status)
	}
}

// artifactsOf sends both artifacts of the definition, as a Station does, and returns what it sent: the tar of each by name.
func (w *stepWorld) sendArtifacts(fence int64) (dist, reports []byte, results []map[string]any) {
	w.t.Helper()
	dist, distList := tarOf(w.t, map[string]string{"dist/hello.txt": "hello\n", "dist/app.bin": strings.Repeat("x", 3000)}, "dist/app.bin", "dist/hello.txt")
	reports, reportList := tarOf(w.t, map[string]string{"reports/r.txt": "report\n"}, "reports/r.txt")
	// The definition sorts the artifacts by name, so dist is the first slot.
	if status, body := w.sendWhole(fence, "artifact-1", dist); status != 200 {
		w.t.Fatalf("send dist: %d %s", status, body)
	}
	if status, body := w.sendWhole(fence, "artifact-2", reports); status != 200 {
		w.t.Fatalf("send reports: %d %s", status, body)
	}
	return dist, reports, []map[string]any{{"name": "dist", "manifest": distList}, {"name": "reports", "manifest": reportList}}
}

type keptArtifact struct {
	ID       string `json:"id"`
	Step     string `json:"step"`
	Attempt  int    `json:"attempt"`
	Name     string `json:"name"`
	Files    int    `json:"files"`
	Bytes    int64  `json:"bytes"`
	Manifest []struct {
		Path string `json:"path"`
	} `json:"manifest"`
}

func (w *stepWorld) artifacts() []keptArtifact {
	w.t.Helper()
	status, text, _ := w.r.call("GET", "/v1/organizations/acme/flights/"+w.flight.ID+"/artifacts", viewer, "")
	var page struct {
		Items []keptArtifact `json:"items"`
	}
	if err := json.Unmarshal([]byte(text), &page); err != nil || status != 200 {
		w.t.Fatalf("the artifacts: %d %s %v", status, text, err)
	}
	return page.Items
}

// An artifact is kept as one stored object with its list of files, listed on the Flight, and downloaded intact as an attachment that is
// never shown.
func TestAnArtifactIsListedAndDownloadedIntactAsAnAttachment(t *testing.T) {
	w := startStepBytes(t)
	dist, reports, results := w.sendArtifacts(w.fence)
	w.finish(w.fence, results...)
	list := w.artifacts()
	if len(list) != 2 || list[0].Name != "dist" || list[1].Name != "reports" || list[0].Files != 2 || list[0].Bytes != int64(len(dist)) || list[0].Step != "build" ||
		list[0].Attempt != 1 || len(list[0].Manifest) != 2 || list[0].Manifest[0].Path != "dist/app.bin" || list[1].Bytes != int64(len(reports)) {
		t.Fatalf("the artifacts: %+v", list)
	}
	before := w.entriesOf("acme", api.KindRead)
	status, body, head := w.getBytes(w.artifactPath(list[0].ID))
	if status != 200 || !bytes.Equal(body, dist) {
		t.Fatalf("the download: %d, %d bytes, want %d intact", status, len(body), len(dist))
	}
	checkAttachment(t, head, len(dist))
	w.rangesOfADownload(list[0].ID, dist)
	if n := w.entriesOf("acme", api.KindRead) - before; n != 4 {
		t.Errorf("four downloads were recorded as %d entries, one for each", n)
	}
}

// checkAttachment says a download is given as a file to save and never to show, of the length it has, and that ranges are taken.
func checkAttachment(t *testing.T, head http.Header, length int) {
	t.Helper()
	want := map[string]string{
		"Content-Type": "application/octet-stream", "X-Content-Type-Options": "nosniff", "Content-Disposition": "attachment; filename=dist.tar",
		"Content-Length": strconv.Itoa(length), "Accept-Ranges": "bytes",
	}
	for name, value := range want {
		if got := head.Get(name); got != value {
			t.Errorf("the download is given with %s %q, want %q", name, got, value)
		}
	}
}

// artifactPath is the address of an artifact of the Flight.
func (w *stepWorld) artifactPath(id string) string {
	return "/v1/organizations/acme/flights/" + w.flight.ID + "/artifacts/" + id
}

// rangesOfADownload asks for parts of an artifact: a range inside, the last bytes, and one past the end.
func (w *stepWorld) rangesOfADownload(id string, whole []byte) {
	t := w.t
	t.Helper()
	status, body, head := w.getBytes(w.artifactPath(id), "Range", "bytes=512-1023")
	if status != 206 || !bytes.Equal(body, whole[512:1024]) || head.Get("Content-Range") != fmt.Sprintf("bytes 512-1023/%d", len(whole)) {
		t.Errorf("a range of the download: %d %d bytes %q", status, len(body), head.Get("Content-Range"))
	}
	if status, body, _ = w.getBytes(w.artifactPath(id), "Range", "bytes=-100"); status != 206 || !bytes.Equal(body, whole[len(whole)-100:]) {
		t.Errorf("the last bytes of the download: %d %d bytes", status, len(body))
	}
	if status, _, head = w.getBytes(w.artifactPath(id), "Range", fmt.Sprintf("bytes=%d-", len(whole))); status != 416 || head.Get("Content-Range") != fmt.Sprintf("bytes */%d", len(whole)) {
		t.Errorf("a range past the end: %d %q", status, head.Get("Content-Range"))
	}
}

// Another Organization is told what it is told for an artifact that is not there, and so is a caller who may not read.
func TestAnArtifactOfAnotherOrganizationOrForACallerWhoMayNotReadIsNotFound(t *testing.T) {
	w := startStepBytes(t)
	_, _, results := w.sendArtifacts(w.fence)
	w.finish(w.fence, results...)
	list := w.artifacts()
	other, otherBody, _ := w.r.call("GET", "/v1/organizations/globex/flights/"+w.flight.ID+"/artifacts/"+list[0].ID, alice, "")
	absent, absentBody, _ := w.r.call("GET", "/v1/organizations/globex/flights/"+uuid.NewString()+"/artifacts/"+uuid.NewString(), alice, "")
	sameProblem(t, "an artifact of another Organization", other, []byte(otherBody), absent, []byte(absentBody))
	if status, _, _ := w.r.call("GET", w.artifactPath(list[0].ID), outsider, ""); status != 404 {
		t.Errorf("a caller who may not read downloaded: %d", status)
	}
	if status, _, _ := w.r.call("GET", w.artifactPath(uuid.NewString()), viewer, ""); status != 404 {
		t.Errorf("an artifact that is not there: %d", status)
	}
}

// another is a second Station of the pool the pipeline names.
func (w *stepWorld) another() *program {
	w.t.Helper()
	status, body := w.asAlice(w.r, "POST", "/v1/organizations/acme/station-pools/"+w.pool.String()+"/join-codes", map[string]any{"labels": []string{"linux"}, "uses": 1})
	var code access.JoinCode
	if err := json.Unmarshal(body, &code); status != 201 || err != nil {
		w.t.Fatalf("issue the code: %d %s", status, body)
	}
	st := newProgram(w.t, w.clk, "acme")
	if status, body = st.join(w.r, code.Code); status != 200 {
		w.t.Fatalf("join: %d %s", status, body)
	}
	return st
}

// objectsOf lists what the Stations wrote for the item under a fence, as the kernel notes it, with the bytes of each object.
func (w *stepWorld) objectsOf(fence int64) map[string][]byte {
	w.t.Helper()
	return readObjectsOf(w.t, w.parts[0], w.scopes["acme"], w.item, fence)
}

// wantLog fails the test when the step's log is not want.
func (w *stepWorld) wantLog(want string) {
	w.t.Helper()
	if status, log, _ := w.getBytes(w.logPath()); status != 200 || string(log) != want {
		w.t.Errorf("the log of the step: %d %q, want %q", status, log, want)
	}
}

// A Station that loses its hold of a step in the middle of an upload never gets a byte into the finished step. The Station holds the item
// under a fence and has written part of the log and an artifact; its lease ends, and the next claim fails the item as lost (a step
// that was begun is offered once: it may have had effects). A part of the Station whose request had passed the check just before still lands, in an object
// of its own fence, and the Station even ends the log; what it sends afterwards, and its result, are refused at once. The step keeps the log
// as it was then, since people need it most when a step ended without a result, and no artifact.
func TestAStationThatLostItsHoldNeverGetsAByteIntoTheFinishedStep(t *testing.T) {
	w := planStepBytes(t)
	first := w.st
	w.hold(first) // the Station holds the item and has read it: one that nobody began would be offered again
	old := w.fence
	staleOne, staleTwo := []byte("first Station, first part\n"), []byte("first Station, a part that was already on its way\n")
	if status, body := w.appendLog(old, 0, staleOne); status != 200 {
		t.Fatalf("the first part of the Station: %d %s", status, body)
	}
	staleArtifact, _ := tarOf(t, map[string]string{"dist/stale.txt": "stale\n"}, "dist/stale.txt")
	if status, body := w.sendWhole(old, "artifact-1", staleArtifact); status != 200 {
		t.Fatalf("the Station's artifact: %d %s", status, body)
	}
	// A request of the Station passes the check, and the lease ends before its bytes are written.
	scope := w.scopes["acme"]
	var passed stations.Plan
	if err := wall.InOrg(actortest.User(t.Context(), uuid.New(), uuid.New()), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		passed, err = w.parts[0].stations.objects.Plan(ctx, tx, scope, first.id, w.item, old, "log")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.clk.Advance(stations.Defaults().Lease + time.Second)
	second := w.another()
	if status, claimed := second.claim(w.r, "?wait=0"); status != 200 || len(claimed) != 0 {
		t.Fatalf("a claim after the lease ended: %d %+v, want the item failed as lost and handed to nobody", status, claimed)
	}
	ctx := actortest.User(t.Context(), uuid.New(), uuid.New())
	if _, err := w.parts[0].stations.objects.Append(ctx, passed, int64(len(staleOne)), bytes.NewReader(staleTwo), int64(len(staleTwo)), sumOf(staleTwo)); err != nil {
		t.Fatalf("the part of the request that had passed the check: %v", err)
	}
	if _, err := w.parts[0].stations.objects.CommitGrowing(ctx, passed, int64(len(staleOne)+len(staleTwo)), nil); err != nil {
		t.Fatalf("the end of the Station's log: %v", err)
	}
	// What the Station sends once its hold is gone is refused at once, whatever the object, and so is its result.
	w.st = first
	if status, body := w.appendLog(old, int64(len(staleOne)+len(staleTwo)), staleTwo); status != 409 {
		t.Errorf("a part after the hold was lost: %d %s, want 409", status, body)
	}
	if status, body := w.sendWhole(old, "artifact-2", staleArtifact); status != 409 {
		t.Errorf("an artifact after the hold was lost: %d %s, want 409", status, body)
	}
	if status, body := first.do(w.r, "PUT", "/v1/organizations/acme/flight-work/"+w.item.String()+"/step-result", map[string]any{
		"fence": old, "outcome": "succeeded", "code": "ok", "image_digest": "sha256:" + strings.Repeat("0a", 32),
	}); status != 409 {
		t.Errorf("a result after the hold was lost: %d %s, want 409", status, body)
	}
	// What the Station wrote is in objects of its own fence, and nothing else is there.
	if got := w.objectsOf(old); !bytes.Equal(got["log"], append(append([]byte{}, staleOne...), staleTwo...)) || len(got["artifact-1"]) == 0 {
		t.Errorf("the objects of the lost fence hold %q and %d bytes: they are the Station's own, and nothing else is there", got["log"], len(got["artifact-1"]))
	}
	// The step keeps the log and no artifact, though the Station wrote both: the artifact is let go of with the loss.
	// The loss is handed to a job, which fails the step. The job is due by the clock of the test.
	eventually(t, "the step whose Station lost it to be failed", func() bool {
		w.clk.Advance(time.Second)
		return strings.Contains(w.flightText("/steps"), `"cause":"station_lost"`)
	})
	w.wantLog(string(staleOne) + string(staleTwo))
	if list := w.artifacts(); len(list) != 0 {
		t.Errorf("the step kept %+v", list)
	}
}

// A Station is revoked in the middle of a step that is run again after its Station is lost. The server refuses it at once. It may be cut off
// and hear nothing of it, and then it runs the step until its lease ends: no Station is handed the next attempt before that, and one is then.
func TestARevokedStationsStepIsRunAgainOnlyWhenItsLeaseIsOver(t *testing.T) {
	w := planStep(t, "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make, retry: {times: 1, on: [infrastructure]}}\n")
	first := w.st
	w.hold(first)
	ends := w.clk.Now().Add(stations.Defaults().Lease)
	second := w.another()
	w.clk.Advance(20 * time.Second)
	if status, body := w.asAlice(w.r, "DELETE", "/v1/organizations/acme/stations/"+first.id.String(), nil); status != 204 {
		t.Fatalf("the revocation: %d %s", status, body)
	}
	if status, body := first.do(w.r, "PUT", "/v1/organizations/acme/station-items/"+w.item.String()+"/lease", map[string]int64{"fence": w.fence}); status != 401 {
		t.Fatalf("a renewal of the revoked Station: %d %s, want 401", status, body)
	}
	steps := func() string {
		_, text, _ := w.r.call("GET", "/v1/organizations/acme/flights/"+w.flight.ID+"/steps", viewer, "")
		return text
	}
	lookUntil(t, "a second attempt that waits", func() bool { // the clock stands before the lease ends
		if w.clk.Now().Before(ends.Add(-5 * time.Second)) {
			w.clk.Advance(3 * time.Second)
		}
		return strings.Contains(steps(), `"attempt":2`)
	})
	for w.clk.Now().Before(ends) {
		if status, claimed := second.claim(w.r, "?wait=0"); status != 200 || len(claimed) != 0 {
			t.Fatalf("%s before the lease of the revoked Station ends another one is handed %+v (%d)", ends.Sub(w.clk.Now()), claimed, status)
		}
		w.clk.Advance(time.Second)
	}
	eventually(t, "the second attempt", func() bool {
		w.clk.Advance(time.Second)
		status, claimed := second.claim(w.r, "?wait=0")
		return status == 200 && len(claimed) == 1 && claimed[0].Kind == "pipelines.step"
	})
}

// A log past the Organization's limit stops at it: the part that would pass it is refused whole, what was kept stays, and the step goes on
// to its own end with the log it has.
func TestALogPastItsLimitIsRefusedAndTheStepKeepsItsOutcome(t *testing.T) {
	w := startStepBytes(t, "pipelines.log_max_bytes=1048576")
	part := bytes.Repeat([]byte("x"), 600<<10)
	if status, body := w.appendLog(w.fence, 0, part); status != 200 {
		t.Fatalf("a part within the limit: %d %s", status, body)
	}
	if status, body := w.appendLog(w.fence, int64(len(part)), part); status != 422 {
		t.Errorf("a part past the limit: %d %s, want 422", status, body)
	}
	w.commitLog(w.fence, int64(len(part)))
	w.finish(w.fence)
	status, got, head := w.getBytes(w.logPath())
	if status != 200 || !bytes.Equal(got, part) || head.Get("X-Log-Complete") != "true" {
		t.Errorf("the log of the step: %d, %d bytes, want the part within the limit", status, len(got))
	}
	_, flight, _ := w.r.call("GET", "/v1/organizations/acme/flights/"+w.flight.ID, viewer, "")
	if !strings.Contains(strings.ReplaceAll(flight, " ", ""), `"status":"succeeded"`) {
		t.Errorf("the Flight: %s", flight)
	}
}

// An artifact past its limit is refused when its upload starts, the step still ends as the Station said, and the artifacts of a Flight are
// kept up to its budget: the first is kept and the one that would pass it is dropped and recorded.
func TestAnArtifactOverItsLimitIsRefusedAndTheFlightsBudgetKeepsTheFirstOnes(t *testing.T) {
	w := startStepBytes(t, "pipelines.artifact_max_bytes=1048576", "pipelines.artifact_max_flight_bytes=1048576")
	if status, body := w.st.do(w.r, "PUT", w.target+"artifact-1/start", access.StationObjectStart{Fence: w.fence, Size: 1<<20 + 1}); status != 422 {
		t.Errorf("an artifact over its limit: %d %s, want 422", status, body)
	}
	one := bytes.Repeat([]byte("a"), 700<<10)
	two := bytes.Repeat([]byte("b"), 700<<10)
	for slot, data := range map[string][]byte{"artifact-1": one, "artifact-2": two} {
		if status, body := w.sendWhole(w.fence, slot, data); status != 200 {
			t.Fatalf("send %s: %d %s", slot, status, body)
		}
	}
	w.finish(w.fence, map[string]any{"name": "dist", "manifest": []map[string]any{{"path": "dist/a", "size": len(one), "sha256": sumOf(one), "mode": 420}}},
		map[string]any{"name": "reports", "manifest": []map[string]any{{"path": "reports/b", "size": len(two), "sha256": sumOf(two), "mode": 420}}})
	list := w.artifacts()
	if len(list) != 1 || list[0].Name != "dist" || list[0].Bytes != int64(len(one)) {
		t.Fatalf("the artifacts kept: %+v", list)
	}
	if n := w.entriesOf("acme", pipelines.KindArtifactDropped); n != 1 {
		t.Errorf("%d artifacts recorded as dropped, want one", n)
	}
	_, flight, _ := w.r.call("GET", "/v1/organizations/acme/flights/"+w.flight.ID, viewer, "")
	if !strings.Contains(strings.ReplaceAll(flight, " ", ""), `"status":"succeeded"`) {
		t.Errorf("the Flight: %s", flight)
	}
}
