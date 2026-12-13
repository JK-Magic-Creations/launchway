package data

// ChildIndexName is the name the runner gives a partition's index.
var ChildIndexName = childIndexName

// WithSteps is the configuration with a hook called after each statement the runner makes for a .partitioned.sql file: an
// error from it stops the run there.
func WithSteps(cfg MigrateConfig, step func(what string) error) MigrateConfig {
	cfg.step = step
	return cfg
}
