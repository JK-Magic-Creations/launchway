package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// The errors of the participants of a deletion.
const (
	// ErrBadParticipant means a cell was configured with a participant it cannot tell from the others: none, one with no
	// name, a name outside the grammar of a slug, or a name twice.
	ErrBadParticipant Err = "tenancy: a participant of deletion needs a name of its own in the grammar of a slug"
	// ErrDeletionRefused means a participant refused the deletion of an Organization (it returned an error made by
	// Refused). The error wraps the participant's reason; the Organization is as it was. A participant that failed to answer
	// is not a refusal: its error is returned as it is, named, and the Organization is as it was too.
	ErrDeletionRefused Err = "tenancy: the deletion of the Organization was refused"
	// ErrParticipantMissing means the Organization's deletion was begun by a server with a participant this server does not
	// have: the sweep deletes no row (what that participant keeps would be left behind), and says which are missing. Wire
	// the server with them, or sweep from one that has them.
	ErrParticipantMissing Err = "tenancy: a participant of the Organization's deletion is missing from this server"
)

// Refused is how a participant refuses the deletion of an Organization: the error it returns from Refuse, with the reason.
// Any other error from Refuse (a cancelled context, a pool, a lock or a connection that failed) is a failure to answer,
// not a refusal.
func Refused(reason error) error {
	if reason == nil {
		return ErrDeletionRefused
	}
	return fmt.Errorf("%w: %w", ErrDeletionRefused, reason)
}

// Participant is a part that keeps something of an Organization that the sweep of its rows does not remove: bytes in a
// store, a key, an entry in another system. A cell is made with its participants (Config.Participants) and
//
//   - asks each, in order, before the deletion of an Organization begins, and begins nothing when one refuses;
//   - asks each, in order, to erase what it keeps, before the sweep deletes a single row: the rows are what a participant
//     reads to know what it keeps, so they go last.
//
// The order is the order of the configuration, and it is the order of erasure: what must go first (an Organization's keys)
// is listed first, so a participant must not need what an earlier one destroys. A part that needs keys to find what to erase
// cannot rely on them: it erases by what the rows and its store's prefix for the Organization say.
//
// A participant may also be a Finisher, to be told once the Organization is deleted.
type Participant interface {
	// Name tells the participant from the others in errors and in what the sweep reports: a slug, the same on every
	// server. The names are recorded with the start of a deletion, so a server without one of them sweeps nothing.
	Name() string
	// Refuse returns Refused(reason) when the Organization may not be deleted now, or nil. Any other error is a failure to
	// answer: the deletion does not begin either, and the error says which participant failed. It is called while the
	// start of the deletion holds the Organization's lock and an open transaction: every write that began before has
	// committed and none can begin, so what Refuse reads through the door (read-only, and on the write login even when the
	// cell has a read login) is everything there is, and what it allows cannot change before the deletion begins. It must
	// only read: the deletion has not begun and may not. Its context ends at two thirds of the time the pool lets a
	// transaction sit idle, shared by every participant: one that answers later gets an error that says it took too long.
	Refuse(ctx context.Context, scope Scope) error
	// Erase removes what the participant keeps of the Organization being deleted and says whether none is left. One call
	// does a bounded amount of work; the sweep calls again until done is true, from any server, any number of times,
	// also after done was true, and at the same time as itself on another server: erasing what is already erased, or what
	// another call is erasing, is not an error. It reads and writes the Organization's rows through the erasure's door,
	// and adds none (see Erasure). It erases by its store's prefix for the Organization as well as by the rows that name
	// what it keeps, so bytes written before their row committed, or whose row never did, do not survive.
	Erase(ctx context.Context, e *Erasure) (done bool, err error)
}

// Finisher is what a participant also implements to be told that an Organization is deleted: after its row has moved to
// deleted, the sweep calls Finished on each participant that has it, in order. An error is returned to the caller of the
// sweep with Done true (the Organization is deleted); the next sweep of it calls Finished again, on every Finisher, so
// Finished must be idempotent: being told twice, or after a call that failed half-way, is not an error.
type Finisher interface {
	Finished(ctx context.Context, id uuid.UUID) error
}

// First is what a participant also implements when it must erase before every other: the keys of an Organization, whose
// destruction makes everything sealed under them unreadable at once, so that a deletion that stops half way leaves nothing
// readable behind. A cell refuses a list of participants where one that is First is not the first (ErrBadParticipant), so the
// order cannot be got wrong where the program is wired: a server so wired does not start.
type First interface {
	Participant
	// ErasesFirst marks the participant; it does nothing.
	ErasesFirst()
}

// FirstName is the name of the participant that destroys an Organization's keys. A participant of that name is held to the
// first place as one that is First is, so that a wrapper around it (a decorator that logs or counts, which hides the marker method)
// cannot move it: the name is what every server records with a deletion, so a wrapper keeps it.
const FirstName = "crypt"

// Erasure is what a participant is handed to erase what it keeps of one Organization that is being deleted. Its door is the
// only way to that Organization's rows now (the door of a Scope refuses an Organization being deleted), and it opens on
// nothing else: on an Organization that is not being deleted it fails with ErrInvalidState, and a zero Erasure opens on
// nothing (ErrNoCell).
//
// A participant must not add rows through it: a row added while the sweep is under way, after its last pass, would be
// left behind when the Organization is deleted.
type Erasure struct {
	cell *Cell
	id   uuid.UUID
}

// Organization is the id of the Organization being deleted.
func (e *Erasure) Organization() uuid.UUID {
	if e == nil {
		return uuid.Nil
	}
	return e.id
}

// InOrg runs fn in a transaction bound to the Organization being deleted, as the door does for a Scope.
func (e *Erasure) InOrg(ctx context.Context, opts Options, fn func(ctx context.Context, tx Tx) error) error {
	if e == nil || e.cell == nil {
		return ErrNoCell
	}
	return e.cell.inOrg(ctx, e.id, opts, modeSweep, fn)
}

// checkParticipants refuses a list the cell could not tell apart, and one where a participant that is First, or is named FirstName
// (a wrapper hides the marker but keeps the name), is not the first.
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
		if _, marked := p.(First); (marked || name == FirstName) && i != 0 {
			return fmt.Errorf("%w: %q erases before every other and is listed at %d", ErrBadParticipant, name, i)
		}
		seen[name] = true
	}
	return nil
}

// Participates says whether the cell lists a participant of deletion of the name. A part that keeps something outside the rows asks
// it when it is made and refuses to start without it, so a program that forgot to list the part's participant does not run: an
// Organization deleted by it would leave what the part keeps behind. A nil cell lists none.
func (c *Cell) Participates(name string) bool {
	return c != nil && slices.Contains(c.participantNames(), name)
}

// participantNames are the names of the cell's participants, in order: what the start of a deletion records.
func (c *Cell) participantNames() []string {
	names := make([]string, 0, len(c.participants))
	for _, p := range c.participants {
		names = append(names, p.Name())
	}
	return names
}

// refusal asks every participant, in order, whether the Organization may be deleted, and stops at the first that refuses
// or fails to answer. ctx is the caller's, not the context of the transaction that holds the Organization's lock: a
// participant reads through the door, in a transaction of its own, on the write pool (markRefusing). The participants
// share one deadline, two thirds of the time the pool lets the holding transaction sit idle, so the database never ends
// the holder while they are asked.
func (c *Cell) refusal(ctx context.Context, o Organization) error {
	if len(c.participants) == 0 {
		return nil
	}
	asked, cancel := context.WithTimeout(markRefusing(ctx), c.pool.IdleInTxTimeout()*2/3)
	defer cancel()
	for _, p := range c.participants {
		err := p.Refuse(asked, OrgScope(o))
		switch {
		case errors.Is(err, ErrDeletionRefused):
			return fmt.Errorf("%s: %w", p.Name(), err)
		case ctx.Err() == nil && errors.Is(asked.Err(), context.DeadlineExceeded):
			return fmt.Errorf("tenancy: %s took too long to say whether the Organization may be deleted: %w", p.Name(), context.DeadlineExceeded)
		case err != nil:
			return fmt.Errorf("tenancy: %s could not say whether the Organization may be deleted: %w", p.Name(), err)
		}
	}
	return nil
}

// missing are the recorded participants of a deletion this cell does not have.
func (c *Cell) missing(recorded []string) []string {
	have := c.participantNames()
	var out []string
	for _, name := range recorded {
		if !slices.Contains(have, name) {
			out = append(out, name)
		}
	}
	return out
}

// erased asks every participant, in order, to erase what it keeps, and stops at the first that has more to do: waiting is
// its name, empty when all are done. It asks nobody when a participant the deletion recorded is missing here.
func (c *Cell) erased(ctx context.Context, id uuid.UUID, recorded []string) (waiting string, err error) {
	if gone := c.missing(recorded); len(gone) > 0 {
		return "", fmt.Errorf("%w: %s", ErrParticipantMissing, strings.Join(gone, ", "))
	}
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

// finished tells every participant that is a Finisher, in order, that the Organization is deleted, and stops at the first
// that fails.
func (c *Cell) finished(ctx context.Context, id uuid.UUID) error {
	for _, p := range c.participants {
		f, ok := p.(Finisher)
		if !ok {
			continue
		}
		if err := f.Finished(ctx, id); err != nil {
			return fmt.Errorf("tenancy: %s could not finish after the Organization was deleted: %w", p.Name(), err)
		}
	}
	return nil
}
