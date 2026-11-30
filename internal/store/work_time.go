package store

import (
	"database/sql"
	"strings"
)

// The statements of the time logged on work items (schema 68, base_id from schema 93): timers and manual entries, one running
// timer per person, and the totals and the export over the items a caller may see. The work package passes the visibility
// condition of its own list (alias i) so that nothing here decides who may read what.

// TimeRow is one entry of work_time_entries. EndedAt is 0 while a timer runs.
type TimeRow struct {
	ID, Item, Who, Kind, Day string
	StartedAt, EndedAt       int64
	Minutes                  int
	Note                     string
	CreatedAt, UpdatedAt     int64
}

const timeCols = `id, item_id, who, kind, day, started_at, ended_at, minutes, note, created_at, updated_at`

func scanTime(r Row) (TimeRow, error) {
	var t TimeRow
	err := r.Scan(&t.ID, &t.Item, &t.Who, &t.Kind, &t.Day, &t.StartedAt, &t.EndedAt, &t.Minutes, &t.Note, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

func timeRows(rows *sql.Rows, err error) ([]TimeRow, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimeRow
	for rows.Next() {
		t, err := scanTime(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// MaxTimeEntries bounds what one read of an item's or a person's time returns.
const MaxTimeEntries = 5000

// TimeInsert adds an entry.
func (w *WorkTx) TimeInsert(t TimeRow) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_time_entries(base_id, `+timeCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			q.Base(), t.ID, t.Item, t.Who, t.Kind, t.Day, t.StartedAt, t.EndedAt, t.Minutes, t.Note, t.CreatedAt, t.UpdatedAt)
		return err
	})
}

// TimeGet returns one entry.
func (w *WorkTx) TimeGet(id string) (TimeRow, bool, error) {
	var rows []TimeRow
	err := w.run(false, func(q *Q) error {
		var err error
		rows, err = timeRows(q.Query(`SELECT `+timeCols+` FROM work_time_entries WHERE base_id = ? AND id = ?`, q.Base(), id))
		return err
	})
	if err != nil || len(rows) == 0 {
		return TimeRow{}, false, err
	}
	return rows[0], true, nil
}

// TimeRunning returns a person's running timer.
func (w *WorkTx) TimeRunning(who string) (TimeRow, bool, error) {
	var rows []TimeRow
	err := w.run(false, func(q *Q) error {
		var err error
		rows, err = timeRows(q.Query(`SELECT `+timeCols+` FROM work_time_entries WHERE base_id = ? AND who = ? AND kind = 'timer' AND ended_at = 0`, q.Base(), who))
		return err
	})
	if err != nil || len(rows) == 0 {
		return TimeRow{}, false, err
	}
	return rows[0], true, nil
}

// TimeRunningOn returns the running timers on an item.
func (w *WorkTx) TimeRunningOn(item string) (rows []TimeRow, more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		rows, err = timeRows(q.Query(`SELECT `+timeCols+` FROM work_time_entries WHERE base_id = ? AND item_id = ? AND kind = 'timer' AND ended_at = 0 ORDER BY started_at LIMIT ?`, q.Base(), item, MaxTimeEntries+1))
		rows, more = capTime(rows)
		return err
	})
	return rows, more, err
}

// capTime cuts a read that asked for one row more than its ceiling back to the ceiling and says whether it had to.
func capTime(rows []TimeRow) ([]TimeRow, bool) {
	if len(rows) > MaxTimeEntries {
		return rows[:MaxTimeEntries], true
	}
	return rows, false
}

// TimeFinish stops a running timer, giving the minutes it counts for; false when it was not running.
func (w *WorkTx) TimeFinish(id string, endedAt int64, minutes int, note string) (bool, error) {
	var ok bool
	err := w.run(true, func(q *Q) error {
		var err error
		ok, err = changed(q.Exec(`UPDATE work_time_entries SET ended_at = ?, minutes = ?, note = CASE WHEN ? <> '' THEN ? ELSE note END, updated_at = ? WHERE base_id = ? AND id = ? AND kind = 'timer' AND ended_at = 0`,
			endedAt, minutes, note, note, endedAt, q.Base(), id))
		return err
	})
	return ok, err
}

// TimeUpdate changes one of a person's own finished entries; false when there is none such.
func (w *WorkTx) TimeUpdate(id, who string, minutes int, note, day string, now int64) (bool, error) {
	var ok bool
	err := w.run(true, func(q *Q) error {
		var err error
		ok, err = changed(q.Exec(`UPDATE work_time_entries SET minutes = ?, note = ?, day = ?, updated_at = ? WHERE base_id = ? AND id = ? AND who = ? AND NOT (kind = 'timer' AND ended_at = 0)`,
			minutes, note, day, now, q.Base(), id, who))
		return err
	})
	return ok, err
}

// TimeDelete removes one of a person's own entries (a running timer too: that discards it).
func (w *WorkTx) TimeDelete(id, who string) (bool, error) {
	var ok bool
	err := w.run(true, func(q *Q) error {
		var err error
		ok, err = changed(q.Exec(`DELETE FROM work_time_entries WHERE base_id = ? AND id = ? AND who = ?`, q.Base(), id, who))
		return err
	})
	return ok, err
}

// TimeOfItem lists an item's finished entries, newest day first, at most MaxTimeEntries; more says there were others.
func (w *WorkTx) TimeOfItem(item string) (rows []TimeRow, more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		rows, err = timeRows(q.Query(`SELECT `+timeCols+` FROM work_time_entries WHERE base_id = ? AND item_id = ? AND NOT (kind = 'timer' AND ended_at = 0) ORDER BY day DESC, created_at DESC, id LIMIT ?`,
			q.Base(), item, MaxTimeEntries+1))
		rows, more = capTime(rows)
		return err
	})
	return rows, more, err
}

// TimeFilter narrows the entries read across items: Visible is the condition on work_items (alias i) of what the
// reader may see, with its arguments.
type TimeFilter struct {
	Visible     string
	VisibleArgs []any
	Who         string
	FromDay     string // inclusive, YYYY-MM-DD; "" for none
	ToDay       string // inclusive
}

// TimeAcross lists finished entries over the items the filter lets the reader see, with each item's place for its
// reference and its title.
type TimeAcross struct {
	TimeRow
	Scope, ScopeID string
	Number         int
	Title          string
}

// TimeEntries lists finished entries across the items the filter lets the reader see, newest first, at most limit.
func (w *WorkTx) TimeEntries(f TimeFilter, limit int) ([]TimeAcross, error) {
	var out []TimeAcross
	err := w.run(false, func(q *Q) error {
		where, args := []string{`(` + f.Visible + `)`, `NOT (t.kind = 'timer' AND t.ended_at = 0)`}, append([]any{q.Base()}, f.VisibleArgs...)
		if f.Who != "" {
			where, args = append(where, `t.who = ?`), append(args, f.Who)
		}
		if f.FromDay != "" {
			where, args = append(where, `t.day >= ?`), append(args, f.FromDay)
		}
		if f.ToDay != "" {
			where, args = append(where, `t.day <= ?`), append(args, f.ToDay)
		}
		return rowsScan(q, `SELECT t.id, t.item_id, t.who, t.kind, t.day, t.started_at, t.ended_at, t.minutes, t.note, t.created_at, t.updated_at, i.scope_kind, i.scope_id, i.number, i.title
			FROM work_time_entries t JOIN work_items i ON i.base_id = t.base_id AND i.id = t.item_id WHERE t.base_id = ? AND (`+strings.Join(where, " AND ")+`)`+
			` ORDER BY t.day DESC, t.created_at DESC, t.id LIMIT ?`, append(args, limit), func(r Row) error {
			var a TimeAcross
			t := &a.TimeRow
			if err := r.Scan(&t.ID, &t.Item, &t.Who, &t.Kind, &t.Day, &t.StartedAt, &t.EndedAt, &t.Minutes, &t.Note, &t.CreatedAt, &t.UpdatedAt, &a.Scope, &a.ScopeID, &a.Number, &a.Title); err != nil {
				return err
			}
			out = append(out, a)
			return nil
		})
	})
	return out, err
}
