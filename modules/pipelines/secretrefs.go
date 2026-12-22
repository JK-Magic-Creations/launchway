package pipelines

import (
	"context"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// This file is what the refs a pipeline names for its secrets (secret_refs) mean outside the pipeline: who may push to such a ref can use the
// secrets, so the Git part asks for the right to the default branch there too, and whoever names one is told what it covers.

const (
	// KindSecretRefsSet is the entry of how much the refs named for a pipeline's secrets covered when they were named.
	KindSecretRefsSet entry.Kind = "pipelines.secret_refs_set"
	// KindSecretRefCovered is the entry of one ref they covered then, with the commit it was at.
	KindSecretRefCovered entry.Kind = "pipelines.secret_ref_covered"

	// coveredNamed is how many of the refs a new setting covers have an entry of their own.
	coveredNamed = 10
)

func secretRefKinds() []entry.Spec {
	return []entry.Spec{{
		Kind: KindSecretRefsSet, Explain: "The refs a pipeline's secrets may be used on besides the default branch were set: how many branches and tags of its repository they covered then.",
		Fields: []entry.Field{{Name: "branches", Type: entry.FieldInt}, {Name: "tags", Type: entry.FieldInt}},
	}, {
		Kind: KindSecretRefCovered, Explain: "A ref that the refs named for a pipeline's secrets covered when they were named, and the commit it was at: the secrets go to what is on it.",
		Fields: []entry.Field{{Name: "ref", Type: entry.FieldString, Max: refBound}, {Name: "commit", Type: entry.FieldString, Max: 64}},
	}}
}

// secretRefCovers says whether a pattern of secret_refs covers the whole of a full ref name: * and ** are any run of characters within one
// part of the name, between slashes. The hand-out of the secrets and the judge of a push both ask it here, so what is protected is what is
// given.
func secretRefCovers(pattern, ref string) bool {
	ok, err := path.Match(pattern, ref)
	return err == nil && ok
}

func anySecretRefCovers(patterns []string, ref string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return secretRefCovers(p, ref) })
}

// SecretRefsAmong says, for the server's wiring, which of the full refs may be used for the secrets of a pipeline linked to the repository,
// in the unit of the caller, each with the name of the first such pipeline.
func SecretRefsAmong(ctx context.Context, u *work.Unit, repository uuid.UUID, refs []string) (map[string]string, error) {
	rows, err := pipelinesdb.New(u.Tx()).GuardedRefsOfRepository(ctx, pipelinesdb.GuardedRefsOfRepositoryParams{OrgID: u.Organization(), RepositoryID: repository})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		for _, ref := range refs {
			if _, named := out[ref]; !named && anySecretRefCovers(r.SecretRefs, ref) {
				out[ref] = r.Name
			}
		}
	}
	return out, nil
}

// SecretRefPipeline is a pipeline whose secrets may be used on more refs than the default branch of its repository.
type SecretRefPipeline struct {
	ID, Repository uuid.UUID
	Refs           []string
}

// secretRefPage is how many pipelines one read of SecretRefPipelines takes.
const secretRefPage = 1000

// SecretRefPipelines lists them all for a report of the host, in the transaction given.
func SecretRefPipelines(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]SecretRefPipeline, error) {
	var out []SecretRefPipeline
	for after := uuid.Nil; ; {
		rows, err := pipelinesdb.New(tx).ListGuardedRefPipelines(ctx, pipelinesdb.ListGuardedRefPipelinesParams{OrgID: org, After: after, PageSize: secretRefPage})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out, after = append(out, SecretRefPipeline{ID: r.ID, Repository: *r.RepositoryID, Refs: r.SecretRefs}), r.ID
		}
		if len(rows) < secretRefPage {
			return out, nil
		}
	}
}

// CredentialPipeline is a pipeline that names the credential its repository is cloned with, and since when there is one.
type CredentialPipeline struct {
	ID        uuid.UUID
	CreatedAt time.Time
}

// CredentialPipelines lists them all for a report of the host, in the transaction given.
func CredentialPipelines(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]CredentialPipeline, error) {
	var out []CredentialPipeline
	for after := uuid.Nil; ; {
		rows, err := pipelinesdb.New(tx).ListNamedClonePipelines(ctx, pipelinesdb.ListNamedClonePipelinesParams{OrgID: org, After: after, PageSize: secretRefPage})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out, after = append(out, CredentialPipeline{ID: r.ID, CreatedAt: r.CreatedAt}), r.ID
		}
		if len(rows) < secretRefPage {
			return out, nil
		}
	}
}

// CoveredRefs is what patterns cover of a repository as it is now.
type CoveredRefs struct {
	// Branches and Tags are how many they cover, and AllBranches how many there are.
	Branches, AllBranches, Tags int
	// First are the first of them, each a full ref and the commit it is at.
	First []CoveredRef
}

// CoveredRef is a ref and the commit it is at.
type CoveredRef struct{ Ref, Commit string }

// CoveredFunc reads what the refs for which covers answers true are in a repository, naming at most limit of them. The server gives it, from
// the Git part.
type CoveredFunc func(ctx context.Context, organization, repository uuid.UUID, covers func(ref string) bool, limit int) (CoveredRefs, error)

// SecretRefsCover is what the refs that were just named for a pipeline's secrets cover, for the one who named them.
type SecretRefsCover struct {
	Branches    int `json:"branches"`
	AllBranches int `json:"all_branches"`
	Tags        int `json:"tags"`
	// Note says in words what follows from it.
	Note string `json:"note"`
}

const (
	noteCovered = "Only maintainers and Owners can now make or move these refs. The secrets go to what is on them now, so look at each ref before you rely on it."
	noteEvery   = " The refs cover every branch there is: a developer can push to none of them."
)

func coverOf(c CoveredRefs) *SecretRefsCover {
	out := &SecretRefsCover{Branches: c.Branches, AllBranches: c.AllBranches, Tags: c.Tags, Note: noteCovered}
	if c.AllBranches > 0 && c.Branches == c.AllBranches {
		out.Note += noteEvery
	}
	return out
}

// setSecretRefs is the change of the refs the pipeline's secrets may be used on: a decision of its own, with a passkey of the last five
// minutes, since it widens who is given secrets. What the refs cover is read first: the entry keeps the commit each was at, because the
// secrets go to what someone pushed there before the ref was protected.
func (h *handlers) setSecretRefs(ctx context.Context, call *api.OrgCall, in SecretRefsBody) (PipelineBody, error) {
	p, err := h.asSeen(ctx, call, in.RepositoryURL)
	if err != nil {
		return PipelineBody{}, err
	}
	if err = validSecretRefs(in.Refs); err != nil {
		return PipelineBody{}, problem(err)
	}
	var cover *CoveredRefs
	if h.covered != nil && p.RepositoryID != uuid.Nil && len(in.Refs) > 0 {
		got, cerr := h.covered(ctx, call.Unit.Organization(), p.RepositoryID, func(ref string) bool { return anySecretRefCovers(in.Refs, ref) }, coveredNamed)
		if cerr != nil {
			return PipelineBody{}, api.NewError("unavailable", "The refs of the repository could not be read, so it cannot be said what would be given the secrets. Nothing was changed. Try again in a moment.").WithCause(cerr).WithRetryAfter(5)
		}
		cover = &got
	}
	changed := !slices.Equal(in.Refs, p.SecretRefs)
	if p, err = h.Update(ctx, call.Unit, p.ID, p.Version, Change{SecretRefs: &in.Refs, Proof: fresh(call)}); err != nil {
		return PipelineBody{}, problem(err)
	}
	call.SetETag(etagOf(p))
	out := pipelineBody(call, p)
	if cover == nil {
		return out, nil
	}
	out.SecretRefsCover = coverOf(*cover)
	if !changed {
		return out, nil
	}
	return out, recordCovered(ctx, call.Unit, p.ID, *cover)
}

// recordCovered records how much the refs named cover, and the first of them with their commits.
func recordCovered(ctx context.Context, u *work.Unit, pipeline uuid.UUID, cover CoveredRefs) error {
	err := u.Record(ctx, entry.Entry{Kind: KindSecretRefsSet, Target: target(pipeline), Facts: map[string]any{"branches": int64(cover.Branches), "tags": int64(cover.Tags)}})
	for _, r := range cover.First {
		if err != nil {
			return err
		}
		ref := r.Ref
		if len(ref) > refBound {
			ref = strings.ToValidUTF8(ref[:refBound], "")
		}
		err = u.Record(ctx, entry.Entry{Kind: KindSecretRefCovered, Target: target(pipeline), Facts: map[string]any{"ref": ref, "commit": r.Commit}})
	}
	return err
}
