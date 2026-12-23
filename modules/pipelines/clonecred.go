package pipelines

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A Station reads a repository this installation hosts with a credential made for the item it holds: the kernel's read credential of an
// item (stations.Units.MintReadIn). It reads that one repository over HTTPS and nothing else, never pushes, is bound to the Station that
// holds the item and ends with the item's lease. It is stored nowhere: it is in the answer of the held read and nowhere else.

// KindCloneCredential is the entry of a run-only clone credential given to a Station. It names the item, never the credential.
const KindCloneCredential entry.Kind = "pipelines.clone_credential_issued"

func cloneKinds() []entry.Spec {
	return []entry.Spec{{
		Kind: KindCloneCredential, Explain: "A Station that holds a plan or step item of a Flight was given a credential that reads the Flight's repository while it holds the item, and nothing else. For a read of the file without a Flight it names the read.",
		Fields: []entry.Field{
			{Name: "flight", Type: entry.FieldUUID}, {Name: "read", Type: entry.FieldUUID}, {Name: "repository", Type: entry.FieldUUID}, {Name: "item", Type: entry.FieldUUID}, {Name: "station", Type: entry.FieldUUID},
		},
	}}
}

// wantsCloneToken says whether the Station is given the run's own credential: the pipeline names no credential of its own, and it reads a
// repository this installation hosts, which is one it is linked to, at the repository's own address. gitDefault is what linkAndGrants said
// of the link, empty for every other case, so that a credential is never sent to an address that may name another repository.
//
// A Flight for a pull request always has the run's own, and never the one the pipeline names (cloneCredential).
func wantsCloneToken(pr pipelinesdb.PipelinesPipeline, fl pipelinesdb.PipelinesFlight, gitDefault string) bool {
	_, named := cloneCredential(pr, fl)
	return !named && pr.RepositoryID != nil && gitDefault != ""
}

// cloneCredential is the credential the pipeline names to clone with, for a Flight that may have it. One for a pull request may not: it runs what
// nobody has agreed to, and that credential may reach further than the repository. Pull requests are of hosted repositories, which the run's own
// credential reads.
func cloneCredential(pr pipelinesdb.PipelinesPipeline, fl pipelinesdb.PipelinesFlight) (keys.SecretRef, bool) {
	if isForPull(fl) {
		return keys.SecretRef{}, false
	}
	return namedCredential(pr)
}

// cloneFor is the item a Station holds, and the Flight or the read of the file it is for.
type cloneFor struct {
	item         uuid.UUID
	fence        int64
	flight, read uuid.UUID
}

// cloneToken gives the Station that holds the item under the fence the run-only credential of the repository, and records that it did.
func (f *Flights) cloneToken(ctx context.Context, u *work.Unit, what cloneFor, repository uuid.UUID) (string, error) {
	station := u.Actor().Ref
	cred, err := f.units.MintReadIn(ctx, u, station, what.item, what.fence, repository)
	if err != nil {
		return "", err
	}
	target, facts := flightTarget(what.flight), map[string]any{"repository": repository, "item": what.item, "station": station}
	if what.flight != uuid.Nil {
		facts["flight"] = what.flight
	} else {
		target, facts["read"] = fileReadTarget(what.read), what.read
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindCloneCredential, Target: target, Facts: facts}); err != nil {
		return "", err
	}
	return cred.Text, nil
}
