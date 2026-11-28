package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

func takenSession(t *testing.T, e *Engine, actor string, limit int) string {
	t.Helper()
	id, err := e.EnqueueInspect(InspectRequest{Target: inspectTarget(), Kind: InspectExec, Params: []byte(`{"max_seconds":60}`), Actor: actor, Follow: true, SessionLimit: limit})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE inspect_requests SET state = 'taken', taken_until = ? WHERE id = ?`, e.now().Add(time.Minute).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Sessions: a person's open sessions and an Airfield's are bounded, and
// sessions do not count against followed logs.
func TestSessionLimits(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	for i := 0; i < 2; i++ {
		takenSession(t, e, "ada", 2)
	}
	if _, err := e.EnqueueInspect(InspectRequest{Target: inspectTarget(), Kind: InspectExec, Actor: "ada", Follow: true, SessionLimit: 2}); !errors.Is(err, ErrConflict) {
		t.Fatalf("a third session for one person: %v", err)
	}
	for i := 0; i < MaxStreamsPerUser; i++ { // her sessions leave room for followed logs
		if _, err := e.EnqueueInspect(InspectRequest{Target: inspectTarget(), Kind: InspectLogs, Actor: "ada", Follow: true}); err != nil {
			t.Fatalf("log stream %d: %v", i, err)
		}
	}
	for i := 2; i < MaxAirfieldSessions; i++ {
		takenSession(t, e, "p"+string(rune('a'+i)), 5)
	}
	if _, err := e.EnqueueInspect(InspectRequest{Target: inspectTarget(), Kind: InspectDebug, Actor: "zed", Follow: true, SessionLimit: 5}); !errors.Is(err, ErrConflict) {
		t.Fatalf("a session beyond the environment's limit: %v", err)
	}
}

// Input travels to the runner; only the session's own person may send it;
// a runner of another Airfield may not take it; the runner is told to stop
// when the session ends.
func TestSessionInputRelay(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	id := takenSession(t, e, "ada", 3)
	if err := e.PushSessionInput(id, "bob", "x"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("another person's input: %v", err)
	}
	if err := e.PushSessionInput(id, "ada", string(make([]byte, MaxInputBytes+1))); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an oversized frame: %v", err)
	}
	for _, b := range []string{"one", "two"} {
		if err := e.PushSessionInput(id, "ada", b); err != nil {
			t.Fatal(err)
		}
	}
	frames, stop, err := e.TakeSessionInput(context.Background(), []string{"kind"}, id, 0, time.Second)
	if err != nil || stop || len(frames) != 2 || frames[0].Body != "one" || frames[1].Seq != 2 {
		t.Fatalf("%+v %v %v", frames, stop, err)
	}
	if frames, _, _ = e.TakeSessionInput(context.Background(), []string{"kind"}, id, 2, 50*time.Millisecond); len(frames) != 0 {
		t.Fatalf("frames again: %+v", frames)
	}
	if _, _, err := e.TakeSessionInput(context.Background(), []string{"other"}, id, 0, 0); !errors.Is(err, ErrForbidden) {
		t.Fatalf("another environment's runner: %v", err)
	}
	e.CancelInspect(id, "the person closed it")
	if _, stop, _ := e.TakeSessionInput(context.Background(), []string{"kind"}, id, 2, 0); !stop {
		t.Fatal("the runner is not told to stop")
	}
	if err := e.PushSessionInput(id, "ada", "late"); !errors.Is(err, ErrConflict) {
		t.Fatalf("input after the end: %v", err)
	}
	s, err := e.SessionOf(id)
	if err != nil || s.State != InspectCanceled || s.Actor != "ada" || s.Kind != InspectExec {
		t.Fatalf("%+v %v", s, err)
	}
	// The input of a day-old session is removed with it.
	clk.Add(25 * time.Hour)
	e.purgeInspectNow(e.now().UnixMilli())
	var n int
	_ = e.db.QueryRow(`SELECT count(*) FROM inspect_chunks WHERE request_id = ?`, id+".in").Scan(&n)
	if n != 0 {
		t.Fatalf("%d input frames kept", n)
	}
}

func TestSessionLifeIsBounded(t *testing.T) {
	if d := sessionLife([]byte(`{"max_seconds":99999999}`)); d > time.Hour+10*time.Second {
		t.Fatalf("an unbounded session: %v", d)
	}
	if d := sessionLife([]byte(`{"max_seconds":120}`)); d != 125*time.Second {
		t.Fatalf("%v", d)
	}
}

func TestRecordingKeysAreFenced(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if _, err := e.OpenAccessRecording(context.Background(), "artifacts/x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read outside the recordings: %v", err)
	}
}

// Two requests at once cannot both pass a person's limit.
func TestSessionLimitHoldsUnderRace(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.EnqueueInspect(InspectRequest{Target: inspectTarget(), Kind: InspectExec, Actor: "ada", Follow: true, SessionLimit: 1}); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("%d sessions opened against a limit of 1", ok)
	}
}

// What a person typed is dropped once the runner has taken it, and with the session's end.
func TestTypedInputIsNotKept(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	id := takenSession(t, e, "ada", 3)
	for _, b := range []string{"secret-1", "secret-2"} {
		if err := e.PushSessionInput(id, "ada", b); err != nil {
			t.Fatal(err)
		}
	}
	frames, _, _ := e.TakeSessionInput(context.Background(), []string{"kind"}, id, 0, time.Second)
	if len(frames) != 2 {
		t.Fatalf("%+v", frames)
	}
	// The next poll says it has both: they are forgotten, and the numbering goes on.
	_, _, _ = e.TakeSessionInput(context.Background(), []string{"kind"}, id, 2, 20*time.Millisecond)
	if n, _ := e.SessionInputKept(id); n != 0 {
		t.Fatalf("%d typed frames kept after delivery", n)
	}
	if err := e.PushSessionInput(id, "ada", "after"); err != nil {
		t.Fatal(err)
	}
	if f, _, _ := e.TakeSessionInput(context.Background(), []string{"kind"}, id, 2, time.Second); len(f) != 1 || f[0].Seq != 3 || f[0].Body != "after" {
		t.Fatalf("numbering broke: %+v", f)
	}
	e.SessionDone(id)
	if n, _ := e.SessionInputKept(id); n != 0 {
		t.Fatalf("%d kept after the end", n)
	}
}

func TestStartAddressIsOneTime(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if !e.ClaimSessionStart("ins_a", 1) || e.ClaimSessionStart("ins_a", 1) || !e.ClaimSessionStart("ins_a", 2) || !e.ClaimSessionStart("ins_b", 1) {
		t.Fatal("the start of a session must be claimed once")
	}
}
