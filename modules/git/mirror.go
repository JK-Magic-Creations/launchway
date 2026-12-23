package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	// KindMirrorInterval is the job that pushes a mirror again when its interval is over.
	KindMirrorInterval = "git.mirror_interval"
	// KindMirrorResync is the job an older build queued for the interval, one for each push it saw succeed, which multiplied without
	// end. It is queued no more; one that is waiting, or that an older server still adds during a rollout, ends here.
	KindMirrorResync = "git.mirror_resync"
	// TargetMirror is the kind of target of an entry about a push mirror.
	TargetMirror = "git.push_mirror"
)

// The kinds of entry of push mirrors.
const (
	KindMirrorCreated  entry.Kind = "git.push_mirror_created"
	KindMirrorChanged  entry.Kind = "git.push_mirror_changed"
	KindMirrorDeleted  entry.Kind = "git.push_mirror_deleted"
	KindMirrorDisabled entry.Kind = "git.push_mirror_disabled"
	KindMirrorQueued   entry.Kind = "git.push_mirror_queued"
	KindMirrorPushed   entry.Kind = "git.push_mirror_pushed"
	KindMirrorFailed   entry.Kind = "git.push_mirror_failed"
	KindMirrorNoPool   entry.Kind = "git.push_mirror_no_pool"
	KindMirrorNoSource entry.Kind = "git.push_mirror_no_source"
)

// The states of a push mirror.
const (
	MirrorIdle   = "idle"
	MirrorDue    = "due"
	MirrorQueued = "queued"
	// MirrorNoPool is a mirror whose pool of Stations is gone: it waits for a person to give it another pool, and is not queued for ever.
	MirrorNoPool = "no_pool"
	// MirrorNoSource is a mirror that cannot be pushed because the installation has no address to read the repository from.
	MirrorNoSource = "no_source"
)

// The values of a mirror's prune setting.
const (
	PruneOff         = "off"
	PruneOn          = "on"
	PruneOnEvenIfAll = "on_even_if_all"
)

// ReasonTrashed is the reason a mirror was turned off when its repository went to the trash.
const ReasonTrashed = "repository_trashed"

// CodeMirrorLost is the result code of a mirror's item the queue lost: no Station finished it within its attempts.
const CodeMirrorLost = "lost"

// ErrMirrorNoSource is a mirror enabled on a server that has no address of its own Git to give a Station to read from.
var ErrMirrorNoSource = errors.New("git: this server has no address of its own Git to push a mirror from")

// ErrMirrorBound is a repository that already has the most push mirrors it may.
var ErrMirrorBound = errors.New("git: the repository has the most push mirrors it may")

// DefaultMirrorRefs are the ref prefixes a mirror copies when it names none: branches, tags and notes.
func DefaultMirrorRefs() []string { return []string{"refs/heads/", "refs/tags/", "refs/notes/"} }

// Mirror is a push mirror of a repository.
type Mirror struct {
	ID, Repository uuid.UUID
	URL            string
	Credential     keys.SecretRef
	// Prune is off, on, or on_even_if_all (see the PruneMode values).
	Prune         string
	Pool          uuid.UUID
	IntervalSecs  int64
	Refs          []string
	Enabled       bool
	AllowInternal bool
	State         string
	Attempts      int
	NextDueAt     *time.Time
	LastSuccessAt *time.Time
	LastResult    string
	CreatedAt     time.Time
}

// MirrorSettings are what a person gives a mirror.
type MirrorSettings struct {
	URL        string
	Credential keys.SecretRef
	// Prune says whether a push takes away the refs the source no longer has: PruneOff (the default), PruneOn, or PruneOnEvenIfAll, which
	// also lets it take away every ref under a prefix.
	Prune string
	Pool  uuid.UUID
	// IntervalSecs pushes the mirror again this many seconds after its last push, whether or not anything was pushed to the repository; zero
	// pushes only when a push is recorded.
	IntervalSecs int64
	Refs         []string
	Enabled      bool
	// AllowInternal lets the address be a name inside a network (no dot, .internal, .local, .svc) or a private address, which is refused
	// unless a person chose it on purpose. The Station that pushes must allow the host as well: the two agree or nothing is pushed.
	AllowInternal bool
}

func mirrorOf(set gitdb.GitPushMirror, st gitdb.GitPushMirrorState) Mirror {
	return Mirror{
		ID: set.ID, Repository: set.RepositoryID, URL: set.TargetUrl, Credential: keys.SecretRef{Store: set.CredentialStore, Key: set.CredentialKey}, Prune: set.PruneMode,
		Pool: set.PoolID, IntervalSecs: set.IntervalMs / 1000, Refs: set.RefsFilter, Enabled: set.IsEnabled, AllowInternal: set.AllowInternal, State: st.State, Attempts: int(st.Attempts), NextDueAt: st.NextDueAt,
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
	storeName   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	hasControls = regexp.MustCompile(`[\x00-\x20\x7f]`)
)

func validMirrorSettings(s MirrorSettings) (MirrorSettings, error) {
	if err := validMirrorURL(s.URL, s.AllowInternal); err != nil {
		return s, err
	}
	if err := validCredential(s.Credential); err != nil {
		return s, err
	}
	if s.Pool == uuid.Nil {
		return s, refuse(ErrInvalid, "a mirror names the pool of Stations that pushes it")
	}
	if s.Prune == "" {
		s.Prune = PruneOff
	}
	if s.Prune != PruneOff && s.Prune != PruneOn && s.Prune != PruneOnEvenIfAll {
		return s, refuse(ErrInvalid, "prune is off, on, or on_even_if_all")
	}
	if s.IntervalSecs != 0 && (s.IntervalSecs < 60 || s.IntervalSecs > 30*24*3600) {
		return s, refuse(ErrInvalid, "the interval of a mirror is none, or from 60 seconds to 30 days")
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
	case c.Field != "":
		return refuse(ErrInvalid, "a credential of a mirror is a whole value of a store: a Station cannot send a field of one as a Git credential")
	case c.Key == "" || len(c.Key) > 256 || hasControls.MatchString(c.Key):
		return refuse(ErrInvalid, "the key of a credential is 1 to 256 characters with no space or control character")
	}
	return nil
}

// mirrorNamespace says whether a ref prefix is inside the branches, the tags or the notes: refs/ alone, or any other namespace, is not
// one a mirror copies, because a prefix wider than those would copy and take away what is not the repository's code.
func mirrorNamespace(prefix string) bool {
	for _, ns := range []string{"refs/heads/", "refs/tags/", "refs/notes/"} {
		if strings.HasPrefix(prefix, ns) {
			return true
		}
	}
	return false
}

func validRefs(refs []string) error {
	if len(refs) > 16 {
		return refuse(ErrInvalid, "a mirror copies at most 16 ref prefixes")
	}
	seen := map[string]bool{}
	for _, r := range refs {
		if !mirrorNamespace(r) || !strings.HasSuffix(r, "/") || len(r) > 200 || hasControls.MatchString(r) || strings.Contains(r, "..") || seen[r] {
			return refuse(ErrInvalid, fmt.Sprintf("%q is not a ref prefix: it starts with refs/, ends with '/' and is given once", r))
		}
		seen[r] = true
	}
	return nil
}

// validSettings is validMirrorSettings and the refusal to enable a mirror where this server has no source address.
func (h *Hosting) validSettings(in MirrorSettings) (MirrorSettings, error) {
	in, err := validMirrorSettings(in)
	if err != nil {
		return in, err
	}
	return in, h.needsSource(in)
}

// needsSource refuses a mirror that would push, on a server that has no address of its own Git for the Station to read from: it would be
// enabled and fail later, with nothing to say why where the person who made it looks. A mirror made disabled is not refused.
func (h *Hosting) needsSource(in MirrorSettings) error {
	if in.Enabled && h.cfg.MirrorSourceURL == "" {
		return refuse(ErrMirrorNoSource, "this server has no address of its own Git for a Station to read a repository from, so a push mirror cannot be enabled; set -git-public-url (https://host[/prefix]) and the server's Git first, or make the mirror disabled")
	}
	return nil
}

// CreateMirror makes a push mirror of a live repository. It is due at once, so its first push is queued in the unit.
func (h *Hosting) CreateMirror(ctx context.Context, u *work.Unit, repo uuid.UUID, in MirrorSettings) (Mirror, error) {
	in, err := h.validSettings(in)
	if err != nil {
		return Mirror{}, err
	}
	if err = h.poolMustExist(ctx, u, in.Pool); err != nil {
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
		PruneMode: in.Prune, PoolID: in.Pool, IntervalMs: in.IntervalSecs * 1000, RefsFilter: in.Refs, IsEnabled: in.Enabled, AllowInternal: in.AllowInternal, Now: u.Now(),
	})
	if err != nil {
		return Mirror{}, err
	}
	st, err := q.CreateMirrorState(ctx, gitdb.CreateMirrorStateParams{OrgID: u.Organization(), ID: id, Now: u.Now()})
	if err != nil {
		return Mirror{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindMirrorCreated, Target: mirrorTarget(id), Facts: map[string]any{
		"repository": repo, "url": in.URL, "store": in.Credential.Store, "key": in.Credential.Key, "pool": in.Pool, "prune": in.Prune, "allow_internal": in.AllowInternal,
	}}); err != nil {
		return Mirror{}, err
	}
	row := mirrorRow{set: set, st: st}
	if !in.Enabled {
		row.st, err = q.MirrorRest(ctx, gitdb.MirrorRestParams{OrgID: u.Organization(), ID: id})
		return row.mirror(), err
	}
	row, err = h.dispatch(ctx, u, row)
	if err == nil {
		err = h.keepSchedule(ctx, u, row.set)
	}
	return row.mirror(), err
}

func mirrorUpdate(u *work.Unit, id uuid.UUID, in MirrorSettings) gitdb.UpdateMirrorParams {
	return gitdb.UpdateMirrorParams{
		OrgID: u.Organization(), ID: id, TargetUrl: in.URL, CredentialStore: in.Credential.Store, CredentialKey: in.Credential.Key,
		PruneMode: in.Prune, PoolID: in.Pool, IntervalMs: in.IntervalSecs * 1000, RefsFilter: in.Refs, IsEnabled: in.Enabled, AllowInternal: in.AllowInternal,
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
	in, err := h.validSettings(in)
	if err != nil {
		return Mirror{}, err
	}
	if err = h.poolMustExist(ctx, u, in.Pool); err != nil {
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
	if err = recordMirrorChange(ctx, u, old.set, in); err != nil {
		return Mirror{}, err
	}
	row := mirrorRow{set: set, st: old.st}
	switch {
	case !in.Enabled:
		row.st, err = h.takeBack(ctx, u, old.st)
	case movesTarget(old.set, in):
		// An item out was made for the old address, credential or pool: it is taken back and a new one is queued for the new.
		if old.st.ItemID != nil {
			if _, err = h.takeBack(ctx, u, old.st); err != nil {
				return Mirror{}, err
			}
		}
		if old.set.TargetUrl != in.URL || strings.Join(old.set.RefsFilter, " ") != strings.Join(in.Refs, " ") {
			// A new target, or other refs, has never been pushed to by this mirror: its first push does not prune, whatever the old one did.
			if _, err = q.MirrorNewTarget(ctx, gitdb.MirrorNewTargetParams{OrgID: u.Organization(), ID: id}); err != nil {
				return Mirror{}, err
			}
		}
		row.st, err = q.MarkMirrorDue(ctx, gitdb.MarkMirrorDueParams{OrgID: u.Organization(), ID: id, Now: u.Now()})
		if err == nil {
			row, err = h.dispatch(ctx, u, row)
		}
	}
	if err == nil {
		err = h.keepSchedule(ctx, u, set)
	}
	return row.mirror(), err
}

// recordMirrorChange writes the entry of a change, with where the mirror pushed before it. The credential is named and never held.
func recordMirrorChange(ctx context.Context, u *work.Unit, old gitdb.GitPushMirror, in MirrorSettings) error {
	return u.Record(ctx, entry.Entry{Kind: KindMirrorChanged, Target: mirrorTarget(old.ID), Facts: map[string]any{
		"url": in.URL, "store": in.Credential.Store, "key": in.Credential.Key, "pool": in.Pool, "enabled": in.Enabled, "prune": in.Prune, "allow_internal": in.AllowInternal,
		"old_url": old.TargetUrl, "old_pool": old.PoolID, "credential_changed": old.CredentialStore != in.Credential.Store || old.CredentialKey != in.Credential.Key,
		"refs": factRefs(in.Refs), "old_refs": factRefs(old.RefsFilter), "refs_widened": widensRefs(old.RefsFilter, in.Refs),
	}})
}

// movesTarget says whether a change of settings makes the target out of date: where, how, by whom or what to push, or enabling it.
func movesTarget(old gitdb.GitPushMirror, in MirrorSettings) bool {
	return !old.IsEnabled || old.TargetUrl != in.URL || old.PoolID != in.Pool || strings.Join(old.RefsFilter, " ") != strings.Join(in.Refs, " ") ||
		old.CredentialStore != in.Credential.Store || old.CredentialKey != in.Credential.Key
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
	// The settings rows first, in the order of their ids, as every other change of a mirror takes them, and the states after: two units
	// that each held the one and waited for the other would end one of them, and the push's record with it.
	sets, err := q.LockRepositoryMirrors(ctx, gitdb.LockRepositoryMirrorsParams{OrgID: u.Organization(), RepositoryID: repo})
	if err != nil || len(sets) == 0 {
		return err
	}
	states, err := q.MarkMirrorsDue(ctx, gitdb.MarkMirrorsDueParams{OrgID: u.Organization(), RepositoryID: repo, Now: u.Now()})
	if err != nil {
		return err
	}
	byID := make(map[uuid.UUID]gitdb.GitPushMirrorState, len(states))
	for _, st := range states {
		byID[st.ID] = st
	}
	for _, set := range sets {
		if st, ok := byID[set.ID]; ok {
			if _, err = h.dispatch(ctx, u, mirrorRow{set: set, st: st}); err != nil {
				return err
			}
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
	if exists, err := h.stations.PoolExistsIn(ctx, u, row.set.PoolID); err != nil {
		return row, err
	} else if !exists {
		return h.noPool(ctx, u, row)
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

// poolMustExist refuses a pool that is not one of the Organization's, when the module has Stations to ask.
func (h *Hosting) poolMustExist(ctx context.Context, u *work.Unit, pool uuid.UUID) error {
	if h.stations == nil {
		return nil
	}
	exists, err := h.stations.PoolExistsIn(ctx, u, pool)
	if err != nil {
		return err
	}
	if !exists {
		return refuse(ErrInvalid, "there is no such pool of Stations in this Organization")
	}
	return nil
}

// noPool puts a due mirror whose pool is gone to rest in the state no_pool, with the reason recorded: no item is queued for a pool
// nobody serves, and nothing retries it until a person gives the mirror another pool.
func (*Hosting) noPool(ctx context.Context, u *work.Unit, row mirrorRow) (mirrorRow, error) {
	st, err := gitdb.New(u.Tx()).MirrorNoPool(ctx, gitdb.MirrorNoPoolParams{OrgID: u.Organization(), ID: row.st.ID})
	if err != nil {
		return row, err
	}
	row.st = st
	return row, u.Record(ctx, entry.Entry{Kind: KindMirrorNoPool, Target: mirrorTarget(st.ID), Facts: map[string]any{
		"repository": row.set.RepositoryID, "pool": row.set.PoolID, "reason": "the pool of Stations is gone",
	}})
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
		if code == mirrorCodeNoSource {
			return h.noSource(ctx, u, cur)
		}
		return h.pushFailed(ctx, u, cur, code)
	}
	st, err := q.MirrorPushed(ctx, gitdb.MirrorPushedParams{OrgID: u.Organization(), ID: mirror, ItemID: &item, Result: code, Now: u.Now()})
	if err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindMirrorPushed, Target: mirrorTarget(mirror), Facts: map[string]any{"item": item, "result_code": code}}); err != nil {
		return err
	}
	if _, err = h.dispatch(ctx, u, mirrorRow{set: set, st: st}); err != nil {
		return err
	}
	return h.keepSchedule(ctx, u, set)
}

// mirrorCodeNoSource is the result code of a Station that was told of no address to read the repository from: the installation has
// none configured, which no retry changes.
const mirrorCodeNoSource = "no_source"

// noSource puts a mirror whose push cannot ever be made, for want of a source to read, to rest in the state no_source and records that
// once. It is not retried: the hour of a backoff only repeats the failure, and a push to the repository does not queue it again. A
// person's change of the mirror, or its push now, makes it due again, which is what to do once the installation has a source.
func (*Hosting) noSource(ctx context.Context, u *work.Unit, cur gitdb.GitPushMirrorState) error {
	st, err := gitdb.New(u.Tx()).MirrorNoSource(ctx, gitdb.MirrorNoSourceParams{OrgID: u.Organization(), ID: cur.ID, ItemID: cur.ItemID})
	if err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindMirrorNoSource, Target: mirrorTarget(st.ID), Facts: map[string]any{
		"item": *cur.ItemID, "reason": "the installation has no address to read repositories from",
	}})
}

// pushFailed keeps the code of a push that failed, waits out the backoff and queues the retry job for when it is over.
func (h *Hosting) pushFailed(ctx context.Context, u *work.Unit, cur gitdb.GitPushMirrorState, code string) error {
	next := u.Now().Add(jobs.RetryDelay(int(cur.Attempts)+1, h.cfg.MirrorBackoff, h.cfg.MirrorBackoffMax))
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
	return h.enqueueRetry(ctx, u, cur.ID, next.Sub(u.Now()))
}

// mirrorTask is the payload of the jobs of a mirror: a mirror of the Organization the job belongs to, and for the job of the
// interval the moment it was queued for, in microseconds.
type mirrorTask struct {
	Mirror string `json:"mirror"`
	Due    int64  `json:"due,omitempty"`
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
	// The job that queues the retry is deduplicated against the ones still waiting, so a failure that came while an older retry waited
	// has no job of its own: when this one runs before the mirror's time, it waits again, for that time.
	if row.st.State == MirrorDue && row.set.IsEnabled && row.st.NextDueAt != nil && row.st.NextDueAt.After(u.Now()) {
		return h.enqueueRetry(ctx, u, id, row.st.NextDueAt.Sub(u.Now()))
	}
	_, err = h.dispatch(ctx, u, row)
	return err
}

// enqueueRetry queues the job that queues a mirror's item after a wait.
func (h *Hosting) enqueueRetry(ctx context.Context, u *work.Unit, id uuid.UUID, wait time.Duration) error {
	if h.jobs == nil {
		return nil
	}
	// The key names the time, so a retry for a shorter wait than one still queued is queued as well, and the one that comes first runs.
	key := mirrorJobKey("retry", id, u.Now().Add(wait))
	_, err := h.jobs.EnqueueFor(ctx, u, KindMirrorRetry, mirrorTask{Mirror: id.String()}, jobs.Delay(wait), jobs.DedupKey(key))
	return err
}

// A mirror with an interval has one schedule: the moment in its schedule row, and one job that names that moment. Only queueInterval
// writes the one and adds the other; a job that names another moment does nothing, so there is never a second chain.

// keepSchedule sees that a mirror has its schedule: none when it has no interval or is disabled, the one it has when that one is still
// to run within an interval from now, and otherwise (there is none, its job was lost, or the interval got shorter) a new one an
// interval from now. It is called when a mirror is made or changed and when a push of it succeeds.
func (h *Hosting) keepSchedule(ctx context.Context, u *work.Unit, set gitdb.GitPushMirror) error {
	if h.jobs == nil {
		return nil
	}
	q := gitdb.New(u.Tx())
	if set.IntervalMs == 0 || !set.IsEnabled {
		return q.DropMirrorSchedule(ctx, gitdb.DropMirrorScheduleParams{OrgID: u.Organization(), ID: set.ID})
	}
	interval := time.Duration(set.IntervalMs) * time.Millisecond
	due, err := q.MirrorSchedule(ctx, gitdb.MirrorScheduleParams{OrgID: u.Organization(), ID: set.ID})
	switch {
	case tenancy.IsNoRows(err):
	case err != nil:
		return err
	// A job more than an interval late is taken for lost; one that is only waiting its turn does nothing when it finds another.
	case due.After(u.Now().Add(-interval)) && !due.After(u.Now().Add(interval)):
		return nil
	}
	return h.queueInterval(ctx, u, set.ID, u.Now().Add(interval))
}

// mirrorIntervalAttempts is how often the job of a mirror's interval is tried. A mirror has only that one job, so one that gives up
// ends its repeats until somebody pushes or changes the mirror: the queue's usual five tries are over in half a minute. The queue
// waits at most ten minutes between tries, at least five of them, so a thousand last three and a half days or more, longer than an
// outage nobody sees over a weekend, and a job that can never work still ends and is listed as failed.
const mirrorIntervalAttempts = 1000

// queueInterval makes at the moment the interval of a mirror is next due, and queues the job of that moment.
func (h *Hosting) queueInterval(ctx context.Context, u *work.Unit, id uuid.UUID, at time.Time) error {
	at = at.Truncate(time.Microsecond) // the database keeps microseconds, and the job compares what it reads with what it names
	if err := gitdb.New(u.Tx()).SetMirrorSchedule(ctx, gitdb.SetMirrorScheduleParams{OrgID: u.Organization(), ID: id, DueAt: at}); err != nil {
		return err
	}
	_, err := h.jobs.EnqueueFor(ctx, u, KindMirrorInterval, mirrorTask{Mirror: id.String(), Due: at.UnixMicro()}, jobs.Delay(at.Sub(u.Now())), jobs.MaxAttempts(mirrorIntervalAttempts))
	return err
}

// intervalMirror is the job of the interval. A mirror at rest whose last success is an interval old is out of date again and pushed;
// one pushed more recently waits until it is that old; one that is not at rest is left to finish. In each case the next run is queued.
func (h *Hosting) intervalMirror(ctx context.Context, u *work.Unit, raw []byte) error {
	row, t, err := taskMirror(ctx, u, raw)
	if err != nil || row.set.ID == uuid.Nil {
		return err
	}
	q := gitdb.New(u.Tx())
	due, err := q.MirrorSchedule(ctx, gitdb.MirrorScheduleParams{OrgID: u.Organization(), ID: row.set.ID})
	if tenancy.IsNoRows(err) || (err == nil && due.UnixMicro() != t.Due) {
		return nil
	}
	if err != nil {
		return err
	}
	if row.set.IntervalMs == 0 || !row.set.IsEnabled {
		return q.DropMirrorSchedule(ctx, gitdb.DropMirrorScheduleParams{OrgID: u.Organization(), ID: row.set.ID})
	}
	interval := time.Duration(row.set.IntervalMs) * time.Millisecond
	if row.st.State == MirrorIdle {
		if last := row.st.LastSuccessAt; last != nil && last.Add(interval).After(u.Now()) {
			return h.queueInterval(ctx, u, row.set.ID, last.Add(interval))
		}
		st, merr := q.MarkMirrorDue(ctx, gitdb.MarkMirrorDueParams{OrgID: u.Organization(), ID: row.set.ID, Now: u.Now()})
		if merr != nil {
			return merr
		}
		if _, merr = h.dispatch(ctx, u, mirrorRow{set: row.set, st: st}); merr != nil {
			return merr
		}
	}
	return h.queueInterval(ctx, u, row.set.ID, u.Now().Add(interval))
}

// endResyncChain is the job an older build queued for the interval (KindMirrorResync): it pushes nothing and queues no job of its
// kind. It only sees that the mirror has its one schedule, so a mirror that had nothing but such a chain goes on.
func (h *Hosting) endResyncChain(ctx context.Context, u *work.Unit, raw []byte) error {
	row, _, err := taskMirror(ctx, u, raw)
	if err != nil || row.set.ID == uuid.Nil {
		return err
	}
	return h.keepSchedule(ctx, u, row.set)
}

// taskMirror reads the payload of a job of a mirror, and locks and reads the mirror it names; one that is gone is the zero row.
func taskMirror(ctx context.Context, u *work.Unit, raw []byte) (mirrorRow, mirrorTask, error) {
	var t mirrorTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return mirrorRow{}, t, fmt.Errorf("git: the payload of a job of a mirror: %w", err)
	}
	id, err := uuid.Parse(t.Mirror)
	if err != nil {
		return mirrorRow{}, t, fmt.Errorf("git: the job of a mirror names no mirror: %q", t.Mirror)
	}
	row, err := lockMirrorByID(ctx, u, id)
	return row, t, err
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
	Item    uuid.UUID `json:"item"`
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
	// The loss is this mirror's only when the item it holds now is the one that was lost, so a mirror that has gone on to another item
	// (it was changed, or pushed now) is left alone.
	if in.Item != *row.st.ItemID {
		return nil
	}
	return h.finishMirror(ctx, u, in.Subject, *row.st.ItemID, stations.OutcomeFailed, CodeMirrorLost)
}

// disableMirrors turns off the enabled mirrors of a repository for the reason, in the unit: each has its item taken back and comes to
// rest, and the entry says why. It takes the locks in the order every change of a mirror does.
func (h *Hosting) disableMirrors(ctx context.Context, u *work.Unit, repo uuid.UUID, reason string) error {
	q := gitdb.New(u.Tx())
	sets, err := q.LockRepositoryMirrors(ctx, gitdb.LockRepositoryMirrorsParams{OrgID: u.Organization(), RepositoryID: repo})
	if err != nil {
		return err
	}
	for _, set := range sets {
		st, err := q.MirrorState(ctx, gitdb.MirrorStateParams{OrgID: u.Organization(), ID: set.ID})
		if err != nil {
			return err
		}
		if _, err = q.DisableMirror(ctx, gitdb.DisableMirrorParams{OrgID: u.Organization(), ID: set.ID}); err != nil {
			return err
		}
		if _, err = h.takeBack(ctx, u, st); err != nil {
			return err
		}
		if err = u.Record(ctx, entry.Entry{Kind: KindMirrorDisabled, Target: mirrorTarget(set.ID), Facts: map[string]any{"reason": reason}}); err != nil {
			return err
		}
	}
	return nil
}

// mirrorJobKey is the key that keeps one job of a kind for a mirror for one moment: a job for another moment has another key, so a
// schedule that is shorter than one already queued is queued as well and the one that comes first runs.
func mirrorJobKey(kind string, id uuid.UUID, at time.Time) string {
	return fmt.Sprintf("git.mirror-%s:%s:%d", kind, id, at.Unix())
}
