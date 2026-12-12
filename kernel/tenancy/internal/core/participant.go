package core

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// The errors of the participants of a deletion.
const (
	// ErrBadParticipant means a cell was configured with a participant it cannot tell from the others: none, one with no
	// name, a name outside the grammar of a slug, or a name twice.
	ErrBadParticipant Err = "tenancy: a participant of deletion needs a name of its own in the grammar of a slug"
	// ErrDeletionRefused means a participant refused the deletion of an Organization. The error wraps the participant's
	// reason; the Organization is as it was.
	ErrDeletionRefused Err = "tenancy: the deletion of the Organization was refused"
)

// Participant is a part that keeps something of an Organization that the sweep of its rows does not remove: bytes in a
// store, a key, an entry in another system. A cell is made with its participants (Config.Participants) and
//
//   - asks each, in order, before the deletion of an Organization begins, and begins nothing when one refuses;
//   - asks each, in order, to erase what it keeps, before the sweep deletes a single row: the rows are what a participant
//     reads to know what it keeps, so they go last.
//
// The order is the order of the configuration, and it is the order of erasure: what must go first (an Organization's keys)
// is listed first.
type Participant interface {
	// Name tells the participant from the others in errors and in what the sweep reports: a slug, the same on every
	// server.
	Name() string
	// Refuse says why the Organization may not be deleted now, or nil. It is called while the start of the deletion holds
	// the Organization's lock: every write that began before has committed and none can begin, so what Refuse reads
	// through the door (read-only) is everything there is, and what it allows cannot change before the deletion begins.
	// It must only read: the deletion has not begun and may not.
	Refuse(ctx context.Context, scope Scope) error
	// Erase removes what the participant keeps of the Organization being deleted and says whether none is left. One call
	// does a bounded amount of work; the sweep calls again until done is true, from any server, any number of times,
	// also after done was true: erasing what is already erased is not an error. It reads and writes the Organization's
	// rows through the erasure's door.
	Erase(ctx context.Context, e *Erasure) (done bool, err error)
}

// Erasure is what a participant is handed to erase what it keeps of one Organization that is being deleted. Its door is the
// only way to that Organization's rows now (the door of a Scope refuses an Organization being deleted), and it opens on
// nothing else: on an Organization that is not being deleted it fails with ErrInvalidState.
type Erasure struct {
	cell *Cell
	id   uuid.UUID
}

// Organization is the id of the Organization being deleted.
func (e *Erasure) Organization() uuid.UUID { return e.id }

// InOrg runs fn in a transaction bound to the Organization being deleted, as the door does for a Scope.
func (e *Erasure) InOrg(ctx context.Context, opts Options, fn func(ctx context.Context, tx Tx) error) error {
	return e.cell.inOrg(ctx, e.id, opts, modeSweep, fn)
}

// checkParticipants refuses a list the cell could not tell apart.
func checkParticipants(parts []Participant) error {
	seen := make(map[string]bool, len(parts))
	for i, p := range parts {
		if p == nil {
			return fmt.Errorf("%w: participant %d is nil", ErrBadParticipant, i)
		}
		name := p.Name()
		switch {
		case name == "" || len(name) > maxSlug || !wordsPattern.MatchString(name):
			return fmt.Errorf("%w: participant %d is named %q", ErrBadParticipant, i, name)
		case seen[name]:
			return fmt.Errorf("%w: two are named %q", ErrBadParticipant, name)
		}
		seen[name] = true
	}
	return nil
}

// refusal asks every participant, in order, whether the Organization may be deleted, and stops at the first that refuses.
// ctx is the caller's, not the context of the transaction that holds the Organization's lock: a participant reads through
// the door, in a transaction of its own.
func (c *Cell) refusal(ctx context.Context, o Organization) error {
	for _, p := range c.participants {
		if err := p.Refuse(ctx, OrgScope(o)); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrDeletionRefused, p.Name(), err)
		}
	}
	return nil
}

// erased asks every participant, in order, to erase what it keeps, and stops at the first that has more to do: waiting is
// its name, empty when all are done.
func (c *Cell) erased(ctx context.Context, id uuid.UUID) (waiting string, err error) {
	for _, p := range c.participants {
		done, perr := p.Erase(ctx, &Erasure{cell: c, id: id})
		if perr != nil {
			return p.Name(), fmt.Errorf("tenancy: %s could not erase what it keeps of the Organization: %w", p.Name(), perr)
		}
		if !done {
			return p.Name(), nil
		}
	}
	return "", nil
}
