package api

import (
	"context"
	"log/slog"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// graceWaiter makes the function a server waits with when the handler of an ended stream has not yet returned. The wait is made of
// the life of the server and not of the request, which is usually gone by then: it ends when the handler returns, when the grace
// is over (by cfg.Pause, so a test decides when), or when the server's life ends.
func graceWaiter(life context.Context, cfg Config) func(handlerDone <-chan struct{}) bool {
	return func(handlerDone <-chan struct{}) bool {
		ctx, stop := context.WithCancel(life)
		defer stop()
		elapsed := make(chan struct{})
		task := spawn.Go(ctx, "api-stream-grace", func(ctx context.Context) error {
			defer close(elapsed)
			return cfg.Pause(ctx, cfg.StreamGrace)
		})
		select {
		case <-handlerDone:
			stop()
			if err := task.Wait(life); err != nil {
				cfg.Logger.LogAttrs(life, slog.LevelDebug, "stream grace", slog.Any("error", err))
			}
			return true
		case <-elapsed:
		}
		select {
		case <-handlerDone:
			return true
		default:
			return false
		}
	}
}
