package operate

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// asJob is the context a job's handler runs in. Nobody is acting as a person: the system acts by way of a job, and the job stands
// for the request, its kind as the operation and its id as the request id. So an entry the handler records (through an
// entry.Recorder) says which job made it, and a handler cannot be taken for a person or write in one's name.
func asJob(ctx context.Context, kind string, id JobID) context.Context {
	ctx = entry.WithActor(ctx, entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
	return entry.WithCall(ctx, entry.Call{Operation: kind, Method: entry.ViaJob, Request: id.String()})
}
