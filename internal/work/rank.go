package work

import (
	"context"
)

// Backlog order is a whole-number rank per scope: lower is higher up. New work
// goes to the bottom with a gap of rankGap, so most moves are one update; when
// two neighbors have no room between them, everything above the gap moves up
// by one gap in the same statement. Every change to ranks first locks the scope, so concurrent
// moves queue instead of colliding.
const rankGap = 1024

func (s *Store) lockScope(ctx context.Context, tx DB, sc Scope) error {
	if err := s.ensureScope(ctx, tx, sc); err != nil {
		return err
	}
	_, err := tx.W().ScopeNext(sc.Kind, sc.ID, true)
	return err
}

func (s *Store) nextRank(ctx context.Context, tx DB, sc Scope) (int64, error) {
	top, err := tx.W().ItemRankEdge(sc.Kind, sc.ID, "", true)
	if err != nil {
		return 0, err
	}
	return top + rankGap, nil
}

// Position says where a moved item goes.
type Position struct {
	Where string `json:"where"` // top, bottom, before or after
	Other string `json:"other"` // a ref, for before and after
}

// Rank moves an item within its scope's order.
func (s *Store) Rank(ctx context.Context, c Caller, ref string, pos Position) (*Item, error) {
	it, err := s.Get(ctx, c, ref)
	if err != nil {
		return nil, err
	}
	if !c.canWrite(it.Scope) {
		return nil, forbidden("you may not reorder work in %s", it.Scope)
	}
	if c.Agent != nil {
		return nil, forbidden("agents do not reorder the backlog")
	}
	err = s.tx(ctx, func(tx DB) error {
		if err := s.lockScope(ctx, tx, it.Scope); err != nil {
			return err
		}
		return s.placeRank(ctx, tx, c, it, pos)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, c, it.ID)
}

func (s *Store) placeRank(ctx context.Context, tx DB, c Caller, it *Item, pos Position) error {
	var target int64
	switch pos.Where {
	case "top":
		lowest, err := tx.W().ItemRankEdge(it.Scope.Kind, it.Scope.ID, it.ID, false)
		if err != nil {
			return err
		}
		target = lowest - rankGap // ranks may go below zero: only their order matters
	case "bottom":
		highest, err := tx.W().ItemRankEdge(it.Scope.Kind, it.Scope.ID, it.ID, true)
		if err != nil {
			return err
		}
		target = highest + rankGap
	case "before", "after":
		oid, err := s.idOf(ctx, tx, pos.Other)
		if err != nil {
			return err
		}
		if oid == it.ID {
			return invalid("an item cannot be placed relative to itself")
		}
		var osc Scope
		orank, kind, sid, err := tx.W().ItemRankOf(oid)
		if err != nil {
			return notFound("no item " + pos.Other)
		}
		osc.Kind, osc.ID = kind, sid
		if osc != it.Scope {
			return invalid("an item is placed relative to one of the same project")
		}
		target, err = s.betweenRank(ctx, tx, it, orank, pos.Where == "before")
		if err != nil {
			return err
		}
	default:
		return invalid("where is top, bottom, before or after")
	}
	if err := tx.W().ItemSetRank(it.ID, target, ms(s.now())); err != nil {
		return err
	}
	return s.event(ctx, tx, it.ID, c.Actor, "ranked", 0, map[string]any{"where": pos.Where, "other": pos.Other})
}

// betweenRank finds a rank next to another item's: halfway to its neighbor,
// and when the two touch, after making room by moving everything above the
// gap up in one statement (the order is kept).
func (s *Store) betweenRank(ctx context.Context, tx DB, it *Item, orank int64, before bool) (int64, error) {
	has, neighbor, err := tx.W().ItemRankNeighbor(it.Scope.Kind, it.Scope.ID, it.ID, orank, before)
	if err != nil {
		return 0, err
	}
	switch {
	case has == 0 && before:
		return orank - rankGap, nil
	case has == 0:
		return orank + rankGap, nil
	}
	low, high := neighbor, orank
	if !before {
		low, high = orank, neighbor
	}
	if high-low < 2 {
		if err := tx.W().ItemRankShift(it.Scope.Kind, it.Scope.ID, it.ID, high, rankGap); err != nil {
			return 0, err
		}
		high += rankGap
	}
	return (low + high) / 2, nil
}
