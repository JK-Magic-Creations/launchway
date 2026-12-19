package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// A push mirror copies a hosted repository to a place outside this server. Every recorded push to the repository marks its mirrors
// out of date; a mirror that is out of date and not waiting out a backoff gets a Station item (git.mirror_push) for the pool the
// mirror names. The push itself is the Station's: it reads the repository from this server, resolves the credential the mirror
// refers to in its own stores, pushes, and reports a result code. This server never holds the credential's value, so nothing here
// can leak it. The module keeps the state, the retry with backoff, the last result and the entries of every change.

// Names of the module's station item and jobs for mirrors, and the target of the mirror's entries.
const (
	// KindMirrorPush is the kind of Station work that pushes one mirror; its subject is the mirror's id.
	KindMirrorPush = "git.mirror_push"
	// KindMirrorRetry is the job that queues a mirror's item once its backoff is over.
	KindMirrorRetry = "git.mirror_retry"
	// KindMirrorLost is the job the queue's loss of a mirror's item is handed to.
	KindMirrorLost = "git.mirror_push_lost"
	// TargetMirror is the kind of target of an entry about a push mirror.
	TargetMirror = "git.push_mirror"
)

// The kinds of entry of push mirrors.
const (
	KindMirrorCreated entry.Kind = "git.push_mirror_created"
	KindMirrorChanged entry.Kind = "git.push_mirror_changed"
	KindMirrorDeleted entry.Kind = "git.push_mirror_deleted"
	KindMirrorQueued  entry.Kind = "git.push_mirror_queued"
	KindMirrorPushed  entry.Kind = "git.push_mirror_pushed"
	KindMirrorFailed  entry.Kind = "git.push_mirror_failed"
)

// The states of a push mirror.
const (
	MirrorIdle   = "idle"
	MirrorDue    = "due"
	MirrorQueued = "queued"
)

// CodeMirrorLost is the result code of a mirror's item the queue lost: no Station finished it within its attempts.
const CodeMirrorLost = "lost"

// ErrMirrorBound is a repository that already has the most push mirrors it may.
var ErrMirrorBound = errors.New("git: the repository has the most push mirrors it may")

// DefaultMirrorRefs are the ref prefixes a mirror copies when it names none: branches, tags and notes.
func DefaultMirrorRefs() []string { return []string{"refs/heads/", "refs/tags/", "refs/notes/"} }

// Mirror is a push mirror of a repository.
type Mirror struct {
	ID, Repository uuid.UUID
	URL            string
	Credential     keys.SecretRef
	Pool           uuid.UUID
	Refs           []string
	Enabled        bool
	State          string
	Attempts       int
	NextDueAt      *time.Time
	LastSuccessAt  *time.Time
	LastResult     string
	CreatedAt      time.Time
}

// MirrorSettings are what a person gives a mirror.
type MirrorSettings struct {
	URL        string
	Credential keys.SecretRef
	Pool       uuid.UUID
	Refs       []string
	Enabled    bool
}

func mirrorOf(set gitdb.GitPushMirror, st gitdb.GitPushMirrorState) Mirror {
	return Mirror{
		ID: set.ID, Repository: set.RepositoryID, URL: set.TargetUrl, Credential: keys.SecretRef{Store: set.CredentialStore, Key: set.CredentialKey, Field: set.CredentialField},
		Pool: set.PoolID, Refs: set.RefsFilter, Enabled: set.IsEnabled, State: st.State, Attempts: int(st.Attempts), NextDueAt: st.NextDueAt,
		LastSuccessAt: st.LastSuccessAt, LastResult: st.LastResult, CreatedAt: set.CreatedAt,
	}
}

// mirrorRow is a mirror as the tables keep it: its settings and the state of its copying.
type mirrorRow struct {
	set gitdb.GitPushMirror
	st  gitdb.GitPushMirrorState
}

func (r mirrorRow) mirror() Mirror { return mirrorOf(r.set, r.st) }

// loadMirror reads the state of a mirror whose settings were read.
func loadMirror(ctx context.Context, q *gitdb.Queries, set gitdb.GitPushMirror) (mirrorRow, error) {
	st, err := q.MirrorState(ctx, gitdb.MirrorStateParams{OrgID: set.OrgID, ID: set.ID})
	return mirrorRow{set: set, st: st}, err
}

func mirrorTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetMirror, ID: id} }

var (
	scpURL      = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}@[A-Za-z0-9][A-Za-z0-9.-]{0,253}:[A-Za-z0-9._~/-]{1,500}$`)
	storeName   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	hasControls = regexp.MustCompile(`[\x00-\x20\x7f]`)
)

// validMirrorURL checks where a mirror pushes: an https or ssh address, or Git's short ssh form, with no password in it. A user name
// alone is allowed (https://x-access-token@host/path names the account, not the secret).
func validMirrorURL(raw string) error {
	bad := func(why string) error { return refuse(ErrInvalid, fmt.Sprintf("the address of a mirror %s", why)) }
	switch {
	case raw == "" || len(raw) > 256:
		return bad("is 1 to 256 characters")
	case hasControls.MatchString(raw):
		return bad("holds a space or a control character")
	case strings.HasPrefix(raw, "-"):
		return bad("starts with '-'")
	case scpURL.MatchString(raw):
		return nil
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Host == "" || u.Hostname() == "":
		return bad("is not an https or ssh address")
	case u.Scheme != "https" && u.Scheme != "ssh":
		return bad("is not an https or ssh address")
	case u.User != nil:
		if _, has := u.User.Password(); has {
			return bad("holds a password: give the credential as a reference to a store")
		}
	case u.RawQuery != "" || u.Fragment != "":
		return bad("holds a query or a fragment")
	}
	return nil
}

func validMirrorSettings(s MirrorSettings) (MirrorSettings, error) {
	if err := validMirrorURL(s.URL); err != nil {
		return s, err
	}
	if err := validCredential(s.Credential); err != nil {
		return s, err
	}
	if s.Pool == uuid.Nil {
		return s, refuse(ErrInvalid, "a mirror names the pool of Stations that pushes it")
	}
	if len(s.Refs) == 0 {
		s.Refs = DefaultMirrorRefs()
	}
	return s, validRefs(s.Refs)
}

func validCredential(c keys.SecretRef) error {
	switch {
	case !storeName.MatchString(c.Store):
		return refuse(ErrInvalid, "the store of a credential is a lower-case name (letters, digits, '_' and '-')")
	case c.Key == "" || len(c.Key) > 256 || hasControls.MatchString(c.Key):
		return refuse(ErrInvalid, "the key of a credential is 1 to 256 characters with no space or control character")
	case len(c.Field) > 128 || hasControls.MatchString(c.Field):
		return refuse(ErrInvalid, "the field of a credential is at most 128 characters with no space or control character")
	}
	return nil
}

func validRefs(refs []string) error {
	if len(refs) > 16 {
		return refuse(ErrInvalid, "a mirror copies at most 16 ref prefixes")
	}
	seen := map[string]bool{}
	for _, r := range refs {
		if !strings.HasPrefix(r, "refs/") || !strings.HasSuffix(r, "/") || len(r) > 200 || hasControls.MatchString(r) || strings.Contains(r, "..") || seen[r] {
			return refuse(ErrInvalid, fmt.Sprintf("%q is not a ref prefix: it starts with refs/, ends with '/' and is given once", r))
		}
		seen[r] = true
	}
	return nil
}

// CreateMirror makes a push mirror of a live repository. It is due at once, so its first push is queued in the unit.
func (h *Hosting) CreateMirror(ctx context.Context, u *work.Unit, repo uuid.UUID, in MirrorSettings) (Mirror, error) {
	in, err := validMirrorSettings(in)
	if err != nil {
		return Mirror{}, err
	}
	q := gitdb.New(u.Tx())
	if _, err = q.LockLive(ctx, gitdb.LockLiveParams{OrgID: u.Organization(), ID: repo}); err != nil {
		if tenancy.IsNoRows(err) {
			return Mirror{}, ErrNotFound
		}
		return Mirror{}, err
	}
	n, err := q.CountMirrors(ctx, gitdb.CountMirrorsParams{OrgID: u.Organization(), RepositoryID: repo})
	if err != nil {
		return Mirror{}, err
	}
	if n >= int64(h.cfg.MaxMirrors) {
		return Mirror{}, refuse(ErrMirrorBound, fmt.Sprintf("a repository has at most %d push mirrors", h.cfg.MaxMirrors))
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Mirror{}, err
	}
	set, err := q.CreateMirror(ctx, gitdb.CreateMirrorParams{
		OrgID: u.Organization(), ID: id, RepositoryID: repo, TargetUrl: in.URL, CredentialStore: in.Credential.Store, CredentialKey: in.Credential.Key,
		CredentialField: in.Credential.Field, PoolID: in.Pool, RefsFilter: in.Refs, IsEnabled: in.Enabled, Now: u.Now(),
	})
	if err != nil {
		return Mirror{}, err
	}
	st, err := q.CreateMirrorState(ctx, gitdb.CreateMirrorStateParams{OrgID: u.Organization(), ID: id, Now: u.Now()})
	if err != nil {
		return Mirror{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindMirrorCreated, Target: mirrorTarget(id), Facts: map[string]any{
		"repository": repo, "url": in.URL, "store": in.Credential.Store, "pool": in.Pool,
	}}); err != nil {
		return Mirror{}, err
	}
	row := mirrorRow{set: set, st: st}
	if !in.Enabled {
		row.st, err = q.MirrorRest(ctx, gitdb.MirrorRestParams{OrgID: u.Organization(), ID: id})
		return row.mirror(), err
	}
	row, err = h.dispatch(ctx, u, row)
	return row.mirror(), err
}

func mirrorUpdate(u *work.Unit, id uuid.UUID, in MirrorSettings) gitdb.UpdateMirrorParams {
	return gitdb.UpdateMirrorParams{
		OrgID: u.Organization(), ID: id, TargetUrl: in.URL, CredentialStore: in.Credential.Store, CredentialKey: in.Credential.Key,
		CredentialField: in.Credential.Field, PoolID: in.Pool, RefsFilter: in.Refs, IsEnabled: in.Enabled,
	}
}

// Mirrors is a page of the push mirrors of a repository, in the order of their ids, after the cursor.
func (*Hosting) Mirrors(ctx context.Context, u *work.Unit, repo, after uuid.UUID, size int32) ([]Mirror, error) {
	q := gitdb.New(u.Tx())
	sets, err := q.ListMirrors(ctx, gitdb.ListMirrorsParams{OrgID: u.Organization(), RepositoryID: repo, After: after, Size: size})
	if err != nil || len(sets) == 0 {
		return nil, err
	}
	ids := make([]uuid.UUID, len(sets))
	for i, s := range sets {
		ids[i] = s.ID
	}
	states, err := q.MirrorStates(ctx, gitdb.MirrorStatesParams{OrgID: u.Organization(), Ids: ids})
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]gitdb.GitPushMirrorState, len(states))
	for _, s := range states {
		byID[s.ID] = s
	}
	out := make([]Mirror, len(sets))
	for i, s := range sets {
		out[i] = mirrorOf(s, byID[s.ID])
	}
	return out, nil
}

// Mirror is one push mirror of a repository.
func (*Hosting) Mirror(ctx context.Context, u *work.Unit, repo, id uuid.UUID) (Mirror, error) {
	q := gitdb.New(u.Tx())
	set, err := q.MirrorByID(ctx, gitdb.MirrorByIDParams{OrgID: u.Organization(), RepositoryID: repo, ID: id})
	if tenancy.IsNoRows(err) {
		return Mirror{}, ErrMirrorNotFound
	}
	if err != nil {
		return Mirror{}, err
	}
	row, err := loadMirror(ctx, q, set)
	return row.mirror(), err
}

// ErrMirrorNotFound is a push mirror that is not there.
var ErrMirrorNotFound = errors.New("git: no such push mirror")

// lockMirror locks the mirror of a repository for a change and reads it.
func lockMirror(ctx context.Context, u *work.Unit, repo, id uuid.UUID) (mirrorRow, error) {
	q := gitdb.New(u.Tx())
	set, err := q.LockMirror(ctx, gitdb.LockMirrorParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) || (err == nil && set.RepositoryID != repo) {
		return mirrorRow{}, ErrMirrorNotFound
	}
	if err != nil {
		return mirrorRow{}, err
	}
	return loadMirror(ctx, q, set)
}

// UpdateMirror changes the settings of a push mirror. A change of where or how to push, or enabling it, makes the target out of date
// and queues a push; disabling it takes back the item that is out.
func (h *Hosting) UpdateMirror(ctx context.Context, u *work.Unit, repo, id uuid.UUID, in MirrorSettings) (Mirror, error) {
	in, err := validMirrorSettings(in)
	if err != nil {
		return Mirror{}, err
	}
	old, err := lockMirror(ctx, u, repo, id)
	if err != nil {
		return Mirror{}, err
	}
	q := gitdb.New(u.Tx())
	set, err := q.UpdateMirror(ctx, mirrorUpdate(u, id, in))
	if err != nil {
		return Mirror{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindMirrorChanged, Target: mirrorTarget(id), Facts: map[string]any{
		"url": in.URL, "store": in.Credential.Store, "pool": in.Pool, "enabled": in.Enabled,
	}}); err != nil {
		return Mirror{}, err
	}
	row := mirrorRow{set: set, st: old.st}
	switch {
	case !in.Enabled:
		row.st, err = h.takeBack(ctx, u, old.st)
	case movesTarget(old.set, in):
		row.st, err = q.MarkMirrorDue(ctx, gitdb.MarkMirrorDueParams{OrgID: u.Organization(), ID: id, Now: u.Now()})
		if err == nil {
			// An item out was made for the old settings; it ends as it ends, and the mirror is due once more when it does.
			row, err = h.dispatch(ctx, u, row)
		}
	}
	return row.mirror(), err
}

// movesTarget says whether a change of settings makes the target out of date: where, how, by whom or what to push, or enabling it.
func movesTarget(old gitdb.GitPushMirror, in MirrorSettings) bool {
	return !old.IsEnabled || old.TargetUrl != in.URL || old.PoolID != in.Pool || strings.Join(old.RefsFilter, " ") != strings.Join(in.Refs, " ") ||
		old.CredentialStore != in.Credential.Store || old.CredentialKey != in.Credential.Key || old.CredentialField != in.Credential.Field
}

// takeBack cancels the item a mirror has out, if any, and brings the mirror to rest.
func (h *Hosting) takeBack(ctx context.Context, u *work.Unit, st gitdb.GitPushMirrorState) (gitdb.GitPushMirrorState, error) {
	if err := h.cancelItem(ctx, u, st); err != nil {
		return st, err
	}
	return gitdb.New(u.Tx()).MirrorRest(ctx, gitdb.MirrorRestParams{OrgID: u.Organization(), ID: st.ID})
}

func (h *Hosting) cancelItem(ctx context.Context, u *work.Unit, st gitdb.GitPushMirrorState) error {
	if st.ItemID == nil {
		return nil
	}
	if _, err := h.stations.CancelIn(ctx, u, *st.ItemID); err != nil && !errors.Is(err, stations.ErrNotFound) {
		return err
	}
	return nil
}

// DeleteMirror removes a push mirror, taking back the item that is out.
func (h *Hosting) DeleteMirror(ctx context.Context, u *work.Unit, repo, id uuid.UUID) error {
	row, err := lockMirror(ctx, u, repo, id)
	if err != nil {
		return err
	}
	if err = h.cancelItem(ctx, u, row.st); err != nil {
		return err
	}
	if _, err = gitdb.New(u.Tx()).DeleteMirror(ctx, gitdb.DeleteMirrorParams{OrgID: u.Organization(), RepositoryID: repo, ID: id}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindMirrorDeleted, Target: mirrorTarget(id), Facts: map[string]any{"repository": repo}})
}

// SyncMirror is the push now of a person: the mirror is out of date and its item is queued at once, whatever backoff it waited out.
func (h *Hosting) SyncMirror(ctx context.Context, u *work.Unit, repo, id uuid.UUID) (Mirror, error) {
	old, err := lockMirror(ctx, u, repo, id)
	if err != nil {
		return Mirror{}, err
	}
	if !old.set.IsEnabled {
		return Mirror{}, refuse(ErrNotAvailable, "the mirror is disabled: enable it to push")
	}
	st, err := gitdb.New(u.Tx()).MarkMirrorDue(ctx, gitdb.MarkMirrorDueParams{OrgID: u.Organization(), ID: id, Now: u.Now()})
	if err != nil {
		return Mirror{}, err
	}
	row, err := h.dispatch(ctx, u, mirrorRow{set: old.set, st: st})
	return row.mirror(), err
}

// markMirrorsDue is what a recorded push does to the repository's mirrors: each is out of date, and each one that may be pushed now
// has its item queued, in the push's own unit, so a push that is recorded is a push every mirror will hear of.
func (h *Hosting) markMirrorsDue(ctx context.Context, u *work.Unit, repo uuid.UUID) error {
	q := gitdb.New(u.Tx())
	states, err := q.MarkMirrorsDue(ctx, gitdb.MarkMirrorsDueParams{OrgID: u.Organization(), RepositoryID: repo, Now: u.Now()})
	if err != nil {
		return err
	}
	for _, st := range states {
		set, serr := q.LockMirror(ctx, gitdb.LockMirrorParams{OrgID: u.Organization(), ID: st.ID})
		if serr != nil {
			return serr
		}
		if _, err = h.dispatch(ctx, u, mirrorRow{set: set, st: st}); err != nil {
			return err
		}
	}
	return nil
}

// dispatch queues the item of a mirror that is due and whose time has come; a mirror in any other state, or still waiting out a
// backoff, is left as it is (the retry job queues it when the time comes). A module that has no Stations (a records-only one) leaves
// every mirror due.
func (h *Hosting) dispatch(ctx context.Context, u *work.Unit, row mirrorRow) (mirrorRow, error) {
	st := row.st
	if st.State != MirrorDue || !row.set.IsEnabled || h.stations == nil {
		return row, nil
	}
	if st.NextDueAt != nil && st.NextDueAt.After(u.Now()) {
		return row, nil
	}
	item, err := h.stations.EnqueueIn(ctx, u, stations.Item{Pool: row.set.PoolID, Kind: KindMirrorPush, Subject: st.ID})
	if err != nil {
		return row, err
	}
	queued, err := gitdb.New(u.Tx()).QueueMirror(ctx, gitdb.QueueMirrorParams{OrgID: u.Organization(), ID: st.ID, ItemID: &item})
	if err != nil {
		return row, err
	}
	row.st = queued
	return row, u.Record(ctx, entry.Entry{Kind: KindMirrorQueued, Target: mirrorTarget(st.ID), Facts: map[string]any{
		"item": item, "repository": row.set.RepositoryID, "attempt": int64(st.Attempts + 1),
	}})
}

// backoff is how long a mirror waits after its attempts-th failure in a row: the base, doubled each time, up to the bound.
func (h *Hosting) backoff(attempts int) time.Duration {
	d := h.cfg.MirrorBackoff
	for i := 1; i < attempts && d < h.cfg.MirrorBackoffMax; i++ {
		d *= 2
	}
	return min(d, h.cfg.MirrorBackoffMax)
}

// finishMirror ends a mirror's item with the Station's outcome and result code, in the unit that finished the item: a push that
// succeeded brings the mirror to rest (or due again, when a change came meanwhile); a failure keeps the code, waits out the backoff
// and is retried by a job. A result for an item the mirror no longer holds (it was changed, disabled or deleted) changes nothing.
func (h *Hosting) finishMirror(ctx context.Context, u *work.Unit, mirror, item uuid.UUID, outcome, code string) error {
	q := gitdb.New(u.Tx())
	set, err := q.LockMirror(ctx, gitdb.LockMirrorParams{OrgID: u.Organization(), ID: mirror})
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	cur, err := q.MirrorState(ctx, gitdb.MirrorStateParams{OrgID: u.Organization(), ID: mirror})
	if err != nil {
		return err
	}
	if cur.ItemID == nil || *cur.ItemID != item {
		return nil
	}
	if outcome != stations.OutcomeSucceeded {
		return h.pushFailed(ctx, u, cur, code)
	}
	st, err := q.MirrorPushed(ctx, gitdb.MirrorPushedParams{OrgID: u.Organization(), ID: mirror, ItemID: &item, Result: code, Now: u.Now()})
	if err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindMirrorPushed, Target: mirrorTarget(mirror), Facts: map[string]any{"item": item, "result_code": code}}); err != nil {
		return err
	}
	_, err = h.dispatch(ctx, u, mirrorRow{set: set, st: st})
	return err
}

// pushFailed keeps the code of a push that failed, waits out the backoff and queues the retry job for when it is over.
func (h *Hosting) pushFailed(ctx context.Context, u *work.Unit, cur gitdb.GitPushMirrorState, code string) error {
	next := u.Now().Add(h.backoff(int(cur.Attempts) + 1))
	if _, err := gitdb.New(u.Tx()).MirrorPushFailed(ctx, gitdb.MirrorPushFailedParams{
		OrgID: u.Organization(), ID: cur.ID, ItemID: cur.ItemID, Result: code, NextDueAt: next, Attempts: cur.Attempts + 1,
	}); err != nil {
		return err
	}
	if err := u.Record(ctx, entry.Entry{Kind: KindMirrorFailed, Target: mirrorTarget(cur.ID), Facts: map[string]any{
		"item": *cur.ItemID, "result_code": code, "attempts": int64(cur.Attempts + 1), "next_due_at": next,
	}}); err != nil {
		return err
	}
	if h.jobs == nil {
		return nil
	}
	_, err := h.jobs.EnqueueFor(ctx, u, KindMirrorRetry, mirrorTask{Mirror: cur.ID.String()}, jobs.Delay(next.Sub(u.Now())), jobs.DedupKey("git.mirror-retry:"+cur.ID.String()))
	return err
}

// mirrorTask is the payload of the retry job: a mirror of the Organization the job belongs to, and nothing else.
type mirrorTask struct {
	Mirror string `json:"mirror"`
}

// retryMirror is the retry job: the mirror's backoff is over, so its item is queued if it is still due.
func (h *Hosting) retryMirror(ctx context.Context, u *work.Unit, raw []byte) error {
	var t mirrorTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return fmt.Errorf("git: the payload of a mirror retry: %w", err)
	}
	id, err := uuid.Parse(t.Mirror)
	if err != nil {
		return fmt.Errorf("git: the mirror retry names no mirror: %q", t.Mirror)
	}
	row, err := lockMirrorByID(ctx, u, id)
	if err != nil || row.set.ID == uuid.Nil {
		return err
	}
	_, err = h.dispatch(ctx, u, row)
	return err
}

// lockMirrorByID locks and reads a mirror by its id alone; a mirror that is gone is the zero row and no error.
func lockMirrorByID(ctx context.Context, u *work.Unit, id uuid.UUID) (mirrorRow, error) {
	q := gitdb.New(u.Tx())
	set, err := q.LockMirror(ctx, gitdb.LockMirrorParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return mirrorRow{}, nil
	}
	if err != nil {
		return mirrorRow{}, err
	}
	return loadMirror(ctx, q, set)
}

// mirrorLost is the payload the kernel hands a job for an item that was lost.
type mirrorLost struct {
	Version int       `json:"v"`
	Kind    string    `json:"kind"`
	Subject uuid.UUID `json:"subject"`
	Attempt int       `json:"attempt"`
	Fence   int64     `json:"fence"`
}

// mirrorLostVersion is the version of that payload this module reads.
const mirrorLostVersion = 1

// lostMirror fails a mirror's item that no Station finished within its attempts, as a push that failed with the code lost.
func (h *Hosting) lostMirror(ctx context.Context, u *work.Unit, raw []byte) error {
	var in mirrorLost
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("git: the payload of a lost mirror push: %w", err)
	}
	if in.Version != mirrorLostVersion || in.Kind != KindMirrorPush {
		return fmt.Errorf("git: the payload of a lost mirror push is version %d of %q, not one this module reads", in.Version, in.Kind)
	}
	row, err := lockMirrorByID(ctx, u, in.Subject)
	if err != nil || row.st.ItemID == nil {
		return err
	}
	return h.finishMirror(ctx, u, in.Subject, *row.st.ItemID, stations.OutcomeFailed, CodeMirrorLost)
}
