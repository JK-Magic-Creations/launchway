package source

// Event sources fed by adapters (internal/eventsrc): one runner for each enabled source whose kind is not the signed
// call to its address. The runners live in the server process. A message goes the way a call to a source goes
// (ReceiveEvent: schema, filter, dedupe key, mapping, windows, trigger) after the message ID has been claimed in the
// dedupe memory of the source, which is what makes at-least-once delivery harmless; the message is acknowledged to its
// origin only after ReceiveEvent has recorded its decision.

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/eventsrc"
	"github.com/jk-magic-creations/launchway/internal/redact"
)

type adapterRun struct {
	cancel  context.CancelFunc
	print   string
	metrics *eventsrc.Metrics
	done    chan struct{}
}

type adapterHost struct {
	mu   sync.Mutex
	runs map[string]*adapterRun
}

// engineSeen is the dedupe memory of an adapter's sources: the engine's keys, in the scope of the source.
type engineSeen struct {
	eng      *engine.Engine
	projects sync.Map // source ID -> project
}

func (s *engineSeen) Claim(_ context.Context, source, id string) (bool, error) {
	p, _ := s.projects.Load(source)
	ok, _, err := s.eng.ClaimKey(p.(string), "adp:"+source, id, "", engine.DedupeMemory)
	return ok, err
}

func (s *engineSeen) Release(_ context.Context, source, id string) error {
	p, _ := s.projects.Load(source)
	return s.eng.ReleaseKey(p.(string), "adp:"+source, id)
}

// SetAdaptersOff stops adapter-fed sources from running here (a hosted installation).
func (m *Manager) SetAdaptersOff(off bool) { m.adaptersOff.Store(off) }

// StartAdapters runs the adapter-fed sources until ctx ends, looking for new, changed and removed ones every few
// seconds, and saves what each reports so that every server and page reads the same.
func (m *Manager) StartAdapters(ctx context.Context, seal engine.AdapterSealer) {
	h := &adapterHost{runs: map[string]*adapterRun{}}
	seen := &engineSeen{eng: m.eng}
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			m.reconcileAdapters(ctx, h, seen, seal)
			select {
			case <-ctx.Done():
				h.mu.Lock()
				for _, r := range h.runs {
					r.cancel()
				}
				h.mu.Unlock()
				return
			case <-t.C:
			}
		}
	}()
}

func (m *Manager) reconcileAdapters(ctx context.Context, h *adapterHost, seen *engineSeen, seal engine.AdapterSealer) {
	if m.adaptersOff.Load() {
		return
	}
	srcs, err := m.eng.AdapterSources()
	if err != nil {
		m.log.Warn("listing the event sources fed by adapters", "err", err)
		return
	}
	want := map[string]engine.AdapterSource{}
	for _, s := range srcs {
		want[s.ID] = s
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, r := range h.runs {
		if s, ok := want[id]; !ok || s.Fingerprint != r.print {
			r.cancel()
			<-r.done
			delete(h.runs, id)
		}
	}
	for id, s := range want {
		if r, ok := h.runs[id]; ok {
			m.saveHealth(id, r.metrics)
			continue
		}
		a, ok := eventsrc.Lookup(s.Kind)
		if !ok {
			_ = m.eng.SaveEventSourceHealth(engine.EventSourceHealth{SourceID: id, State: "unknown kind", LastError: "this server has no event source adapter " + s.Kind})
			continue
		}
		secrets, err := m.eng.AdapterSecrets(ctx, id, seal)
		if err != nil {
			_ = m.eng.SaveEventSourceHealth(engine.EventSourceHealth{SourceID: id, State: eventsrc.StateRetrying, LastError: "the credentials cannot be opened: " + err.Error()})
			continue
		}
		seen.projects.Store(id, s.Project)
		rctx, cancel := context.WithCancel(ctx)
		run := &adapterRun{cancel: cancel, print: s.Fingerprint, metrics: &eventsrc.Metrics{}, done: make(chan struct{})}
		r := &eventsrc.Runner{Source: id, Adapter: a, Config: eventsrc.Config{Settings: s.Settings, Secrets: secrets}, Seen: seen, Metrics: run.metrics,
			Deliver: m.adapterDeliver(s), Poison: m.adapterPoison(s)}
		go func() { defer close(run.done); r.Run(rctx) }()
		h.runs[id] = run
	}
}

func (m *Manager) saveHealth(id string, mt *eventsrc.Metrics) {
	s := mt.Snapshot()
	_ = m.eng.SaveEventSourceHealth(engine.EventSourceHealth{SourceID: id, State: s.State, LastError: s.LastError, LastMessage: s.LastMessage,
		Received: s.Received, Delivered: s.Delivered, Duplicates: s.Duplicates, Failed: s.Failed})
}

// adapterDeliver is the Deliver function of one source: the body is the message as it came when it is JSON, and
// otherwise {"text": ...}; the headers are the message's, in lower case, with the adapter's kind.
func (m *Manager) adapterDeliver(s engine.AdapterSource) eventsrc.Deliver {
	var mu sync.Mutex
	var minute int64
	var n int
	return func(ctx context.Context, msg eventsrc.Message) error {
		src, _, err := m.eng.EventSourceNamed(s.Project, s.Name)
		if err != nil {
			return err
		}
		mu.Lock()
		if now := time.Now().Unix() / 60; now != minute {
			minute, n = now, 0
		}
		n++
		over := n > src.RatePerMinute
		mu.Unlock()
		if over {
			return eventsrc.ErrBusy // the source's limit is its back-pressure: the rest wait at the origin
		}
		body := msg.Body
		if len(body) > src.MaxBody {
			body = body[:src.MaxBody]
		}
		if !json.Valid(body) {
			body, _ = json.Marshal(map[string]string{"text": string(body)})
		}
		h := map[string]string{"adapter": s.Kind, "message_id": msg.ID}
		for k, v := range msg.Headers {
			h[strings.ToLower(k)] = v
		}
		m.eng.TouchEventSource(src.ID)
		_, err = m.ReceiveEvent(ctx, s.Project, SourceCall{Source: *src, Body: body, Headers: h}, false)
		return err
	}
}

// adapterPoison records a message that could not be delivered in several tries and is given up on, so that it is in the
// event log with the reason and does not hold the source.
func (m *Manager) adapterPoison(s engine.AdapterSource) func(context.Context, eventsrc.Message, error) {
	return func(_ context.Context, msg eventsrc.Message, err error) {
		reason := "the message was given up on after " + strconv.Itoa(eventsrc.DefaultMaxAttempts) + " tries: " + redact.URLs(err.Error())
		_, _ = m.eng.RecordEvent(engine.EventRecord{Project: s.Project, Source: engine.SourceEventSource, SourceName: s.Name, Verified: true,
			Summary: "Message " + shorten(msg.ID, 80) + " of event source " + s.Name + " given up on", Payload: engine.ScrubPayload(msg.Body)},
			engine.EventDecision{Trigger: "source:" + s.Name, Decision: engine.DecError, Reason: "poison: " + reason})
	}
}

func shorten(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
