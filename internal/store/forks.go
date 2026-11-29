package store

// An owner's fork switch (schema 64). The copy of a parent's manifest into a fork (ForkLedgerCopy) and the rule for when
// a shared blob may go (BlobInUse) are with the ledger, in forge_ledger.go; see internal/forge/storage/fork.go for the
// design: a fork shares the packs of its parent by reference, each pack a row of repo_packs of the fork that names the
// same blob as the parent's row.

// OwnerAllowForks reads an owner's switch: ok is false when the owner has not set one. The switch is the Organization's
// own: another Organization's owner of the same name has its own.
func (f *Forge) OwnerAllowForks(sc Scope, owner string) (allow bool, ok bool, err error) {
	err = f.env.Do(sc, false, func(q *Q) error {
		var v int
		e := q.QueryRow(`SELECT allow_forks FROM owner_fork_settings WHERE base_id = ? AND owner = ?`, q.Base(), owner).Scan(&v)
		if isNoRows(e) {
			return nil
		}
		allow, ok = v != 0, e == nil
		return e
	})
	return allow, ok, err
}

// SetOwnerAllowForks sets an owner's switch; unset removes it, so the default applies again.
func (f *Forge) SetOwnerAllowForks(sc Scope, owner string, allow, unset bool, by string, now int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if unset {
			_, err := q.Exec(`DELETE FROM owner_fork_settings WHERE base_id = ? AND owner = ?`, q.Base(), owner)
			return err
		}
		v := 0
		if allow {
			v = 1
		}
		_, err := q.Exec(`INSERT INTO owner_fork_settings(base_id, owner, allow_forks, updated_by, updated_at) VALUES(?, ?, ?, ?, ?)
			ON CONFLICT(base_id, owner) DO UPDATE SET allow_forks = excluded.allow_forks, updated_by = excluded.updated_by, updated_at = excluded.updated_at`, q.Base(), owner, v, by, now)
		return err
	})
}
