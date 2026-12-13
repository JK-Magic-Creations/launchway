package work_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work/internal/workdb"
)

// The digest the check at commit is held to is the one of the trigger the kernel's migrations give every table behind the wall
// that holds rows, as a freshly migrated database prints it: a change to the migration that is not carried to the digest fails
// here, before the start-up check refuses every database.
func TestTheDigestOfTheCheckAtCommitIsTheMigratedOne(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "acme")
	seen := 0
	err := wall.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		tables, err := workdb.New(tx).WallState(ctx)
		for _, table := range tables {
			for _, trigger := range table.Triggers {
				printed, _ := strings.CutPrefix(trigger, "O ")
				if !strings.HasPrefix(printed, "CREATE CONSTRAINT TRIGGER unit_commit ") {
					continue
				}
				seen++
				want := tenancy.WallTriggers(table.Name, table.Root, true)[0]
				if got := tenancy.TriggerDigest(printed, table.Name, table.Root); want.Name != "unit_commit" || got != want.Digest {
					t.Errorf("%s: the migrated check at commit has digest %s, the kernel holds %s to %s", table.Name, got, want.Name, want.Digest)
				}
			}
		}
		return err
	})
	if err != nil || seen == 0 {
		t.Fatalf("%d checks at commit read: %v", seen, err)
	}
}
