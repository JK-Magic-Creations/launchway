package store

import (
	"context"
)

// The statements of the repository trash (schema 66): who deleted a repository and when, and the permanent removal
// of a repository's rows. The repository's Git storage (refs, packs, the pack blobs) is removed by the storage
// package in an order that survives a crash; the statements it uses are here too. Like parity.go's they run on the
// connection the caller hands in.

// ---- the Git storage of a repository (ledger tables) ----

// PackRow is a row of repo_packs, as far as removal needs it.
type PackRow struct {
	ID, BlobKey string
	Bytes       int64
}

// PacksOf lists every pack row of a repository, in whatever state.
func PacksOf(ctx context.Context, q CtxQueryer, repoID string) ([]PackRow, error) {
	rows, err := q.Query(ctx, `SELECT pack_id, blob_key, bytes FROM repo_packs WHERE repo_id = ? ORDER BY pack_id`, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PackRow
	for rows.Next() {
		var p PackRow
		if err := rows.Scan(&p.ID, &p.BlobKey, &p.Bytes); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletePackRow removes one pack row.
func DeletePackRow(ctx context.Context, x CtxExecer, repoID, packID string) error {
	_, err := x.Exec(ctx, `DELETE FROM repo_packs WHERE repo_id = ? AND pack_id = ?`, repoID, packID)
	return err
}

// DeleteRefRows removes every ref of a repository.
func DeleteRefRows(ctx context.Context, x CtxExecer, repoID string) error {
	_, err := x.Exec(ctx, `DELETE FROM repo_refs WHERE repo_id = ?`, repoID)
	return err
}

// FlagRepoStorage sets the reason on a repository's generation row, which stops maintenance from touching it.
func FlagRepoStorage(ctx context.Context, x CtxExecer, repoID, why string) error {
	_, err := x.Exec(ctx, `UPDATE repo_generation SET flagged = ? WHERE repo_id = ?`, why, repoID)
	return err
}

// DeleteRepoLedger removes the generation and maintenance rows: the last step of removing a repository's storage,
// after which the ledger no longer knows it.
func DeleteRepoLedger(ctx context.Context, x CtxExecer, repoID string) error {
	if _, err := x.Exec(ctx, `DELETE FROM repo_maintenance WHERE repo_id = ?`, repoID); err != nil {
		return err
	}
	_, err := x.Exec(ctx, `DELETE FROM repo_generation WHERE repo_id = ?`, repoID)
	return err
}
