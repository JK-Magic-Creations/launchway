package engine

import (
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// The Home dashboards: a person's own arrangement of widgets and the default of each role, kept as JSON documents. The
// widget catalog and the check of a document are the api's; the engine only keeps what it is handed.

// DashboardGet returns the stored document of a person ("user") or a role ("role"), and whether there is one.
func (e *Engine) DashboardGet(kind, owner string) (string, bool, error) {
	if !e.knows(schemaDashboards) {
		return "", false, nil
	}
	return e.ident().DashboardGet(e.scope0(), kind, owner)
}

// DashboardPut keeps a document.
func (e *Engine) DashboardPut(kind, owner, doc, by string) error {
	if !e.knows(schemaDashboards) {
		return fmt.Errorf("%w: the database is older than the dashboards", ErrNeedsNewer)
	}
	return e.ident().DashboardPut(e.scope0(), kind, owner, doc, e.now().UnixMilli(), by)
}

// DashboardDelete removes a document.
func (e *Engine) DashboardDelete(kind, owner string) error {
	if !e.knows(schemaDashboards) {
		return nil
	}
	return e.ident().DashboardDelete(e.scope0(), kind, owner)
}

// DashboardRow is a stored document of the dashboards with its owner key, who kept it and when.
type DashboardRow = store.DashboardRow

// DashboardList returns the documents of a kind whose owner key begins with prefix, at most limit.
func (e *Engine) DashboardList(kind, prefix string, limit int) ([]DashboardRow, error) {
	if !e.knows(schemaDashboards) {
		return nil, nil
	}
	return e.ident().DashboardList(e.scope0(), kind, prefix, limit)
}
