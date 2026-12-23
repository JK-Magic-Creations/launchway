package pipelines

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// SecretsReach says which of the full refs of a repository the secrets of a pipeline may be used on, each with the name of the first such
// pipeline (usable), and which of them a secret that is granted now reaches (granted), by the rule the steps are given their secrets by
// (mayUseSecretsOn and the grants). The Git part asks it, through the server's wiring, in the unit of its caller, with the default branch it
// holds. What can be brought back without a new decision counts: a pipeline that is archived or in the trash, one whose address is not its
// repository's own at the moment, and a grant to the repository that no pipeline of it uses yet.
func SecretsReach(ctx context.Context, u *work.Unit, repository uuid.UUID, defaultBranch string, refs []string) (usable map[string]string, granted map[string]bool, err error) {
	q := pipelinesdb.New(u.Tx())
	pipes, err := q.PipelinesOfRepository(ctx, pipelinesdb.PipelinesOfRepositoryParams{OrgID: u.Organization(), RepositoryID: repository})
	if err != nil {
		return nil, nil, err
	}
	rows, err := q.GrantsAround(ctx, pipelinesdb.GrantsAroundParams{OrgID: u.Organization(), RepositoryID: repository})
	if err != nil {
		return nil, nil, err
	}
	var given []pipelinesdb.PipelinesPipeline
	for _, r := range rows {
		g := grantOf(r)
		if g.TargetKind == GrantToRepository {
			given = append(given, pipelinesdb.PipelinesPipeline{RepositoryID: &repository}) // whichever pipeline comes to be linked
		}
		given = append(given, slices.DeleteFunc(slices.Clone(pipes), func(pr pipelinesdb.PipelinesPipeline) bool { return !g.reaches(pr) })...)
	}
	usable, granted = map[string]string{}, map[string]bool{}
	for _, ref := range refs {
		on := func(pr pipelinesdb.PipelinesPipeline) bool { return mayUseSecretsOn(pr, defaultBranch, ref) }
		if i := slices.IndexFunc(pipes, on); i >= 0 {
			usable[ref] = pipes[i].Name
		}
		if slices.ContainsFunc(given, on) {
			granted[ref] = true
		}
	}
	return usable, granted, nil
}
