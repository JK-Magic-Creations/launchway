package api

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// RecordApart is the function that records one entry in an Organization's ledger, in a transaction of its own and in the name of the
// system (a job's), for work of the kernel that changed nothing, or whose own transaction ended with an error and took its entries
// with it: the refusal of an edge of the software graph that has had too many spans is one. The operation names the call the entry
// is recorded under. An Organization that is being deleted takes no entry (tenancy.ErrGone).
func RecordApart(cell *admin.Cell, rec entry.Recorder) func(ctx context.Context, org uuid.UUID, operation string, e entry.Entry) error {
	return func(ctx context.Context, org uuid.UUID, operation string, e entry.Entry) error {
		o, err := cell.GetByID(ctx, org)
		if err != nil {
			return err
		}
		caller := door.Caller{Actor: entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob}, Call: entry.Call{Operation: operation, Request: uuid.NewString()}}
		return door.Record(ctx, admin.OrgScope(o), rec, caller, e)
	}
}
