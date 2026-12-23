package module_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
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
	cell, _ := wall.NewCellWith(t, wall.Pool{})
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
