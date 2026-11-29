package engine

import (
	"github.com/jk-magic-creations/launchway/internal/store"
)

// atNow gives a change to a built-in account the server's clock, ahead of the caller's own options.
func (e *Engine) atNow(opts []store.ChangeOpt) []store.ChangeOpt {
	return append([]store.ChangeOpt{store.At(e.now().UnixMilli())}, opts...)
}
