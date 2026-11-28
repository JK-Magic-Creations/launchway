package engine

import "github.com/jk-magic-creations/launchway/internal/store"

// AppConfigStore is the store of application configuration (schema 80). It is
// nil-safe to ask whether the database has it with HasAppConfig.
func (e *Engine) AppConfigStore() *store.AppConfig { return e.wall.appconfig }

// HasAppConfig says whether the database has the application configuration tables.
func (e *Engine) HasAppConfig() bool { return e.knows(schemaAppConfig) }

// ConfigScope is the Base application configuration is read and written in:
// today the one Base of the installation, as for the Home dashboards.
func (e *Engine) ConfigScope() store.Scope { return e.scope0() }
