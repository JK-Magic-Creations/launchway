package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// MirrorBody is a push mirror as the API shows it. It shows where the credential is kept, never what it is.
type MirrorBody struct {
	ID            string         `json:"id"`
	URL           string         `json:"url"`
	Credential    keys.SecretRef `json:"credential_ref"`
	Pool          string         `json:"pool"`
	Prune         string         `json:"prune"`
	IntervalSecs  int64          `json:"interval_seconds"`
	Refs          []string       `json:"refs"`
	Enabled       bool           `json:"enabled"`
	AllowInternal bool           `json:"allow_internal,omitempty"`
	State         string         `json:"state"`
	Attempts      int            `json:"attempts"`
	NextDueAt     *time.Time     `json:"next_due_at,omitempty"`
	LastSuccessAt *time.Time     `json:"last_success_at,omitempty"`
	LastResult    string         `json:"last_result,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
}

// MirrorPage is a page of push mirrors.
type MirrorPage struct {
	Items      []MirrorBody `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// MirrorSettingsBody is the body of gitCreateMirror and gitUpdateMirror.
type MirrorSettingsBody struct {
	URL          string         `json:"url"`
	Credential   keys.SecretRef `json:"credential_ref"`
	Pool         string         `json:"pool"`
	Prune        string         `json:"prune,omitempty"`
	IntervalSecs int64          `json:"interval_seconds,omitempty"`
	Refs         []string       `json:"refs,omitempty"`
	Enabled      *bool          `json:"enabled,omitempty"`
	// AllowInternal is the choice to push to a name or private address inside a network.
	AllowInternal bool `json:"allow_internal,omitempty"`
}

// MirrorRemoved is the answer of the removal of a mirror.
type MirrorRemoved struct {
	Removed bool `json:"removed"`
}

// MirrorPushFence is the body of a Station's read of a mirror push it holds.
type MirrorPushFence struct {
	Fence int64 `json:"fence"`
}

// MirrorPushHeld is what a Station is told of the push it holds: which repository to read from this server, where to push and which
// credential to resolve in its own stores. The credential is a reference.
type MirrorPushHeld struct {
	Mirror     string         `json:"mirror"`
	Repository string         `json:"repository"`
	URL        string         `json:"url"`
	Credential keys.SecretRef `json:"credential_ref"`
	Refs       []string       `json:"refs"`
	Attempt    int            `json:"attempt"`
	// AllowInternal is the mirror's recorded choice to push to a name or an address inside a network. The Station pushes to one only when
	// its own list of hosts allows the host too: both must agree.
	AllowInternal bool `json:"allow_internal"`
	// Prune says the push takes away the refs under the prefixes the source no longer has; AllowDeleteAll that it may take away every
	// ref under a prefix. A mirror that has never been pushed never prunes.
	Prune          bool `json:"prune"`
	AllowDeleteAll bool `json:"allow_delete_all"`
	// SourceURL is where the Station reads the repository from, and SourceToken the credential it reads it with: made for this push, one
	// repository, read only, and good only while the Station holds the item. Both are empty when the installation has no source
	// configured. The token is a secret: it is in this answer and nowhere else, and neither side logs or records it.
	SourceURL   string `json:"source_url,omitempty"`
	SourceToken string `json:"source_token,omitempty"`
}

// MirrorPushResult is the body of a Station's finish of a mirror push.
type MirrorPushResult struct {
	Fence   int64  `json:"fence"`
	Outcome string `json:"outcome"`
	Code    string `json:"result"`
}

// MirrorPushFinished is the answer of a finish: Replayed says the same finish was made before.
type MirrorPushFinished struct {
	Replayed bool `json:"replayed"`
}

func mirrorBodyOf(m Mirror) MirrorBody {
	utc := func(t *time.Time) *time.Time {
		if t == nil {
			return nil
		}
		v := t.UTC()
		return &v
	}
	return MirrorBody{
		ID: m.ID.String(), URL: m.URL, Credential: m.Credential, Pool: m.Pool.String(), Prune: m.Prune, IntervalSecs: m.IntervalSecs, Refs: m.Refs, Enabled: m.Enabled, AllowInternal: m.AllowInternal, State: m.State, Attempts: m.Attempts,
		NextDueAt: utc(m.NextDueAt), LastSuccessAt: utc(m.LastSuccessAt), LastResult: m.LastResult,
		CreatedAt: m.CreatedAt.UTC(),
	}
}

func settingsOf(in MirrorSettingsBody) (MirrorSettings, error) {
	pool, err := uuid.Parse(in.Pool)
	if err != nil {
		return MirrorSettings{}, refuse(ErrInvalid, "the pool of a mirror is the id of a pool of Stations")
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	return MirrorSettings{URL: in.URL, Credential: in.Credential, Pool: pool, Prune: in.Prune, IntervalSecs: in.IntervalSecs, Refs: in.Refs, Enabled: enabled, AllowInternal: in.AllowInternal}, nil
}

func mirrorProblem(err error) error {
	switch {
	case errors.Is(err, ErrMirrorNotFound):
		return api.NewError("not_found", "There is no such push mirror.")
	case errors.Is(err, ErrMirrorBound), errors.Is(err, ErrMirrorNoSource):
		return api.NewError("unprocessable", sentence(err))
	}
	return problem(err)
}

// repositoryOf is the repository of the path: a live one, by its current name (a mirror is never changed through an old name).
func (h *Hosting) repositoryOf(ctx context.Context, call *api.OrgCall, write bool) (Repository, error) {
	r, moved, err := h.Find(ctx, call.Unit, call.Path("repository"))
	if err != nil {
		return Repository{}, problem(err)
	}
	if moved && write {
		return Repository{}, problem(refuse(ErrMoved, fmt.Sprintf("the repository is now named %q: address the change to it by that name", r.Name)))
	}
	return r, nil
}

func mirrorID(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("mirror"))
	if err != nil {
		return uuid.Nil, mirrorProblem(ErrMirrorNotFound)
	}
	return id, nil
}

func (h *Hosting) listMirrors(ctx context.Context, call *api.OrgCall, _ api.None) (MirrorPage, error) {
	r, err := h.repositoryOf(ctx, call, false)
	if err != nil {
		return MirrorPage{}, err
	}
	items, next, err := byID(call, func(after uuid.UUID, size int32) ([]Mirror, error) {
		return h.Mirrors(ctx, call.Unit, r.ID, after, size)
	}, func(m Mirror) uuid.UUID { return m.ID }, mirrorBodyOf)
	return MirrorPage{Items: items, NextCursor: next}, err
}

func (h *Hosting) createMirror(ctx context.Context, call *api.OrgCall, in MirrorSettingsBody) (MirrorBody, error) {
	r, err := h.repositoryOf(ctx, call, true)
	if err != nil {
		return MirrorBody{}, err
	}
	s, err := settingsOf(in)
	if err != nil {
		return MirrorBody{}, problem(err)
	}
	if s, err = h.validSettings(s); err != nil {
		return MirrorBody{}, mirrorProblem(err)
	}
	if err = api.FreshPasskey(call.Call, stepUpWithin); err != nil {
		return MirrorBody{}, err
	}
	m, err := h.CreateMirror(ctx, call.Unit, r.ID, s)
	if err != nil {
		return MirrorBody{}, mirrorProblem(err)
	}
	return mirrorBodyOf(m), nil
}

// sendsElsewhere says whether a change of a mirror sends the repository, or a credential of a store, where or what nobody with a fresh
// passkey sent before: another address, another credential, another pool (whose Stations are given the credential), refs it did not copy,
// a stopped mirror enabled again, or the choice of an address inside a network. The request names the credential whenever it names an
// address, so there is none that stays named for a place it was not named for. Stopping a mirror asks for no passkey, nor does a change of
// anything else, narrowing the refs among them.
func sendsElsewhere(old gitdb.GitPushMirror, in MirrorSettings) bool {
	if old.TargetUrl != in.URL || old.CredentialStore != in.Credential.Store || old.CredentialKey != in.Credential.Key || old.PoolID != in.Pool {
		return true
	}
	return in.Enabled && !old.IsEnabled || widensRefs(old.RefsFilter, in.Refs) || in.AllowInternal && !old.AllowInternal
}

// widensRefs says whether a mirror of the new ref prefixes would copy a ref the old ones did not.
func widensRefs(old, refs []string) bool {
	return slices.ContainsFunc(refs, func(prefix string) bool {
		return !slices.ContainsFunc(old, func(had string) bool { return strings.HasPrefix(prefix, had) })
	})
}

// factRefsBytes is the most bytes of ref prefixes one fact holds: the longest string the ledger takes, which refuses the module's kinds
// when it starts if they declare more.
const factRefsBytes = 256

// factRefs writes ref prefixes as one fact of the ledger, cut to factRefsBytes.
func factRefs(refs []string) string {
	text := strings.Join(refs, " ")
	if len(text) <= factRefsBytes {
		return text
	}
	const more = " ..."
	return strings.ToValidUTF8(text[:factRefsBytes-len(more)], "") + more
}

// stepUpWithin is how recent the caller's last passkey assertion must be for a change that sends a mirror
// elsewhere; gitCreateMirror asks for the same in its contract.
const stepUpWithin = 5 * time.Minute

func (h *Hosting) getMirror(ctx context.Context, call *api.OrgCall, _ api.None) (MirrorBody, error) {
	r, err := h.repositoryOf(ctx, call, false)
	if err != nil {
		return MirrorBody{}, err
	}
	id, err := mirrorID(call)
	if err != nil {
		return MirrorBody{}, err
	}
	m, err := h.Mirror(ctx, call.Unit, r.ID, id)
	if err != nil {
		return MirrorBody{}, mirrorProblem(err)
	}
	return mirrorBodyOf(m), nil
}

func (h *Hosting) updateMirror(ctx context.Context, call *api.OrgCall, in MirrorSettingsBody) (MirrorBody, error) {
	r, err := h.repositoryOf(ctx, call, true)
	if err != nil {
		return MirrorBody{}, err
	}
	id, err := mirrorID(call)
	if err != nil {
		return MirrorBody{}, err
	}
	s, err := settingsOf(in)
	if err != nil {
		return MirrorBody{}, problem(err)
	}
	// What cannot be made is refused before a passkey is asked for.
	if s, err = h.validSettings(s); err == nil {
		err = h.poolMustExist(ctx, call.Unit, s.Pool)
	}
	if err != nil {
		return MirrorBody{}, mirrorProblem(err)
	}
	was, err := lockMirror(ctx, call.Unit, r.ID, id)
	if err != nil {
		return MirrorBody{}, mirrorProblem(err)
	}
	if sendsElsewhere(was.set, s) {
		if err = api.FreshPasskey(call.Call, stepUpWithin); err != nil {
			return MirrorBody{}, err
		}
	}
	m, err := h.UpdateMirror(ctx, call.Unit, r.ID, id, s)
	if err != nil {
		return MirrorBody{}, mirrorProblem(err)
	}
	return mirrorBodyOf(m), nil
}

func (h *Hosting) deleteMirror(ctx context.Context, call *api.OrgCall, _ api.None) (MirrorRemoved, error) {
	r, err := h.repositoryOf(ctx, call, true)
	if err != nil {
		return MirrorRemoved{}, err
	}
	id, err := mirrorID(call)
	if err != nil {
		return MirrorRemoved{}, err
	}
	if err = h.DeleteMirror(ctx, call.Unit, r.ID, id); err != nil {
		return MirrorRemoved{}, mirrorProblem(err)
	}
	return MirrorRemoved{Removed: true}, nil
}

func (h *Hosting) syncMirror(ctx context.Context, call *api.OrgCall, _ api.None) (MirrorBody, error) {
	r, err := h.repositoryOf(ctx, call, true)
	if err != nil {
		return MirrorBody{}, err
	}
	id, err := mirrorID(call)
	if err != nil {
		return MirrorBody{}, err
	}
	m, err := h.SyncMirror(ctx, call.Unit, r.ID, id)
	if err != nil {
		return MirrorBody{}, mirrorProblem(err)
	}
	return mirrorBodyOf(m), nil
}

// stationItemError answers a failure of the queue as the kernel's Station routes do.
func stationItemError(err error) error {
	switch {
	case errors.Is(err, stations.ErrFence), errors.Is(err, stations.ErrConflict):
		return api.NewError("conflict", "The Station does not hold this item under that fence.")
	case errors.Is(err, stations.ErrNotFound):
		return api.NewError("not_found", "There is no such item.")
	case errors.Is(err, stations.ErrOutcome):
		return api.NewError("unprocessable", "The request cannot be applied.")
	}
	return err
}

func itemOf(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("item"))
	if err != nil {
		return uuid.Nil, api.NewError("conflict", "The Station does not hold this item under that fence.")
	}
	return id, nil
}

// heldMirrorPush is a Station's read of the mirror push it holds under the fence it names: what to read, where to push and which
// credential to resolve. A push whose mirror or repository is gone, or that is disabled, is a conflict, so the Station stops.
func (h *Hosting) heldMirrorPush(ctx context.Context, call *api.OrgCall, in MirrorPushFence) (MirrorPushHeld, error) {
	item, err := itemOf(call)
	if err != nil {
		return MirrorPushHeld{}, err
	}
	return h.held(ctx, call.Unit, item, in.Fence)
}

func (h *Hosting) held(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) (MirrorPushHeld, error) {
	if h.stations == nil {
		return MirrorPushHeld{}, api.NewError("not_found", "There is no such item.")
	}
	held, err := h.stations.HeldIn(ctx, u, u.Actor().Ref, item, fence)
	if err != nil {
		return MirrorPushHeld{}, stationItemError(err)
	}
	out, err := h.describePush(ctx, u, item, fence, held)
	if err != nil {
		return MirrorPushHeld{}, err
	}
	// The Station has read what to push, so the push may have effects from here: the item is begun, which is never handed back to
	// another Station when its lease ends (it is failed as lost and the mirror is pushed again after the backoff). A second read of the
	// same Station under the same fence finds it begun already, which is no reason to refuse it.
	if err = h.stations.BeginIn(ctx, u, u.Actor().Ref, item, fence, 0); err != nil && !errors.Is(err, stations.ErrBegun) {
		return MirrorPushHeld{}, stationItemError(err)
	}
	return out, nil
}

func (h *Hosting) describePush(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64, held stations.Held) (MirrorPushHeld, error) {
	gone := api.NewError("conflict", "The Station does not hold this item under that fence.")
	row, err := lockMirrorByID(ctx, u, held.Subject)
	if err != nil {
		return MirrorPushHeld{}, err
	}
	if row.set.ID == uuid.Nil || row.st.ItemID == nil || *row.st.ItemID != item || !row.set.IsEnabled {
		return MirrorPushHeld{}, gone
	}
	name, err := gitdb.New(u.Tx()).MirrorRepositoryName(ctx, gitdb.MirrorRepositoryNameParams{OrgID: u.Organization(), ID: row.set.RepositoryID})
	if tenancy.IsNoRows(err) {
		return MirrorPushHeld{}, gone
	}
	if err != nil {
		return MirrorPushHeld{}, err
	}
	m := row.mirror()
	out := MirrorPushHeld{Mirror: m.ID.String(), Repository: name, URL: m.URL, Credential: m.Credential, Refs: m.Refs, Attempt: held.Attempt, AllowInternal: m.AllowInternal,
		Prune: m.Prune != PruneOff && row.st.LastSuccessAt != nil, AllowDeleteAll: m.Prune == PruneOnEvenIfAll}
	if base := h.cfg.MirrorSourceURL; base != "" {
		cred, merr := h.stations.MintReadIn(ctx, u, u.Actor().Ref, item, fence, row.set.RepositoryID)
		if merr != nil {
			return MirrorPushHeld{}, stationItemError(merr)
		}
		out.SourceURL, out.SourceToken = strings.TrimRight(base, "/")+"/"+u.Slug()+"/"+name+".git", cred.Text
	}
	return out, nil
}

// finishMirrorPush is a Station's finish of the push it holds: the queue ends the item once, and the mirror takes the result in the
// same unit.
func (h *Hosting) finishMirrorPush(ctx context.Context, call *api.OrgCall, in MirrorPushResult) (MirrorPushFinished, error) {
	item, err := itemOf(call)
	if err != nil {
		return MirrorPushFinished{}, err
	}
	return h.finished(ctx, call.Unit, item, in)
}

func (h *Hosting) finished(ctx context.Context, u *work.Unit, item uuid.UUID, in MirrorPushResult) (MirrorPushFinished, error) {
	if h.stations == nil {
		return MirrorPushFinished{}, api.NewError("not_found", "There is no such item.")
	}
	// The mirror's row is locked before the item's, as every change of a mirror locks them: the item says which mirror it is for, read
	// without a lock, and the lock on the item follows the lock on the mirror.
	st, err := h.stations.StateIn(ctx, u, item)
	if err != nil {
		return MirrorPushFinished{}, stationItemError(err)
	}
	if _, err = lockMirrorByID(ctx, u, st.Subject); err != nil {
		return MirrorPushFinished{}, err
	}
	done, err := h.stations.FinishIn(ctx, u, u.Actor().Ref, item, in.Fence, in.Outcome, in.Code)
	if err != nil {
		return MirrorPushFinished{}, stationItemError(err)
	}
	if done.Replayed {
		return MirrorPushFinished{Replayed: true}, nil
	}
	return MirrorPushFinished{}, h.finishMirror(ctx, u, st.Subject, item, in.Outcome, in.Code)
}
