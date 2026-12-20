package git

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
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
	if operation == "fetch" && r.Visibility == Public {
		return r.ID, r.Version, true, nil
	}
	if err = authorize(ctx, permission); err != nil {
		if !errors.Is(err, api.ErrDenied) {
			return uuid.Nil, 0, false, err
		}
		if operation == "receive" {
			// A reader may be told that writing was refused; anyone else gets the missing-repository answer.
			if r.Visibility == Public {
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
	for _, name := range names {
		ids := updates[name]
		facts := map[string]any{"old": ids.Old, "new": ids.New, "ref_encoding": transportRefEncoding}
		encoded := base64.RawURLEncoding.EncodeToString([]byte(name))
		for i := range transportRefParts {
			n := min(transportRefPartBytes, len(encoded))
			part := encoded[:n]
			encoded = encoded[n:]
			facts[fmt.Sprintf("ref_%d", i+1)] = part
		}
		if err := u.Record(ctx, entry.Entry{Kind: KindPushRefUpdated, Target: target(repository), Facts: facts}); err != nil {
			return err
		}
		if err := h.sendRefUpdated(ctx, u, repository, name, ids); err != nil {
			return err
		}
	}
	return nil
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
}

// sendRefUpdated sends the signal of one ref, in the unit that recorded it, so the signal and the record exist together or not at all.
// The signal's id is made from the repository and the move, so the same move is one signal. A ref whose name is not text (Git allows
// any bytes) is not signaled: its entry holds its name, and no filter a person writes names it. A list of paths that would not fit
// the signal is sent as unknown.
func (h *Hosting) sendRefUpdated(ctx context.Context, u *work.Unit, repository uuid.UUID, name string, ids api.RefUpdate) error {
	if h.signals == nil || !utf8.ValidString(name) {
		return nil
	}
	body := RefUpdatedSignal{Repository: repository, Ref: name, Old: ids.Old, New: ids.New, Changed: []string{}, ChangedKnown: ids.ChangedKnown}
	if ids.ChangedKnown {
		body.Changed = ids.Changed
		if raw, err := json.Marshal(body); err != nil || len(raw) > module.MaxSignalPayload-1024 {
			body.Changed, body.ChangedKnown = []string{}, false
		}
	}
	id := uuid.NewSHA1(repository, []byte(name+"\x00"+ids.Old+"\x00"+ids.New))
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
