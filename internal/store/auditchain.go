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
	Seq       int64  `json:"seq,omitempty"` // the place in the chain; 0 while it has none
}

const auditCols = `id, at, username, source, action, project, target, outcome, detail, token_id, token_name, prev_hash, hash, seq`

func scanAudit(sc interface{ Scan(...any) error }) (AuditRow, error) {
	var a AuditRow
	err := sc.Scan(&a.ID, &a.At, &a.User, &a.Source, &a.Action, &a.Project, &a.Target, &a.Outcome, &a.Detail, &a.TokenID, &a.TokenName, &a.PrevHash, &a.Hash, &a.Seq)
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

const auditLock = LockAudit

const auditAnchorKey = "audit_anchor"

// AuditAnchor returns the last entry that was pruned (its place in the chain and its hash), if any was.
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
		return 0, "", false, fmt.Errorf("the audit anchor %q is not <seq>:<hash>", v)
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

// auditTail returns the place and hash of the last chained entry; before the first, the anchor or the genesis.
func auditTail(ctx context.Context, q CtxDB) (seq int64, hash string, err error) {
	err = q.QueryRow(ctx, `SELECT seq, hash FROM audit WHERE seq > 0 ORDER BY seq DESC LIMIT 1`).Scan(&seq, &hash)
	if err == nil {
		return seq, hash, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", err
	}
	aseq, ahash, ok, err := AuditAnchor(ctx, q)
	if err != nil {
		return 0, "", err
	}
	if ok {
		return aseq, ahash, nil
	}
	return 0, AuditGenesis, nil
}

// chainPending chains the entries that have no hash yet, whatever their ID (an older server may write one after a
// newer one has chained later ones), at most limit of them, each at the next place of the chain. It returns how many it
// chained, the place and hash of the end of the chain and whether there are more.
func chainPending(ctx context.Context, q CtxDB, limit int) (n int, seq int64, last string, more bool, err error) {
	seq, last, err = auditTail(ctx, q)
	if err != nil {
		return 0, 0, "", false, err
	}
	rows, err := q.Query(ctx, `SELECT `+auditCols+` FROM audit WHERE hash = '' ORDER BY id LIMIT ?`, limit+1)
	if err != nil {
		return 0, 0, "", false, err
	}
	var pending []AuditRow
	for rows.Next() {
		a, err := scanAudit(rows)
		if err != nil {
			rows.Close()
			return 0, 0, "", false, err
		}
		pending = append(pending, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, "", false, err
	}
	if more = len(pending) > limit; more {
		pending = pending[:limit]
	}
	for _, a := range pending {
		h := AuditHash(last, a)
		if _, err := q.Exec(ctx, `UPDATE audit SET prev_hash = ?, hash = ?, seq = ? WHERE id = ? AND hash = ''`, last, h, seq+1, a.ID); err != nil {
			return n, seq, last, more, err
		}
		last, seq = h, seq+1
		n++
	}
	return n, seq, last, more, nil
}

// AuditBackfill chains up to limit entries that have no hash yet, in one transaction the caller holds, and says whether
// more are left.
func AuditBackfill(ctx context.Context, tx CtxDB, pg bool, limit int) (n int, more bool, err error) {
	if err := lockAudit(ctx, tx, pg); err != nil {
		return 0, false, err
	}
	n, _, _, more, err = chainPending(ctx, tx, limit)
	return n, more, err
}

// AuditAppend writes an entry at the end of the chain, in the caller's transaction. Entries that have no hash yet (an
// older server wrote them) are chained first, up to catchUp of them; with more than that the new entry is written
// without a hash too and the backfill chains them all in order.
func AuditAppend(ctx context.Context, tx CtxDB, pg bool, a AuditRow, catchUp int) error {
	if err := lockAudit(ctx, tx, pg); err != nil {
		return err
	}
	_, seq, prev, more, err := chainPending(ctx, tx, catchUp)
	if err != nil {
		return err
	}
	prevHash, hash := "", ""
	var place int64
	if !more {
		prevHash, hash, place = prev, AuditHash(prev, a), seq+1
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit(at, username, source, action, project, target, outcome, detail, token_id, token_name, prev_hash, hash, seq)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.At, a.User, a.Source, a.Action, a.Project, a.Target, a.Outcome, a.Detail, a.TokenID, a.TokenName, prevHash, hash, place)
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

// AuditVerify reads the trail in the order of the chain, in batches, and reports the first entry that does not follow
// from the one before it. The caller runs it in one snapshot of the database. Entries with no place in the chain yet
// (an older server wrote them and no newer one has chained them) are counted and are not a break.
func AuditVerify(ctx context.Context, q CtxDB) (AuditCheck, error) {
	var res AuditCheck
	expect, next := AuditGenesis, int64(1)
	if aseq, ahash, ok, err := AuditAnchor(ctx, q); err != nil {
		return res, err
	} else if ok {
		expect, next = ahash, aseq+1
	}
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM audit`).Scan(&res.Entries); err != nil {
		return res, err
	}
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM audit WHERE hash = ''`).Scan(&res.Pending); err != nil {
		return res, err
	}
	last := next - 1
	for res.Break == nil {
		rows, err := q.Query(ctx, `SELECT `+auditCols+` FROM audit WHERE seq > ? ORDER BY seq LIMIT 1000`, last)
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
			last = a.Seq
			switch {
			case res.Break != nil:
			case a.Seq != next:
				res.Break = &AuditBreak{ID: a.ID, Reason: "an entry is missing before this one: the chain skips from place " + strconv.FormatInt(next-1, 10) + " to " + strconv.FormatInt(a.Seq, 10)}
			case a.PrevHash != expect:
				res.Break = &AuditBreak{ID: a.ID, Reason: "the entry does not follow the one before it: an entry was removed, added or reordered"}
			case a.Hash != AuditHash(a.PrevHash, a):
				res.Break = &AuditBreak{ID: a.ID, Reason: "the entry's hash does not match what it says: it was changed"}
			}
			if res.Break == nil {
				res.Chained++
				res.Head = &AuditHead{ID: a.ID, Hash: a.Hash}
				expect, next = a.Hash, next+1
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
	rows, err := tx.Query(ctx, `SELECT seq, at, hash FROM audit WHERE seq > 0 ORDER BY seq LIMIT ?`, limit)
	if err != nil {
		return 0, err
	}
	var lastSeq int64
	var lastHash string
	var n int64
	for rows.Next() {
		var seq, at int64
		var h string
		if err := rows.Scan(&seq, &at, &h); err != nil {
			rows.Close()
			return 0, err
		}
		if at >= cutoff {
			break
		}
		lastSeq, lastHash, n = seq, h, n+1
	}
	rows.Close()
	if err := rows.Err(); err != nil || n == 0 {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		auditAnchorKey, strconv.FormatInt(lastSeq, 10)+":"+lastHash); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM audit WHERE seq > 0 AND seq <= ?`, lastSeq); err != nil {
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
