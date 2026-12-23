package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

type healthOut struct {
	Status string `json:"status"`
}

// registerAll binds the handlers of the core operations and then the handlers of every module.
func registerAll(reg *Registry, cfg Config, doc *contract.Document) error {
	if err := registerCore(reg, cfg, doc); err != nil {
		return err
	}
	modules := cfg.Modules
	if cfg.Identity != nil {
		modules = append(append([]Module(nil), modules...), cfg.Identity)
	}
	for _, m := range modules {
		if err := m.Register(RegistryFor(reg, m.Name())); err != nil {
			return fmt.Errorf("%w: module %s: %w", ErrConfig, m.Name(), err)
		}
	}
	return nil
}

func registerCore(reg *Registry, cfg Config, doc *contract.Document) error {
	text, err := doc.JSON()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrConfig, err)
	}
	health := func(context.Context, *Call, None) (healthOut, error) { return healthOut{Status: "ok"}, nil }
	cache := newReadyCache()
	ready := func(ctx context.Context, _ *Call, _ None) (healthOut, error) {
		return cache.answer(ctx, cfg)
	}
	document := func(context.Context, *Call, None) (json.RawMessage, error) { return json.RawMessage(text), nil }
	for _, step := range []error{
		Handle(reg, "getHealth", health),
		Handle(reg, "getReadiness", ready),
		Handle(reg, "getContract", document),
	} {
		if step != nil {
			return fmt.Errorf("%w: %w", ErrConfig, step)
		}
	}
	return nil
}

// readyCache keeps the answer of the readiness check for Config.ReadyCacheFor, and lets one request at a time ask: a probe, or
// an attacker, cannot turn the check into load on the database. The liveness route asks nothing at all. The answer is everybody's,
// so the checks do not end with the request that happens to ask: they run detached from it, with a short deadline of their own.
type readyCache struct {
	turn  chan struct{} // one place: whoever holds it reads and writes what follows
	valid bool
	at    time.Time // when the check that gave ok ended
	ok    bool
}

func newReadyCache() *readyCache { return &readyCache{turn: make(chan struct{}, 1)} }

// take waits for the turn, no longer than the caller's request lives. A free turn is taken whatever became of the request.
func (c *readyCache) take(ctx context.Context) bool {
	select {
	case c.turn <- struct{}{}:
		return true
	default:
	}
	select {
	case c.turn <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *readyCache) answer(ctx context.Context, cfg Config) (healthOut, error) {
	notReady := NewError("unavailable", "The server is not ready.").WithRetryAfter(1)
	if !c.take(ctx) {
		return healthOut{}, notReady
	}
	defer func() { <-c.turn }()
	if !c.valid || cfg.Clock.Since(c.at) >= cfg.ReadyCacheFor {
		// The check runs before the clock is read: one that takes longer than the answer is kept would be stale as it is stored.
		ok := runReady(ctx, cfg)
		c.valid, c.at, c.ok = true, cfg.Clock.Now(), ok
	}
	if !c.ok {
		return healthOut{}, notReady
	}
	return healthOut{Status: "ok"}, nil
}

func runReady(ctx context.Context, cfg Config) bool {
	ctx, stop := tenancy.Cleanup(ctx)
	defer stop()
	for _, c := range cfg.Ready {
		if err := c.Check(ctx); err != nil {
			cfg.Logger.LogAttrs(ctx, slog.LevelWarn, "not ready", slog.String("check", c.Name), slog.Any("error", err))
			return false
		}
	}
	return true
}
