package entry

import (
	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// Option changes how a Recorder is made.
type Option func(*Settings)

// Settings are what a Recorder is made from: the catalogue of kinds, the clock and the source of ids.
type Settings struct {
	Registry *Registry
	Clock    clock.Clock
	NewID    func() (uuid.UUID, error)
}

// WithRegistry names the catalogue of kinds the Recorder checks against.
func WithRegistry(r *Registry) Option { return func(s *Settings) { s.Registry = r } }

// WithClock sets the clock that says when an entry happened (the real one unless a test says otherwise).
func WithClock(c clock.Clock) Option { return func(s *Settings) { s.Clock = c } }

// WithIDs sets the source of entry ids (UUIDv7 unless a test says otherwise).
func WithIDs(next func() (uuid.UUID, error)) Option { return func(s *Settings) { s.NewID = next } }

// Resolve applies the options to the defaults.
func Resolve(opts ...Option) Settings {
	s := Settings{Clock: clock.Real(), NewID: uuid.NewV7}
	for _, o := range opts {
		o(&s)
	}
	if s.Registry == nil {
		s.Registry = NewRegistry()
	}
	return s
}

// Maker is the Maker these settings describe.
func (s Settings) Maker() Maker { return Maker{Registry: s.Registry, Clock: s.Clock, NewID: s.NewID} }

// TargetOfCall is what EndCall's entry is about: the Organization the call was made in.
func TargetOfCall(org uuid.UUID) Ref { return Ref{Kind: "organization", ID: org} }
