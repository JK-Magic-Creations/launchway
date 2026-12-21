package pipelines_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// bytesServer is the module over the wire with a store of bytes of its own, and a Flight whose build step kept a log and an artifact.
type bytesServer struct {
	*flightServer
	store    *fakeStore
	flight   string
	artifact uuid.UUID
}

const logText = "first line\nsecond line\n"

func newBytesServer(t *testing.T) *bytesServer {
	t.Helper()
	store := newStore()
	s := newFlightServerWith(t, pipelines.ModuleWith(store))
	s.pipeline(t, "payments", s.pool)
	started, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{}`)
	flightID, err := uuid.Parse(field(started.body, "id"))
	if err != nil {
		t.Fatal(err)
	}
	logObject := uuid.New()
	artifactObject := uuid.New()
	store.objects[logObject] = newObject(logText, true)
	store.objects[artifactObject] = newObject(strings.Repeat("0123456789", 10), true)
	attempt, artifact := uuid.New(), uuid.New()
	if err = s.units.Do(actortest.User(t.Context(), person, uuid.New()), s.scope, false, func(ctx context.Context, u *work.Unit) error {
		q := pipelinesdb.New(u.Tx())
		if _, ierr := q.InsertStepAttempt(ctx, pipelinesdb.InsertStepAttemptParams{
			OrgID: u.Organization(), ID: attempt, FlightID: flightID, Step: "build", Attempt: 1, Status: "succeeded", Needs: []byte(`[]`),
		}); ierr != nil {
			return ierr
		}
		if _, ierr := q.InsertStepAttempt(ctx, pipelinesdb.InsertStepAttemptParams{
			OrgID: u.Organization(), ID: uuid.New(), FlightID: flightID, Step: "lint", Attempt: 1, Status: "failed", Needs: []byte(`[]`),
		}); ierr != nil {
			return ierr
		}
		keep := pipelinesdb.KeepAttemptLogParams{OrgID: u.Organization(), ID: attempt, LogObjectID: &logObject}
		keep.LogBytes.Int64, keep.LogBytes.Valid = int64(len(logText)), true
		keep.ArtifactCount.Int32, keep.ArtifactCount.Valid = 1, true
		if _, ierr := q.KeepAttemptLog(ctx, keep); ierr != nil {
			return ierr
		}
		if _, ierr := q.InsertArtifact(ctx, pipelinesdb.InsertArtifactParams{
			OrgID: u.Organization(), ID: artifact, FlightID: flightID, AttemptID: attempt, Name: "dist", ObjectID: artifactObject,
			Files: 1, Bytes: 100, Manifest: []byte(`[{"path":"dist/a","size":3,"sha256":"` + strings.Repeat("ab", 32) + `","mode":420}]`),
		}); ierr != nil {
			return ierr
		}
		return u.Record(ctx, entry.Entry{Kind: pipelines.KindStepFinished, Target: entry.Ref{Kind: pipelines.TargetFlight, ID: flightID},
			Facts: map[string]any{"flight": flightID, "step": "build", "attempt": int64(1), "status": "succeeded", "cause": "", "image_digest": ""}})
	}); err != nil {
		t.Fatal(err)
	}
	return &bytesServer{flightServer: s, store: store, flight: flightID.String(), artifact: artifact}
}

// raw sends a GET and reads the answer as bytes.
func (b *bytesServer) raw(t *testing.T, token, path string, headers ...string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, b.ts.URL+"/v1/organizations/acme"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := b.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(data), res.Header
}

// The log of a step is read over the wire as plain text that is never an attachment, whole, from an offset, as its last bytes and as a range,
// with the headers that say how long it is and that the Station ended it; a read that cannot be given is the answer the contract names.
func TestTheLogOfAStepIsReadOverTheWire(t *testing.T) {
	b := newBytesServer(t)
	path := "/flights/" + b.flight + "/steps/build/log"
	status, body, head := b.raw(t, "maintainer", path)
	if status != 200 || body != logText || head.Get("X-Log-Size") != fmt.Sprint(len(logText)) || head.Get("X-Log-Complete") != "true" ||
		!strings.HasPrefix(head.Get("Content-Type"), "text/plain") || head.Get("Content-Disposition") != "" || head.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("the log: %d %q %v", status, body, head)
	}
	for name, c := range map[string]struct {
		query   string
		headers []string
		status  int
		want    string
	}{
		"from an offset":           {"?offset=11&length=6", nil, 206, "second"},
		"the last bytes":           {"?tail=5", nil, 206, "line\n"},
		"a range":                  {"", []string{"Range", "bytes=0-4"}, 206, "first"},
		"the attempt named":        {"?attempt=1", nil, 200, logText},
		"the end of the log":       {fmt.Sprintf("?offset=%d&wait_ms=5000", len(logText)), nil, 200, ""},
		"an offset past the end":   {fmt.Sprintf("?offset=%d", len(logText)+1), nil, 416, ""},
		"a wait that is too long":  {"?wait_ms=20001", nil, 400, ""},
		"a length that is too big": {"?length=16777217", nil, 400, ""},
		"an attempt that is not":   {"?attempt=2", nil, 404, ""},
	} {
		status, body, head = b.raw(t, "maintainer", path+c.query, c.headers...)
		if status != c.status || (status < 300 && body != c.want) {
			t.Errorf("%s: %d %q, want %d %q", name, status, body, c.status, c.want)
		}
		if status == 416 && head.Get("Content-Range") != fmt.Sprintf("bytes */%d", len(logText)) {
			t.Errorf("%s: Content-Range %q", name, head.Get("Content-Range"))
		}
	}
}

// A step that kept no log, one that is not there and a Flight that is not there have no log to read.
func TestALogThatIsNotThereIsNotFoundOverTheWire(t *testing.T) {
	b := newBytesServer(t)
	for name, path := range map[string]string{
		"a step that kept no log":      "/flights/" + b.flight + "/steps/lint/log",
		"a step that is not there":     "/flights/" + b.flight + "/steps/missing/log",
		"a Flight that is not there":   "/flights/" + uuid.NewString() + "/steps/build/log",
		"the text of a missing step":   "/flights/" + b.flight + "/steps/missing/log-text",
		"the text of a step with none": "/flights/" + b.flight + "/steps/lint/log-text",
	} {
		if status, _, _ := b.raw(t, "maintainer", path); status != 404 {
			t.Errorf("%s: %d", name, status)
		}
	}
}

// The text of a log is JSON with the offset to ask for next, bounded, and it takes the same attempts and the end of the log as the bytes do.
func TestTheTextOfALogIsReadOverTheWire(t *testing.T) {
	b := newBytesServer(t)
	path := "/flights/" + b.flight + "/steps/build/log-text"
	status, body, _ := b.raw(t, "maintainer", path+"?length=5")
	var got struct {
		Attempt    int    `json:"attempt"`
		Offset     int64  `json:"offset"`
		NextOffset int64  `json:"next_offset"`
		Size       int64  `json:"size"`
		Complete   bool   `json:"complete"`
		Untrusted  bool   `json:"untrusted"`
		Source     string `json:"source"`
		Text       string `json:"text"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || status != 200 || !got.Untrusted || got.Source != "step output" || got.Text != "first" || got.NextOffset != 5 || got.Size != int64(len(logText)) || !got.Complete || got.Attempt != 1 {
		t.Fatalf("the text: %d %s %v", status, body, err)
	}
	if status, body, _ = b.raw(t, "maintainer", path+"?tail=7"); status != 200 || !strings.Contains(body, `"text":"d line\n"`) {
		t.Errorf("the end of the log as text: %d %s", status, body)
	}
	for name, c := range map[string]struct {
		query  string
		status int
	}{"more than the bound": {"?length=65537", 400}, "a start past the end": {"?offset=500", 416}, "an attempt that is not there": {"?attempt=3", 404}} {
		if status, _, _ = b.raw(t, "maintainer", path+c.query); status != c.status {
			t.Errorf("%s: %d, want %d", name, status, c.status)
		}
	}
}

// listedArtifact is an artifact as the list shows it.
type listedArtifact struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Bytes    int64  `json:"bytes"`
	Files    int    `json:"files"`
	Manifest []struct {
		Path string `json:"path"`
	} `json:"manifest"`
}

// listArtifacts reads the list of the artifacts of the Flight over the wire.
func (b *bytesServer) listArtifacts(t *testing.T) []listedArtifact {
	t.Helper()
	status, body, _ := b.raw(t, "maintainer", "/flights/"+b.flight+"/artifacts")
	var page struct {
		Untrusted bool             `json:"untrusted"`
		Source    string           `json:"source"`
		Items     []listedArtifact `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &page); err != nil || status != 200 {
		t.Fatalf("the list: %d %s %v", status, body, err)
	}
	if !page.Untrusted || page.Source != "step output" {
		t.Errorf("the list is not marked as untrusted content: %s", body)
	}
	return page.Items
}

// The artifacts of a Flight are listed with the files of each.
func TestTheArtifactsOfAFlightAreListedOverTheWire(t *testing.T) {
	b := newBytesServer(t)
	items := b.listArtifacts(t)
	if len(items) != 1 {
		t.Fatalf("the list: %+v", items)
	}
	if got := items[0]; got.Name != "dist" || got.Bytes != 100 || got.ID != b.artifact.String() || len(got.Manifest) != 1 {
		t.Errorf("the artifact: %+v", got)
	}
}

// An artifact is downloaded as an attachment that is never shown, whole or in a range, and a range past the end is refused with the length.
func TestAnArtifactIsDownloadedAsAnAttachmentOverTheWire(t *testing.T) {
	b := newBytesServer(t)
	path := "/flights/" + b.flight + "/artifacts/" + b.artifact.String()
	status, body, head := b.raw(t, "maintainer", path)
	if status != 200 || body != strings.Repeat("0123456789", 10) || head.Get("Content-Disposition") != "attachment; filename=dist.tar" || head.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("the download: %d %d bytes %v", status, len(body), head)
	}
	if status, body, head = b.raw(t, "maintainer", path, "Range", "bytes=-5"); status != 206 || body != "56789" || head.Get("Content-Range") != "bytes 95-99/100" {
		t.Errorf("the last bytes: %d %q %q", status, body, head.Get("Content-Range"))
	}
	if status, _, head = b.raw(t, "maintainer", path, "Range", "bytes=100-"); status != 416 || head.Get("Content-Range") != "bytes */100" {
		t.Errorf("a range past the end: %d %q", status, head.Get("Content-Range"))
	}
}

// An artifact that is not on the Flight, an id that is not one and a Flight that is not there are not found, and a cursor that is not ours
// is refused.
func TestAnArtifactThatIsNotThereIsNotFoundOverTheWire(t *testing.T) {
	b := newBytesServer(t)
	for name, p := range map[string]string{
		"an artifact that is not on the Flight": "/flights/" + b.flight + "/artifacts/" + uuid.NewString(),
		"an id that is not one":                 "/flights/" + b.flight + "/artifacts/not-an-id",
		"a Flight that is not there":            "/flights/" + uuid.NewString() + "/artifacts/" + b.artifact.String(),
	} {
		if status, _, _ := b.raw(t, "maintainer", p); status != 404 && status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
	if status, _, _ := b.raw(t, "maintainer", "/flights/"+b.flight+"/artifacts?cursor=garbage"); status != 400 {
		t.Errorf("a cursor that is not ours: %d", status)
	}
}

// A server that gives the module no store of bytes keeps no log and no artifact: the log of a step is not found.
func TestAServerWithNoStoreOfBytesHasNoLogs(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	started, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{}`)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.ts.URL+"/v1/organizations/acme/flights/"+field(started.body, "id")+"/steps/build/log", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer maintainer")
	res, err := s.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = res.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 404 {
		t.Errorf("the log of a server with no store: %d", res.StatusCode)
	}
}
