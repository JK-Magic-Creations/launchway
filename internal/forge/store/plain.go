package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/forge"
)

// PlainConnectionName is the connection every watched project belongs to: the
// plain Git provider, today's watcher of a Git address.
const PlainConnectionName = "plain-git"

// Project is what the store needs to know of a watched project.
type Project struct {
	Name          string
	URL           string
	DefaultBranch string
}

// SyncPlain makes sure the plain connection exists and that every project is
// a repository on it, creating or updating rows. It never deletes: a project
// that left the configuration keeps its row (its history of events matters),
// and nothing about how the project is watched changes. It is safe to run
// at every start-up, and on several servers at once.
func (s *Store) SyncPlain(ctx context.Context, projects []Project) (forge.Connection, error) {
	conn, _, err := s.SyncPlainReport(ctx, projects)
	return conn, err
}

// SyncPlainReport is SyncPlain that tells which projects it could not fully record: one whose SSH address is not
// acceptable is recorded without it, one that cannot be recorded at all is left out, and each is named in problems. One
// project's address never stops the others from being recorded.
func (s *Store) SyncPlainReport(ctx context.Context, projects []Project) (conn forge.Connection, problems []error, err error) {
	conn, err = s.ConnectionByName(ctx, PlainConnectionName)
	if errors.Is(err, ErrNotFound) {
		conn, err = s.CreateConnection(ctx, forge.Connection{Name: PlainConnectionName, Kind: forge.KindPlain, Events: forge.EventsPolling, Enabled: true}, "startup")
		if errors.Is(err, ErrExists) { // another server did it first
			conn, err = s.ConnectionByName(ctx, PlainConnectionName)
		}
	}
	if err != nil {
		return conn, nil, fmt.Errorf("the plain Git connection: %w", err)
	}
	for _, p := range projects {
		https, ssh := CleanAddress(p.URL)
		put := func(clone forge.CloneAddresses) error {
			_, err := s.PutRepository(ctx, forge.Repository{
				Connection: conn.ID, Name: p.Name, Path: p.Name, DefaultBranch: p.DefaultBranch,
				Visibility: forge.Private, Clone: clone,
			}, p.Name)
			return err
		}
		err := put(forge.CloneAddresses{HTTPS: https, SSH: ssh})
		if errors.Is(err, forge.ErrInvalid) && ssh != "" {
			problems = append(problems, fmt.Errorf("the SSH address of project %s is not recorded: %w", p.Name, err))
			err = put(forge.CloneAddresses{HTTPS: https})
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("the repository of project %s is not recorded: %w", p.Name, err))
		}
	}
	return conn, problems, nil
}
