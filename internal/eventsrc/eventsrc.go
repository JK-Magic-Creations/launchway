// Package eventsrc is the framework of event source adapters: one small interface for anything that can hand
// Launchway messages (a queue, a stream, a bucket, a calendar), one runner that gives them the same delivery
// guarantees, and a registry of the adapters built in.
//
// An adapter only connects and reads; it never decides what a message means. Each message is delivered to the
// event model (internal/source: filter, dedupe key, mapping, trigger) and is acknowledged to its origin only after
// that delivery answered, so a crash or a refusal leaves the message to be offered again: delivery is at least once,
// and a dedupe key makes the repeats harmless. Adapters connect outward only: nothing listens for them. They run
// where the runner runs; today that is the server process (a Detachment that hosts them is the later home, and the
// runner needs nothing from the server but the deliver function it is given).
package eventsrc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Message is one thing an origin offered.
type Message struct {
	// ID identifies the message at its origin (a queue's message ID, a stream offset, an object key and version). It
	// is the dedupe key of the adapter: a message with an ID seen lately is a repeat.
	ID      string
	Body    []byte
	Headers map[string]string
	At      time.Time
	// token is what Ack needs; the adapter's own (a receipt handle, an offset).
	Token string
}

// Config is what an adapter is opened with: settings that are safe to show and secrets that are not.
type Config struct {
	Settings map[string]string
	Secrets  map[string]string
}

// Setting returns a setting or its default.
func (c Config) Setting(name, def string) string {
	if v := c.Settings[name]; v != "" {
		return v
	}
	return def
}

// Consumer is one open connection to an origin.
type Consumer interface {
	// Poll returns up to max messages, waiting a bounded time (shorter than a few seconds) for the first; none and
	// no error is an idle origin.
	Poll(ctx context.Context, max int) ([]Message, error)
	// Ack tells the origin these messages were taken, by Message.Token. An origin with nothing to acknowledge does
	// nothing.
	Ack(ctx context.Context, msgs []Message) error
	// Health checks the connection without taking a message.
	Health(ctx context.Context) error
	Close() error
}

// Field describes one setting of an adapter, for the form that makes a source and for validation.
type Field struct {
	Name     string `json:"name"`
	Help     string `json:"help"`
	Required bool   `json:"required,omitempty"`
	// Secret fields are kept sealed and never shown again.
	Secret  bool   `json:"secret,omitempty"`
	Default string `json:"default,omitempty"`
}

// Schema is what an adapter says about itself.
type Schema struct {
	Kind    string  `json:"kind"`
	Summary string  `json:"summary"`
	Fields  []Field `json:"fields"`
	// Ordered says messages arrive in the order the origin holds them (a stream), and not otherwise.
	Ordered bool `json:"ordered,omitempty"`
}

// Adapter makes consumers of one kind of origin.
type Adapter interface {
	Schema() Schema
	Open(ctx context.Context, cfg Config) (Consumer, error)
}

var (
	regMu    sync.RWMutex
	registry = map[string]Adapter{}
)

// Register adds an adapter; a duplicate kind panics (a programming error).
func Register(a Adapter) {
	k := a.Schema().Kind
	if k == "" {
		panic("eventsrc: an adapter needs a kind")
	}
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := registry[k]; dup {
		panic("eventsrc: kind registered twice: " + k)
	}
	registry[k] = a
}

// Lookup returns the adapter of a kind.
func Lookup(kind string) (Adapter, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	a, ok := registry[kind]
	return a, ok
}

// Schemas lists what every registered adapter says about itself, by kind.
func Schemas() []Schema {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]Schema, 0, len(registry))
	for _, a := range registry {
		out = append(out, a.Schema())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

// Validate checks a configuration against the schema of its kind: unknown settings, missing required ones.
func Validate(kind string, cfg Config) error {
	a, ok := Lookup(kind)
	if !ok {
		return fmt.Errorf("there is no event source adapter %q; the kinds are %v", kind, kinds())
	}
	known := map[string]Field{}
	for _, f := range a.Schema().Fields {
		known[f.Name] = f
	}
	for k := range cfg.Settings {
		if f, ok := known[k]; (!ok && k != "allow_insecure") || f.Secret {
			return fmt.Errorf("%s has no setting %q", kind, k)
		}
	}
	for k := range cfg.Secrets {
		if f, ok := known[k]; !ok || !f.Secret {
			return fmt.Errorf("%s has no secret %q", kind, k)
		}
	}
	if Insecure(kind, cfg) && cfg.Settings["allow_insecure"] != "true" {
		return fmt.Errorf("%s would send its credentials without TLS; use TLS (https, tls, amqps), or set allow_insecure=true for a trusted network", kind)
	}
	for _, f := range a.Schema().Fields {
		if f.Required && cfg.Settings[f.Name] == "" && cfg.Secrets[f.Name] == "" {
			return fmt.Errorf("%s needs %s: %s", kind, f.Name, f.Help)
		}
	}
	return nil
}

func kinds() []string {
	var k []string
	for _, s := range Schemas() {
		k = append(k, s.Kind)
	}
	return k
}

// ErrBusy is what a deliver function answers when it cannot take more now (back-pressure): the message is not lost
// and not acknowledged, and the runner slows down.
var ErrBusy = errors.New("busy")

// HexDigest is a short digest of a body, for message IDs that are made of content.
func HexDigest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}
