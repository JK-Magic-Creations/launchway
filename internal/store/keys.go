package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
)

// DEKRecord is a data key as stored: wrapped by a key-encryption key.
type DEKRecord struct {
	Org, Purpose string
	Version      uint32
	KEKVersion   uint32
	Wrapped      string
	CreatedAt    int64
}

// BaseKEKRecord is an Organization's key-encryption key as stored: wrapped by the installation's root key.
type BaseKEKRecord struct {
	Org       string
	Version   uint32
	Holder    string
	Wrapped   string
	CreatedAt int64
	Retired   int64
}

// Keys is the store of the keyring's keys (the engine hands it to the keyring as a keyring.KeyStore): the data keys of every Organization and the key-encryption keys of every Organization
// but the default one (schema 80). A key is read and written in the scope of the Organization it belongs to, so that on
// PostgreSQL a statement that forgot its predicate finds nothing of another Organization's keys.
//
// The org of the keyring's bindings is "" for the default Organization and the Organization's id for any other.
type Keys struct {
	env *Env
	reg *Registry

	once sync.Once
	old  bool
}

// legacy reports whether the database is below schema 80, where encryption_deks has no base_id and there are no
// Organization keys: the keys of the one Organization are then read and written the way every build before did
// (keys_legacy.go). A database that was migrated stays migrated, so the answer is kept.
func (k *Keys) legacy() bool {
	k.once.Do(func() {
		var n int
		err := k.env.DB.QueryRow(`SELECT count(base_id) FROM encryption_deks WHERE 1 = 0`).Scan(&n)
		k.old = err != nil
	})
	return k.old
}

// NewKeys returns the key store on the environment.
func NewKeys(env *Env, reg *Registry) *Keys { return &Keys{env: env, reg: reg} }

// baseOf names the Organization an org slot stands for.
func baseOf(org string) BaseID {
	if org == "" {
		return DefaultBaseID
	}
	return BaseID(org)
}

// BindingOrg is the org slot of a keyring Binding for an Organization: "" for the default one (so that what was sealed
// before Organizations existed still opens), the Organization's id for any other. A value sealed for one Organization
// does not open for another, because the slot is bound into the sealed data and selects the keys.
func BindingOrg(sc Scope) string {
	if sc.id == DefaultBaseID {
		return ""
	}
	return string(sc.id)
}

func (k *Keys) scope(ctx context.Context, org string) (Scope, error) {
	return k.reg.ServiceScope(ctx, baseOf(org))
}

// DEK returns a data key as stored.
func (k *Keys) DEK(ctx context.Context, org, purpose string, version uint32) (DEKRecord, bool, error) {
	if k.legacy() {
		return k.legacyDEK(org, purpose, version)
	}
	sc, err := k.scope(ctx, org)
	if err != nil {
		return DEKRecord{}, false, err
	}
	rec := DEKRecord{Org: org, Purpose: purpose, Version: version}
	found := false
	err = k.env.Do(sc, false, func(q *Q) error {
		var kv, at int64
		err := q.QueryRow(`SELECT kek_version, wrapped, created_at FROM encryption_deks WHERE base_id = ? AND purpose = ? AND org = ? AND version = ?`,
			q.Base(), purpose, org, int64(version)).Scan(&kv, &rec.Wrapped, &at)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		rec.KEKVersion, rec.CreatedAt, found = u32(kv), at, true
		return nil
	})
	return rec, found, err
}

// NewestDEK returns the newest data key version of a purpose.
func (k *Keys) NewestDEK(ctx context.Context, org, purpose string) (uint32, bool, error) {
	if k.legacy() {
		return k.legacyNewestDEK(org, purpose)
	}
	sc, err := k.scope(ctx, org)
	if err != nil {
		return 0, false, err
	}
	var top sql.NullInt64
	err = k.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT MAX(version) FROM encryption_deks WHERE base_id = ? AND purpose = ? AND org = ?`, q.Base(), purpose, org).Scan(&top)
	})
	return u32(top.Int64), top.Valid, err
}

// PutDEK stores a data key; the stored one stands if the version exists.
func (k *Keys) PutDEK(ctx context.Context, r DEKRecord) error {
	if k.legacy() {
		return k.legacyPutDEK(r)
	}
	sc, err := k.scope(ctx, r.Org)
	if err != nil {
		return err
	}
	return k.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO encryption_deks(base_id, purpose, org, version, kek_version, wrapped, created_at) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(base_id, purpose, org, version) DO NOTHING`, q.Base(), r.Purpose, r.Org, int64(r.Version), int64(r.KEKVersion), r.Wrapped, r.CreatedAt)
		return err
	})
}

// DEKs lists every data key of every Organization.
func (k *Keys) DEKs(ctx context.Context) ([]DEKRecord, error) {
	if k.legacy() {
		return k.legacyDEKs()
	}
	var out []DEKRecord
	err := k.reg.eachBase(ctx, true, func(sc Scope) error {
		return k.env.Do(sc, false, func(q *Q) error {
			rows, err := q.Query(`SELECT purpose, org, version, kek_version, created_at FROM encryption_deks WHERE base_id = ? ORDER BY purpose, org, version`, q.Base())
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var r DEKRecord
				var v, kv int64
				if err := rows.Scan(&r.Purpose, &r.Org, &v, &kv, &r.CreatedAt); err != nil {
					return err
				}
				r.Version, r.KEKVersion = u32(v), u32(kv)
				out = append(out, r)
			}
			return rows.Err()
		})
	})
	return out, err
}

// RewrapDEK replaces the wrapping of a data key.
func (k *Keys) RewrapDEK(ctx context.Context, r DEKRecord, kek uint32, wrapped string) (bool, error) {
	if k.legacy() {
		return k.legacyRewrapDEK(r, kek, wrapped)
	}
	sc, err := k.scope(ctx, r.Org)
	if err != nil {
		return false, err
	}
	var n int64
	err = k.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE encryption_deks SET kek_version = ?, wrapped = ? WHERE base_id = ? AND purpose = ? AND org = ? AND version = ? AND kek_version = ?`,
			int64(kek), wrapped, q.Base(), r.Purpose, r.Org, int64(r.Version), int64(r.KEKVersion))
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		return nil
	})
	return n > 0, err
}

// CountDEKsUnder counts the data keys of an Organization wrapped by a key-encryption key version.
func (k *Keys) CountDEKsUnder(ctx context.Context, org string, kek uint32) (int, error) {
	if k.legacy() {
		return k.legacyCountDEKsUnder(org, kek)
	}
	sc, err := k.scope(ctx, org)
	if err != nil {
		return 0, err
	}
	var n int
	err = k.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT count(*) FROM encryption_deks WHERE base_id = ? AND kek_version = ?`, q.Base(), int64(kek)).Scan(&n)
	})
	return n, err
}

// DeleteDEKsUnder removes the data keys wrapped by a key-encryption key version.
func (k *Keys) DeleteDEKsUnder(ctx context.Context, org string, kek uint32) error {
	if k.legacy() {
		return k.legacyDeleteDEKsUnder(org, kek)
	}
	sc, err := k.scope(ctx, org)
	if err != nil {
		return err
	}
	return k.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM encryption_deks WHERE base_id = ? AND kek_version = ?`, q.Base(), int64(kek))
		return err
	})
}

// BaseKEKs lists an Organization's key-encryption keys, oldest first.
func (k *Keys) BaseKEKs(ctx context.Context, org string) ([]BaseKEKRecord, error) {
	if k.legacy() {
		return nil, nil
	}
	sc, err := k.scope(ctx, org)
	if err != nil {
		return nil, err
	}
	var out []BaseKEKRecord
	err = k.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT version, holder, wrapped, created_at, retired_at FROM encryption_base_keks WHERE base_id = ? ORDER BY version`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r := BaseKEKRecord{Org: org}
			var v int64
			if err := rows.Scan(&v, &r.Holder, &r.Wrapped, &r.CreatedAt, &r.Retired); err != nil {
				return err
			}
			r.Version = u32(v)
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// PutBaseKEK stores a key-encryption key; the stored one stands if the version exists.
func (k *Keys) PutBaseKEK(ctx context.Context, r BaseKEKRecord) error {
	if k.legacy() {
		return errNoOrganizationKeys
	}
	sc, err := k.scope(ctx, r.Org)
	if err != nil {
		return err
	}
	// The first key-encryption key is made only for an active Organization: one that was suspended (to be shredded) or
	// is gone gets none, so that a shred is not quietly undone by the next write. A later version (a rotation) of an
	// Organization that has keys is fine whatever its status.
	if st, err := k.reg.status(ctx, sc.id); err != nil {
		return err
	} else if st != "active" {
		var n int
		if err := k.env.Do(sc, false, func(q *Q) error {
			return q.QueryRow(`SELECT count(*) FROM encryption_base_keks WHERE base_id = ?`, q.Base()).Scan(&n)
		}); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: no key can be made for an Organization that is not active", ErrConflict)
		}
	}
	return k.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO encryption_base_keks(base_id, version, holder, wrapped, created_at) VALUES(?,?,?,?,?)
			ON CONFLICT(base_id, version) DO NOTHING`, q.Base(), int64(r.Version), r.Holder, r.Wrapped, r.CreatedAt)
		return err
	})
}

// SetBaseKEKWrap replaces how a key-encryption key is wrapped, if it still has the wrapping that was read.
func (k *Keys) SetBaseKEKWrap(ctx context.Context, org string, version uint32, holder, wrapped, old string) (bool, error) {
	if k.legacy() {
		return false, nil
	}
	sc, err := k.scope(ctx, org)
	if err != nil {
		return false, err
	}
	var n int64
	err = k.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE encryption_base_keks SET holder = ?, wrapped = ? WHERE base_id = ? AND version = ? AND wrapped = ?`,
			holder, wrapped, q.Base(), int64(version), old)
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		return nil
	})
	return n > 0, err
}

// DeleteBaseKEK removes one of an Organization's key-encryption keys.
func (k *Keys) DeleteBaseKEK(ctx context.Context, org string, version uint32) error {
	if k.legacy() {
		return errNoOrganizationKeys
	}
	sc, err := k.scope(ctx, org)
	if err != nil {
		return err
	}
	return k.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM encryption_base_keks WHERE base_id = ? AND version = ?`, q.Base(), int64(version))
		return err
	})
}

// RetireBaseKEK marks a key-encryption key retired.
func (k *Keys) RetireBaseKEK(ctx context.Context, org string, version uint32, at int64) error {
	if k.legacy() {
		return errNoOrganizationKeys
	}
	sc, err := k.scope(ctx, org)
	if err != nil {
		return err
	}
	return k.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE encryption_base_keks SET retired_at = ? WHERE base_id = ? AND version = ? AND retired_at = 0`, at, q.Base(), int64(version))
		return err
	})
}

// BasesWithKeys lists the Organizations other than the default one that have key-encryption keys.
func (k *Keys) BasesWithKeys(ctx context.Context) ([]string, error) {
	if k.legacy() {
		return nil, nil
	}
	var out []string
	err := k.reg.eachBase(ctx, true, func(sc Scope) error {
		if sc.id == DefaultBaseID {
			return nil
		}
		return k.env.Do(sc, false, func(q *Q) error {
			var n int
			if err := q.QueryRow(`SELECT count(*) FROM encryption_base_keks WHERE base_id = ?`, q.Base()).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				out = append(out, string(sc.id))
			}
			return nil
		})
	})
	return out, err
}

// ShredBase destroys an Organization's key-encryption keys and data keys.
func (k *Keys) ShredBase(ctx context.Context, org string) (deks, keks int, err error) {
	if k.legacy() {
		return 0, 0, errNoOrganizationKeys
	}
	if org == "" {
		return 0, 0, ErrConflict
	}
	sc, err := k.scope(ctx, org)
	if err != nil {
		return 0, 0, err
	}
	if st, err := k.reg.status(ctx, sc.id); err != nil {
		return 0, 0, err
	} else if st != "suspended" {
		return 0, 0, fmt.Errorf("%w: suspend the Organization before shredding its keys", ErrConflict)
	}
	err = k.env.Do(sc, true, func(q *Q) error {
		r, err := q.Exec(`DELETE FROM encryption_deks WHERE base_id = ?`, q.Base())
		if err != nil {
			return err
		}
		n, _ := r.RowsAffected()
		deks = int(n)
		r, err = q.Exec(`DELETE FROM encryption_base_keks WHERE base_id = ?`, q.Base())
		if err != nil {
			return err
		}
		n, _ = r.RowsAffected()
		keks = int(n)
		return nil
	})
	return deks, keks, err
}

func u32(v int64) uint32 {
	if v < 0 || v > 1<<32-1 {
		return 0
	}
	return uint32(v) //nolint:gosec // range checked above
}
