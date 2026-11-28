package store

import "strings"

// What an evidence pack reads from the run engine's tables, a page at a time. Those tables are not Base tables yet (they
// belong to the Sortie engine), so the pages are keyed by the Flights the caller names. A page is read after a key, so
// a pack can walk every row however many there are.

// Launch is one deployment as the pack records it.
type Launch struct {
	ID          string `json:"id"`
	RunID       string `json:"run_id"`
	RunNumber   int    `json:"run_number"`
	Flight      string `json:"project"`
	Environment string `json:"environment"`
	Service     string `json:"service"`
	Version     string `json:"version"`
	Commit      string `json:"commit,omitempty"`
	Mode        string `json:"mode,omitempty"`
	Phase       string `json:"phase"`
	Verdict     string `json:"verdict,omitempty"`
	OpenedAt    int64  `json:"opened_at"`
	DeployedAt  int64  `json:"deployed_at,omitempty"`
	ClosedAt    int64  `json:"closed_at,omitempty"`
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func names(l []string) []any {
	out := make([]any, len(l))
	for i, v := range l {
		out[i] = v
	}
	return out
}

// LaunchesPage reads up to limit deployments of the Flights opened in [from, to) after the given (opened_at, id), oldest
// first.
func (i *Inventory) LaunchesPage(flights []string, from, to, afterAt int64, afterID string, limit int) ([]Launch, error) {
	if len(flights) == 0 {
		return nil, nil
	}
	args := append(names(flights), from, to, afterAt, afterAt, afterID, limit)
	rows, err := i.env.DB.Query(`SELECT id, run_id, run_number, project, environment, service, version, commit_sha, mode, phase, verdict, opened_at, deployed_at, closed_at
		FROM deployments WHERE project IN (`+marks(len(flights))+`) AND opened_at >= ? AND opened_at < ? AND (opened_at > ? OR (opened_at = ? AND id > ?)) ORDER BY opened_at, id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Launch
	for rows.Next() {
		var l Launch
		if err := rows.Scan(&l.ID, &l.RunID, &l.RunNumber, &l.Flight, &l.Environment, &l.Service, &l.Version, &l.Commit, &l.Mode, &l.Phase, &l.Verdict, &l.OpenedAt, &l.DeployedAt, &l.ClosedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SessionsPage reads up to limit dev-access sessions on the Flights started in [from, to) after (created_at, id).
func (i *Inventory) SessionsPage(flights []string, from, to, afterAt int64, afterID string, limit int) ([]AccessSessionRow, error) {
	if len(flights) == 0 {
		return nil, nil
	}
	args := append(names(flights), from, to, afterAt, afterAt, afterID, limit)
	rows, err := i.env.DB.Query(`SELECT `+accessSessionCols+` FROM inspect_requests WHERE kind IN ('exec','debug','forward') AND project IN (`+marks(len(flights))+`)
		AND created_at >= ? AND created_at < ? AND (created_at > ? OR (created_at = ? AND id > ?)) ORDER BY created_at, id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccessSessionRow
	for rows.Next() {
		s, err := scanAccessSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
