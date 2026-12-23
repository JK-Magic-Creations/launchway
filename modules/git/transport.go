package git

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/refrule"
)

// decideTransport resolves the name in the door's read-only unit. A refusal to read and a missing repository both return no id
// and false, so the door gives them to the role as the same access decision.
func (h *Hosting) decideTransport(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
	r, _, err := h.Find(ctx, u, name)
	if errors.Is(err, ErrNotFound) {
		return uuid.Nil, 0, false, nil
	}
	if err != nil {
		return uuid.Nil, 0, false, err
	}
	permission := "git.read"
	if operation == "receive" {
		permission = "git.push"
	} else if operation != "fetch" {
		return uuid.Nil, 0, false, fmt.Errorf("git: unknown transport operation %q", operation)
	}
	// Whether anyone may read it: its own row, and the Organization's say over public resources.
	open, err := h.readableByAnyone(ctx, u, r)
	if err != nil {
		return uuid.Nil, 0, false, err
	}
	if operation == "fetch" && open {
		return r.ID, r.Version, true, nil
	}
	if err = authorize(ctx, permission); err != nil {
		if !errors.Is(err, api.ErrDenied) {
			return uuid.Nil, 0, false, err
		}
		if operation == "receive" {
			// A reader may be told that writing was refused; anyone else gets the missing-repository answer.
			if open {
				return r.ID, r.Version, false, nil
			}
			readErr := authorize(ctx, "git.read")
			if readErr == nil {
				return r.ID, r.Version, false, nil
			}
			if !errors.Is(readErr, api.ErrDenied) {
				return uuid.Nil, 0, false, readErr
			}
			return uuid.Nil, 0, false, nil
		}
		return r.ID, r.Version, false, nil
	}
	return r.ID, r.Version, true, nil
}

// The two refusals of a batch of acknowledged refs, before anything is written.
var (
	errTransportRefName   = errors.New("git: an acknowledged ref name is outside the recording length bound")
	errTransportObjectIDs = errors.New("git: an acknowledged ref update has invalid object ids")
)

const (
	transportRefNameBytes = 1024 // the role's receive bound
	transportRefPartBytes = 256
	transportRefParts     = 6
	transportRefEncoding  = "base64url"
)

// recordTransport writes one entry for each ref Git acknowledged, in raw name order. Encode before splitting: a Git ref
// need not be UTF-8, and even a valid UTF-8 name could be split inside a character.
func (h *Hosting) recordTransport(ctx context.Context, u *work.Unit, repository uuid.UUID, updates map[string]api.RefUpdate) error {
	by := pusher{kind: string(u.Actor().Kind), id: u.Actor().Ref, push: pushOf(repository, u.Call().Request)}
	if via, ok := api.TransportViaFrom(ctx); ok {
		by.facts = map[string]any{"way": via.Way, "key": via.Credential}
	}
	return h.recordPush(ctx, u, repository, updates, by)
}

// pusher is who made a push, which is the actor of the unit that records it unless a job does that for them, the id of the push, and what
// more its entries say.
type pusher struct {
	kind  string
	id    uuid.UUID
	push  uuid.UUID
	facts map[string]any
}

// pushOf is the id of the push a request made to a repository.
func pushOf(repository uuid.UUID, request string) uuid.UUID {
	return uuid.NewSHA1(repository, []byte(request))
}

// recordPush records a push however it came in: through a transport, or as a commit made through the API.
func (h *Hosting) recordPush(ctx context.Context, u *work.Unit, repository uuid.UUID, updates map[string]api.RefUpdate, by pusher) error {
	names := make([]string, 0, len(updates))
	for name, ids := range updates {
		if len(name) == 0 || len(name) > transportRefNameBytes {
			return errTransportRefName
		}
		if !validTransportObjectIDs([2]string{ids.Old, ids.New}) {
			return errTransportObjectIDs
		}
		names = append(names, name)
	}
	slices.Sort(names)
	// The record touches no pull request and takes no pull lock (the invariant at the top of pullsync.go): the live pull requests that name a
	// branch follow the push in the job that subscribes to the signal sent below (followPush), after this unit committed.
	for _, name := range names {
		ids := updates[name]
		facts := map[string]any{"old": ids.Old, "new": ids.New, "ref_encoding": transportRefEncoding}
		maps.Copy(facts, by.facts)
		putRefName(facts, name)
		if err := h.recordBypasses(ctx, u, repository, name, ids, by); err != nil {
			return err
		}
		if err := u.Record(ctx, entry.Entry{Kind: KindPushRefUpdated, Target: target(repository), Facts: facts}); err != nil {
			return err
		}
		if err := h.sendRefUpdated(ctx, u, repository, name, ids, by); err != nil {
			return err
		}
		if err := keepBranchPush(ctx, u, repository, name, ids, by); err != nil {
			return err
		}
	}
	if err := h.wantMaintain(ctx, u, repository); err != nil {
		return err
	}
	// The repository changed, so its push mirrors are out of date, in this same unit: a push that is recorded is heard by every mirror.
	return h.markMirrorsDue(ctx, u, repository)
}

// putRefName puts a ref name in the facts of an entry: unpadded base64url in order in ref_1 to ref_6, because a ref need not be UTF-8.
func putRefName(facts map[string]any, name string) {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(name))
	facts["ref_encoding"] = transportRefEncoding
	for i := range transportRefParts {
		n := min(transportRefPartBytes, len(encoded))
		part := encoded[:n]
		encoded = encoded[n:]
		facts[fmt.Sprintf("ref_%d", i+1)] = part
	}
}

// refNameFields are the fields putRefName fills.
func refNameFields() []entry.Field {
	out := []entry.Field{{Name: "ref_encoding", Type: entry.FieldString, Max: len(transportRefEncoding)}}
	for i := range transportRefParts {
		out = append(out, entry.Field{Name: fmt.Sprintf("ref_%d", i+1), Type: entry.FieldString, Max: transportRefPartBytes})
	}
	return out
}

// SignalRefUpdated is the signal of a ref a push moved: a module that acts on pushes subscribes to it (RefUpdatedSignal is its payload).
const SignalRefUpdated = "git.ref_updated"

// RefUpdatedSignal is the payload of SignalRefUpdated. Ref is the full name of the ref; Old and New are the object ids it moved from and
// to (all zeros when the push made or deleted the ref). Changed lists the paths the move changed when ChangedKnown is set, and is empty
// when it is not: an unknown list is not an empty one, and a reader that filters on paths treats it as matching every path.
type RefUpdatedSignal struct {
	Repository   uuid.UUID `json:"repository"`
	Ref          string    `json:"ref"`
	Old          string    `json:"old"`
	New          string    `json:"new"`
	Changed      []string  `json:"changed"`
	ChangedKnown bool      `json:"changed_known"`
	// Order is the number the push was given in its Organization, in the unit that recorded it: a push that follows another has a larger
	// one, whatever the clocks say, and a reader orders the pushes of a ref by it.
	Order int64 `json:"order"`
	// RecordedAt is when the push was recorded, by the clock of the database.
	RecordedAt time.Time `json:"recorded_at"`
	// Push is the id of the push the ref moved in, the same for every ref of it and different for every push, even of the same move.
	Push uuid.UUID `json:"push"`
	// PusherKind and Pusher name who pushed, and Holds lists the permissions the door asked after that the pusher holds.
	PusherKind string    `json:"pusher_kind"`
	Pusher     uuid.UUID `json:"pusher"`
	Holds      []string  `json:"holds"`
	// HoldsUnknown says the rights of the pusher could not be read when the push was recorded: Holds is empty for that reason.
	HoldsUnknown bool `json:"holds_unknown"`
}

// sendRefUpdated sends the signal of one ref, in the unit that recorded it, so the signal and the record exist together or not at all.
// The signal's id is made from the push and the ref, so a push is one signal for each ref and a later push of the same move (a tag
// deleted and made again at the same commit, a branch that goes from A to B to A to B) is another. A ref whose name is not text (Git allows
// any bytes) is not signaled: its entry holds its name, and no filter a person writes names it. A list of paths that would not fit
// the signal is sent as unknown.
func (h *Hosting) sendRefUpdated(ctx context.Context, u *work.Unit, repository uuid.UUID, name string, ids api.RefUpdate, by pusher) error {
	if h.signals == nil || !utf8.ValidString(name) {
		return nil
	}
	next, err := gitdb.New(u.Tx()).NextPushOrder(ctx, gitdb.NextPushOrderParams{OrgID: u.Organization(), ID: uuid.New()})
	if err != nil {
		return err
	}
	body := RefUpdatedSignal{Repository: repository, Ref: name, Old: ids.Old, New: ids.New, Changed: []string{}, ChangedKnown: ids.ChangedKnown,
		Order: next.LastOrder, RecordedAt: next.RecordedAt, Push: by.push, PusherKind: by.kind, Pusher: by.id, Holds: append([]string{}, ids.Held...), HoldsUnknown: ids.HeldUnknown}
	if ids.ChangedKnown {
		body.Changed = ids.Changed
		if raw, err := json.Marshal(body); err != nil || len(raw) > module.MaxSignalPayload-1024 {
			body.Changed, body.ChangedKnown = []string{}, false
		}
	}
	id := uuid.NewSHA1(by.push, []byte(name))
	return h.signals.Send(ctx, u, SignalRefUpdated, id, body)
}

func validTransportObjectIDs(ids [2]string) bool {
	n := len(ids[0])
	if (n != 40 && n != 64) || len(ids[1]) != n {
		return false
	}
	for _, id := range ids {
		for i := range len(id) {
			if c := id[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return false
			}
		}
	}
	return true
}

// SignalRemoved is the signal of a repository removed for good (RemovedSignal is its payload).
const SignalRemoved = "git.repository_removed"

// RemovedSignal is the payload of SignalRemoved.
type RemovedSignal struct {
	Repository uuid.UUID `json:"repository"`
}

// sendRemoved tells the modules that subscribed that a repository is gone for good, in the unit that removed it.
func (h *Hosting) sendRemoved(ctx context.Context, u *work.Unit, repository uuid.UUID) error {
	if h.signals == nil {
		return nil
	}
	return h.signals.Send(ctx, u, SignalRemoved, repository, RemovedSignal{Repository: repository})
}

// LookupRepository is the lookup of a live repository by id, for the modules that link to one. Beside the name, the default branch, the address
// and the protected refs it says the number of the last push (AttributeLastPush).
const LookupRepository = "git.repository"

// AttributeLastPush is the attribute of a found repository that holds, in decimal, the number (RefUpdatedSignal.Order) of the last push recorded in
// the Organization, 0 before the first: every push recorded later has a larger one, and every one before has not, whenever its signal arrives.
const AttributeLastPush = "last_push_order"

// AttributeDefaultBranchSet is the attribute of a repository that says when its default branch was last made another (RFC 3339), by the clock of
// the database. A repository whose default branch never changed has none.
const AttributeDefaultBranchSet = "default_branch_set_at"

// AttributeRepository is the attribute that says the id of the repository, for a lookup by its address.
const AttributeRepository = "repository_id"

// lookupAddress says whether an address is one this server gives its own repositories, and which repository of the unit's Organization it is. An
// address of the server that leads to none, to one in the trash or to one of another Organization is found, with no name and no attribute: whoever
// asks learns only that the server's own Git answers there.
func (h *Hosting) lookupAddress(ctx context.Context, u *work.Unit, address string) (module.Found, bool, error) {
	path, ok := h.cfg.ownPath(address)
	if !ok {
		return module.Found{}, false, nil
	}
	name, ok := nameBelow(u.Slug(), path)
	if !ok {
		return module.Found{}, true, nil
	}
	row, err := gitdb.New(u.Tx()).LiveByKey(ctx, gitdb.LiveByKeyParams{OrgID: u.Organization(), NameKey: nameKey(name)})
	if tenancy.IsNoRows(err) {
		return module.Found{}, true, nil
	}
	if err != nil {
		return module.Found{}, false, err
	}
	found, ok, err := h.lookupRepository(ctx, u, row.ID)
	if err == nil && ok {
		found.Attributes[AttributeRepository] = row.ID.String()
	}
	return found, true, err
}

// nameBelow is the name of a repository in the path of its address, when the path is one of the Organization's.
func nameBelow(organization, path string) (string, bool) {
	name, below := strings.CutPrefix(path, organization+"/")
	return name, below && validName(name, nameBound) == nil
}

// lookupRepository says whether an id names a live repository of the unit's Organization.
func (h *Hosting) lookupRepository(ctx context.Context, u *work.Unit, id uuid.UUID) (module.Found, bool, error) {
	row, err := gitdb.New(u.Tx()).LiveByID(ctx, gitdb.LiveByIDParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return module.Found{}, false, nil
	}
	if err != nil {
		return module.Found{}, false, err
	}
	found := module.Found{Name: row.Name, DefaultBranch: row.DefaultBranch}
	rules, err := h.refRulesOf(ctx, u, row.ID)
	if err != nil {
		return module.Found{}, false, err
	}
	for _, r := range rules {
		if _, err = refrule.Compile(r.Pattern); err != nil { // a rule that is not readable fails the lookup: it never reports a ref as not protected
			return module.Found{}, false, fmt.Errorf("%w: rule %s", refrule.ErrUnreadable, r.ID)
		}
		if !r.AllowDelete || !r.AllowForce || !r.AllowDirect {
			found.ProtectedRefs = append(found.ProtectedRefs, r.Pattern)
		}
	}
	if h.cfg.CloneBase != "" {
		found.Address = strings.TrimSuffix(h.cfg.cloneHTTPS(u.Slug(), row.Name), ".git")
	}
	last, err := pushFloor(ctx, u)
	if err != nil {
		return module.Found{}, false, err
	}
	found.Attributes = map[string]string{AttributeLastPush: strconv.FormatInt(last, 10)}
	if row.DefaultBranchSetAt != nil {
		found.Attributes[AttributeDefaultBranchSet] = row.DefaultBranchSetAt.UTC().Format(time.RFC3339Nano)
	}
	return found, true, nil
}
