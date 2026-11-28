package keyring

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
)

// testDB is also the tests' KeyStore: the data keys and the Organizations' key-encryption keys in the same SQLite file
// (the product's implementation is internal/store.Keys, tested with the engine).

const testBaseKEKSchema = `
CREATE TABLE encryption_base_keks (
  org        TEXT    NOT NULL,
  version    INTEGER NOT NULL,
  holder     TEXT    NOT NULL,
  wrapped    TEXT    NOT NULL,
  created_at INTEGER NOT NULL DEFAULT 0,
  retired_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (org, version)
);`

var _ KeyStore = testDB{}

func (d testDB) DEK(ctx context.Context, org, purpose string, version uint32) (DEKRecord, bool, error) {
	r := DEKRecord{Org: org, Purpose: purpose, Version: version}
	var kv int64
	err := d.QueryRowContext(ctx, `SELECT kek_version, wrapped, created_at FROM encryption_deks WHERE purpose = ? AND org = ? AND version = ?`,
		purpose, org, int64(version)).Scan(&kv, &r.Wrapped, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	r.KEKVersion = u32(kv)
	return r, err == nil, err
}

func (d testDB) NewestDEK(ctx context.Context, org, purpose string) (uint32, bool, error) {
	var top sql.NullInt64
	err := d.QueryRowContext(ctx, `SELECT MAX(version) FROM encryption_deks WHERE purpose = ? AND org = ?`, purpose, org).Scan(&top)
	return u32(top.Int64), top.Valid, err
}

func (d testDB) PutDEK(ctx context.Context, r DEKRecord) error {
	_, err := d.ExecContext(ctx, `INSERT INTO encryption_deks(purpose, org, version, kek_version, wrapped, created_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(purpose, org, version) DO NOTHING`, r.Purpose, r.Org, int64(r.Version), int64(r.KEKVersion), r.Wrapped, r.CreatedAt)
	return err
}

func (d testDB) DEKs(ctx context.Context) ([]DEKRecord, error) {
	rs, err := d.QueryContext(ctx, `SELECT purpose, org, version, kek_version, created_at FROM encryption_deks`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []DEKRecord
	for rs.Next() {
		var r DEKRecord
		var v, kv int64
		if err := rs.Scan(&r.Purpose, &r.Org, &v, &kv, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.Version, r.KEKVersion = u32(v), u32(kv)
		out = append(out, r)
	}
	return out, rs.Err()
}

func (d testDB) RewrapDEK(ctx context.Context, r DEKRecord, kek uint32, wrapped string) (bool, error) {
	res, err := d.ExecContext(ctx, `UPDATE encryption_deks SET kek_version = ?, wrapped = ? WHERE purpose = ? AND org = ? AND version = ? AND kek_version = ?`,
		int64(kek), wrapped, r.Purpose, r.Org, int64(r.Version), int64(r.KEKVersion))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (d testDB) CountDEKsUnder(ctx context.Context, org string, kek uint32) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT count(*) FROM encryption_deks WHERE org = ? AND kek_version = ?`, org, int64(kek)).Scan(&n)
	return n, err
}

func (d testDB) DeleteDEKsUnder(ctx context.Context, org string, kek uint32) error {
	_, err := d.ExecContext(ctx, `DELETE FROM encryption_deks WHERE org = ? AND kek_version = ?`, org, int64(kek))
	return err
}

func (d testDB) ensureBaseKEKs() {
	_, _ = d.DB.Exec(strings.Replace(testBaseKEKSchema, "CREATE TABLE", "CREATE TABLE IF NOT EXISTS", 1))
}

func (d testDB) BaseKEKs(ctx context.Context, org string) ([]BaseKEKRecord, error) {
	d.ensureBaseKEKs()
	rs, err := d.QueryContext(ctx, `SELECT version, holder, wrapped, created_at, retired_at FROM encryption_base_keks WHERE org = ? ORDER BY version`, org)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []BaseKEKRecord
	for rs.Next() {
		r := BaseKEKRecord{Org: org}
		var v int64
		if err := rs.Scan(&v, &r.Holder, &r.Wrapped, &r.CreatedAt, &r.Retired); err != nil {
			return nil, err
		}
		r.Version = u32(v)
		out = append(out, r)
	}
	return out, rs.Err()
}

func (d testDB) PutBaseKEK(ctx context.Context, r BaseKEKRecord) error {
	d.ensureBaseKEKs()
	_, err := d.ExecContext(ctx, `INSERT INTO encryption_base_keks(org, version, holder, wrapped, created_at) VALUES(?,?,?,?,?) ON CONFLICT(org, version) DO NOTHING`,
		r.Org, int64(r.Version), r.Holder, r.Wrapped, r.CreatedAt)
	return err
}

func (d testDB) SetBaseKEKWrap(ctx context.Context, org string, version uint32, holder, wrapped, old string) (bool, error) {
	res, err := d.ExecContext(ctx, `UPDATE encryption_base_keks SET holder = ?, wrapped = ? WHERE org = ? AND version = ? AND wrapped = ?`, holder, wrapped, org, int64(version), old)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (d testDB) RetireBaseKEK(ctx context.Context, org string, version uint32, at int64) error {
	_, err := d.ExecContext(ctx, `UPDATE encryption_base_keks SET retired_at = ? WHERE org = ? AND version = ? AND retired_at = 0`, at, org, int64(version))
	return err
}

func (d testDB) BasesWithKeys(ctx context.Context) ([]string, error) {
	d.ensureBaseKEKs()
	rs, err := d.QueryContext(ctx, `SELECT DISTINCT org FROM encryption_base_keks`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []string
	for rs.Next() {
		var o string
		if err := rs.Scan(&o); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	sort.Strings(out)
	return out, rs.Err()
}

func (d testDB) ShredBase(ctx context.Context, org string) (deks, keks int, err error) {
	d.ensureBaseKEKs()
	r, err := d.ExecContext(ctx, `DELETE FROM encryption_deks WHERE org = ?`, org)
	if err != nil {
		return 0, 0, err
	}
	n, _ := r.RowsAffected()
	deks = int(n)
	r, err = d.ExecContext(ctx, `DELETE FROM encryption_base_keks WHERE org = ?`, org)
	n, _ = r.RowsAffected()
	return deks, int(n), err
}

func (d testDB) DeleteBaseKEK(ctx context.Context, org string, version uint32) error {
	_, err := d.ExecContext(ctx, `DELETE FROM encryption_base_keks WHERE org = ? AND version = ?`, org, int64(version))
	return err
}
