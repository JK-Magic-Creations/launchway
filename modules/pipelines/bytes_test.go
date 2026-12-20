package pipelines_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// fakeObject is an object of the fake store: the bytes it holds, and whether it was ended.
type fakeObject struct {
	mu    sync.Mutex
	data  []byte
	final bool
	wake  chan struct{}
}

func newObject(data string, final bool) *fakeObject {
	return &fakeObject{data: []byte(data), final: final, wake: make(chan struct{})}
}

func (o *fakeObject) append(more string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.data = append(o.data, more...)
	close(o.wake)
	o.wake = make(chan struct{})
}

func (o *fakeObject) state() blob.Growing {
	o.mu.Lock()
	defer o.mu.Unlock()
	return blob.Growing{Size: int64(len(o.data)), Final: o.final}
}

// fakeStore is the module's store of bytes for the tests: the objects Stations wrote for items, by fence, and the objects it holds.
type fakeStore struct {
	mu        sync.Mutex
	written   map[uuid.UUID]map[int64][]stations.WrittenObject
	current   map[uuid.UUID]int64
	objects   map[uuid.UUID]*fakeObject
	released  []uuid.UUID
	discarded []int64
	failWrite error
}

func newStore() *fakeStore {
	return &fakeStore{written: map[uuid.UUID]map[int64][]stations.WrittenObject{}, current: map[uuid.UUID]int64{}, objects: map[uuid.UUID]*fakeObject{}}
}

// put makes an object a Station wrote for the item under the fence, and answers its id.
func (s *fakeStore) put(item uuid.UUID, fence int64, name string, obj *fakeObject) uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := uuid.New()
	s.objects[id] = obj
	if s.written[item] == nil {
		s.written[item] = map[int64][]stations.WrittenObject{}
	}
	s.written[item][fence] = append(s.written[item][fence], stations.WrittenObject{Name: name, ID: id, Growing: name == "log", Committed: obj.final, Fence: fence})
	return id
}

func (s *fakeStore) Written(_ context.Context, _ *work.Unit, item uuid.UUID, fence int64) ([]stations.WrittenObject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failWrite != nil {
		return nil, s.failWrite
	}
	if fence == 0 {
		fence = s.current[item]
	}
	return slices.Clone(s.written[item][fence]), nil
}

func (s *fakeStore) Discard(_ context.Context, _ *work.Unit, _ uuid.UUID, keep int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.discarded = append(s.discarded, keep)
	return 0, nil
}

func (s *fakeStore) Release(_ context.Context, _ *work.Unit, id, _ uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.released = append(s.released, id)
	return nil
}

func (s *fakeStore) Read(_ context.Context, _ *work.Unit, id uuid.UUID) (pipelines.ObjectRead, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objects[id]
	if !ok {
		return nil, blob.ErrNotFound
	}
	return &fakeRead{o: o, state: o.state()}, nil
}

// fakeRead is a read decided in a unit: the state it found, and the object it opens after.
type fakeRead struct {
	o     *fakeObject
	state blob.Growing
}

func (r *fakeRead) State() blob.Growing { return r.state }

func (r *fakeRead) Open(_ context.Context, offset, length int64) (io.ReadCloser, blob.Growing, error) {
	r.o.mu.Lock()
	defer r.o.mu.Unlock()
	end := int64(len(r.o.data))
	if length >= 0 {
		end = min(end, offset+length)
	}
	if offset > end {
		offset = end
	}
	return io.NopCloser(bytes.NewReader(bytes.Clone(r.o.data[offset:end]))), blob.Growing{}, nil
}

func (r *fakeRead) Wait(ctx context.Context, after int64) (blob.Growing, error) {
	for {
		r.o.mu.Lock()
		size, final, wake := int64(len(r.o.data)), r.o.final, r.o.wake
		r.o.mu.Unlock()
		if size > after || final {
			return blob.Growing{Size: size, Final: final}, nil
		}
		select {
		case <-wake:
		case <-ctx.Done():
			return blob.Growing{Size: size}, ctx.Err()
		}
	}
}

const bytesDefinition = head + "  build:\n    run: make\n    artifacts:\n      - {name: reports, paths: [reports/]}\n      - {name: dist, paths: [dist/]}\n"

func manifestOf(paths ...string) []pipelines.ManifestEntry {
	out := make([]pipelines.ManifestEntry, 0, len(paths))
	for _, p := range paths {
		out = append(out, pipelines.ManifestEntry{Path: p, Size: 3, SHA256: strings.Repeat("ab", 32), Mode: 0o644})
	}
	return out
}

// bytesWorld is a Flight of one step whose item a Station holds and has read, with a store of bytes of the test's own.
type bytesWorld struct {
	*flightWorld
	store  *fakeStore
	flight pipelines.Flight
	held   held
}

func newBytesWorld(t *testing.T, name string) *bytesWorld {
	t.Helper()
	w := newFlightWorld(t)
	store := newStore()
	w.flights.UseByteStore(store)
	f := w.planFlight(t, name, bytesDefinition)
	h := w.take(t)
	store.current[h.item] = h.fence
	return &bytesWorld{flightWorld: w, store: store, flight: f, held: h}
}

func (b *bytesWorld) result(arts ...pipelines.ArtifactResult) pipelines.StepResult {
	r := okResult(b.held)
	r.Artifacts = arts
	return r
}

func (b *bytesWorld) artifacts(t *testing.T) []pipelines.Artifact {
	t.Helper()
	var out []pipelines.Artifact
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = b.flights.ListArtifacts(ctx, u, b.flight.ID, "", 0, "", 100)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func (b *bytesWorld) entries(kind entry.Kind) int {
	n := 0
	for _, e := range b.rec.Entries() {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

// A result notes the log and the artifacts of the fence it is accepted under, by the size the store holds and not the one the Station
// says, lets go of every other fence and of what was written and not reported, and the step lists what it kept.
func TestAResultNotesTheLogAndTheArtifactsOfTheFenceItAcceptsAndNothingElse(t *testing.T) {
	b := newBytesWorld(t, "payments")
	b.store.put(b.held.item, b.held.fence, "log", newObject("line one\nline two\n", true))
	dist := b.store.put(b.held.item, b.held.fence, "artifact-1", newObject(strings.Repeat("d", 700), true))
	reports := b.store.put(b.held.item, b.held.fence, "artifact-2", newObject(strings.Repeat("r", 300), true))
	unreported := b.store.put(b.held.item, b.held.fence, "artifact-3", newObject("never listed", true))
	b.store.put(b.held.item, b.held.fence+7, "log", newObject("a Station that lost the item wrote this", true))
	b.mustEnd(t, b.held, b.result(
		pipelines.ArtifactResult{Name: "dist", Manifest: manifestOf("dist/a", "dist/b")},
		pipelines.ArtifactResult{Name: "reports", Manifest: manifestOf("reports/x")},
	))
	step := b.stepsOf(t, b.flight.ID)["build"]
	if !step.HasLog || !step.LogComplete || step.LogBytes != int64(len("line one\nline two\n")) || step.Artifacts != 2 {
		t.Errorf("the step lists %+v", step)
	}
	got := b.artifacts(t)
	if len(got) != 2 || got[0].Name != "dist" || got[0].Bytes != 700 || got[0].Files != 2 || got[1].Name != "reports" || got[1].Bytes != 300 || got[0].Step != "build" || got[0].Attempt != 1 {
		t.Fatalf("the artifacts: %+v", got)
	}
	if !slices.Equal(b.store.discarded, []int64{b.held.fence}) {
		t.Errorf("what the store let go of by fence: %v, want everything but %d", b.store.discarded, b.held.fence)
	}
	if !slices.Equal(b.store.released, []uuid.UUID{unreported}) {
		t.Errorf("the objects let go of: %v, want only the one that was written and not listed (%v, %v are kept)", b.store.released, dist, reports)
	}
	if n := b.entries(pipelines.KindArtifactDropped); n != 0 {
		t.Errorf("%d artifacts were recorded as dropped", n)
	}
}

// An artifact the module cannot keep is dropped with its reason and recorded, its object is let go of, the step's outcome is what the Station
// said, and the others are kept.
func TestAnArtifactThatCannotBeKeptIsDroppedAndTheStepKeepsItsOutcome(t *testing.T) {
	for name, c := range map[string]struct {
		prepare  func(b *bytesWorld)
		artifact pipelines.ArtifactResult
		kept     int
	}{
		"a name the definition does not give": {func(b *bytesWorld) {}, pipelines.ArtifactResult{Name: "ghost", Manifest: manifestOf("a")}, 1},
		"an object that was never written": {func(b *bytesWorld) {
			delete(b.store.written[b.held.item], b.held.fence)
			b.store.put(b.held.item, b.held.fence, "artifact-2", newObject("reports", true))
		}, pipelines.ArtifactResult{Name: "dist", Manifest: manifestOf("a")}, 1},
		"an object that was not ended": {func(b *bytesWorld) {
			b.store.written[b.held.item][b.held.fence][0].Committed = false
			for id := range b.store.objects {
				if len(b.store.objects[id].data) == 700 {
					b.store.objects[id].final = false
				}
			}
		}, pipelines.ArtifactResult{Name: "dist", Manifest: manifestOf("a")}, 1},
		"more files than the setting": {func(b *bytesWorld) {
			if err := b.cell.SetModuleSetting(t.Context(), b.a.Organization(), pipelines.Name, pipelines.SettingArtifactMaxFiles, "2"); err != nil {
				t.Fatal(err)
			}
		}, pipelines.ArtifactResult{Name: "dist", Manifest: manifestOf("a", "b", "c")}, 1},
		"a list of files that is not plain": {func(b *bytesWorld) {}, pipelines.ArtifactResult{Name: "dist", Manifest: manifestOf("../outside")}, 1},
		"a name sent twice":                 {func(b *bytesWorld) {}, pipelines.ArtifactResult{Name: "reports", Manifest: manifestOf("reports/x")}, 2},
	} {
		b := newBytesWorld(t, "pay"+strings.ReplaceAll(strings.ToLower(name[:6]), " ", ""))
		b.store.put(b.held.item, b.held.fence, "artifact-1", newObject(strings.Repeat("d", 700), true))
		b.store.put(b.held.item, b.held.fence, "artifact-2", newObject(strings.Repeat("r", 300), true))
		c.prepare(b)
		arts := []pipelines.ArtifactResult{{Name: "reports", Manifest: manifestOf("reports/x")}, c.artifact}
		if name == "a name sent twice" {
			arts = []pipelines.ArtifactResult{{Name: "reports", Manifest: manifestOf("reports/x")}, c.artifact}
		}
		b.mustEnd(t, b.held, b.result(arts...))
		if step := b.stepsOf(t, b.flight.ID)["build"]; step.Status != "succeeded" {
			t.Errorf("%s: the step is %s", name, step.Status)
		}
		got := b.artifacts(t)
		if name != "a name sent twice" {
			if len(got) != c.kept {
				t.Errorf("%s: the Flight kept %+v", name, got)
			}
			if b.entries(pipelines.KindArtifactDropped) != 1 {
				t.Errorf("%s: %d artifacts recorded as dropped, want one", name, b.entries(pipelines.KindArtifactDropped))
			}
		} else if len(got) != 1 || b.entries(pipelines.KindArtifactDropped) != 1 {
			t.Errorf("%s: the Flight kept %+v and dropped %d", name, got, b.entries(pipelines.KindArtifactDropped))
		}
	}
}

// The artifacts of a Flight are kept up to its budget: the first ones are kept and one that would pass it is dropped.
func TestAFlightPastItsArtifactBudgetKeepsTheFirstOnes(t *testing.T) {
	b := newBytesWorld(t, "budget")
	if err := b.cell.SetModuleSetting(t.Context(), b.a.Organization(), pipelines.Name, pipelines.SettingArtifactMaxFlightBytes, fmt.Sprint(1<<20)); err != nil {
		t.Fatal(err)
	}
	b.store.put(b.held.item, b.held.fence, "artifact-1", newObject(strings.Repeat("d", 700<<10), true))
	b.store.put(b.held.item, b.held.fence, "artifact-2", newObject(strings.Repeat("r", 700<<10), true))
	b.mustEnd(t, b.held, b.result(
		pipelines.ArtifactResult{Name: "dist", Manifest: manifestOf("a")},
		pipelines.ArtifactResult{Name: "reports", Manifest: manifestOf("b")},
	))
	got := b.artifacts(t)
	if len(got) != 1 || got[0].Name != "dist" || b.entries(pipelines.KindArtifactDropped) != 1 {
		t.Errorf("the Flight kept %+v and dropped %d", got, b.entries(pipelines.KindArtifactDropped))
	}
	if len(b.store.released) != 1 {
		t.Errorf("the objects let go of: %v", b.store.released)
	}
}

// A log the Station did not end is not kept, and a store that cannot say what was written fails the report, which is then sent again.
func TestALogThatWasNotEndedIsNotKeptAndAStoreThatFailsFailsTheReport(t *testing.T) {
	b := newBytesWorld(t, "notended")
	b.store.put(b.held.item, b.held.fence, "log", newObject("never ended", false))
	b.mustEnd(t, b.held, b.result())
	if step := b.stepsOf(t, b.flight.ID)["build"]; step.HasLog || step.LogBytes != 0 {
		t.Errorf("a log that was not ended is listed: %+v", step)
	}
	failing := newBytesWorld(t, "failing")
	failing.store.failWrite = errors.New("the store is down")
	if _, err := failing.endStep(t, failing.held, failing.result()); err == nil {
		t.Fatal("a report was accepted while the store could not say what was written")
	}
	if step := failing.stepsOf(t, failing.flight.ID)["build"]; step.Status == "succeeded" {
		t.Errorf("the step ended though its report failed: %+v", step)
	}
}

// A log is read while the step runs, from the object its Station is writing, whole, from an offset, as its last bytes and as a range; a read
// at the end is empty, one past it is refused with the length, and a read that waits is answered when bytes come or the time is up.
func TestALogIsReadWhileTheStepRunsAndAfter(t *testing.T) {
	b := newBytesWorld(t, "running")
	live := newObject("0123456789", false)
	b.store.put(b.held.item, b.held.fence, "log", live)
	read := func(in pipelines.LogRead, want api.ByteRange) (string, api.FileInfo, error) {
		var file api.File
		if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			file, err = b.flights.LogFile(ctx, u, b.flight.ID, "build", in)
			return err
		}); err != nil {
			return "", api.FileInfo{}, err
		}
		rc, info, err := file.Open(t.Context(), want)
		if err != nil {
			return "", info, err
		}
		data, rerr := io.ReadAll(rc)
		return string(data), info, errors.Join(rerr, rc.Close())
	}
	for name, c := range map[string]struct {
		in         pipelines.LogRead
		want       api.ByteRange
		data       string
		start, tot int64
	}{
		"the whole log":      {pipelines.LogRead{}, api.ByteRange{}, "0123456789", 0, 10},
		"from an offset":     {pipelines.LogRead{Offset: 4, Length: 3}, api.ByteRange{}, "456", 4, 10},
		"the last bytes":     {pipelines.LogRead{Tail: 4}, api.ByteRange{}, "6789", 6, 10},
		"a range":            {pipelines.LogRead{}, api.ByteRange{Set: true, First: 2, Last: 3}, "23", 2, 10},
		"the end of the log": {pipelines.LogRead{Offset: 10}, api.ByteRange{}, "", 10, 10},
	} {
		got, info, err := read(c.in, c.want)
		if err != nil || got != c.data || info.Start != c.start || info.Total != c.tot || info.Media != "text/plain" ||
			info.Headers["X-Log-Size"] != "10" || info.Headers["X-Log-Complete"] != "false" {
			t.Errorf("%s: %q %+v %v", name, got, info, err)
		}
	}
	if _, _, err := read(pipelines.LogRead{Offset: 11}, api.ByteRange{}); err == nil {
		t.Error("a read past the end was answered")
	}
	// A read that waits is answered when bytes come.
	done := make(chan string, 1)
	go func() {
		got, _, _ := read(pipelines.LogRead{Offset: 10, Wait: 20 * time.Second}, api.ByteRange{})
		done <- got
	}()
	time.Sleep(200 * time.Millisecond)
	live.append("abc")
	select {
	case got := <-done:
		if got != "abc" {
			t.Errorf("the read that waited gave %q", got)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("a read that waits was not answered when bytes came")
	}
	// A read that waits and gets nothing is the empty answer at the end of the log, not an error.
	if got, info, err := read(pipelines.LogRead{Offset: 13, Wait: 100 * time.Millisecond}, api.ByteRange{}); err != nil || got != "" || info.Total != 13 {
		t.Errorf("a wait that ran out: %q %+v %v", got, info, err)
	}
	// The step has no other attempt, no other step and no store.
	for name, in := range map[string]pipelines.LogRead{"another attempt": {Attempt: 2}} {
		if _, _, err := read(in, api.ByteRange{}); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}

// An agent's text of a log is cut to whole characters, bounded, and says where to go on; the last bytes and a start past the end are
// asked for as the bytes' read is.
func TestTheTextOfALogIsBoundedAndCutToWholeCharacters(t *testing.T) {
	b := newBytesWorld(t, "text")
	text := strings.Repeat("\u00e9", 10) // twenty bytes of ten characters
	b.store.put(b.held.item, b.held.fence, "log", newObject(text, true))
	var read func(context.Context) (pipelines.LogText, error)
	ask := func(offset, limit int64, tail bool) (pipelines.LogText, error) {
		if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			read, err = b.flights.LogTextOf(ctx, u, b.flight.ID, "build", 0, offset, limit, tail)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return read(t.Context())
	}
	got, err := ask(0, 5, false)
	if err != nil || got.Text != "\u00e9\u00e9" || got.NextOffset != 4 || got.Size != 20 || !got.Complete || got.Offset != 0 {
		t.Errorf("five bytes: %+v %v", got, err)
	}
	if got, err = ask(4, 0, false); err != nil || got.Text != strings.Repeat("\u00e9", 8) || got.NextOffset != 20 {
		t.Errorf("the default limit: %+v %v", got, err)
	}
	if got, err = ask(0, 7, true); err != nil || got.Offset != 13 || got.Text == "" || got.NextOffset != 20 {
		t.Errorf("the last bytes: %+v %v", got, err)
	}
	if _, err = ask(21, 5, false); err == nil {
		t.Error("a start past the end was answered")
	}
	if got, err = ask(0, 1<<30, false); err != nil || got.NextOffset != 20 || len(got.Text) != 20 {
		t.Errorf("a limit past the bound: %+v %v", got, err)
	}
}

// An artifact is downloaded whole or in a range as a tar file named for it; one that is not on the Flight, or whose object is gone, is
// not found.
func TestAnArtifactIsDownloadedWholeOrInARange(t *testing.T) {
	b := newBytesWorld(t, "download")
	body := strings.Repeat("0123456789", 30)
	id := b.store.put(b.held.item, b.held.fence, "artifact-1", newObject(body, true))
	b.mustEnd(t, b.held, b.result(pipelines.ArtifactResult{Name: "dist", Manifest: manifestOf("dist/a")}))
	art := b.artifacts(t)[0]
	open := func(want api.ByteRange) (string, api.FileInfo, error) {
		var file api.File
		if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			file, _, err = b.flights.ArtifactFile(ctx, u, b.flight.ID, art.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		rc, info, err := file.Open(t.Context(), want)
		if err != nil {
			return "", info, err
		}
		data, rerr := io.ReadAll(rc)
		return string(data), info, errors.Join(rerr, rc.Close())
	}
	if got, info, err := open(api.ByteRange{}); err != nil || got != body || info.Name != "dist.tar" || info.Media != "application/octet-stream" || info.Total != 300 {
		t.Errorf("the whole artifact: %d bytes %+v %v", len(got), info, err)
	}
	if got, info, err := open(api.ByteRange{Set: true, First: 10, Last: 19}); err != nil || got != body[10:20] || info.Start != 10 || info.Length != 10 {
		t.Errorf("a range: %q %+v %v", got, info, err)
	}
	if _, _, err := open(api.ByteRange{Set: true, First: 300, Last: -1}); err == nil {
		t.Error("a range past the end was given")
	}
	delete(b.store.objects, id)
	err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) error {
		_, _, e := b.flights.ArtifactFile(ctx, u, b.flight.ID, art.ID)
		return e
	})
	if !errors.Is(err, pipelines.ErrNoArtifact) {
		t.Errorf("an artifact whose object is gone: %v", err)
	}
	err = b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) error {
		_, _, e := b.flights.ArtifactFile(ctx, u, b.flight.ID, uuid.New())
		return e
	})
	if !errors.Is(err, pipelines.ErrNoArtifact) {
		t.Errorf("an artifact that is not there: %v", err)
	}
	// Another Organization's Flight is not found.
	err = b.do(t, b.b, true, func(ctx context.Context, u *work.Unit) error {
		_, _, e := b.flights.ArtifactFile(ctx, u, b.flight.ID, art.ID)
		return e
	})
	if !errors.Is(err, pipelines.ErrNoFlight) {
		t.Errorf("a Flight of another Organization: %v", err)
	}
}

// The artifacts of a Flight are listed in pages by step, attempt and name.
func TestTheArtifactsOfAFlightArePaged(t *testing.T) {
	b := newBytesWorld(t, "paged")
	b.store.put(b.held.item, b.held.fence, "artifact-1", newObject("d", true))
	b.store.put(b.held.item, b.held.fence, "artifact-2", newObject("r", true))
	b.mustEnd(t, b.held, b.result(
		pipelines.ArtifactResult{Name: "dist", Manifest: manifestOf("a")}, pipelines.ArtifactResult{Name: "reports", Manifest: manifestOf("b")}))
	var first, second []pipelines.Artifact
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		if first, err = b.flights.ListArtifacts(ctx, u, b.flight.ID, "", 0, "", 1); err != nil {
			return err
		}
		second, err = b.flights.ListArtifacts(ctx, u, b.flight.ID, first[0].Step, first[0].Attempt, first[0].Name, 5)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || first[0].Name != "dist" || len(second) != 1 || second[0].Name != "reports" {
		t.Errorf("the pages: %+v then %+v", first, second)
	}
}

// A step that runs and has written nothing yet has a log that is there and empty, as bytes and as text, and asking for a range of it is
// not satisfiable; a step that has not begun has none.
func TestTheLogOfAStepThatHasWrittenNothingYetIsEmpty(t *testing.T) {
	b := newBytesWorld(t, "quiet")
	var file api.File
	var text func(context.Context) (pipelines.LogText, error)
	if err := b.do(t, b.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		if file, err = b.flights.LogFile(ctx, u, b.flight.ID, "build", pipelines.LogRead{}); err != nil {
			return err
		}
		text, err = b.flights.LogTextOf(ctx, u, b.flight.ID, "build", 0, 0, 0, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rc, info, err := file.Open(t.Context(), api.ByteRange{})
	if err != nil {
		t.Fatal(err)
	}
	data, rerr := io.ReadAll(rc)
	if cerr := rc.Close(); rerr != nil || cerr != nil || len(data) != 0 || info.Total != 0 || info.Headers["X-Log-Complete"] != "false" || info.Headers["X-Log-Size"] != "0" {
		t.Errorf("the empty log: %q %+v %v %v", data, info, rerr, cerr)
	}
	if _, _, err = file.Open(t.Context(), api.ByteRange{Set: true, First: 0, Last: 5}); err == nil {
		t.Error("a range of an empty log was given")
	}
	if got, terr := text(t.Context()); terr != nil || got.Text != "" || got.Size != 0 || got.Attempt != 1 {
		t.Errorf("the empty log as text: %+v %v", got, terr)
	}
}

// An attempt the queue lost lets go of whatever its Station ended for it: nothing reads it, so nothing is to keep it.
func TestALostAttemptLetsGoOfWhatItsStationWrote(t *testing.T) {
	b := newBytesWorld(t, "lostbytes")
	b.store.put(b.held.item, b.held.fence, "log", newObject("half a log", true))
	raw := b.lostRaw(t, b.stepsOf(t, b.flight.ID)["build"].ID, "")
	if err := b.lose(t, raw); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b.store.discarded, []int64{0}) {
		t.Errorf("what the store let go of by fence: %v, want everything", b.store.discarded)
	}
	if step := b.stepsOf(t, b.flight.ID)["build"]; step.HasLog || step.Status != "failed" || step.Cause != pipelines.CauseStationLost {
		t.Errorf("the lost attempt: %+v", step)
	}
}

// A report for an attempt that ended before it (the queue lost it) changes nothing of the attempt and keeps nothing of what the Station
// wrote: it is let go of.
func TestAReportForAnAttemptThatEndedKeepsNothingOfWhatTheStationWrote(t *testing.T) {
	b := newBytesWorld(t, "ended")
	b.store.put(b.held.item, b.held.fence, "log", newObject("written too late", true))
	raw := b.lostRaw(t, b.stepsOf(t, b.flight.ID)["build"].ID, "")
	if err := b.lose(t, raw); err != nil {
		t.Fatal(err)
	}
	b.store.discarded = nil
	b.mustEnd(t, b.held, b.result())
	if !slices.Equal(b.store.discarded, []int64{0}) {
		t.Errorf("what the store let go of after the late report: %v", b.store.discarded)
	}
	if step := b.stepsOf(t, b.flight.ID)["build"]; step.HasLog || step.Status != "failed" {
		t.Errorf("the attempt after the late report: %+v", step)
	}
}
