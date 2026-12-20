package inventory_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/inventory/inventorydbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

func TestTheWallSuitePassesTheInventoryModule(t *testing.T) {
	man := inventory.Module{}.Manifest()
	wall.Run(t, wall.Module[inventorydb.Queries]{
		Name:       man.Name,
		Migrations: wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir},
		New:        func(tx tenancy.Tx) *inventorydb.Queries { return inventorydb.New(tx) },
		Calls:      inventorydbcalls.Calls(),
		Seed: func(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, tag string) error {
			product := uuid.New()
			if _, err := q.CreateProduct(ctx, inventorydb.CreateProductParams{OrgID: org, ID: product, Name: tag, Slug: "p-" + uuid.NewString()[:8], Source: "manual"}); err != nil {
				return err
			}
			project := uuid.New()
			if _, err := q.InsertFacts(ctx, inventorydb.InsertFactsParams{OrgID: org, ID: project, ProductID: &product, Links: []byte("[]"), Source: "manual"}); err != nil {
				return err
			}
			if err := q.InsertTags(ctx, inventorydb.InsertTagsParams{OrgID: org, ProjectID: project, Ids: []uuid.UUID{uuid.New()}, Tags: []string{"seed"}}); err != nil {
				return err
			}
			_, err := q.InsertStar(ctx, inventorydb.InsertStarParams{OrgID: org, ID: uuid.New(), MemberID: uuid.New(), ProjectID: project})
			return err
		},
		Tune: func(_ string, params any) {
			// The values the tables' checks hold a row to; the suite's own values are not ones a row can have.
			switch p := params.(type) {
			case *inventorydb.CreateProductParams:
				p.Slug, p.Source, p.Importance = "tuned-"+p.ID.String()[:8], "manual", nil
			case *inventorydb.UpdateProductParams:
				p.Source, p.Importance = "manual", nil
			case *inventorydb.InsertFactsParams:
				p.Links, p.Source, p.Importance, p.ProductID = []byte("[]"), "manual", nil, nil
			case *inventorydb.UpdateFactsParams:
				p.Links, p.Source, p.Importance, p.ProductID = []byte("[]"), "manual", nil, nil
			case *inventorydb.InsertTagsParams:
				p.Tags, p.Ids = []string{"tuned"}, []uuid.UUID{p.ProjectID}
			}
		},
	})
}
