package store

import "context"

// DisableAgentsOwnedBy switches off every agent a person owns and returns the names of those that were on. The agents
// table belongs to no Organization yet (see tables.go), so this takes the database as the other such tables' functions do.
func DisableAgentsOwnedBy(ctx context.Context, db CtxDB, owner string) ([]string, error) {
	rows, err := db.Query(ctx, `UPDATE work_agents SET disabled = 1 WHERE owner = ? AND disabled = 0 RETURNING name`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}
