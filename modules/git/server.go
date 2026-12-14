package git

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// RunBy says who runs a Git server.
type RunBy string

// Who runs a Git server.
const (
	// RunByPlatform is a Git server the platform runs: the default one of every Organization.
	RunByPlatform RunBy = "platform"
	// RunByCustomer is a Git server the customer runs on its own side and registers with the Organization.
	RunByCustomer RunBy = "customer"
)

// ServerState says whether a Git server can hold repositories.
type ServerState string

// The states of a Git server.
const (
	// ServerPending is a Git server registered and not yet connected: no repository is made on it.
	ServerPending ServerState = "pending"
	// ServerReady is a Git server that holds repositories.
	ServerReady ServerState = "ready"
)

// DefaultServerName is the name of the default Git server of an Organization.
const DefaultServerName = "default"

// Server is a Git server of an Organization: the server that holds the data of its repositories and serves clone and push.
type Server struct {
	ID        uuid.UUID
	Name      string
	RunBy     RunBy
	State     ServerState
	Default   bool
	CreatedAt time.Time
}

func serverOf(s gitdb.GitServer) Server {
	return Server{ID: s.ID, Name: s.Name, RunBy: RunBy(s.RunBy), State: ServerState(s.State), Default: s.IsDefault, CreatedAt: s.CreatedAt}
}

func serverTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetServer, ID: id} }

// RegisterServer registers a Git server the customer runs, under a name unique in the Organization in any case, and records it.
// It waits, pending, until it connects.
func (h *Hosting) RegisterServer(ctx context.Context, u *work.Unit, name string) (Server, error) {
	if err := h.ValidName(name); err != nil {
		return Server{}, invalid(err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Server{}, err
	}
	row, err := gitdb.New(u.Tx()).CreateServer(ctx, gitdb.CreateServerParams{
		OrgID: u.Organization(), ID: id, Name: name, NameKey: nameKey(name), RunBy: string(RunByCustomer), State: string(ServerPending),
	})
	if err != nil {
		return Server{}, taken(err, "")
	}
	s := serverOf(row)
	return s, recordServer(ctx, u, s)
}

func recordServer(ctx context.Context, u *work.Unit, s Server) error {
	return u.Record(ctx, entry.Entry{Kind: KindServerRegistered, Target: serverTarget(s.ID), Facts: map[string]any{
		"name": s.Name, "run_by": string(s.RunBy), "state": string(s.State), "default": s.Default,
	}})
}

// Servers is a page of the Git servers of the unit's Organization, in the order of their ids, after the cursor.
func (h *Hosting) Servers(ctx context.Context, u *work.Unit, after uuid.UUID, size int32) ([]Server, error) {
	rows, err := gitdb.New(u.Tx()).ListServers(ctx, gitdb.ListServersParams{OrgID: u.Organization(), After: after, Size: size})
	if err != nil {
		return nil, err
	}
	out := make([]Server, len(rows))
	for i, r := range rows {
		out[i] = serverOf(r)
	}
	return out, nil
}

// holder is the Git server a new repository is made on: the one named, which must be the Organization's and ready, or, for
// none, the Organization's default, made and recorded with its first repository.
func holder(ctx context.Context, u *work.Unit, q *gitdb.Queries, id uuid.UUID) (Server, error) {
	if id == uuid.Nil {
		return defaultServer(ctx, u, q)
	}
	row, err := q.ServerByID(ctx, gitdb.ServerByIDParams{OrgID: u.Organization(), ID: id})
	switch {
	case tenancy.IsNoRows(err):
		return Server{}, refuse(ErrInvalid, fmt.Sprintf("there is no Git server %s in the Organization", id))
	case err != nil:
		return Server{}, err
	case ServerState(row.State) != ServerReady:
		return Server{}, refuse(ErrNotAvailable, fmt.Sprintf("the Git server %q is not ready: it holds repositories once it connects", row.Name))
	}
	return serverOf(row), nil
}

func defaultServer(ctx context.Context, u *work.Unit, q *gitdb.Queries) (Server, error) {
	org := u.Organization()
	row, err := q.DefaultServer(ctx, org)
	if err == nil {
		return serverOf(row), nil
	}
	if !tenancy.IsNoRows(err) {
		return Server{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Server{}, err
	}
	row, err = q.CreateDefaultServer(ctx, gitdb.CreateDefaultServerParams{OrgID: org, ID: id, Name: DefaultServerName, NameKey: nameKey(DefaultServerName)})
	if tenancy.IsNoRows(err) {
		// Another writer made it first.
		row, err = q.DefaultServer(ctx, org)
		if err != nil {
			return Server{}, err
		}
		return serverOf(row), nil
	}
	if err != nil {
		return Server{}, err
	}
	s := serverOf(row)
	return s, recordServer(ctx, u, s)
}
