package module_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func validName(string) error { return nil }

func decideNothing(context.Context, *work.Unit, string, string, func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
	return uuid.Nil, 0, false, nil
}

func judgeNothing(context.Context, *work.Unit, uuid.UUID, []api.RefChange) (api.RefPlan, error) {
	return api.RefPlan{}, nil
}

// bind starts a module whose start is fn and returns what its start answered.
func bind(t *testing.T, fn func(*module.Kit) error) (*module.Started, error) {
	t.Helper()
	set, err := module.Load(plain{man: named("notes").man, start: func(_ context.Context, k *module.Kit) error { return fn(k) }})
	if err != nil {
		t.Fatal(err)
	}
	return set.Start(t.Context(), deps())
}

func transportOf(k *module.Kit) error {
	return k.Transport("/git/{org}/{name}", []string{"info/refs"}, validName, decideNothing, nil)
}

// A judge is bound after the transport it judges for, once, never nil, and never after the start; what is bound is what the wiring asks for.
func TestAJudgeIsBoundToTheTransportOfItsModuleOnly(t *testing.T) {
	var kept *module.Kit
	called := 0
	judged := uuid.New()
	var gotRepo uuid.UUID
	var gotChanges []api.RefChange
	bound := func(_ context.Context, _ *work.Unit, repo uuid.UUID, changes []api.RefChange) (api.RefPlan, error) {
		called++
		gotRepo, gotChanges = repo, changes
		return api.RefPlan{DenyNonFastForward: true}, nil
	}
	started, err := bind(t, func(k *module.Kit) error {
		kept = k
		return errors.Join(transportOf(k), k.TransportJudge(bound))
	})
	if err != nil {
		t.Fatal(err)
	}
	judge := started.TransportJudge("notes")
	if judge == nil {
		t.Fatal("the judge the module bound is not given to the wiring")
	}
	plan, err := judge(t.Context(), nil, judged, []api.RefChange{{Ref: "refs/heads/main"}})
	if err != nil || !plan.DenyNonFastForward || called != 1 || gotRepo != judged || len(gotChanges) != 1 || gotChanges[0].Ref != "refs/heads/main" {
		t.Errorf("the judge was called with what was asked: %+v %v, %d calls, %v %v", plan, err, called, gotRepo, gotChanges)
	}
	if started.TransportJudge("other") != nil {
		t.Error("a module that bound no judge was given one")
	}
	if err = kept.TransportJudge(judgeNothing); !errors.Is(err, module.ErrStart) {
		t.Errorf("a judge bound after the start: %v", err)
	}
}

func TestAJudgeThatIsNotBoundWhereItBelongsRefusesTheStart(t *testing.T) {
	cases := map[string]func(k *module.Kit) error{
		"a judge with no transport": func(k *module.Kit) error { return k.TransportJudge(judgeNothing) },
		"a nil judge": func(k *module.Kit) error {
			return errors.Join(transportOf(k), k.TransportJudge(nil))
		},
	}
	for name, fn := range cases {
		if _, err := bind(t, func(k *module.Kit) error {
			if err := fn(k); err != nil {
				if !errors.Is(err, module.ErrStart) {
					t.Errorf("%s: %v", name, err)
				}
				return err
			}
			return nil
		}); !errors.Is(err, module.ErrStart) {
			t.Errorf("%s: the start answered %v", name, err)
		}
	}
	// A second judge replaces the first: the last one bound is the one asked.
	var which string
	started, err := bind(t, func(k *module.Kit) error {
		return errors.Join(transportOf(k),
			k.TransportJudge(func(context.Context, *work.Unit, uuid.UUID, []api.RefChange) (api.RefPlan, error) {
				which = "first"
				return api.RefPlan{}, nil
			}),
			k.TransportJudge(func(context.Context, *work.Unit, uuid.UUID, []api.RefChange) (api.RefPlan, error) {
				which = "second"
				return api.RefPlan{}, nil
			}))
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = started.TransportJudge("notes")(t.Context(), nil, uuid.Nil, nil); err != nil || which != "second" {
		t.Errorf("two judges: %q %v, want the second asked", which, err)
	}
}

// The transport itself: what is declared is given back whole and cloned, and what is refused is named.
func TestATransportIsBoundOnceWithWhatItNeeds(t *testing.T) {
	started, err := bind(t, func(k *module.Kit) error { return transportOf(k) })
	if err != nil {
		t.Fatal(err)
	}
	path, routes, _, _, record, ok := started.Transport("notes")
	if !ok || path != "/git/{org}/{name}" || len(routes) != 1 || record != nil {
		t.Errorf("the transport: %q %v %v", path, routes, ok)
	}
	if _, _, _, _, _, ok = started.Transport("other"); ok {
		t.Error("a transport of a module that declared none")
	}
	for name, fn := range map[string]func(k *module.Kit) error{
		"twice":         func(k *module.Kit) error { return errors.Join(transportOf(k), transportOf(k)) },
		"no name check": func(k *module.Kit) error { return k.Transport("/p", []string{"r"}, nil, decideNothing, nil) },
		"no decide":     func(k *module.Kit) error { return k.Transport("/p", []string{"r"}, validName, nil, nil) },
		"no routes":     func(k *module.Kit) error { return k.Transport("/p", nil, validName, decideNothing, nil) },
	} {
		if _, err = bind(t, fn); !errors.Is(err, module.ErrStart) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
