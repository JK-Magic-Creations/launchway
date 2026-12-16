package pipelines_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/pipelines/pipelinesdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

func TestTheWallSuitePassesThePipelinesModule(t *testing.T) {
	man := pipelines.Module{}.Manifest()
	wall.Run(t, wall.Module[pipelinesdb.Queries]{
		Name:       man.Name,
		Migrations: wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir},
		New:        func(tx tenancy.Tx) *pipelinesdb.Queries { return pipelinesdb.New(tx) },
		Calls:      pipelinesdbcalls.Calls(),
		Seed: func(ctx context.Context, q *pipelinesdb.Queries, org uuid.UUID, tag string) error {
			if _, err := q.ReserveSlot(ctx, pipelinesdb.ReserveSlotParams{OrgID: org, ID: uuid.New(), Most: 100}); err != nil {
				return err
			}
			for _, name := range []string{tag + "-one", tag + "-two"} {
				if _, err := q.CreatePipeline(ctx, pipelinesdb.CreatePipelineParams{
					OrgID: org, ID: uuid.New(), Name: name, NameKey: []byte(name), RepositoryUrl: "https://git.example.com/" + name + ".git",
					DefaultBranch: "main", DefinitionPath: ".launchway/pipeline.yaml", Settings: []byte("{}"),
				}); err != nil {
					return err
				}
			}
			return nil
		},
		Tune: func(_ string, params any) {
			// The values the table's checks hold a row to; the suite's own values are not ones a pipeline can have.
			switch p := params.(type) {
			case *pipelinesdb.CreatePipelineParams:
				p.Name, p.NameKey, p.RepositoryUrl = "tuned", []byte("tuned"), "https://git.example.com/tuned.git"
				p.CredentialStore, p.CredentialKey, p.CredentialField = nil, nil, nil
				p.DefaultBranch, p.DefinitionPath, p.Settings = "main", ".launchway/pipeline.yaml", []byte("{}")
			case *pipelinesdb.UpdatePipelineParams:
				p.RepositoryUrl, p.DefaultBranch, p.DefinitionPath, p.Settings = "https://git.example.com/tuned.git", "main", ".launchway/pipeline.yaml", []byte("{}")
				p.CredentialStore, p.CredentialKey, p.CredentialField = nil, nil, nil
			}
		},
	})
}
