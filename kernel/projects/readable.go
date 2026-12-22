package projects

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// readPermissions are the permissions that reading the declared kinds of resource takes, each once, in order.
func (s *Service) readPermissions() []string {
	var out []string
	for _, p := range s.reads {
		out = append(out, p)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// readable says whether the caller may read a resource of the kind (full).
func (s *Service) readable(call *api.PartCall, kind string) bool {
	p := s.reads[kind]
	return p == "" || api.Holds(call.Call, p)
}

// heldFor is Held of the kinds the caller may read: the others are left out before the page is taken, as if the Project held none.
func (s *Service) heldFor(ctx context.Context, call *api.PartCall, project uuid.UUID, kind, afterKind string, after uuid.UUID, limit int, withPrivate bool) ([]Resource, error) {
	hidden := false
	for k := range s.reads {
		hidden = hidden || !s.readable(call, k)
	}
	switch {
	case kind != "" && !s.readable(call, kind):
		return nil, nil
	case kind != "" || !hidden:
		return s.Held(ctx, call.Tx, call.Scope, project, kind, afterKind, after, limit, withPrivate)
	}
	// One walk for each kind that may be read, so that the resources of the others are never read, however many they are.
	var out []Resource
	for _, k := range s.Kinds() {
		if len(out) >= limit || k < afterKind || !s.readable(call, k) {
			continue
		}
		from := uuid.Nil
		if k == afterKind {
			from = after
		}
		rows, err := s.Held(ctx, call.Tx, call.Scope, project, k, "", from, limit-len(out), withPrivate)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// alsoHolds is api.AlsoHolds of permissions that may be none.
func alsoHolds(r *api.Registry, operation string, permissions []string) error {
	if len(permissions) == 0 {
		return nil
	}
	return api.AlsoHolds(r, operation, permissions...)
}
