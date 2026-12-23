package module_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// taking is a module that takes the report taker.result and binds fn for it.
func taking(fn module.ReportFunc) plain {
	m := with("taker", func(m *module.Manifest) {
		m.Reports = []module.ReportKind{{Kind: "taker.result", Explain: "A result."}}
	})
	m.start = func(_ context.Context, kit *module.Kit) error { return kit.Report("taker.result", fn) }
	return m
}

func ignore(context.Context, module.Taking, json.RawMessage) error { return nil }

// The manifest of a module that takes reports is held to its rules: a name of the module's own, once, that says what is reported.
func TestLoadRefusesAManifestWhoseReportsBreakTheRules(t *testing.T) {
	good := module.ReportKind{Kind: "taker.result", Explain: "A result."}
	for name, kinds := range map[string][]module.ReportKind{
		"another module's name": {{Kind: "other.result", Explain: "x"}},
		"no dot":                {{Kind: "takerresult", Explain: "x"}},
		"twice":                 {good, good},
		"says nothing":          {{Kind: "taker.result", Explain: " "}},
	} {
		if _, err := module.Load(with("taker", func(m *module.Manifest) { m.Reports = kinds })); !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A report is bound by the module that declared it: a module that declares one and binds none does not start, nor does one that binds what it
// did not declare, or no function.
func TestAModuleThatDeclaresAReportMustBindIt(t *testing.T) {
	for name, bind := range map[string]func(kit *module.Kit) error{
		"bound":     func(kit *module.Kit) error { return kit.Report("taker.result", ignore) },
		"not bound": func(*module.Kit) error { return nil },
		"another kind": func(kit *module.Kit) error {
			return errors.Join(kit.Report("taker.result", ignore), kit.Report("taker.other", ignore))
		},
		"twice": func(kit *module.Kit) error {
			return errors.Join(kit.Report("taker.result", ignore), kit.Report("taker.result", ignore))
		},
		"no function": func(kit *module.Kit) error { return kit.Report("taker.result", nil) },
	} {
		m := taking(nil)
		m.start = func(_ context.Context, kit *module.Kit) error { return bind(kit) }
		set, err := module.Load(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = set.Start(t.Context(), deps()); (name == "bound") != (err == nil) || err != nil && !errors.Is(err, module.ErrStart) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A binding after the start is refused: what a server takes is fixed when it starts.
func TestAReportIsNotBoundAfterTheStart(t *testing.T) {
	var kept *module.Kit
	m := taking(nil)
	m.start = func(_ context.Context, kit *module.Kit) error {
		kept = kit
		return kit.Report("taker.result", ignore)
	}
	set, err := module.Load(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps()); err != nil {
		t.Fatal(err)
	}
	if err = kept.Report("taker.result", ignore); !errors.Is(err, module.ErrStart) {
		t.Errorf("a binding after the start: %v", err)
	}
}

// reporting starts a taker with fn, a module that needs it and one that does not, and gives how each of the two reports.
func reporting(t *testing.T, fn module.ReportFunc) (needing, stranger *module.Reports) {
	t.Helper()
	sender := named("sender", "taker")
	sender.start = func(_ context.Context, kit *module.Kit) error { needing = kit.Reports(); return nil }
	other := named("stranger")
	other.start = func(_ context.Context, kit *module.Kit) error { stranger = kit.Reports(); return nil }
	set, err := module.Load(taking(fn), sender, other)
	if err != nil {
		t.Fatal(err)
	}
	started, err := set.Start(t.Context(), deps())
	if err != nil {
		t.Fatal(err)
	}
	if started.Reports("sender") != needing || started.Reports("nobody") != nil {
		t.Error("the set does not hand out the reporter of a module that started")
	}
	return needing, stranger
}

// inUnits runs work in units of modules on a database.
func inUnits(t *testing.T) func(name string, readOnly bool, do func(ctx context.Context, u *work.Unit)) {
	t.Helper()
	cell, _ := wall.NewCellWith(t, wall.Pool{}, fixture.Source())
	acme, checker := wall.NewOrganization(t, cell, "acme"), wall.Checker(t, cell)
	return func(name string, readOnly bool, do func(ctx context.Context, u *work.Unit)) {
		t.Helper()
		units := worktest.Units{Module: name, Recorder: recordtest.Memory(), Checker: checker}
		if err := units.Do(t.Context(), acme, readOnly, func(ctx context.Context, u *work.Unit) error { do(ctx, u); return nil }); err != nil {
			t.Fatal(err)
		}
	}
}

// A report reaches the module that takes it at once, for the sender's Organization and as the sender wrote it. What the taker is given is
// closed after the call, and an error of the taker is the sender's, whose own unit can go on.
func TestAReportIsTakenInTheTransactionOfTheSender(t *testing.T) {
	refused := errors.New("no")
	var kept module.Taking
	var got string
	var answer error
	sender, _ := reporting(t, func(_ context.Context, in module.Taking, body json.RawMessage) error {
		kept, got = in, string(body)
		return answer
	})
	inUnits(t)("sender", false, func(ctx context.Context, u *work.Unit) {
		if err := sender.Send(ctx, u, "taker.result", map[string]int{"run": 7}); err != nil || got != `{"run":7}` || kept.Organization != u.Organization() || !kept.Now.Equal(u.Now()) {
			t.Errorf("the taker got %q for %s at %s: %v", got, kept.Organization, kept.Now, err)
		}
		if _, err := tenancy.HoldToIndexes(ctx, kept.Tx); !errors.Is(err, tenancy.ErrLentClosed) {
			t.Errorf("the taker's transaction after the call: %v", err)
		}
		answer = refused
		if err := sender.Send(ctx, u, "taker.result", 1); !errors.Is(err, refused) {
			t.Errorf("the error of the taker: %v", err)
		}
		answer = nil
		if err := sender.Send(ctx, u, "taker.result", 2); err != nil {
			t.Errorf("a report after a refused one: %v", err)
		}
	})
}

// A report is refused, and the taker not called, from a module that does not need the taker, of a kind nobody declared, in the unit of
// another module, one that only reads and one that ended, and with a body that is too long or is not JSON.
func TestAReportThatBreaksTheRulesIsNotTaken(t *testing.T) {
	calls := 0
	sender, stranger := reporting(t, func(context.Context, module.Taking, json.RawMessage) error { calls++; return nil })
	in := inUnits(t)
	refuses := func(name string, from *module.Reports, ctx context.Context, u *work.Unit, kind string, body any) {
		t.Helper()
		if err := from.Send(ctx, u, kind, body); !errors.Is(err, module.ErrReport) {
			t.Errorf("%s: %v", name, err)
		}
	}
	atMost := strings.Repeat("a", module.MaxReportBody-2) // with its quotes the body is exactly the bound
	var ended *work.Unit
	in("stranger", false, func(ctx context.Context, u *work.Unit) {
		refuses("a module that does not need it", stranger, ctx, u, "taker.result", 1)
	})
	in("taker", false, func(ctx context.Context, u *work.Unit) {
		refuses("the unit of another module", sender, ctx, u, "taker.result", 1)
	})
	in("sender", true, func(ctx context.Context, u *work.Unit) {
		refuses("a unit that only reads", sender, ctx, u, "taker.result", 1)
	})
	in("sender", false, func(ctx context.Context, u *work.Unit) {
		ended = u
		refuses("no reporter", nil, ctx, u, "taker.result", 1)
		refuses("a kind nobody declared", sender, ctx, u, "taker.ghost", 1)
		refuses("too long", sender, ctx, u, "taker.result", atMost+"a")
		refuses("not JSON", sender, ctx, u, "taker.result", func() {})
		if calls != 0 {
			t.Errorf("the taker was called %d times", calls)
		}
		if err := sender.Send(ctx, u, "taker.result", atMost); err != nil || calls != 1 {
			t.Errorf("a body of the bound: %v, %d calls", err, calls)
		}
	})
	refuses("a unit that ended", sender, t.Context(), ended, "taker.result", 1)
	if calls != 1 {
		t.Errorf("the taker was called %d times", calls)
	}
}

// keepWidget is what a taker of these tests keeps of a report: a row of an Organization, in the transaction it was given.
func keepWidget(ctx context.Context, tx tenancy.Tx, organization uuid.UUID, name string) error {
	_, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: organization, ID: uuid.New(), Name: name})
	return err
}

// widgetsSeen is how many rows of takers the transaction of a unit sees.
func widgetsSeen(ctx context.Context, t *testing.T, u *work.Unit) int64 {
	t.Helper()
	n, err := fixturedb.New(u.Tx()).CountVisibleWidgets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A taker that is slow does not hold the sender for longer than ReportTime: the database ends its statement, what it wrote before is gone,
// the sender is told, and the sender's own unit can go on.
func TestASlowTakerIsEndedAndKeepsNothing(t *testing.T) {
	sender, _ := reporting(t, func(ctx context.Context, in module.Taking, _ json.RawMessage) error {
		if err := keepWidget(ctx, in.Tx, in.Organization, "before the wait"); err != nil {
			return err
		}
		return fixturedb.New(in.Tx).Sleep(ctx, 60)
	})
	inUnits(t)("sender", false, func(ctx context.Context, u *work.Unit) {
		began := time.Now()
		err := sender.Send(ctx, u, "taker.result", 1)
		if took := time.Until(began).Abs(); !tenancy.StatementTimedOut(err) || took < module.ReportTime || took > 4*module.ReportTime {
			t.Errorf("a slow taker was ended after %s: %v", took, err)
		}
		if n := widgetsSeen(ctx, t, u); n != 0 {
			t.Errorf("%d rows of the slow taker are kept", n)
		}
	})
}

// A report cannot cross to another Organization. A taker that writes for one is refused by the wall, and it sees no row of one. A taker that
// binds the transaction to another Organization, which only hostile code can try, fails the whole unit of the sender: nothing is kept for
// either.
func TestATakerCannotReachAnotherOrganization(t *testing.T) {
	cell, _ := wall.NewCellWith(t, wall.Pool{}, fixture.Source())
	acme, other, checker := wall.NewOrganization(t, cell, "acme"), wall.NewOrganization(t, cell, "other"), wall.Checker(t, cell)
	recorder := recordtest.Memory()
	if err := recorder.Registry().Declare("sender", entry.Spec{Kind: "sender.kept", Explain: "The sender kept a row."}); err != nil {
		t.Fatal(err)
	}
	in := func(scope tenancy.Scope, do func(ctx context.Context, u *work.Unit) error) error {
		return worktest.Units{Module: "sender", Recorder: recorder, Checker: checker}.Do(t.Context(), scope, false, do)
	}
	keep := func(ctx context.Context, u *work.Unit) error { // a row of the sender's own, with the entry it owes
		return errors.Join(keepWidget(ctx, u.Tx(), u.Organization(), "its own"), u.Record(ctx, entry.Entry{Kind: "sender.kept", Target: entry.Ref{Kind: "sender.row", ID: uuid.New()}}))
	}
	if err := in(other, keep); err != nil {
		t.Fatal(err)
	}
	foreign := other.Organization().ID()
	var take module.ReportFunc
	sender, _ := reporting(t, func(ctx context.Context, in module.Taking, body json.RawMessage) error { return take(ctx, in, body) })
	take = func(ctx context.Context, in module.Taking, _ json.RawMessage) error {
		if n, err := fixturedb.New(in.Tx).CountVisibleWidgets(ctx); err != nil || n != 0 {
			t.Errorf("the taker sees %d rows of the other Organization: %v", n, err)
		}
		return keepWidget(ctx, in.Tx, foreign, "smuggled")
	}
	if err := in(acme, func(ctx context.Context, u *work.Unit) error {
		if err := sender.Send(ctx, u, "taker.result", 1); !tenancy.IsWallViolation(err) {
			t.Errorf("a row for another Organization: %v", err)
		}
		return nil
	}); err != nil {
		t.Errorf("the unit of the sender after a taker that was refused: %v", err)
	}
	take = func(ctx context.Context, in module.Taking, _ json.RawMessage) error {
		return errors.Join(fixturedb.New(in.Tx).SetOrg(ctx, foreign.String()), keepWidget(ctx, in.Tx, foreign, "smuggled"))
	}
	if err := in(acme, func(ctx context.Context, u *work.Unit) error {
		if err := keep(ctx, u); err != nil {
			return err
		}
		return sender.Send(ctx, u, "taker.result", 1)
	}); !errors.Is(err, tenancy.ErrWrongOrganization) {
		t.Errorf("a unit whose taker bound it to another Organization: %v", err)
	}
	for name, want := range map[string]struct {
		scope tenancy.Scope
		rows  int64
	}{"the sender's": {acme, 0}, "the other": {other, 1}} {
		if err := in(want.scope, func(ctx context.Context, u *work.Unit) error {
			if n := widgetsSeen(ctx, t, u); n != want.rows {
				t.Errorf("%s Organization has %d rows, want %d", name, n, want.rows)
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
	}
}
