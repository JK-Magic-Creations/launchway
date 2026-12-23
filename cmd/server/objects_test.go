package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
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
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The kinds the test module declares, and its kind of item.
const (
	writerLogKind      = "writer-log"
	writerArtifactKind = "writer-artifact"
	writerStep         = "writer.step"
	// writerLimit is the most either object of the test module holds: its setting's default.
	writerLimit = 4096
)

// writerModule is a module that has Stations write a log (which grows in parts) and an artifact (sent whole) for its items.
type writerModule struct{}

func (writerModule) Manifest() module.Manifest {
	return module.Manifest{
		Name:    "writer",
		Explain: "Has Stations write a log and an artifact for each item, for the tests of the objects Stations write.",
		Blobs: []blob.KindDecl{
			{Kind: writerLogKind, Class: blob.ClassOperational, LifetimeDays: 30},
			{Kind: writerArtifactKind, Class: blob.ClassOperational, LifetimeDays: 30},
		},
		Settings: []module.Setting{
			{Name: "max_log", Explain: "The most a log holds, in bytes.", Class: blob.ClassOperational, Type: module.SettingInt, Default: strconv.Itoa(writerLimit), Min: 1, Max: 1 << 20, Organization: true},
			{Name: "max_artifact", Explain: "The most an artifact holds, in bytes.", Class: blob.ClassOperational, Type: module.SettingInt, Default: strconv.Itoa(writerLimit), Min: 1, Max: 1 << 20, Organization: true},
		},
		Items: []module.ItemKind{{
			Kind: writerStep, Explain: "A step a Station runs and writes a log and an artifact of.",
			Writes: []module.Write{
				{Name: "log", BlobKind: writerLogKind, Growing: true, MaxBytesSetting: "max_log"},
				{Name: "artifact", BlobKind: writerArtifactKind, MaxBytesSetting: "max_artifact"},
			},
		}},
		// It has no operations: a Station reaches its objects through the kernel's routes.
		Contract: []byte("tags:\n  - name: writer\n    description: The module of the tests of the objects Stations write.\npaths: {}\n"),
		// It keeps nothing of its own, so it has nothing to refuse or erase.
		Participant: kindsParticipant{},
	}
}

func (writerModule) Start(context.Context, *module.Kit) error { return nil }

// writerWorld is a server with the test module, a Station of acme that joined, and an item of the module's kind that it holds.
type writerWorld struct {
	*stationWorld
	r      *running
	st     *program
	pool   uuid.UUID
	item   uuid.UUID
	fence  int64
	target string
}

func sumOf(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// startWriters starts a server with the test module and places its kinds of stored object for both Organizations.
func startWriters(t *testing.T) *writerWorld {
	t.Helper()
	w, servers := startStationsWith(t, 1, 0, []module.Module{writerModule{}})
	ctx := actortest.User(t.Context(), uuid.New(), uuid.New())
	for _, scope := range w.scopes {
		for _, kind := range []string{writerLogKind, writerArtifactKind} {
			if _, err := w.parts[0].blob.SetPlacement(ctx, scope, blob.Placement{Kind: kind, Store: storeID}); err != nil {
				t.Fatal(err)
			}
		}
	}
	return &writerWorld{stationWorld: w, r: servers[0]}
}

// hold has the Station of acme claim a new item of the module's kind.
func (w *writerWorld) hold() {
	w.t.Helper()
	if w.st == nil {
		w.st, w.pool = w.joined(w.r, "acme")
	}
	w.item = w.stationQueueKind(0, "acme", w.pool, writerStep, "linux")
	status, claimed := w.st.claim(w.r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Item != w.item {
		w.t.Fatalf("claimed %d %v, want %v", status, claimed, w.item)
	}
	w.fence = claimed[0].Fence
	w.target = "/v1/organizations/acme/station-items/" + w.item.String() + "/objects/"
}

// bytesCall sends bytes the way a Station does: signed for the body, with their SHA-256 in the header.
func (p *program) bytesCall(r *running, method, target string, data []byte, sum string) (int, []byte) {
	p.t.Helper()
	path, query, _ := strings.Cut(target, "?")
	token := p.jws(p.claims(method, path, query, "", data))
	ctx, cancel := context.WithCancel(p.t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, r.base+target, bytes.NewReader(data))
	if err != nil {
		p.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Station "+token)
	req.Header.Set("Content-Type", "application/octet-stream")
	if sum != "" {
		req.Header.Set("X-Content-SHA256", sum)
	}
	res, err := r.client.Do(ctx, req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			p.t.Log(cerr)
		}
	}()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		p.t.Fatal(err)
	}
	return res.StatusCode, answer
}

// appendTo appends a part to the log at offset under the fence.
func (w *writerWorld) appendTo(name string, fence, offset int64, data []byte) (int, []byte) {
	w.t.Helper()
	return w.st.bytesCall(w.r, "PUT", fmt.Sprintf("%s%s/parts?fence=%d&offset=%d", w.target, name, fence, offset), data, sumOf(data))
}

// received is the size an append answered.
func received(t *testing.T, body []byte) int64 {
	t.Helper()
	var got access.StationObjectAppended
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("the answer %s: %v", body, err)
	}
	return got.Received
}

// written reads what the module finds written for the item under the fence it asks about: the names, and the bytes of each object.
func (w *writerWorld) written(fence int64) map[string][]byte {
	w.t.Helper()
	return readObjectsOf(w.t, w.parts[0], w.scopes["acme"], w.item, fence)
}

// readObjectsOf lists the objects the Stations wrote for an item under a fence, as the kernel notes them, and reads the bytes of each.
func readObjectsOf(t *testing.T, p *parts, scope tenancy.Scope, item uuid.UUID, fence int64) map[string][]byte {
	t.Helper()
	var found []stations.Written
	if err := wall.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		found, err = p.stations.objects.ObjectsOf(ctx, tx, scope, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return readObjects(t, p, scope, found)
}

// readObjects reads the bytes of the objects a Station wrote, by name, as the blob part holds them.
func readObjects(t *testing.T, p *parts, scope tenancy.Scope, found []stations.Written) map[string][]byte {
	t.Helper()
	ctx := actortest.User(t.Context(), uuid.New(), uuid.New())
	out := map[string][]byte{}
	for _, o := range found {
		var rd io.ReadCloser
		var err error
		if o.Growing {
			rd, _, err = p.blob.OpenGrowing(ctx, scope, o.ID, 0, -1)
		} else {
			rd, err = p.blob.Open(ctx, scope, o.ID, 0, -1)
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rd)
		if err != nil {
			t.Fatal(err)
		}
		if err = rd.Close(); err != nil {
			t.Fatal(err)
		}
		out[o.Name] = data
	}
	return out
}

// A Station writes only objects the kind of its item declares, in the form it declares, within the module's setting, for an item it
// holds under the fence it names.
func TestAStationWritesOnlyTheObjectsItsItemAllows(t *testing.T) {
	w := startWriters(t)
	w.hold()
	part := []byte("first line of the log\n")
	status, body := w.appendTo("log", w.fence, 0, part)
	if status != 200 || received(t, body) != int64(len(part)) {
		t.Fatalf("a part of the declared log: %d %s", status, body)
	}
	for name, c := range map[string]struct {
		got  func() (int, []byte)
		want int
	}{
		"an object the kind does not declare":    {func() (int, []byte) { return w.appendTo("secrets", w.fence, 0, part) }, 404},
		"a part of an object that is sent whole": {func() (int, []byte) { return w.appendTo("artifact", w.fence, 0, part) }, 409},
		"a part over the module's limit":         {func() (int, []byte) { return w.appendTo("log", w.fence, int64(len(part)), make([]byte, writerLimit)) }, 422},
		"a fence the Station does not hold":      {func() (int, []byte) { return w.appendTo("log", w.fence+1, int64(len(part)), part) }, 409},
		"a start of an object that grows": {func() (int, []byte) {
			return w.st.do(w.r, "PUT", w.target+"log/start", map[string]int64{"fence": w.fence, "size": 10})
		}, 409},
		"a start of more than the limit": {func() (int, []byte) {
			return w.st.do(w.r, "PUT", w.target+"artifact/start", map[string]int64{"fence": w.fence, "size": writerLimit + 1})
		}, 422},
	} {
		if status, body = c.got(); status != c.want {
			t.Errorf("%s: %d %s, want %d", name, status, body, c.want)
		}
	}
	// Another Station of the Organization, which does not hold the item, writes nothing for it.
	other, _ := w.joinedPool(w.r, "acme", "others")
	if status, body = other.bytesCall(w.r, "PUT", fmt.Sprintf("%slog/parts?fence=%d&offset=%d", w.target, w.fence, len(part)), part, sumOf(part)); status != 409 {
		t.Errorf("a Station that does not hold the item: %d %s, want 409", status, body)
	}
	if got := w.written(w.fence); len(got) != 1 || !bytes.Equal(got["log"], part) {
		t.Errorf("the item holds %q, want the one part of the log and nothing else", got)
	}
}

// planFor is what the unit of a request finds for the Station of the world: the item held under the fence, and the object named.
func (w *writerWorld) planFor(fence int64, name string) stations.Plan {
	w.t.Helper()
	scope := w.scopes["acme"]
	var plan stations.Plan
	if err := wall.InOrg(actortest.User(w.t.Context(), uuid.New(), uuid.New()), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		plan, err = w.parts[0].stations.objects.Plan(ctx, tx, scope, w.st.id, w.item, fence, name)
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return plan
}

// A holder fenced out of an item never gets a byte into the item's finished objects: not when it asks after the fence moved, and not
// when its request had passed the check just before.
func TestAPartAfterTheFenceMovedIsRefused(t *testing.T) {
	w := startWriters(t)
	w.hold()
	old := w.fence
	first := []byte("written under the first fence\n")
	if status, body := w.appendTo("log", old, 0, first); status != 200 {
		t.Fatalf("a part under the first fence: %d %s", status, body)
	}
	// A request of the holder passes the check, and the fence moves before its bytes are written.
	passed := w.planFor(old, "log")
	w.clk.Advance(stations.Defaults().Lease + time.Second)
	status, claimed := w.st.claim(w.r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Item != w.item || claimed[0].Fence <= old {
		t.Fatalf("claim again: %d %v", status, claimed)
	}
	next := claimed[0].Fence
	stale := []byte("a stale holder's late part\n")
	if _, err := w.parts[0].stations.objects.Append(actortest.User(t.Context(), uuid.New(), uuid.New()), passed, int64(len(first)), bytes.NewReader(stale), int64(len(stale)), sumOf(stale)); err != nil {
		t.Fatalf("the part of the request that had passed: %v", err)
	}
	// Asking after the fence moved is refused at once, and writes nothing.
	if code, text := w.appendTo("log", old, int64(len(first)+len(stale)), stale); code != 409 {
		t.Errorf("a part under the lost fence: %d %s, want 409", code, text)
	}
	// The holder of the new fence writes its own log and commits it.
	second := []byte("written under the second fence\n")
	if code, text := w.appendTo("log", next, 0, second); code != 200 {
		t.Fatalf("a part under the new fence: %d %s", code, text)
	}
	status, body := w.st.do(w.r, "PUT", w.target+"log/commit", access.StationObjectCommit{Fence: next, Size: int64(len(second))})
	check(t, status, body, 200, "commit under the new fence")
	if got := w.written(next); len(got) != 1 || !bytes.Equal(got["log"], second) {
		t.Errorf("the finished item holds %q, want only what the holder of the new fence wrote", got)
	}
	// What the holder that was fenced out wrote is in an object of its own fence, which nothing reads.
	if got := w.written(old); string(got["log"]) != string(first)+string(stale) {
		t.Errorf("the objects of the lost fence hold %q, want its own parts, apart from the new fence's", got)
	}
}

// sendWholeObject sends an object whole as a Station does: the start, each part (twice when asked, to see it kept once) and the commit; it
// answers the answer of the commit, or of the first step that was refused.
func sendWholeObject(t *testing.T, st *program, r *running, target string, fence int64, name string, data []byte, twice bool) (int, []byte) {
	t.Helper()
	status, body := st.do(r, "PUT", target+name+"/start", access.StationObjectStart{Fence: fence, Size: int64(len(data))})
	if status != 200 {
		return status, body
	}
	var session access.StationObjectSession
	if err := json.Unmarshal(body, &session); err != nil || session.PartSize < 1 {
		t.Fatalf("the start answered %s: %v", body, err)
	}
	for n := 1; n <= session.Parts; n++ {
		lo := int64(n-1) * session.PartSize
		part := data[lo:min(int64(len(data)), lo+session.PartSize)]
		for range map[bool]int{false: 1, true: 2}[twice] {
			if status, body = st.bytesCall(r, "PUT", fmt.Sprintf("%s%s/parts/%d?fence=%d", target, name, n, fence), part, sumOf(part)); status != 200 {
				return status, body
			}
		}
	}
	return st.do(r, "PUT", target+name+"/commit", access.StationObjectCommit{Fence: fence, Size: int64(len(data))})
}

// uploadWhole sends an object whole for the item the world holds.
func (w *writerWorld) uploadWhole(fence int64, name string, data []byte, twice bool) (int, []byte) {
	w.t.Helper()
	return sendWholeObject(w.t, w.st, w.r, w.target, fence, name, data, twice)
}

// The same part sent twice is kept once, for a log that grows and for an object sent whole.
func TestTheSamePartTwiceIsStoredOnce(t *testing.T) {
	w := startWriters(t)
	w.hold()
	part := []byte("one part, sent twice\n")
	for i := range 2 {
		status, body := w.appendTo("log", w.fence, 0, part)
		if status != 200 || received(t, body) != int64(len(part)) {
			t.Fatalf("send %d: %d %s", i+1, status, body)
		}
	}
	status, body := w.st.do(w.r, "PUT", w.target+"log/commit", access.StationObjectCommit{Fence: w.fence, Size: int64(len(part))})
	check(t, status, body, 200, "commit the log")
	artifact := bytes.Repeat([]byte("artifact bytes\n"), 50)
	status, body = w.uploadWhole(w.fence, "artifact", artifact, true)
	check(t, status, body, 200, "send the artifact with every part twice")
	got := w.written(w.fence)
	if !bytes.Equal(got["log"], part) || !bytes.Equal(got["artifact"], artifact) {
		t.Errorf("the log is %q and the artifact %d bytes, want each kept once", got["log"], len(got["artifact"]))
	}
}

// A body that says it is larger than the class allows is refused before a byte of it is read: the server answers while the Station has
// sent only the head of the request.
func TestAPartOverTheClassBoundIsRefusedBeforeItIsRead(t *testing.T) {
	w := startWriters(t)
	w.hold()
	over := 16<<20 + 1
	target := fmt.Sprintf("%slog/parts?fence=%d&offset=0", w.target, w.fence)
	path, query, _ := strings.Cut(target, "?")
	token := w.st.jws(w.st.claims("PUT", path, query, "", nil))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", strings.TrimPrefix(w.r.base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := conn.Close(); cerr != nil {
			t.Log(cerr)
		}
	}()
	if err = conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	head := fmt.Sprintf("PUT %s HTTP/1.1\r\nHost: x\r\nAuthorization: Station %s\r\nContent-Type: application/octet-stream\r\nX-Content-SHA256: %s\r\nContent-Length: %d\r\n\r\n", target, token, sumOf(nil), over)
	if _, err = conn.Write([]byte(head)); err != nil {
		t.Fatal(err)
	}
	line := make([]byte, 64)
	n, err := conn.Read(line)
	if err != nil || !strings.HasPrefix(string(line[:n]), "HTTP/1.1 413") {
		t.Fatalf("the answer to a head that declares %d bytes and sends none: %q, %v, want 413 at once", over, line[:n], err)
	}
}

// A body that is not the bytes whose SHA-256 the Station declared is refused, and so is one that declares none.
func TestABadChecksumIsRefused(t *testing.T) {
	w := startWriters(t)
	w.hold()
	part := []byte("the bytes of a part\n")
	target := fmt.Sprintf("%slog/parts?fence=%d&offset=0", w.target, w.fence)
	for name, sum := range map[string]string{"the digest of other bytes": sumOf([]byte("other")), "no digest": "", "a digest in capitals": strings.ToUpper(sumOf(part))} {
		if status, body := w.st.bytesCall(w.r, "PUT", target, part, sum); status != 400 || name == "the digest of other bytes" && !strings.Contains(string(body), `"digest_mismatch"`) {
			t.Errorf("%s: %d %s, want 400 and the code that says to send it again", name, status, body)
		}
	}
	if got := w.written(w.fence); len(got) != 0 {
		t.Errorf("the item holds %q after parts that were refused", got)
	}
	if status, body := w.st.bytesCall(w.r, "PUT", target, part, sumOf(part)); status != 200 {
		t.Errorf("the part with its own digest: %d %s", status, body)
	}
}

// entriesOfKind counts the entries of a kind in the Organization's ledger.
func (w *writerWorld) entriesOfKind(kind entry.Kind) int { return w.entriesOf("acme", kind) }

// A log is one object: however many parts it takes, the ledger has the entry of its start and the entry of its commit, and none for a
// part or for the lease it is written under.
func TestOneLogObjectIsOneLedgerEntryHoweverManyParts(t *testing.T) {
	w := startWriters(t)
	w.hold()
	var offset int64
	for i := range 6 {
		part := []byte(fmt.Sprintf("line %d of the log\n", i))
		status, body := w.appendTo("log", w.fence, offset, part)
		if status != 200 {
			t.Fatalf("part %d: %d %s", i, status, body)
		}
		offset = received(t, body)
	}
	status, body := w.st.do(w.r, "PUT", w.target+"log/commit", access.StationObjectCommit{Fence: w.fence, Size: offset})
	check(t, status, body, 200, "commit the log")
	for kind, want := range map[entry.Kind]int{blob.KindGrowingStarted: 1, blob.KindGrowingCommitted: 1, blob.KindGrowingLeaseTaken: 0, blob.KindPartRecorded: 0} {
		if got := w.entriesOfKind(kind); got != want {
			t.Errorf("the ledger has %d entries of %s after six parts, want %d", got, kind, want)
		}
	}
}

// A Station of another Organization writes nothing for an item of this one, and what it is told is what it is told for an item that is
// not there.
func TestAStationOfAnotherOrganizationWritesNothingAndLearnsNothing(t *testing.T) {
	w := startWriters(t)
	w.hold()
	globex, _ := w.joined(w.r, "globex")
	part := []byte("not yours\n")
	theirs := "/v1/organizations/globex/station-items/" + w.item.String() + "/objects/log/parts?fence=" + strconv.FormatInt(w.fence, 10) + "&offset=0"
	missing := "/v1/organizations/globex/station-items/" + uuid.NewString() + "/objects/log/parts?fence=" + strconv.FormatInt(w.fence, 10) + "&offset=0"
	aStatus, aBody := globex.bytesCall(w.r, "PUT", theirs, part, sumOf(part))
	bStatus, bBody := globex.bytesCall(w.r, "PUT", missing, part, sumOf(part))
	sameProblem(t, "an item of another Organization and one that is not there", aStatus, aBody, bStatus, bBody)
	if aStatus != 409 {
		t.Errorf("a write for an item of another Organization: %d %s, want 409", aStatus, aBody)
	}
	if got := w.written(w.fence); len(got) != 0 {
		t.Errorf("the item holds %q after a Station of another Organization wrote", got)
	}
}
