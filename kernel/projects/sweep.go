package projects

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Sweep is how far a look at every Organization of the cell has come (Resweep for each): the build of the server that looks, the
// Organization it has come to, whether it went through all of them, whether one of them failed, when this look began and when a
// server of the build last showed it was there.
type Sweep struct {
	Build           string
	After           uuid.UUID
	Done, Failed    bool
	BeganAt, SeenAt time.Time
}

// LockSweep reads the look of a name in a transaction of the cell and holds it until the transaction ends; found is false when
// none was ever saved.
func (*Service) LockSweep(ctx context.Context, tx tenancy.Tx, name string) (sw Sweep, found bool, err error) {
	row, err := projectsdb.New(tx).LockSweep(ctx, name)
	switch {
	case tenancy.IsNoRows(err):
		return Sweep{}, false, nil
	case err != nil:
		return Sweep{}, false, err
	}
	return Sweep{Build: row.Build, After: row.AfterID, Done: row.IsDone, Failed: row.HasFailed, BeganAt: row.BeganAt, SeenAt: row.SeenAt}, true, nil
}

// SaveSweep writes the look of a name in a transaction of the cell.
func (*Service) SaveSweep(ctx context.Context, tx tenancy.Tx, name string, sw Sweep) error {
	return projectsdb.New(tx).SaveSweep(ctx, projectsdb.SaveSweepParams{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(name)), Name: name, Build: sw.Build, AfterID: sw.After, IsDone: sw.Done, HasFailed: sw.Failed, BeganAt: sw.BeganAt, SeenAt: sw.SeenAt})
}

// A look that could not be made of an Organization (it was suspended) is owed: one record for it, under the look's name, holds
// until the look is made. A name ends in a slash and the Organization's id, so the records of one look are one range of names.

func owedName(name string, org uuid.UUID) string { return name + "/" + org.String() }

// Owe records that the look of a name is owed to an Organization.
func (s *Service) Owe(ctx context.Context, tx tenancy.Tx, name string, org uuid.UUID, build string, now time.Time) error {
	return s.SaveSweep(ctx, tx, owedName(name, org), Sweep{Build: build, After: org, BeganAt: now, SeenAt: now})
}

// Owed returns the Organizations a look of a name is owed, after one (uuid.Nil is the start), at most limit, in the order of
// their ids.
func (*Service) Owed(ctx context.Context, tx tenancy.Tx, name string, after uuid.UUID, limit int32) ([]uuid.UUID, error) {
	rows, err := projectsdb.New(tx).ListWaitingSweeps(ctx, projectsdb.ListWaitingSweepsParams{FromName: owedName(name, after), ToName: name + "0", RowLimit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.AfterID)
	}
	return out, nil
}

// Paid removes the record that a look is owed.
func (*Service) Paid(ctx context.Context, tx tenancy.Tx, name string, org uuid.UUID) error {
	return projectsdb.New(tx).DeleteSweep(ctx, owedName(name, org))
}
