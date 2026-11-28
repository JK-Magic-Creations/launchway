package store

import (
	"database/sql"
	"errors"

)

// The keys of a database below schema 80: encryption_deks has no base_id, there are no Organization keys, and the one
// Organization's data keys are read and written as every build before this one did. These statements are the old
// schema's and are not checked for base_id (store/lint_test.go skips this file).

var errNoOrganizationKeys = errors.New("this database is below schema 80: it has no keys for Organizations other than the default one")

func (k *Keys) legacyOnly(org string) error {
	if org != "" {
		return errNoOrganizationKeys
	}
	return nil
}

func (k *Keys) legacyDEK(org, purpose string, version uint32) (DEKRecord, bool, error) {
	rec := DEKRecord{Org: org, Purpose: purpose, Version: version}
	if err := k.legacyOnly(org); err != nil {
		return rec, false, err
	}
	var kv int64
	err := k.env.DB.QueryRow(`SELECT kek_version, wrapped, created_at FROM encryption_deks WHERE purpose = ? AND org = ? AND version = ?`,
		purpose, org, int64(version)).Scan(&kv, &rec.Wrapped, &rec.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return rec, false, nil
	}
	rec.KEKVersion = u32(kv)
	return rec, err == nil, err
}

func (k *Keys) legacyNewestDEK(org, purpose string) (uint32, bool, error) {
	if err := k.legacyOnly(org); err != nil {
		return 0, false, err
	}
	var top sql.NullInt64
	err := k.env.DB.QueryRow(`SELECT MAX(version) FROM encryption_deks WHERE purpose = ? AND org = ?`, purpose, org).Scan(&top)
	return u32(top.Int64), top.Valid, err
}

func (k *Keys) legacyPutDEK(r DEKRecord) error {
	if err := k.legacyOnly(r.Org); err != nil {
		return err
	}
	return k.env.doGlobal(true, func(q Querier) error {
		_, err := q.Exec(`INSERT INTO encryption_deks(purpose, org, version, kek_version, wrapped, created_at) VALUES(?,?,?,?,?,?)
			ON CONFLICT(purpose, org, version) DO NOTHING`, r.Purpose, r.Org, int64(r.Version), int64(r.KEKVersion), r.Wrapped, r.CreatedAt)
		return err
	})
}

func (k *Keys) legacyDEKs() ([]DEKRecord, error) {
	rows, err := k.env.DB.Query(`SELECT purpose, org, version, kek_version, created_at FROM encryption_deks ORDER BY purpose, org, version`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DEKRecord
	for rows.Next() {
		var r DEKRecord
		var v, kv int64
		if err := rows.Scan(&r.Purpose, &r.Org, &v, &kv, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.Version, r.KEKVersion = u32(v), u32(kv)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (k *Keys) legacyRewrapDEK(r DEKRecord, kek uint32, wrapped string) (bool, error) {
	var n int64
	err := k.env.doGlobal(true, func(q Querier) error {
		res, err := q.Exec(`UPDATE encryption_deks SET kek_version = ?, wrapped = ? WHERE purpose = ? AND org = ? AND version = ? AND kek_version = ?`,
			int64(kek), wrapped, r.Purpose, r.Org, int64(r.Version), int64(r.KEKVersion))
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		return nil
	})
	return n > 0, err
}

func (k *Keys) legacyCountDEKsUnder(org string, kek uint32) (int, error) {
	var n int
	err := k.env.DB.QueryRow(`SELECT count(*) FROM encryption_deks WHERE org = ? AND kek_version = ?`, org, int64(kek)).Scan(&n)
	return n, err
}

func (k *Keys) legacyDeleteDEKsUnder(org string, kek uint32) error {
	return k.env.doGlobal(true, func(q Querier) error {
		_, err := q.Exec(`DELETE FROM encryption_deks WHERE org = ? AND kek_version = ?`, org, int64(kek))
		return err
	})
}
