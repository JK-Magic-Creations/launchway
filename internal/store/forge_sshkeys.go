package store

// ---- SSH keys ----

// SSHKeyRow is one row of ssh_keys: a person's key or a repository's deploy key. The same public key may be registered
// in two Organizations; each is a row of its own, and a key is looked up only in the Organization the connection named.
type SSHKeyRow struct {
	ID, Kind, Owner, RepoID, Name, KeyType, Public, Fingerprint string
	CanWrite                                                    bool
	Groups                                                      string
	CreatedAt                                                   int64
	CreatedBy                                                   string
	ExpiresAt, LastUsedAt                                       int64
	LastUsedFrom                                                string
	Source                                                      string // how it was made: SourceLocal or SourceProvider (user keys; "" if not sorted yet)
}

const sshKeyColsBase = `id, kind, owner, repo_id, name, key_type, public, fingerprint, can_write, groups, created_at, created_by, expires_at, last_used_at, last_used_from`

// sshKeyCols are the columns of a key, with its source as the database has it (empty, before schema 89).
func (q *Q) sshKeyCols() string {
	if q.src {
		return sshKeyColsBase + `, source`
	}
	return sshKeyColsBase + `, ''`
}

func scanSSHKey(sc interface{ Scan(...any) error }) (SSHKeyRow, error) {
	var k SSHKeyRow
	var w int
	err := sc.Scan(&k.ID, &k.Kind, &k.Owner, &k.RepoID, &k.Name, &k.KeyType, &k.Public, &k.Fingerprint, &w, &k.Groups, &k.CreatedAt, &k.CreatedBy,
		&k.ExpiresAt, &k.LastUsedAt, &k.LastUsedFrom, &k.Source)
	k.CanWrite = w != 0
	return k, err
}

// AddSSHKey registers a key. A fingerprint already registered in the Organization is ErrConflict.
func (f *Forge) AddSSHKey(sc Scope, k SSHKeyRow) error {
	return f.env.Do(sc, true, func(q *Q) error {
		var err error
		if q.src {
			_, err = q.Exec(`INSERT INTO ssh_keys(base_id, `+sshKeyColsBase+`, source) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,'',?)`,
				q.Base(), k.ID, k.Kind, k.Owner, k.RepoID, k.Name, k.KeyType, k.Public, k.Fingerprint, b2i(k.CanWrite), k.Groups, k.CreatedAt, k.CreatedBy, k.ExpiresAt, k.Source)
		} else {
			_, err = q.Exec(`INSERT INTO ssh_keys(base_id, `+sshKeyColsBase+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,'')`,
				q.Base(), k.ID, k.Kind, k.Owner, k.RepoID, k.Name, k.KeyType, k.Public, k.Fingerprint, b2i(k.CanWrite), k.Groups, k.CreatedAt, k.CreatedBy, k.ExpiresAt)
		}
		if IsConflict(err) {
			return ErrConflict
		}
		return err
	})
}

// SSHKeysOf returns a person's keys (kind user, owner) or a repository's deploy keys (kind deploy, repository ID), oldest
// first.
func (f *Forge) SSHKeysOf(sc Scope, kind, owner string) ([]SSHKeyRow, error) {
	col := `owner`
	if kind == "deploy" {
		col = `repo_id`
	}
	out := []SSHKeyRow{}
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+q.sshKeyCols()+` FROM ssh_keys WHERE base_id = ? AND kind = ? AND `+col+` = ? ORDER BY created_at, id`, q.Base(), kind, owner)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			k, err := scanSSHKey(rows)
			if err != nil {
				return err
			}
			out = append(out, k)
		}
		return rows.Err()
	})
	return out, err
}

// SSHKey returns a key by ID, or ErrNotFound.
func (f *Forge) SSHKey(sc Scope, id string) (SSHKeyRow, error) {
	var out SSHKeyRow
	err := f.env.Do(sc, false, func(q *Q) error {
		k, err := scanSSHKey(q.QueryRow(`SELECT `+q.sshKeyCols()+` FROM ssh_keys WHERE base_id = ? AND id = ?`, q.Base(), id))
		out = k
		return noRowsToNotFound(err)
	})
	return out, err
}

// SSHKeyByFingerprint finds the Organization's key with a SHA256 fingerprint, or ErrNotFound.
func (f *Forge) SSHKeyByFingerprint(sc Scope, fp string) (SSHKeyRow, error) {
	var out SSHKeyRow
	err := f.env.Do(sc, false, func(q *Q) error {
		k, err := scanSSHKey(q.QueryRow(`SELECT `+q.sshKeyCols()+` FROM ssh_keys WHERE base_id = ? AND fingerprint = ?`, q.Base(), fp))
		out = k
		return noRowsToNotFound(err)
	})
	return out, err
}

// DeleteSSHKey removes a key, or ErrNotFound.
func (f *Forge) DeleteSSHKey(sc Scope, id string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		return affectedOne(q.Exec(`DELETE FROM ssh_keys WHERE base_id = ? AND id = ?`, q.Base(), id))
	})
}

// DeleteDeployKeysOf removes a repository's deploy keys.
func (f *Forge) DeleteDeployKeysOf(sc Scope, repoID string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM ssh_keys WHERE base_id = ? AND kind = 'deploy' AND repo_id = ?`, q.Base(), repoID)
		return err
	})
}

// TouchSSHKey records that a key was used, from an address, when it was not recorded since notAfter.
func (f *Forge) TouchSSHKey(sc Scope, id, from string, now, notAfter int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE ssh_keys SET last_used_at = ?, last_used_from = ? WHERE base_id = ? AND id = ? AND last_used_at < ?`, now, from, q.Base(), id, notAfter)
		return err
	})
}
