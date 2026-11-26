package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The audit trail as a hash chain (schema 73). Each entry stores the hash of the entry before it, and its own hash is
// made of that and of what the entry says, so a changed, removed or inserted entry breaks the chain from there on.
// The first entry has the genesis value as its previous hash; when old entries are pruned, the last one removed is
// kept as the anchor that the first remaining entry must continue from.

// AuditRow is one entry of the audit trail, with its place in the chain.
type AuditRow struct {
	ID        int64  `json:"id"`
	At        int64  `json:"at"`
	User      string `json:"user"`
	Source    string `json:"source"`
	Action    string `json:"action"`
	Project   string `json:"project"`
	Target    string `json:"target"`
	Outcome   string `json:"outcome"`
	Detail    string `json:"detail"`
	TokenID   string `json:"token_id,omitempty"`
	TokenName string `json:"token_name,omitempty"`
	PrevHash  string `json:"prev_hash,omitempty"`
	Hash      string `json:"hash,omitempty"`
}

const auditCols = `id, at, username, source, action, project, target, outcome, detail, token_id, token_name, prev_hash, hash`

func scanAudit(sc interface{ Scan(...any) error }) (AuditRow, error) {
	var a AuditRow
	err := sc.Scan(&a.ID, &a.At, &a.User, &a.Source, &a.Action, &a.Project, &a.Target, &a.Outcome, &a.Detail, &a.TokenID, &a.TokenName, &a.PrevHash, &a.Hash)
	return a, err
}

// AuditGenesis is the previous hash of the first entry of a trail.
var AuditGenesis = func() string {
	h := sha256.Sum256([]byte("launchway audit trail: genesis"))
	return hex.EncodeToString(h[:])
}()

// AuditHash is the hash of an entry that follows the entry with the hash prev. The ID is not part of it (it is not
// known before the entry is stored); the order of the entries is what the chain fixes.
func AuditHash(prev string, a AuditRow) string {
	b, _ := json.Marshal([]any{prev, a.At, a.User, a.Source, a.Action, a.Project, a.Target, a.Outcome, a.Detail, a.TokenID, a.TokenName})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

const auditLock = 7123403

const auditAnchorKey = "audit_anchor"

// AuditAnchor returns the last entry that was pruned (its ID and hash), if any was.
func AuditAnchor(ctx context.Context, q CtxDB) (id int64, hash string, ok bool, err error) {
	var v string
	err = q.QueryRow(ctx, `SELECT value FROM meta WHERE key = ?`, auditAnchorKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	if err != nil {
		return 0, "", false, err
	}
	a, b, found := strings.Cut(v, ":")
	n, perr := strconv.ParseInt(a, 10, 64)
	if !found || perr != nil {
		return 0, "", false, fmt.Errorf("the audit anchor %q is not <id>:<hash>", v)
	}
	return n, b, true, nil
}

func lockAudit(ctx context.Context, x CtxExecer, pg bool) error {
	if !pg {
		return nil
	}
	_, err := x.Exec(ctx, `SELECT pg_advisory_xact_lock(?)`, auditLock)
	return err
}

// auditTail returns the ID and hash of the last chained entry; before the first, the anchor or the genesis.
func auditTail(ctx context.Context, q CtxDB) (id int64, hash string, err error) {
	err = q.QueryRow(ctx, `SELECT id, hash FROM audit WHERE hash <> '' ORDER BY id DESC LIMIT 1`).Scan(&id, &hash)
	if err == nil {
		return id, hash, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", err
	}
	aid, ahash, ok, err := AuditAnchor(ctx, q)
	if err != nil {
		return 0, "", err
	}
	if ok {
		return aid, ahash, nil
	}
	return 0, AuditGenesis, nil
}

// chainPending chains the entries after the tail that have no hash yet, at most limit of them, and returns how many it
// chained, the hash of the last entry of the chain and whether there are more.
func chainPending(ctx context.Context, q CtxDB, limit int) (n int, last string, more bool, err error) {
	tailID, last, err := auditTail(ctx, q)
	if err != nil {
		return 0, "", false, err
	}
	rows, err := q.Query(ctx, `SELECT `+auditCols+` FROM audit WHERE id > ? AND hash = '' ORDER BY id LIMIT ?`, tailID, limit+1)
	if err != nil {
		return 0, "", false, err
	}
	var pending []AuditRow
	for rows.Next() {
		a, err := scanAudit(rows)
		if err != nil {
			rows.Close()
			return 0, "", false, err
		}
		pending = append(pending, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, "", false, err
	}
	if more = len(pending) > limit; more {
		pending = pending[:limit]
	}
	for _, a := range pending {
		h := AuditHash(last, a)
		if _, err := q.Exec(ctx, `UPDATE audit SET prev_hash = ?, hash = ? WHERE id = ? AND hash = ''`, last, h, a.ID); err != nil {
			return n, last, more, err
		}
		last = h
		n++
	}
	return n, last, more, nil
}

// AuditBackfill chains up to limit entries that have no hash yet, in one transaction the caller holds, and says whether
// more are left.
func AuditBackfill(ctx context.Context, tx CtxDB, pg bool, limit int) (n int, more bool, err error) {
	if err := lockAudit(ctx, tx, pg); err != nil {
		return 0, false, err
	}
	n, _, more, err = chainPending(ctx, tx, limit)
	return n, more, err
}

// AuditAppend writes an entry at the end of the chain, in the caller's transaction. Entries that have no hash yet (an
// older server wrote them) are chained first, up to catchUp of them; with more than that the new entry is written
// without a hash too and the backfill chains them all in order.
func AuditAppend(ctx context.Context, tx CtxDB, pg bool, a AuditRow, catchUp int) error {
	if err := lockAudit(ctx, tx, pg); err != nil {
		return err
	}
	_, prev, more, err := chainPending(ctx, tx, catchUp)
	if err != nil {
		return err
	}
	prevHash, hash := "", ""
	if !more {
		prevHash, hash = prev, AuditHash(prev, a)
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit(at, username, source, action, project, target, outcome, detail, token_id, token_name, prev_hash, hash)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.At, a.User, a.Source, a.Action, a.Project, a.Target, a.Outcome, a.Detail, a.TokenID, a.TokenName, prevHash, hash)
	return err
}

// AuditHead is the last chained entry: what an operator writes down somewhere else to notice a truncated trail.
type AuditHead struct {
	ID   int64  `json:"id"`
	Hash string `json:"hash"`
}

// AuditBreak is the first place where the chain does not hold.
type AuditBreak struct {
	ID     int64  `json:"id"`
	Reason string `json:"reason"`
}

// AuditCheck is the result of reading the whole chain.
type AuditCheck struct {
	OK      bool        `json:"ok"`
	Entries int64       `json:"entries"`
	Chained int64       `json:"chained"`
	Pending int64       `json:"pending"` // entries not chained yet: written by an older server, or not backfilled
	Head    *AuditHead  `json:"head,omitempty"`
	Break   *AuditBreak `json:"break,omitempty"`
}

// AuditVerify reads the trail in order, in batches, and reports the first entry that does not follow from the one
// before it.
func AuditVerify(ctx context.Context, q CtxDB) (AuditCheck, error) {
	var res AuditCheck
	expect := AuditGenesis
	anchorID, anchorHash, hasAnchor, err := AuditAnchor(ctx, q)
	if err != nil {
		return res, err
	}
	if hasAnchor {
		expect = anchorHash
	}
	var last int64
	sawPending := false
	for {
		rows, err := q.Query(ctx, `SELECT `+auditCols+` FROM audit WHERE id > ? ORDER BY id LIMIT 1000`, last)
		if err != nil {
			return res, err
		}
		n := 0
		for rows.Next() {
			a, err := scanAudit(rows)
			if err != nil {
				rows.Close()
				return res, err
			}
			n++
			last = a.ID
			res.Entries++
			if hasAnchor && a.ID <= anchorID {
				continue
			}
			switch {
			case res.Break != nil:
			case a.Hash == "":
				res.Pending++
				sawPending = true
			case sawPending:
				res.Break = &AuditBreak{ID: a.ID, Reason: "a chained entry follows an entry that was never chained"}
			case a.PrevHash != expect:
				res.Break = &AuditBreak{ID: a.ID, Reason: "the entry does not follow the one before it: an entry was removed, added or reordered"}
			case a.Hash != AuditHash(a.PrevHash, a):
				res.Break = &AuditBreak{ID: a.ID, Reason: "the entry's hash does not match what it says: it was changed"}
			}
			if a.Hash != "" {
				res.Chained++
				res.Head = &AuditHead{ID: a.ID, Hash: a.Hash}
				expect = a.Hash
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return res, err
		}
		if n < 1000 {
			break
		}
	}
	res.OK = res.Break == nil
	return res, nil
}

// AuditExportFilter says which entries to export.
type AuditExportFilter struct {
	From, To int64 // At in [From, To)
}

// AuditEach calls fn with the entries in order (oldest first), reading them in batches so that a long trail is
// never held in memory or in one cursor.
func AuditEach(ctx context.Context, q CtxQueryer, f AuditExportFilter, fn func(AuditRow) error) error {
	var last int64
	for {
		query, args := `SELECT `+auditCols+` FROM audit WHERE id > ?`, []any{last}
		if f.From > 0 {
			query, args = query+` AND at >= ?`, append(args, f.From)
		}
		if f.To > 0 {
			query, args = query+` AND at < ?`, append(args, f.To)
		}
		rows, err := q.Query(ctx, query+` ORDER BY id LIMIT 1000`, args...)
		if err != nil {
			return err
		}
		n := 0
		for rows.Next() {
			a, err := scanAudit(rows)
			if err != nil {
				rows.Close()
				return err
			}
			n++
			last = a.ID
			if err := fn(a); err != nil {
				rows.Close()
				return err
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if n < 1000 {
			return nil
		}
	}
}

// AuditPrune removes the oldest chained entries written before cutoff (Unix ms), at most limit of them, in the
// caller's transaction, and keeps the last one removed as the anchor of what is left. It removes a run of entries from
// the start and stops at the first one that is newer or not chained, so the chain stays whole.
func AuditPrune(ctx context.Context, tx CtxDB, pg bool, cutoff int64, limit int) (int64, error) {
	if err := lockAudit(ctx, tx, pg); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `SELECT id, at, hash FROM audit ORDER BY id LIMIT ?`, limit)
	if err != nil {
		return 0, err
	}
	var lastID int64
	var lastHash string
	var n int64
	for rows.Next() {
		var id, at int64
		var h string
		if err := rows.Scan(&id, &at, &h); err != nil {
			rows.Close()
			return 0, err
		}
		if at >= cutoff || h == "" {
			break
		}
		lastID, lastHash, n = id, h, n+1
	}
	rows.Close()
	if err := rows.Err(); err != nil || n == 0 {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		auditAnchorKey, strconv.FormatInt(lastID, 10)+":"+lastHash); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM audit WHERE id <= ?`, lastID); err != nil {
		return 0, err
	}
	return n, nil
}

// OldestAudit returns when the oldest kept audit entry was written, or 0 for an empty trail.
func OldestAudit(ctx context.Context, q CtxDB) (int64, error) {
	var at sql.NullInt64
	err := q.QueryRow(ctx, `SELECT MIN(at) FROM audit`).Scan(&at)
	return at.Int64, err
}
