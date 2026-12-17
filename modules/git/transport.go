package git

import (
	"context"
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

// recordTransport writes one entry for each ref Git acknowledged. The role bounds a ref to 1,024 bytes; four bounded fields keep
// the whole name without truncating it. Sorting makes the entries deterministic even though the door passes a map.
func (*Hosting) recordTransport(ctx context.Context, u *work.Unit, repository uuid.UUID, updates map[string][2]string) error {
	names := make([]string, 0, len(updates))
	for name, ids := range updates {
		if len(name) > 1024 || len(ids[0]) > 64 || len(ids[1]) > 64 {
			return fmt.Errorf("git: an acknowledged ref update is too large to record")
		}
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		ids := updates[name]
		facts := map[string]any{"old": ids[0], "new": ids[1]}
		for i := range 4 {
			part := ""
			if i*256 < len(name) {
				part = name[i*256 : min((i+1)*256, len(name))]
			}
			facts[fmt.Sprintf("ref_%d", i+1)] = part
		}
		if err := u.Record(ctx, entry.Entry{Kind: KindPushRefUpdated, Target: target(repository), Facts: facts}); err != nil {
			return err
		}
	}
	return nil
}
