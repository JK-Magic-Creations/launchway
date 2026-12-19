package migcheck

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

const sealedBase = `CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    w_sealed bytea,
    note text,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT t_w_sealed_check CHECK (octet_length(w_sealed) >= 62 AND get_byte(w_sealed, 0) = 1)
);

SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=secret; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.w_sealed IS 'class=%s';
COMMENT ON COLUMN probe.t.note IS 'class=operational';
`

func sealedMigrations(t *testing.T, class string) []data.Migration {
	t.Helper()
	tree := testlib.WriteTree(t, map[string]string{"migrations/0001_base.sql": fmt.Sprintf(sealedBase, class)})
	files, err := data.Load(data.Source{Name: "probe", FS: os.DirFS(tree)})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestADeclaredSealedColumnTheMigrationsHoldAsASealedSecretPasses(t *testing.T) {
	files := sealedMigrations(t, "secret; enc=sealed")
	if got := CheckSealedDeclarations(files, []SealedDeclared{{"probe", "probe.t", "w_sealed"}}); len(got) != 0 {
		t.Fatalf("findings: %v", got)
	}
}

func TestADeclaredSealedColumnTheMigrationsDoNotKnowFailsTheGate(t *testing.T) {
	files := sealedMigrations(t, "secret; enc=sealed")
	for name, d := range map[string]SealedDeclared{
		"no such table":  {"probe", "probe.nothing", "w_sealed"},
		"no such column": {"probe", "probe.t", "nothing_sealed"},
		"clear column":   {"probe", "probe.t", "note"},
	} {
		got := CheckSealedDeclarations(files, []SealedDeclared{d})
		if len(got) != 1 || got[0].Rule != RuleSealedDeclared {
			t.Errorf("%s: findings %v, want one of %s", name, got, RuleSealedDeclared)
		}
	}
}

func TestADeclaredSealedColumnOfAnotherClassFailsTheGate(t *testing.T) {
	files := sealedMigrations(t, "personal; enc=sealed; purpose=test; retention=1y")
	got := CheckSealedDeclarations(files, []SealedDeclared{{"probe", "probe.t", "w_sealed"}})
	if !slices.ContainsFunc(got, func(f Finding) bool { return f.Rule == RuleSealedDeclared }) {
		t.Fatalf("a sealed personal column was accepted as a module's sealed secret: %v", got)
	}
}
