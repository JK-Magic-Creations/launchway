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
			if _, err := q.InsertFacts(ctx, inventorydb.InsertFactsParams{OrgID: org, ID: project, ProductID: &product, Links: []byte("[]"), Path: []byte("seed"), Source: "manual"}); err != nil {
				return err
			}
			if err := q.InsertTags(ctx, inventorydb.InsertTagsParams{OrgID: org, ProjectID: project, Path: []byte("seed"), Ids: []uuid.UUID{uuid.New()}, Tags: []string{"seed"}}); err != nil {
				return err
			}
			if _, err := q.InsertStar(ctx, inventorydb.InsertStarParams{OrgID: org, ID: uuid.New(), MemberID: uuid.New(), ProjectID: project, Path: []byte("seed")}); err != nil {
				return err
			}
			if err := q.InsertTerms(ctx, inventorydb.InsertTermsParams{OrgID: org, ProjectID: project, Path: []byte("seed"), Ids: []uuid.UUID{uuid.New()}, Terms: []string{"seed"}}); err != nil {
				return err
			}
			return seedExtras(ctx, q, org, project, tag)
		},
		Tune: tuneInventory,
	})
}

// schemeID and definitionID are the ids of the scheme and the field the seed writes for an Organization, so a statement that names
// them has a row to point at.
func schemeID(org uuid.UUID) uuid.UUID     { return uuid.NewSHA1(org, []byte("scheme")) }
func definitionID(org uuid.UUID) uuid.UUID { return uuid.NewSHA1(org, []byte("definition")) }

// seedExtras writes, for an Organization, a scheme and a custom field if it has none yet, and an identifier and a value on a Project
// that carry the tag, and the names of a level.
func seedExtras(ctx context.Context, q *inventorydb.Queries, org, subject uuid.UUID, tag string) error {
	if _, err := q.GetSchemeByKey(ctx, inventorydb.GetSchemeByKeyParams{OrgID: org, Key: "seed"}); tenancy.IsNoRows(err) {
		if _, err = q.InsertScheme(ctx, inventorydb.InsertSchemeParams{OrgID: org, ID: schemeID(org), Key: "seed", Label: "Seed", IsUnique: true, Levels: []string{"project"}, RequiredLevels: []string{}}); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if _, err := q.GetFieldDefinition(ctx, inventorydb.GetFieldDefinitionParams{OrgID: org, Level: "project", Key: "seed"}); tenancy.IsNoRows(err) {
		if _, err = q.InsertFieldDefinition(ctx, inventorydb.InsertFieldDefinitionParams{OrgID: org, ID: definitionID(org), Level: "project", Key: "seed", Label: "Seed", Type: "text", Choices: []string{}, EditableBy: "manager"}); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if err := q.InsertIdentifier(ctx, inventorydb.InsertIdentifierParams{OrgID: org, ID: uuid.New(), Level: "project", SubjectID: subject, SchemeID: schemeID(org), Path: []byte("seed"), Value: "seed-" + tag, IsUnique: true}); err != nil {
		return err
	}
	if _, err := q.SetFieldValue(ctx, inventorydb.SetFieldValueParams{OrgID: org, ID: uuid.New(), DefinitionID: definitionID(org), Level: "project", SubjectID: subject, Path: []byte("seed"), Value: "seed"}); err != nil {
		return err
	}
	_, err := q.SetLevelName(ctx, inventorydb.SetLevelNameParams{OrgID: org, ID: uuid.New(), Level: "product", Singular: "Seed", Plural: "Seeds"})
	return err
}

func tuneInventory(_ string, params any) {
	// The values the tables' checks hold a row to; the suite's own values are not ones a row can have.
	// A path is bytes the database keeps as they are; the suite's own values may be none, which the column does not take.
	tunePath := func(path *[]byte) { *path = []byte("tuned") }
	switch p := params.(type) {
	case *inventorydb.CreateProductParams:
		p.Slug, p.Source, p.Importance = "tuned-"+p.ID.String()[:8], "manual", nil
	case *inventorydb.UpdateProductParams:
		p.Source, p.Importance = "manual", nil
	case *inventorydb.InsertFactsParams:
		p.Links, p.Source, p.Importance, p.ProductID = []byte("[]"), "manual", nil, nil
		tunePath(&p.Path)
	case *inventorydb.UpdateFactsParams:
		p.Links, p.Source, p.Importance, p.ProductID = []byte("[]"), "manual", nil, nil
		tunePath(&p.Path)
	case *inventorydb.InsertTagsParams:
		p.Tags, p.Ids = []string{"tuned"}, []uuid.UUID{p.ProjectID}
		tunePath(&p.Path)
	case *inventorydb.InsertTermsParams:
		p.Terms, p.Ids = []string{"tuned"}, []uuid.UUID{p.ProjectID}
		tunePath(&p.Path)
	case *inventorydb.InsertSchemeParams:
		p.Key, p.Levels, p.RequiredLevels, p.Pattern = "tuned", []string{"project"}, []string{}, nil
	case *inventorydb.InsertIdentifierParams:
		p.Level, p.SchemeID, p.Value = "project", schemeID(p.OrgID), "tuned"
		tunePath(&p.Path)
	case *inventorydb.InsertFieldDefinitionParams:
		p.Level, p.Key, p.Type, p.Choices, p.EditableBy = "project", "tuned", "text", []string{}, "manager"
	case *inventorydb.SetFieldValueParams:
		p.Level, p.DefinitionID, p.Value = "project", definitionID(p.OrgID), "tuned"
		tunePath(&p.Path)
	case *inventorydb.InsertStarParams:
		tunePath(&p.Path)
	case *inventorydb.SetLevelNameParams:
		p.Level, p.Singular, p.Plural = "product", "Tuned", "Tuneds"
	}
}
