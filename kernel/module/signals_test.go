package module_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func signalling(change func(m *module.Manifest)) plain {
	return with("sender", func(m *module.Manifest) {
		m.Signals = []module.SignalKind{{Kind: "sender.happened", Explain: "Something happened."}}
		change(m)
	})
}

// The manifest of a module that sends signals is held to its rules: a signal is named with the module's name and a dot, once, and says
// what it tells; a subscription names a job of the short form that the module declares.
func TestLoadRefusesAManifestWhoseSignalsOrSubscriptionsBreakTheRules(t *testing.T) {
	good := module.SignalKind{Kind: "sender.happened", Explain: "Something happened."}
	for name, change := range map[string]func(m *module.Manifest){
		"another module's name": func(m *module.Manifest) { m.Signals = []module.SignalKind{{Kind: "other.happened", Explain: "x"}} },
		"no dot":                func(m *module.Manifest) { m.Signals = []module.SignalKind{{Kind: "senderhappened", Explain: "x"}} },
		"upper case":            func(m *module.Manifest) { m.Signals = []module.SignalKind{{Kind: "sender.Happened", Explain: "x"}} },
		"twice":                 func(m *module.Manifest) { m.Signals = []module.SignalKind{good, good} },
		"says nothing":          func(m *module.Manifest) { m.Signals = []module.SignalKind{{Kind: "sender.happened", Explain: " "}} },
		"a job that is not there": func(m *module.Manifest) {
			m.Subscriptions = []module.Subscription{{Signal: "sender.happened", Job: "sender.nothing"}}
		},
		"a long job": func(m *module.Manifest) {
			m.Jobs = []module.JobKind{{Kind: "sender.slow", Explain: "Slow.", Long: true}}
			m.Subscriptions = []module.Subscription{{Signal: "sender.happened", Job: "sender.slow"}}
		},
	} {
		if _, err := module.Load(signalling(change)); !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := module.Load(signalling(func(*module.Manifest) {})); err != nil {
		t.Errorf("a module with a signal and no subscriber: %v", err)
	}
}

// A subscription to a signal that no module declares, or that a module that is not needed declares, is refused with the set.
func TestLoadRefusesASubscriptionToASignalNoNeededModuleDeclares(t *testing.T) {
	sender := signalling(func(*module.Manifest) {})
	listener := func(needs []string, signal string) plain {
		return with("listener", func(m *module.Manifest) {
			m.Needs = needs
			m.Jobs = []module.JobKind{{Kind: "listener.hear", Explain: "Hears."}}
			m.Subscriptions = []module.Subscription{{Signal: signal, Job: "listener.hear"}}
		})
	}
	if _, err := module.Load(sender, listener([]string{"sender"}, "sender.happened")); err != nil {
		t.Errorf("a subscription to the signal of a needed module: %v", err)
	}
	if _, err := module.Load(sender, listener(nil, "sender.happened")); !errors.Is(err, module.ErrManifest) {
		t.Errorf("a sender that is not needed: %v", err)
	}
	if _, err := module.Load(sender, listener([]string{"sender"}, "sender.ghost")); !errors.Is(err, module.ErrManifest) {
		t.Errorf("a signal no module declares: %v", err)
	}
}

// A module started with no queue is given no way to send: its Signals are nil, and a send through them is refused, not lost.
func TestAModuleStartedWithNoQueueCannotSendASignal(t *testing.T) {
	var sent error
	var kit *module.Kit
	sender := signalling(func(*module.Manifest) {})
	sender.start = func(_ context.Context, k *module.Kit) error {
		kit = k
		return nil
	}
	set, err := module.Load(sender)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps()); err != nil {
		t.Fatal(err)
	}
	if kit.Signals() != nil {
		t.Error("a module with no queue was given signals")
	}
	sent = kit.Signals().Send(t.Context(), (*work.Unit)(nil), "sender.happened", uuid.New(), "x")
	if !errors.Is(sent, module.ErrSignal) {
		t.Errorf("a send with no queue: %v", sent)
	}
}
