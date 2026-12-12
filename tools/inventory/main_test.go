package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// repository is a copy of the files the tool reads, in a directory the test works in: the rules, the stores and one module.
func repository(t *testing.T, migration string) {
	t.Helper()
	root := testlib.Root(t)
	rules, err := os.ReadFile(root + "/quality/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := testlib.WriteTree(t, map[string]string{
		"quality/rules.json":                  string(rules),
		"quality/stores.json":                 `{"kinds":[{"name":"logs","class":"customer-content","encryption":"envelope-per-organization","key_custody":"customer-capable","reason":"build logs"}]}`,
		"modules/probe/migrations/0001_t.sql": migration,
		"docs/reference/.keep":                "",
	})
	t.Chdir(dir)
}

const good = `CREATE TABLE probe.t (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    w_sealed bytea,
    CONSTRAINT t_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT t_w_sealed_check CHECK (octet_length(w_sealed) >= 62 AND get_byte(w_sealed, 0) = 1)
);
SELECT kernel.wall('probe.t');
COMMENT ON TABLE probe.t IS 'class=personal; about=a test table';
COMMENT ON COLUMN probe.t.org_id IS 'class=operational';
COMMENT ON COLUMN probe.t.id IS 'class=operational';
COMMENT ON COLUMN probe.t.w_sealed IS 'class=personal; enc=sealed; purpose=signing in; retention=30d';
`

func runTool(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestThePageIsWrittenFromTheDeclarationsAndThenChecked(t *testing.T) {
	repository(t, good)
	if code, _, errOut := runTool("-check"); code != 1 || !strings.Contains(errOut, "missing") {
		t.Fatalf("a page that was never written: %d %q", code, errOut)
	}
	if code, out, errOut := runTool(); code != 0 || !strings.Contains(out, "wrote") {
		t.Fatalf("write: %d %q %q", code, out, errOut)
	}
	page, err := os.ReadFile("docs/reference/data-inventory.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| `probe.t` | `w_sealed` | personal | sealed | signing in | 30d | - |", "| `kernel.org_keys` | `key_wrapped` | secret | wrapped |", "| `logs` | customer-content | envelope-per-organization | customer-capable |", "## Summary"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if code, out, errOut := runTool("-check"); code != 0 || !strings.Contains(out, "current") {
		t.Fatalf("a fresh page: %d %q %q", code, out, errOut)
	}
	if err = os.WriteFile("docs/reference/data-inventory.md", append(page, []byte("edited by hand\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runTool("-check"); code != 1 || !strings.Contains(errOut, "stale") {
		t.Fatalf("a page edited by hand: %d %q", code, errOut)
	}
}

func TestNothingIsWrittenWhileADeclarationBreaksARule(t *testing.T) {
	repository(t, strings.Replace(good, "enc=sealed; ", "", 1))
	code, _, errOut := runTool()
	if code != 1 || !strings.Contains(errOut, "encryption-required") {
		t.Fatalf("a personal column in the clear: %d %q", code, errOut)
	}
	if _, err := os.Stat("docs/reference/data-inventory.md"); err == nil {
		t.Fatal("a page was written from declarations that break the rules")
	}
}

func TestTheToolRefusesWhatItCannotRead(t *testing.T) {
	if code, _, errOut := runTool("-nothing"); code != 2 || !strings.Contains(errOut, "usage") {
		t.Fatalf("a flag it does not have: %d %q", code, errOut)
	}
	if code, _, errOut := runTool("extra"); code != 2 || !strings.Contains(errOut, "usage") {
		t.Fatalf("an argument: %d %q", code, errOut)
	}
	t.Chdir(t.TempDir())
	if code, _, errOut := runTool(); code != 1 || !strings.Contains(errOut, "inventory:") {
		t.Fatalf("a directory with no rules: %d %q", code, errOut)
	}
}
