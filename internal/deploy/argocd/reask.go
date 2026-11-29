package argocd

import (
	"context"
	"errors"
)

// reask is what requestSync asks of the controller about the commit it wrote: one normal refresh at once, then,
// while the application has not shown the commit, a hard one with the pause and bound of refresh.go, saying once
// what it did or why it could not.
type reask struct {
	a        *Agent
	cl       *Cluster
	ok       bool // sync.refresh allows asking and the credentials may
	key, app string
	commit   string
	said     bool
	log      func(string, ...any)
}

func (r *reask) first(ctx context.Context) {
	if !r.ok {
		return
	}
	if err := r.cl.Refresh(ctx, r.app); err != nil {
		r.log("Could not ask Argo CD to refresh %s (%v); it will notice the commit at its next poll", r.app, err)
	}
}

func (r *reask) again(ctx context.Context, seen bool) {
	if seen || !r.ok {
		return
	}
	n, denied, err := r.a.refresh.try(ctx, r.cl, r.key, r.app, r.a.refreshFirst())
	switch {
	case r.said:
	case denied || err != nil:
		r.said = true
		r.log("Could not ask Argo CD to refresh %s (%v); it will notice the commit at its next poll. To ask now: %s", r.app, errors.Join(err), howToRefresh(r.app))
	case n == 1:
		r.said = true
		r.log("Asked Argo CD to re-read the repository for %s; it is asked again, with a growing pause, until it shows commit %s", r.app, short(r.commit))
	}
}
