package module

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// SignalKind is a kind of signal a module sends: a short notice that something happened, queued as a job for each module that
// subscribed, in the transaction of the change that caused it. A signal is not a record: the entry of the ledger says what
// happened; the signal makes the other modules act on it.
type SignalKind struct {
	// Kind is the signal's name: the module's name, a dot and lower-case letters, digits, '_' and '-'.
	Kind string
	// Explain says what the signal tells.
	Explain string
}

// Subscription is a module's handler for a signal of another module: the kernel queues a job of kind Job, which the module
// declares in Jobs and binds with Kit.Job, for every signal of kind Signal sent in the Organization. The module needs the module
// that sends the signal (Needs).
type Subscription struct {
	Signal string
	Job    string
}

// SignalBody is what the job of a subscription is given as its payload: the signal's kind, its id (the same for every delivery of
// the one signal: a handler that has seen it does nothing), and the payload the sender gave. Delivery is at least once, within the
// Organization of the unit that sent the signal and no other.
type SignalBody struct {
	Version int             `json:"v"`
	Signal  string          `json:"signal"`
	ID      uuid.UUID       `json:"id"`
	Payload json.RawMessage `json:"payload"`
}

// ErrSignal means a signal was not sent: its kind is not one the module declared, or it has no id.
var ErrSignal = errors.New("module: the signal is not sent")

// MaxSignalPayload is the most bytes of payload a signal carries; a larger fact is kept in a blob and the signal names it.
const MaxSignalPayload = 64 << 10

var signalKindName = regexp.MustCompile(`^[a-z][a-z0-9]{0,30}\.[a-z][a-z0-9_-]{0,63}$`)

// maxSignalKind is the longest a signal's name can be: a module's name (at most 31 bytes), a dot and 64 more. With ":" and an id (36
// bytes) it is the key of the job's deduplication, which the queue holds to 200 bytes: it always fits, and the test of the bound says so.
const maxSignalKind = 31 + 1 + 64

// Signals is how a module sends the signals its manifest declares (Kit.Signals).
type Signals struct {
	module string
	kinds  map[string]bool
	to     map[string][]string
	queue  *jobs.Units
}

// Send queues the job of every subscription to the signal, in the transaction of the unit and for its Organization: they exist
// when the unit commits and not otherwise. id names the signal (the id of the thing that happened, such as the push); the same
// signal sent twice is queued once while the first waits. The unit must be the module's own, and the kind one it declared.
func (s *Signals) Send(ctx context.Context, u *work.Unit, signal string, id uuid.UUID, payload any) error {
	if s == nil || s.queue == nil {
		return fmt.Errorf("%w: there is no queue", ErrSignal)
	}
	if !s.kinds[signal] || u.Module() != s.module {
		return fmt.Errorf("%w: %q is not a signal module %q declared", ErrSignal, signal, s.module)
	}
	if id == uuid.Nil {
		return fmt.Errorf("%w: the signal has no id", ErrSignal)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSignal, err)
	}
	if len(raw) > MaxSignalPayload {
		return fmt.Errorf("%w: the payload is %d bytes, more than %d", ErrSignal, len(raw), MaxSignalPayload)
	}
	body := SignalBody{Version: 1, Signal: signal, ID: id, Payload: raw}
	for _, job := range s.to[signal] {
		if _, err = jobs.EnqueueSubscriber(ctx, s.queue, u, job, body, jobs.DedupKey(signal+":"+id.String())); err != nil {
			return err
		}
	}
	return nil
}

// Signals is how the module sends its signals. Nil when the server gave no queue.
func (k *Kit) Signals() *Signals { return k.signals }

// subscribers maps each signal to the jobs queued for it, in the order of the modules.
func (s *Set) subscribers() map[string][]string {
	out := map[string][]string{}
	for _, m := range s.manifests {
		for _, sub := range m.Subscriptions {
			out[sub.Signal] = append(out[sub.Signal], sub.Job)
		}
	}
	return out
}

func newSignals(man Manifest, to map[string][]string, queue *jobs.Units) *Signals {
	if queue == nil {
		return nil
	}
	kinds := make(map[string]bool, len(man.Signals))
	for _, k := range man.Signals {
		kinds[k.Kind] = true
	}
	return &Signals{module: man.Name, kinds: kinds, to: to, queue: queue}
}

func checkSignals(m Manifest) error {
	seen := map[string]bool{}
	for _, s := range m.Signals {
		switch {
		case !signalKindName.MatchString(s.Kind) || len(s.Kind) > maxSignalKind || !strings.HasPrefix(s.Kind, m.Name+"."):
			return fmt.Errorf("the signal %q is not its name, a dot and a lower-case name", s.Kind)
		case seen[s.Kind]:
			return fmt.Errorf("the signal %s is declared twice", s.Kind)
		case strings.TrimSpace(s.Explain) == "":
			return fmt.Errorf("the signal %s says nothing of what it tells", s.Kind)
		}
		seen[s.Kind] = true
	}
	for _, sub := range m.Subscriptions {
		if !slices.ContainsFunc(m.Jobs, func(j JobKind) bool { return j.Kind == sub.Job && !j.Long }) {
			return fmt.Errorf("the subscription to %s names %s, which the module does not declare as a job of the short form", sub.Signal, sub.Job)
		}
	}
	return nil
}

// checkSubscriptions holds each subscription to a signal some module in the set declares, and the subscriber to need its sender.
func (s *Set) checkSubscriptions() error {
	owner := map[string]string{}
	for _, m := range s.manifests {
		for _, sg := range m.Signals {
			owner[sg.Kind] = m.Name
		}
	}
	for _, m := range s.manifests {
		for _, sub := range m.Subscriptions {
			from, ok := owner[sub.Signal]
			switch {
			case !ok:
				return fmt.Errorf("%w: module %s subscribes to %s, which no module declares", ErrManifest, m.Name, sub.Signal)
			case from != m.Name && !slices.Contains(m.Needs, from):
				return fmt.Errorf("%w: module %s subscribes to %s and does not need module %s", ErrManifest, m.Name, sub.Signal, from)
			}
		}
	}
	return nil
}
