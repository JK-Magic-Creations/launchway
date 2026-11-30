package store

import (
	"context"
	"errors"
	"fmt"
)

// The storage ledger of a hosted repository's Git objects (schema 26, base_id from schema 89): the generation (one
// number that moves with every push, and the flag that stops maintenance), the refs, the manifest of packs and the
// maintenance lease. The objects themselves are blobs under bases/<id>/ in the blob store; this is what says which are
// live.
//
// This is the hot path of a push and of a clone. A push is the one transaction of LedgerCommit (the generation row
// locked first, then the compare of every ref, the swap, the pack made live, the generation moved), the same
// statements in the same order as before the wall; what the wall adds is base_id in each predicate and key, and, on
// PostgreSQL, the statement that sets the Organization at the start of the transaction (as for every scoped call). A
// read is one scoped call: LedgerSnapshot reads the generation, the refs and the live packs, and the generation again,
// in one call rather than four. Every statement names base_id, so a repository ID of another Organization has no
// generation, refs, packs or lease here, as one that does not exist.

// LedgerPack is one row of the manifest.
type LedgerPack struct {
	ID, BlobKey string
	Bytes       int64
	Objects     int64
	State       string
	Born, Died  int64
}

// LedgerRefUpdate is one line of a push. Old and New are full object names; empty means "does not exist".
type LedgerRefUpdate struct{ Name, Old, New string }

// LedgerStale says a compare-and-swap failed: a ref is not where the pusher said it was. Nothing was changed.
type LedgerStale struct{ Ref, Have, Want string }

func (e *LedgerStale) Error() string {
	return fmt.Sprintf("the ref %s is at %q, not at %q", e.Ref, e.Have, e.Want)
}

// LedgerSteps are called between the statements of LedgerCommit, so that tests can end a process or fail the connection
// at each of them. Any may be nil.
type LedgerSteps struct{ AfterCheck, AfterRefs, AfterPack, BeforeCommit func() error }

func step(f func() error) error {
	if f == nil {
		return nil
	}
	return f()
}

func isZeroSHA(s string) bool {
	for _, c := range s {
		if c != '0' {
			return false
		}
	}
	return true
}

func lockRow(q *Q) string {
	if q.pg {
		return " FOR UPDATE"
	}
	return ""
}

// LedgerCreate makes a repository exist in the ledger: generation 0, no refs. Creating one that exists changes nothing.
func (f *Forge) LedgerCreate(sc Scope, repo string, now int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if err := q.hasRepo(repo); err != nil { // once per repository, when it is made: never on the push path
			return err
		}
		_, err := q.Exec(`INSERT INTO repo_generation(base_id, repo_id, gen, created_at) VALUES(?, ?, 0, ?) ON CONFLICT(base_id, repo_id) DO NOTHING`, q.Base(), repo, now)
		return err
	})
}

// LedgerExists reports whether the repository is known to the ledger.
func (f *Forge) LedgerExists(sc Scope, repo string) (bool, error) {
	var n int
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT count(*) FROM repo_generation WHERE base_id = ? AND repo_id = ?`, q.Base(), repo).Scan(&n)
	})
	return n > 0, err
}

// LedgerGeneration reads the repository's generation, or ErrNotFound.
func (f *Forge) LedgerGeneration(sc Scope, repo string) (int64, error) {
	var g int64
	err := f.env.Do(sc, false, func(q *Q) error {
		return noRowsToNotFound(q.QueryRow(`SELECT gen FROM repo_generation WHERE base_id = ? AND repo_id = ?`, q.Base(), repo).Scan(&g))
	})
	return g, err
}

// LedgerRegisterPack records an uploaded pack as pending. Registering one that is there already changes nothing.
func (f *Forge) LedgerRegisterPack(sc Scope, repo string, p LedgerPack, now int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO repo_packs(base_id, repo_id, pack_id, blob_key, bytes, objects, state, created_at)
			VALUES(?, ?, ?, ?, ?, ?, 'pending', ?) ON CONFLICT(base_id, repo_id, pack_id) DO NOTHING`, q.Base(), repo, p.ID, p.BlobKey, p.Bytes, p.Objects, now)
		return err
	})
}

// LedgerCommit is the commit point of a push. In one transaction it locks the generation row (PostgreSQL), compares and
// swaps every ref, makes the pack live (if the push had one) and bumps the generation. When any ref is not where the
// pusher said it returns *LedgerStale and changes nothing; a repository the ledger does not know is ErrNotFound. The
// steps run between the statements.
func (f *Forge) LedgerCommit(ctx context.Context, sc Scope, repo string, ups []LedgerRefUpdate, pack string, steps LedgerSteps) (int64, error) {
	var out int64
	err := f.env.DoCtx(ctx, sc, true, func(q *Q) error {
		var gen int64
		if err := noRowsToNotFound(q.QueryRow(`SELECT gen FROM repo_generation WHERE base_id = ? AND repo_id = ?`+lockRow(q), q.Base(), repo).Scan(&gen)); err != nil {
			return err
		}
		for _, u := range ups {
			var cur string
			err := q.QueryRow(`SELECT target FROM repo_refs WHERE base_id = ? AND repo_id = ? AND name = ?`, q.Base(), repo, u.Name).Scan(&cur)
			if err != nil && !isNoRows(err) {
				return err
			}
			if cur != u.Old {
				return &LedgerStale{Ref: u.Name, Have: cur, Want: u.Old}
			}
		}
		if err := step(steps.AfterCheck); err != nil {
			return err
		}
		for _, u := range ups {
			var err error
			if isZeroSHA(u.New) {
				_, err = q.Exec(`DELETE FROM repo_refs WHERE base_id = ? AND repo_id = ? AND name = ?`, q.Base(), repo, u.Name)
			} else {
				_, err = q.Exec(`INSERT INTO repo_refs(base_id, repo_id, name, target, updated_gen) VALUES(?, ?, ?, ?, ?)
					ON CONFLICT(base_id, repo_id, name) DO UPDATE SET target = excluded.target, updated_gen = excluded.updated_gen`, q.Base(), repo, u.Name, u.New, gen+1)
			}
			if err != nil {
				return err
			}
		}
		if err := step(steps.AfterRefs); err != nil {
			return err
		}
		if pack != "" {
			res, err := q.Exec(`UPDATE repo_packs SET state = 'live', born_gen = ? WHERE base_id = ? AND repo_id = ? AND pack_id = ? AND state IN ('pending', 'live')`, gen+1, q.Base(), repo, pack)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return fmt.Errorf("pack %s is not registered; refusing to point refs at objects nobody can fetch", shortSHA(pack))
			}
		}
		if err := step(steps.AfterPack); err != nil {
			return err
		}
		if _, err := q.Exec(`UPDATE repo_generation SET gen = ? WHERE base_id = ? AND repo_id = ?`, gen+1, q.Base(), repo); err != nil {
			return err
		}
		if err := step(steps.BeforeCommit); err != nil {
			return err
		}
		out = gen + 1
		return nil
	})
	if err != nil {
		return 0, err
	}
	return out, nil
}

func shortSHA(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

// LedgerSnapshot is a consistent reading of a repository: the generation, the flag, the refs and the live packs, oldest
// first. The generation is read again at the end: if it moved, a push committed in between and the reading is taken
// afresh, so what is returned is one generation's state. ErrNotFound for a repository the ledger does not know.
type LedgerSnapshot struct {
	Gen     int64
	Flagged string
	Refs    map[string]string
	Packs   []LedgerPack
}

// ErrLedgerChurn says the repository kept changing while it was being read.
var ErrLedgerChurn = errors.New("the repository kept changing while it was being read")

// How a snapshot is read: refs and live packs come in pages of a bounded size (keyset on the name, or on the generation and pack
// identifier), so that no single statement returns more than a bound read may hold, and the snapshot as a whole is bounded too.
// They are variables only so that a test in this package can lower them.
var (
	ledgerPageRows = 2000   // rows one page of refs or packs reads
	ledgerMaxRefs  = 500000 // the most refs one snapshot holds
	ledgerMaxPacks = 100000 // the most live packs one snapshot holds
)

// ErrLedgerTooLarge says a repository has more refs or live packs than one snapshot holds.
var ErrLedgerTooLarge = errors.New("the repository has more refs or packs than can be read at once")

// ledgerReadRefs reads every ref of the repository into s, a page at a time in the order of the name.
func ledgerReadRefs(q *Q, repo string, s *LedgerSnapshot) error {
	after := ""
	for {
		n := 0
		err := rowsScan(q, `SELECT name, target FROM repo_refs WHERE base_id = ? AND repo_id = ? AND name > ? ORDER BY name LIMIT ?`,
			[]any{q.Base(), repo, after, ledgerPageRows}, func(r Row) error {
				var name, target string
				if err := r.Scan(&name, &target); err != nil {
					return err
				}
				s.Refs[name] = target
				after = name
				n++
				return nil
			})
		if err != nil {
			return err
		}
		if len(s.Refs) > ledgerMaxRefs {
			return fmt.Errorf("%w: more than %d refs", ErrLedgerTooLarge, ledgerMaxRefs)
		}
		if n < ledgerPageRows {
			return nil
		}
	}
}

// ledgerReadLivePacks reads every live pack of the repository into s, oldest first, a page at a time.
func ledgerReadLivePacks(q *Q, repo string, s *LedgerSnapshot) error {
	var born int64 // the last pack read: generation and identifier
	last := ""
	for {
		n := 0
		err := rowsScan(q, `SELECT pack_id, blob_key, bytes, objects, state, born_gen, died_gen FROM repo_packs
			WHERE base_id = ? AND repo_id = ? AND state = 'live' AND (born_gen > ? OR (born_gen = ? AND pack_id > ?))
			ORDER BY born_gen, pack_id LIMIT ?`, []any{q.Base(), repo, born, born, last, ledgerPageRows}, func(r Row) error {
			var p LedgerPack
			if err := r.Scan(&p.ID, &p.BlobKey, &p.Bytes, &p.Objects, &p.State, &p.Born, &p.Died); err != nil {
				return err
			}
			s.Packs = append(s.Packs, p)
			born, last = p.Born, p.ID
			n++
			return nil
		})
		if err != nil {
			return err
		}
		if len(s.Packs) > ledgerMaxPacks {
			return fmt.Errorf("%w: more than %d live packs", ErrLedgerTooLarge, ledgerMaxPacks)
		}
		if n < ledgerPageRows {
			return nil
		}
	}
}

// LedgerSnapshot reads one repository's ledger state (see LedgerSnapshot).
func (f *Forge) LedgerSnapshot(sc Scope, repo string) (LedgerSnapshot, error) {
	var out LedgerSnapshot
	err := f.env.Do(sc, false, func(q *Q) error {
		for attempt := 0; attempt < 8; attempt++ {
			s := LedgerSnapshot{Refs: map[string]string{}}
			if err := noRowsToNotFound(q.QueryRow(`SELECT gen, flagged FROM repo_generation WHERE base_id = ? AND repo_id = ?`, q.Base(), repo).Scan(&s.Gen, &s.Flagged)); err != nil {
				return err
			}
			if err := ledgerReadRefs(q, repo, &s); err != nil {
				return err
			}
			if err := ledgerReadLivePacks(q, repo, &s); err != nil {
				return err
			}
			var again int64
			if err := q.QueryRow(`SELECT gen FROM repo_generation WHERE base_id = ? AND repo_id = ?`, q.Base(), repo).Scan(&again); err != nil {
				return err
			}
			if again == s.Gen {
				out = s
				return nil
			}
		}
		return ErrLedgerChurn
	})
	return out, err
}

// LedgerConsolidate adds a consolidated pack as live and retires every live pack born at or before snapshotGen, in one
// transaction, bumping the generation so caches notice. Packs that arrived after the snapshot stay live: the
// consolidated pack does not contain them.
func (f *Forge) LedgerConsolidate(ctx context.Context, sc Scope, repo string, snapshotGen int64, newPack string, now int64) error {
	return f.env.DoCtx(ctx, sc, true, func(q *Q) error {
		var gen int64
		if err := q.QueryRow(`SELECT gen FROM repo_generation WHERE base_id = ? AND repo_id = ?`+lockRow(q), q.Base(), repo).Scan(&gen); err != nil {
			return err
		}
		if _, err := q.Exec(`UPDATE repo_packs SET state = 'retired', died_gen = ?, retired_at = ? WHERE base_id = ? AND repo_id = ? AND state = 'live' AND born_gen <= ? AND pack_id <> ?`,
			gen+1, now, q.Base(), repo, snapshotGen, newPack); err != nil {
			return err
		}
		if _, err := q.Exec(`UPDATE repo_packs SET state = 'live', born_gen = ? WHERE base_id = ? AND repo_id = ? AND pack_id = ? AND state IN ('pending', 'live')`, gen+1, q.Base(), repo, newPack); err != nil {
			return err
		}
		_, err := q.Exec(`UPDATE repo_generation SET gen = ? WHERE base_id = ? AND repo_id = ?`, gen+1, q.Base(), repo)
		return err
	})
}

// LedgerPacksWhere lists packs of a repository in a state, older than a cut-off (Unix ms) on the given timestamp column
// ("created_at" or "retired_at").
func (f *Forge) LedgerPacksWhere(sc Scope, repo, state, col string, before int64) ([]LedgerPack, error) {
	if col != "created_at" && col != "retired_at" {
		return nil, fmt.Errorf("no such pack timestamp %q", col)
	}
	var out []LedgerPack
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT pack_id, blob_key, bytes, objects FROM repo_packs WHERE base_id = ? AND repo_id = ? AND state = ? AND `+col+` <= ?`, q.Base(), repo, state, before)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			p := LedgerPack{State: state}
			if err := rows.Scan(&p.ID, &p.BlobKey, &p.Bytes, &p.Objects); err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// LedgerSetPackState moves a pack from one state to another.
func (f *Forge) LedgerSetPackState(sc Scope, repo, pack, from, to string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_packs SET state = ? WHERE base_id = ? AND repo_id = ? AND pack_id = ? AND state = ?`, to, q.Base(), repo, pack, from)
		return err
	})
}

// LedgerLease takes the repository's maintenance lease for until (Unix ms), or reports that another holder has it;
// ErrNotFound for a repository the ledger does not know in this Organization.
func (f *Forge) LedgerLease(sc Scope, repo, holder string, until, now int64) (bool, error) {
	var ok bool
	err := f.env.Do(sc, true, func(q *Q) error {
		// A lease is taken on a repository the ledger knows (its generation, or what is left of its packs and refs while a
		// removal finishes); a repository id the Organization does not hold gets no row.
		var hit int
		if err := q.QueryRow(`SELECT CASE WHEN EXISTS(SELECT 1 FROM repo_generation WHERE base_id = ? AND repo_id = ?) OR EXISTS(SELECT 1 FROM repo_packs WHERE base_id = ? AND repo_id = ?)
			OR EXISTS(SELECT 1 FROM repo_refs WHERE base_id = ? AND repo_id = ?) THEN 1 ELSE 0 END`, q.Base(), repo, q.Base(), repo, q.Base(), repo).Scan(&hit); err != nil {
			return err
		}
		if hit == 0 {
			return ErrNotFound
		}
		res, err := q.Exec(`INSERT INTO repo_maintenance(base_id, repo_id, holder, until_at) VALUES(?, ?, ?, ?)
			ON CONFLICT(base_id, repo_id) DO UPDATE SET holder = excluded.holder, until_at = excluded.until_at
			WHERE repo_maintenance.until_at < ? OR repo_maintenance.holder = excluded.holder`, q.Base(), repo, holder, until, now)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		ok = n > 0
		return nil
	})
	return ok, err
}

// LedgerFlag marks a repository as damaged, with the reason, so that people see it and maintenance does not make it
// worse. An empty reason clears the flag.
func (f *Forge) LedgerFlag(sc Scope, repo, why string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE repo_generation SET flagged = ? WHERE base_id = ? AND repo_id = ?`, why, q.Base(), repo)
		return err
	})
}

// LedgerUsageRow is what a repository takes in the blob store in one pack state.
type LedgerUsageRow struct {
	State          string
	Packs          int
	Bytes, Objects int64
}

// LedgerUsage sums the manifest by state.
func (f *Forge) LedgerUsage(sc Scope, repo string) ([]LedgerUsageRow, error) {
	var out []LedgerUsageRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT state, count(*), COALESCE(sum(bytes), 0), COALESCE(sum(objects), 0) FROM repo_packs WHERE base_id = ? AND repo_id = ? GROUP BY state`, q.Base(), repo)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r LedgerUsageRow
			if err := rows.Scan(&r.State, &r.Packs, &r.Bytes, &r.Objects); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// ---- removal of a repository's storage (the repository trash) ----

// PackRow is a row of repo_packs, as far as removal needs it.
type PackRow struct {
	ID, BlobKey string
	Bytes       int64
}

// PacksOf lists every pack row of a repository, in whatever state.
func (f *Forge) PacksOf(sc Scope, repoID string) ([]PackRow, error) {
	var out []PackRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT pack_id, blob_key, bytes FROM repo_packs WHERE base_id = ? AND repo_id = ? ORDER BY pack_id`, q.Base(), repoID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p PackRow
			if err := rows.Scan(&p.ID, &p.BlobKey, &p.Bytes); err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// DeletePackRow removes one pack row.
func (f *Forge) DeletePackRow(sc Scope, repoID, packID string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM repo_packs WHERE base_id = ? AND repo_id = ? AND pack_id = ?`, q.Base(), repoID, packID)
		return err
	})
}

// DeleteRefRows removes every ref of a repository.
func (f *Forge) DeleteRefRows(sc Scope, repoID string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM repo_refs WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID)
		return err
	})
}

// FlagRepoStorage sets the reason on a repository's generation row, which stops maintenance from touching it.
func (f *Forge) FlagRepoStorage(sc Scope, repoID, why string) error {
	return f.LedgerFlag(sc, repoID, why)
}

// DeleteRepoLedger removes the generation and maintenance rows: the last step of removing a repository's storage,
// after which the ledger no longer knows it.
func (f *Forge) DeleteRepoLedger(sc Scope, repoID string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if _, err := q.Exec(`DELETE FROM repo_maintenance WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID); err != nil {
			return err
		}
		_, err := q.Exec(`DELETE FROM repo_generation WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID)
		return err
	})
}

// BlobInUse reports whether any row other than (repo, pack) still needs the blob: a live pack of any repository of the
// Organization, a pending one registered after pendingAfter, or a retired one retired after retiredAfter (Unix ms).
// Only when it says no may the blob be deleted. Blob keys live under the Organization's own prefix, so no other
// Organization's row can name the same blob.
func (f *Forge) BlobInUse(sc Scope, key, repo, pack string, retiredAfter, pendingAfter int64) (bool, error) {
	var n int
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT count(*) FROM repo_packs WHERE base_id = ? AND blob_key = ? AND NOT (repo_id = ? AND pack_id = ?)
			AND (state = 'live' OR (state = 'pending' AND created_at > ?) OR (state = 'retired' AND retired_at > ?))`,
			q.Base(), key, repo, pack, pendingAfter, retiredAfter).Scan(&n)
	})
	return n > 0, err
}

// ---- forks ----

// ErrForkSource says the parent changed in a way that makes the copy of its manifest unsafe to finish (it is gone, or
// the child is not empty).
var ErrForkSource = errors.New("the fork could not be made from the parent as it is now")

// ForkLedger is what ForkLedgerCopy did.
type ForkLedger struct {
	Gen   int64 // the child's generation after the copy
	Refs  int
	Packs int
}

// ForkLedgerCopy makes the child's manifest from the parent's, in one transaction: the branches and tags of the parent
// (never its pull request or imported refs), and a row for every live pack that names the parent's blob. The child must
// exist (generation 0) and be empty. On PostgreSQL the parent's generation row is locked first, as a push and a
// consolidation lock it, so refs and packs are read as one generation's state; on SQLite the transaction holds the write
// lock. Objects pushed to the parent afterwards are in packs the child has no row for: they are never reachable through
// it. Both repositories are the Organization's: another Organization's has no generation here.
func (f *Forge) ForkLedgerCopy(ctx context.Context, sc Scope, parent, child string, now int64, hit func(point string) error) (ForkLedger, error) {
	var out ForkLedger
	if hit == nil {
		hit = func(string) error { return nil }
	}
	err := f.env.DoCtx(ctx, sc, true, func(q *Q) error {
		out = ForkLedger{}
		for _, r := range []string{parent, child} { // both are the Organization's own, once per fork
			if err := q.hasRepo(r); err != nil {
				return err
			}
		}
		var pgen int64
		var flagged string
		if err := q.QueryRow(`SELECT gen, flagged FROM repo_generation WHERE base_id = ? AND repo_id = ?`+lockRow(q), q.Base(), parent).Scan(&pgen, &flagged); err != nil {
			if isNoRows(err) {
				return fmt.Errorf("%w: the parent has no storage", ErrForkSource)
			}
			return err
		}
		if flagged != "" {
			return fmt.Errorf("%w: the parent is flagged as damaged (%s)", ErrForkSource, flagged)
		}
		var cgen int64
		if err := q.QueryRow(`SELECT gen FROM repo_generation WHERE base_id = ? AND repo_id = ?`+lockRow(q), q.Base(), child).Scan(&cgen); err != nil {
			if isNoRows(err) {
				return fmt.Errorf("%w: the fork has no storage", ErrForkSource)
			}
			return err
		}
		var have int
		if err := q.QueryRow(`SELECT (SELECT count(*) FROM repo_refs WHERE base_id = ? AND repo_id = ?) + (SELECT count(*) FROM repo_packs WHERE base_id = ? AND repo_id = ?)`,
			q.Base(), child, q.Base(), child).Scan(&have); err != nil {
			return err
		}
		if cgen != 0 || have != 0 {
			return fmt.Errorf("%w: the fork already has content", ErrForkSource)
		}
		res, err := q.Exec(`INSERT INTO repo_refs(base_id, repo_id, name, target, updated_gen)
			SELECT ?, ?, name, target, 1 FROM repo_refs WHERE base_id = ? AND repo_id = ? AND (name LIKE 'refs/heads/%' OR name LIKE 'refs/tags/%')`, q.Base(), child, q.Base(), parent)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		out.Refs = int(n)
		if err := hit("fork:after-refs"); err != nil {
			return err
		}
		res, err = q.Exec(`INSERT INTO repo_packs(base_id, repo_id, pack_id, blob_key, bytes, objects, state, born_gen, died_gen, created_at, retired_at)
			SELECT ?, ?, pack_id, blob_key, bytes, objects, 'live', 1, 0, ?, 0 FROM repo_packs WHERE base_id = ? AND repo_id = ? AND state = 'live'`, q.Base(), child, now, q.Base(), parent)
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		out.Packs = int(n)
		if err := hit("fork:after-packs"); err != nil {
			return err
		}
		if _, err := q.Exec(`UPDATE repo_generation SET gen = 1 WHERE base_id = ? AND repo_id = ? AND gen = 0`, q.Base(), child); err != nil {
			return err
		}
		if err := hit("fork:before-commit"); err != nil {
			return err
		}
		out.Gen = 1
		return nil
	})
	return out, err
}
