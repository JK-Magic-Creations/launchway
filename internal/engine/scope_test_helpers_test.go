package engine

import "github.com/jk-magic-creations/launchway/internal/store"

// testScope is the default Organization, for the tests that build a RunnerInfo by hand (the server sets it in production: callerInfo).
var testScope = (*store.Registry)(nil).DefaultScope()
