package api_test

import (
	"context"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const (
	fileAsked entry.Kind = "files.asked"
	fileKept  entry.Kind = "files.kept"
)

// laterWorld is a server whose putTestFile records that it was asked, and then does what the test says in the two steps after its unit.
func laterWorld(t *testing.T, put func(w *world, call *api.PartCall)) *world {
	t.Helper()
	var w *world
	m := &filesModule{}
	m.put = func(ctx context.Context, call *api.PartCall, _ api.Bytes) (taken, error) {
		put(w, call)
		return taken{}, recordFile(ctx, call.Unit, fileAsked)
	}
	w = newWorld(t, options{modules: []api.Module{m}, tweak: func(w *world, _ *api.Config) {
		if err := w.rec.Registry().Declare("files", entry.Spec{Kind: fileAsked, Explain: "A file was asked for."}, entry.Spec{Kind: fileKept, Explain: "A file was kept."}); err != nil {
			t.Fatal(err)
		}
	}})
	return w
}

func recordFile(ctx context.Context, u *work.Unit, kind entry.Kind) error {
	return u.Record(ctx, entry.Entry{Kind: kind, Target: entry.Ref{Kind: "files.file", ID: uuid.NewSHA1(uuid.NameSpaceURL, []byte("notes"))}})
}

func (w *world) putFile() reply {
	return w.do("PUT", filePath+"notes", "alice", "x", "Content-Type", "application/octet-stream", "X-Content-SHA256", sum("x"))
}

// rowsOf are the entries of a kind that committed.
func (w *world) rowsOf(kind entry.Kind) []entry.Row {
	return slices.DeleteFunc(w.rec.Entries(), func(r entry.Row) bool { return r.Kind != kind })
}

// The first unit has committed when away runs, and record runs after it in a unit of the same Organization, principal and request, whose
// answer is the answer. The permission is asked for once.
func TestTheSecondUnitRunsAfterTheFirstCommittedAndInItsName(t *testing.T) {
	var steps []string
	var asked int32
	w := laterWorld(t, func(w *world, call *api.PartCall) {
		org, actor, request := call.Unit.Organization(), call.Unit.Actor(), call.Unit.Call()
		first := call.Unit
		api.LaterUnit(call.OrgCall, func(context.Context) error {
			steps = append(steps, "away")
			if len(w.rowsOf(fileAsked)) != 1 || first.Err() == nil {
				t.Error("the first unit is not over when away runs")
			}
			w.authz.revoke("alice") // what away did is recorded all the same
			asked = w.authz.calls.Load()
			return nil
		}, func(ctx context.Context, second *api.OrgCall) (any, error) {
			steps = append(steps, "record")
			u := second.Unit
			type name struct {
				org    uuid.UUID
				actor  entry.Actor
				call   entry.Call
				module string
			}
			got, want := name{u.Organization(), u.Actor(), u.Call(), u.Module()}, name{org, actor, request, "files"}
			if u == first || got != want || u.ReadOnly() {
				t.Errorf("the second unit is of %+v, want %+v", got, want)
			}
			if until, ok := ctx.Deadline(); !ok || time.Until(until) > api.LaterUnitTime {
				t.Errorf("the second unit ends at %v", until)
			}
			return taken{}, recordFile(ctx, u, fileKept)
		})
	})
	if got := w.putFile(); got.status != http.StatusNoContent {
		t.Fatalf("the answer: %d %s", got.status, got.body)
	}
	if strings.Join(steps, " ") != "away record" || len(w.rowsOf(fileKept)) != 1 {
		t.Errorf("the steps %v, %d entries", steps, len(w.rowsOf(fileKept)))
	}
	if now := w.authz.calls.Load(); now != asked || asked == 0 {
		t.Errorf("the permission was asked for %d times before the second unit and %d after", asked, now)
	}
}

// LastLook runs between the first unit and away, in a read-only unit of the same Organization, principal and request that is over when away
// starts. An error of it is the answer, and then nothing runs away and nothing is recorded for it.
func TestTheLastLookRunsInAReadOnlyUnitRightBeforeAway(t *testing.T) {
	for name, fails := range map[string]bool{"it ends well": false, "it fails": true} {
		t.Run(name, func(t *testing.T) {
			var steps []string
			w := laterWorld(t, func(_ *world, call *api.PartCall) {
				first := call.Unit
				org, actor, request := first.Organization(), first.Actor(), first.Call()
				var looked *work.Unit
				api.LaterUnit(call.OrgCall, func(context.Context) error {
					steps = append(steps, "away")
					if looked == nil || looked.Err() == nil {
						t.Error("the unit of the last look is not over when away runs")
					}
					return nil
				}, func(ctx context.Context, second *api.OrgCall) (any, error) {
					steps = append(steps, "record")
					return taken{}, recordFile(ctx, second.Unit, fileKept)
				})
				api.LastLook(call.OrgCall, func(_ context.Context, u *work.Unit) error {
					steps, looked = append(steps, "look"), u
					if !u.ReadOnly() || first.Err() == nil || u.Organization() != org || u.Actor() != actor || u.Call() != request {
						t.Errorf("the last look has the unit of %v, read-only %v", u.Actor(), u.ReadOnly())
					}
					if fails {
						return api.NewError("unavailable", "Not now.")
					}
					return nil
				})
			})
			got := w.putFile()
			want, status, kept := "look away record", http.StatusNoContent, 1
			if fails {
				want, status, kept = "look", http.StatusServiceUnavailable, 0
			}
			if got.status != status || strings.Join(steps, " ") != want || len(w.rowsOf(fileKept)) != kept {
				t.Errorf("answered %d %s after %v, %d entries", got.status, got.body, steps, len(w.rowsOf(fileKept)))
			}
		})
	}
}

// recheckedAuthn is an Authenticator whose callers' credentials end when gone is set.
type recheckedAuthn struct {
	api.Authenticator
	gone atomic.Bool
}

func (a *recheckedAuthn) RecheckCredential(context.Context, api.Principal) error {
	if a.gone.Load() {
		return api.ErrUnauthenticated
	}
	return nil
}

// A credential that ended once the first unit let go of it starts no work outside: what the first unit wrote stays, for the job of the
// operation, and the caller is refused.
func TestNothingRunsAwayForACredentialThatEndedAfterTheFirstUnit(t *testing.T) {
	var authn *recheckedAuthn
	m := &filesModule{}
	ran := false
	m.put = func(ctx context.Context, call *api.PartCall, _ api.Bytes) (taken, error) {
		api.LaterUnit(call.OrgCall, func(context.Context) error { ran = true; return nil }, func(context.Context, *api.OrgCall) (any, error) { ran = true; return taken{}, nil })
		authn.gone.Store(true)
		return taken{}, recordFile(ctx, call.Unit, fileAsked)
	}
	w := newWorld(t, options{modules: []api.Module{m}, tweak: func(w *world, cfg *api.Config) {
		authn = &recheckedAuthn{Authenticator: cfg.Authenticator}
		cfg.Authenticator = authn
		if err := w.rec.Registry().Declare("files", entry.Spec{Kind: fileAsked, Explain: "A file was asked for."}); err != nil {
			t.Fatal(err)
		}
	}})
	if got := w.putFile(); got.status != http.StatusUnauthorized || ran || len(w.rowsOf(fileAsked)) != 1 {
		t.Errorf("answered %d %s, ran %v, %d entries", got.status, got.body, ran, len(w.rowsOf(fileAsked)))
	}
}

// Once away is done the caller's leaving does not end the record.
func TestTheSecondUnitIsWrittenWhenTheCallerHasGone(t *testing.T) {
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	done := make(chan error, 1)
	w := laterWorld(t, func(_ *world, call *api.PartCall) {
		api.LaterUnit(call.OrgCall, func(ctx context.Context) error {
			leave()
			<-ctx.Done() // away sees that the caller left
			return nil
		}, func(ctx context.Context, second *api.OrgCall) (any, error) {
			done <- ctx.Err()
			return taken{}, recordFile(ctx, second.Unit, fileKept)
		})
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, w.ts.URL+filePath+"notes", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer alice")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Content-SHA256", sum("x"))
	if resp, derr := w.ts.Client().Do(req); derr == nil {
		t.Errorf("a caller that left was answered: %d %v", resp.StatusCode, resp.Body.Close())
	}
	limit, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	select {
	case err = <-done:
		if err != nil {
			t.Errorf("the second unit began ended: %v", err)
		}
	case <-limit.Done():
		t.Fatal("the second unit did not run once the caller had gone")
	}
	// The request is over for the server once its caller left, so the test waits for the unit.
	for len(w.rowsOf(fileKept)) == 0 {
		if limit.Err() != nil {
			t.Fatal("what away did was not recorded")
		}
		runtime.Gosched()
	}
}

// What fails is the answer: an error of away runs no second unit, and one of record writes nothing of it. The first unit stands in both, with
// the job that ends what they left.
func TestAnErrorOfEitherStepIsTheAnswerAndTheFirstUnitStands(t *testing.T) {
	for name, c := range map[string]struct{ away, record error }{
		"away":   {away: api.NewError("not_found", "It is not there.")},
		"record": {record: api.NewError("not_found", "It is not there.")},
	} {
		ran := false
		w := laterWorld(t, func(_ *world, call *api.PartCall) {
			api.LaterUnit(call.OrgCall, func(context.Context) error { return c.away }, func(ctx context.Context, second *api.OrgCall) (any, error) {
				ran = true
				if err := recordFile(ctx, second.Unit, fileKept); err != nil {
					return nil, err
				}
				return taken{}, c.record
			})
		})
		if got := w.putFile(); got.status != http.StatusNotFound {
			t.Errorf("%s: the answer is %d", name, got.status)
		}
		if ran != (c.away == nil) || len(w.rowsOf(fileKept)) != 0 || len(w.rowsOf(fileAsked)) != 1 {
			t.Errorf("%s: record ran: %v, %d entries of it and %d of the first unit", name, ran, len(w.rowsOf(fileKept)), len(w.rowsOf(fileAsked)))
		}
	}
}

// A record that ends with KeepAndRefuse keeps what it wrote and answers the error: how the second unit takes back what the first one left.
func TestTheSecondUnitCanKeepWhatItWroteAndAnswerAnError(t *testing.T) {
	w := laterWorld(t, func(_ *world, call *api.PartCall) {
		api.LaterUnit(call.OrgCall, func(context.Context) error { return nil }, func(ctx context.Context, second *api.OrgCall) (any, error) {
			api.KeepAndRefuse(second, api.NewError("not_found", "It is not there."))
			return taken{}, recordFile(ctx, second.Unit, fileKept)
		})
	})
	if got := w.putFile(); got.status != http.StatusNotFound || len(w.rowsOf(fileKept)) != 1 {
		t.Errorf("the answer is %d, %d entries of the second unit, want 404 and one", got.status, len(w.rowsOf(fileKept)))
	}
}

// The second unit is the last: it leaves no work for later.
func TestTheSecondUnitLeavesNothingForLater(t *testing.T) {
	away := func(context.Context) error { return nil }
	for name, leave := range map[string]func(second *api.OrgCall){
		"a third unit": func(second *api.OrgCall) {
			api.LaterUnit(second, away, func(context.Context, *api.OrgCall) (any, error) { return taken{}, nil })
		},
		"work after it": func(second *api.OrgCall) {
			api.Later(second.Call, func(context.Context) (any, error) { return taken{}, nil })
		},
	} {
		w := laterWorld(t, func(_ *world, call *api.PartCall) {
			api.LaterUnit(call.OrgCall, away, func(ctx context.Context, second *api.OrgCall) (any, error) {
				leave(second)
				return taken{}, recordFile(ctx, second.Unit, fileKept)
			})
		})
		if got := w.putFile(); got.status != http.StatusInternalServerError || len(w.rowsOf(fileKept)) != 0 {
			t.Errorf("%s: %d, %d entries", name, got.status, len(w.rowsOf(fileKept)))
		}
	}
}

// The first unit keeps what it wrote and answers the error too.
func TestAUnitCanKeepWhatItWroteAndAnswerAnError(t *testing.T) {
	w := laterWorld(t, func(_ *world, call *api.PartCall) {
		api.KeepAndRefuse(call.OrgCall, api.NewError("not_found", "It is not there."))
	})
	if got := w.putFile(); got.status != http.StatusNotFound || len(w.rowsOf(fileAsked)) != 1 {
		t.Errorf("the answer is %d, %d entries, want 404 and one", got.status, len(w.rowsOf(fileAsked)))
	}
}
