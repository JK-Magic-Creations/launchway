package work

import "context"

// DisableAgentsOf switches off every agent a person owns (the person accountable for it; its token is the one they saw)
// and returns the names of those that were on. An agent is switched on again only by an administrator, by name.
func (s *Store) DisableAgentsOf(ctx context.Context, owner string) ([]string, error) {
	var names []string
	err := s.tx(ctx, func(tx DB) error {
		names = nil
		rows, err := tx.Query(ctx, `UPDATE work_agents SET disabled = 1 WHERE owner = ? AND disabled = 0 RETURNING name`, owner)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return err
			}
			names = append(names, n)
		}
		return rows.Err()
	})
	return names, err
}
