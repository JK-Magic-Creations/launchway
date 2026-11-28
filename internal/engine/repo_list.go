package engine

import "github.com/jk-magic-creations/launchway/internal/store"

// RepoPipelineCounts counts the pipelines that have run for each of these Repositories, in one query.
func (e *Engine) RepoPipelineCounts(projects []string) (map[string]int, error) {
	return store.RepoPipelineCounts(e.db, projects)
}

// FailedSteps names the step that failed first in each of these runs, in one query.
func (e *Engine) FailedSteps(runIDs []string) (map[string]string, error) {
	return store.FailedSteps(e.db, runIDs)
}
