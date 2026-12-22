package pipelines

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// SecretsReach says which of the full refs of a repository have runs that a granted secret can reach, by the rule the steps are given their
// secrets by (mayUseSecretsOn and the grants). The Git part asks it, through the server's wiring, in the unit of its caller, with the default
// branch it holds. What can be brought back without a new decision counts as there: a pipeline that is archived or in the trash, one whose
// address is not its repository's own at the moment, and a grant to the repository that no pipeline of it uses yet.
func SecretsReach(ctx context.Context, u *work.Unit, repository uuid.UUID, defaultBranch string, refs []string) (map[string]bool, error) {
	q := pipelinesdb.New(u.Tx())
	rows, err := q.GrantsAround(ctx, pipelinesdb.GrantsAroundParams{OrgID: u.Organization(), RepositoryID: repository})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	pipes, err := q.PipelinesOfRepository(ctx, pipelinesdb.PipelinesOfRepositoryParams{OrgID: u.Organization(), RepositoryID: repository})
	if err != nil {
		return nil, err
	}
	var given []pipelinesdb.PipelinesPipeline
	for _, r := range rows {
		g := grantOf(r)
		if g.TargetKind == GrantToRepository {
			given = append(given, pipelinesdb.PipelinesPipeline{RepositoryID: &repository}) // whichever pipeline comes to be linked
		}
		given = append(given, slices.DeleteFunc(slices.Clone(pipes), func(pr pipelinesdb.PipelinesPipeline) bool { return !g.reaches(pr) })...)
	}
	out := map[string]bool{}
	for _, ref := range refs {
		if slices.ContainsFunc(given, func(pr pipelinesdb.PipelinesPipeline) bool { return mayUseSecretsOn(pr, defaultBranch, ref) }) {
			out[ref] = true
		}
	}
	return out, nil
}
