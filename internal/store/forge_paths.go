package store

// RepositoryPaths lists the paths of the Organization's hosted repositories, in order, at most limit of them: the names a dashboard
// filter can be built from for repositories that have never had a Flight (so are known to nothing else).
func (f *Forge) RepositoryPaths(sc Scope, limit int) ([]string, error) {
	out := []string{}
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT path FROM forge_repositories WHERE base_id = ? ORDER BY path LIMIT ?`, q.Base(), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}
