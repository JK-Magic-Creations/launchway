package git

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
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
func (*Hosting) recordTransport(ctx context.Context, u *work.Unit, repository uuid.UUID, updates map[string][2]string) error {
	names := make([]string, 0, len(updates))
	for name, ids := range updates {
		if len(name) == 0 || len(name) > transportRefNameBytes {
			return errTransportRefName
		}
		if !validTransportObjectIDs(ids) {
			return errTransportObjectIDs
		}
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		ids := updates[name]
		facts := map[string]any{"old": ids[0], "new": ids[1], "ref_encoding": transportRefEncoding}
		if via, ok := api.TransportViaFrom(ctx); ok {
			facts["way"], facts["key"] = via.Way, via.Credential
		}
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
	}
	return nil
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
