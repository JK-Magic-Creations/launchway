package engine

import "github.com/jk-magic-creations/launchway/internal/store"

// LaunchRepositories lists, of the Repositories in within, those that have a Launch to an application and/or an environment
// (see store.LaunchRepositories): what a dashboard narrowed to either is limited to.
func (e *Engine) LaunchRepositories(application, environment string, within []string) ([]string, error) {
	if !e.knows(schemaDeploy) {
		return []string{}, nil
	}
	return store.LaunchRepositories(e.db, application, environment, within)
}

// CountRuns counts the runs that meet a condition made by store.Where* (see the dashboard's viewing filter).
func (e *Engine) CountRuns(where string, args []any) (int, error) {
	return store.CountRuns(e.db, where, args)
}
