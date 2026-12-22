package projects

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Hooks is what a module hears of the Projects of an Organization, in the transaction of the change itself: a module that keeps
// something by Project (the inventory, which keeps facts by path) is told when a Project is made, when the paths of Projects change
// and when Projects are deleted, and writes its own rows in that transaction. A hook that returns an error fails the change: the
// kernel's transaction does not commit. The hooks of the modules run in the order of the modules' names. tx is the kernel's
// transaction, bound to the Organization org, and is the hook's only for the length of the call: it must not be kept.
//
// A call carries at most Config.HookBatch Projects; a change of more is told in several calls, in order, in the same transaction.
//
// The tx a hook is given is lent for the call: it answers until the hook returns and refuses after (tenancy.ErrLentClosed), so one
// that is kept cannot be used. Each call runs in a savepoint, each of its statements ended by the database after Config.HookTimeout,
// and the call itself by its context a margin later; a timeout is an error of the hook like any other, and fails the change (the
// whole point of the hook is that what it keeps and the Project agree when the transaction commits). A transaction that is read only
// refuses the hook's writes as it refuses the part's own: the part cannot have made a change in one.
//
// Lock order: a hook runs inside the change, after the part has locked the structure of the Organization (the default Project's row)
// and the Projects it changes. A module's rows that a hook locks must never be locked by the module's own work before it calls the
// part (Projects.Place, MoveResource, Remove) in the same transaction, which locks the structure too: one transaction would hold the
// module's rows and wait for the structure while another held the structure, ran a hook, and waited for the rows. Lock the structure
// first (call the part) and your own rows after, as the hooks do.
type Hooks interface {
	// Created is called when a Project is made, the default Project included, with the path it was made at. It is also called, by a
	// job, for the Projects that already exist when the module's hooks are new to the Organization, and may then be called for a
	// Project the hook was told of as it was made: it must set what the module keeps for the Project to what the Project is, never
	// add to it, so a second call changes nothing.
	Created(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, path string) error
	// PathsChanged is called when the paths of Projects change by a rename or a move: the Project that was renamed or moved and each
	// Project below it, with ids[i] now at paths[i]. A rename or a move of more Projects than the part's SubtreeLimit is refused
	// before it is made, so the calls together name at most that many.
	PathsChanged(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID, paths []string) error
	// Deleted is called when Projects are deleted, deepest first.
	Deleted(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) error
	// ResourceMoved is called when a person (or the part, for any module) moves a resource of kind (the full kind, the owning module's
	// name and the kind's) from one Project to another; a module hears of the moves of every module's resources, and keeps those it
	// owns by the kind. The module's own MoveResource is its own act and is not told back to it as a hook.
	ResourceMoved(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, kind string, from, to uuid.UUID) error
}

// NamedHooks are the hooks of the module of that name.
type NamedHooks struct {
	Module string
	Hooks  Hooks
}

// DefaultHookBatch is the most Projects one call of a hook is given when Config.HookBatch says none.
const DefaultHookBatch = 500

// DefaultHookTimeout is how long each statement of a hook call may run, and the call itself (a margin later), when
// Config.HookTimeout says none.
const DefaultHookTimeout = 10 * time.Second

// ordered returns the hooks in the order of the modules' names.
func ordered(in []NamedHooks) []NamedHooks {
	out := slices.Clone(in)
	slices.SortFunc(out, func(a, b NamedHooks) int {
		switch {
		case a.Module < b.Module:
			return -1
		case a.Module > b.Module:
			return 1
		}
		return 0
	})
	return out
}

// call runs one call of a module's hook with the transaction lent to it, bounded; the error names the module and what it was told.
func (s *Service) call(ctx context.Context, tx tenancy.Tx, module, what string, f func(context.Context, tenancy.Tx) error) error {
	if err := tenancy.Lend(ctx, tx, s.lim.HookTimeout, f); err != nil {
		return fmt.Errorf("projects: the hook of module %s refused %s: %w", module, what, err)
	}
	return nil
}

func (s *Service) created(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, path string) error {
	for _, h := range s.hooks {
		if err := s.createdFor(ctx, tx, h, org, id, path); err != nil {
			return err
		}
	}
	return nil
}

// createdFor tells one module's hook of a Project, made or found.
func (s *Service) createdFor(ctx context.Context, tx tenancy.Tx, h NamedHooks, org, id uuid.UUID, path string) error {
	return s.call(ctx, tx, h.Module, "a new Project", func(ctx context.Context, lent tenancy.Tx) error {
		return h.Hooks.Created(ctx, lent, org, id, path)
	})
}

func (s *Service) pathsChanged(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID, paths []string) error {
	if len(s.hooks) == 0 {
		return nil
	}
	for from := 0; from < len(ids); from += s.lim.HookBatch {
		to := min(from+s.lim.HookBatch, len(ids))
		for _, h := range s.hooks {
			if err := s.call(ctx, tx, h.Module, "a change of paths", func(ctx context.Context, lent tenancy.Tx) error {
				return h.Hooks.PathsChanged(ctx, lent, org, slices.Clone(ids[from:to]), slices.Clone(paths[from:to]))
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) deleted(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) error {
	if len(s.hooks) == 0 {
		return nil
	}
	for from := 0; from < len(ids); from += s.lim.HookBatch {
		to := min(from+s.lim.HookBatch, len(ids))
		for _, h := range s.hooks {
			if err := s.call(ctx, tx, h.Module, "a deletion", func(ctx context.Context, lent tenancy.Tx) error {
				return h.Hooks.Deleted(ctx, lent, org, slices.Clone(ids[from:to]))
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) resourceMoved(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, kind string, from, to uuid.UUID) error {
	for _, h := range s.hooks {
		if err := s.call(ctx, tx, h.Module, "the move of a resource", func(ctx context.Context, lent tenancy.Tx) error {
			return h.Hooks.ResourceMoved(ctx, lent, org, id, kind, from, to)
		}); err != nil {
			return err
		}
	}
	return nil
}
