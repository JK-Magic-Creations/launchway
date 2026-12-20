package projects

import (
	"context"
	"fmt"
	"slices"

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
type Hooks interface {
	// Created is called when a Project is made, the default Project included, with the path it was made at.
	Created(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, path string) error
	// PathsChanged is called when the paths of Projects change by a rename or a move: the Project that was renamed or moved and each
	// Project below it, with ids[i] now at paths[i]. A rename or a move of more Projects than the part's SubtreeLimit is refused
	// before it is made, so the calls together name at most that many.
	PathsChanged(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID, paths []string) error
	// Deleted is called when Projects are deleted, deepest first.
	Deleted(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) error
}

// NamedHooks are the hooks of the module of that name.
type NamedHooks struct {
	Module string
	Hooks  Hooks
}

// DefaultHookBatch is the most Projects one call of a hook is given when Config.HookBatch says none.
const DefaultHookBatch = 500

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

func (s *Service) created(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, path string) error {
	for _, h := range s.hooks {
		if err := h.Hooks.Created(ctx, tx, org, id, path); err != nil {
			return fmt.Errorf("projects: the hook of module %s refused a new Project: %w", h.Module, err)
		}
	}
	return nil
}

func (s *Service) pathsChanged(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID, paths []string) error {
	if len(s.hooks) == 0 {
		return nil
	}
	for from := 0; from < len(ids); from += s.lim.HookBatch {
		to := min(from+s.lim.HookBatch, len(ids))
		for _, h := range s.hooks {
			if err := h.Hooks.PathsChanged(ctx, tx, org, slices.Clone(ids[from:to]), slices.Clone(paths[from:to])); err != nil {
				return fmt.Errorf("projects: the hook of module %s refused a change of paths: %w", h.Module, err)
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
			if err := h.Hooks.Deleted(ctx, tx, org, slices.Clone(ids[from:to])); err != nil {
				return fmt.Errorf("projects: the hook of module %s refused a deletion: %w", h.Module, err)
			}
		}
	}
	return nil
}
