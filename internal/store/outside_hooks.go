package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The webhooks Launchway makes on outside Git hosts (outside_hooks, schema 74). A row is one repository of one
// connection: where the hook is on the host, its state and why, and its signing secret, which is sealed under the root
// key and bound to the row (the registered column outside_hooks.secret_sealed). The statements are here; what to do
// with them is internal/forge/hosts.

// HookSealer seals and opens a hook's secret for its row (internal/sealing's box of outside hook secrets).
type HookSealer interface {
	Seal(ctx context.Context, row string, plain []byte) (string, error)
	Open(ctx context.Context, row, stored string) ([]byte, error)
}

// CtxRowQueryer reads one row with a context.
type CtxRowQueryer interface {
	QueryRow(ctx context.Context, q string, args ...any) *sql.Row
}

// HookRow is one row of outside_hooks. The secret is not part of it.
type HookRow struct {
	ID           string
	ConnectionID string
	Repository   string
	State        string
	Reason       string
	HostHookID   string
	HostExtra    string
	Events       string
	Fails        int
	CreatedAt    int64
	VerifiedAt   int64
	RekeyedAt    int64
	CheckedAt    int64
	HasSecret    bool
}

const hookCols = `id, connection_id, repo_path, state, reason, host_hook_id, host_extra, events, fails, created_at, verified_at, rekeyed_at, checked_at, secret_sealed`

func scanHook(sc interface{ Scan(...any) error }) (HookRow, error) {
	var h HookRow
	var sealed string
	err := sc.Scan(&h.ID, &h.ConnectionID, &h.Repository, &h.State, &h.Reason, &h.HostHookID, &h.HostExtra, &h.Events, &h.Fails,
		&h.CreatedAt, &h.VerifiedAt, &h.RekeyedAt, &h.CheckedAt, &sealed)
	h.HasSecret = sealed != ""
	return h, err
}

// HookSecrets are the secrets a hook's deliveries may be signed with: the current one, and for a while after a re-key
// the one before it (the host is changed first and the database second, and a delivery in flight is signed with
// either). They are sealed together as one value.
type HookSecrets struct {
	Current       string
	Previous      string
	PreviousUntil int64 // Unix ms
}

func (s HookSecrets) encode() string {
	return s.Current + "\x00" + s.Previous + "\x00" + strconv.FormatInt(s.PreviousUntil, 10)
}

func decodeSecrets(v string) HookSecrets {
	parts := strings.SplitN(v, "\x00", 3)
	s := HookSecrets{Current: parts[0]}
	if len(parts) == 3 {
		s.Previous = parts[1]
		s.PreviousUntil, _ = strconv.ParseInt(parts[2], 10, 64)
	}
	return s
}

// PutHook writes the row of a repository's hook, sealing sec (when not nil) for the row; a row that exists is
// replaced, keeping its ID and, when sec is nil, its secrets. The caller gives the ID it will use for a new row.
func PutHook(ctx context.Context, x CtxExecer, seal HookSealer, h HookRow, sec *HookSecrets) error {
	sealed := ""
	if sec != nil {
		var err error
		if sealed, err = seal.Seal(ctx, h.ID, []byte(sec.encode())); err != nil {
			return err
		}
	}
	keep := `outside_hooks.secret_sealed`
	if sec != nil {
		keep = `excluded.secret_sealed`
	}
	_, err := x.Exec(ctx, `INSERT INTO outside_hooks(id, connection_id, repo_path, state, reason, host_hook_id, host_extra, secret_sealed, events, fails, created_at, verified_at, rekeyed_at, checked_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(connection_id, repo_path) DO UPDATE SET state = excluded.state, reason = excluded.reason, host_hook_id = excluded.host_hook_id,
		host_extra = excluded.host_extra, secret_sealed = `+keep+`, events = excluded.events, fails = excluded.fails, verified_at = excluded.verified_at,
		rekeyed_at = excluded.rekeyed_at, checked_at = excluded.checked_at`,
		h.ID, h.ConnectionID, h.Repository, h.State, h.Reason, h.HostHookID, h.HostExtra, sealed, h.Events, h.Fails, h.CreatedAt, h.VerifiedAt, h.RekeyedAt, h.CheckedAt)
	return err
}

// HookOf returns the hook of a repository of a connection; false when there is none.
func HookOf(ctx context.Context, q CtxQueryer, connection, repo string) (HookRow, bool, error) {
	hs, err := queryHooks(ctx, q, `WHERE connection_id = ? AND repo_path = ?`, connection, repo)
	if err != nil || len(hs) == 0 {
		return HookRow{}, false, err
	}
	return hs[0], true, nil
}

// HookByID returns a hook by its ID; false when there is none.
func HookByID(ctx context.Context, q CtxQueryer, id string) (HookRow, bool, error) {
	hs, err := queryHooks(ctx, q, `WHERE id = ?`, id)
	if err != nil || len(hs) == 0 {
		return HookRow{}, false, err
	}
	return hs[0], true, nil
}

// HooksOfConnection lists the hooks of a connection, by repository.
func HooksOfConnection(ctx context.Context, q CtxQueryer, connection string) ([]HookRow, error) {
	return queryHooks(ctx, q, `WHERE connection_id = ? ORDER BY repo_path`, connection)
}

// AllHooks lists every hook, by connection and repository.
func AllHooks(ctx context.Context, q CtxQueryer) ([]HookRow, error) {
	return queryHooks(ctx, q, `ORDER BY connection_id, repo_path`)
}

func queryHooks(ctx context.Context, q CtxQueryer, where string, args ...any) ([]HookRow, error) {
	rows, err := q.Query(ctx, `SELECT `+hookCols+` FROM outside_hooks `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HookRow
	for rows.Next() {
		h, err := scanHook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// HookSecretsOf opens the secrets of a hook.
func HookSecretsOf(ctx context.Context, q CtxRowQueryer, seal HookSealer, id string) (HookSecrets, error) {
	var sealed string
	err := q.QueryRow(ctx, `SELECT secret_sealed FROM outside_hooks WHERE id = ?`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return HookSecrets{}, fmt.Errorf("no hook %s", id)
	}
	if err != nil || sealed == "" {
		return HookSecrets{}, err
	}
	b, err := seal.Open(ctx, id, sealed)
	if err != nil {
		return HookSecrets{}, err
	}
	return decodeSecrets(string(b)), nil
}

// MarkHookVerified records the first signed delivery of a hook (and the state it makes it), and returns whether
// this was the first.
func MarkHookVerified(ctx context.Context, x CtxExecer, id string, at int64) (bool, error) {
	res, err := x.Exec(ctx, `UPDATE outside_hooks SET verified_at = ?, state = 'active', reason = '', fails = 0 WHERE id = ? AND verified_at = 0`, at, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteHook removes a hook's row.
func DeleteHook(ctx context.Context, x CtxExecer, id string) error {
	_, err := x.Exec(ctx, `DELETE FROM outside_hooks WHERE id = ?`, id)
	return err
}
