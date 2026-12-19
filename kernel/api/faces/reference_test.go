package faces_test

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

var updateCLIDocs = flag.Bool("update-cli-docs", false, "rewrite the generated tables in docs/reference/cli.md")

const (
	cliDoc   = "docs/reference/cli.md"
	cliBegin = "<!-- reference:begin -->"
	cliEnd   = "<!-- reference:end -->"
)

// cliReference writes the tables of the reference: a command for each operation a token can reach, grouped by area, and the operations
// that have none with the reason. Everything in it comes from the committed contract and from the rules of the faces package.
func cliReference(cat *faces.Catalog) string {
	var out strings.Builder
	for _, area := range cat.Areas() {
		fmt.Fprintf(&out, "\n### %s\n\n| Command | Operation | What it does | Permission |\n|---|---|---|---|\n", area)
		for _, c := range cat.Commands {
			if c.Area != area {
				continue
			}
			usage := c.Name()
			for _, p := range c.Positionals {
				usage += " <" + faces.Kebab(p.Name) + ">"
			}
			perm := "none"
			if c.Operation.Permission != "" {
				perm = "`" + c.Operation.Permission + "`"
			}
			fmt.Fprintf(&out, "| `%s` | `%s` | %s | %s |\n", usage, c.Operation.ID, strings.ReplaceAll(c.Operation.Summary, "|", "/"), perm)
		}
	}
	out.WriteString("\n### Operations with no command\n\n| Operation | Why it has none |\n|---|---|\n")
	for _, s := range cat.Skipped {
		fmt.Fprintf(&out, "| `%s` | %s |\n", s.OperationID, s.Reason)
	}
	return out.String()
}

// The tables of docs/reference/cli.md are written from the committed contract, and a test fails when they are out of date.
func TestTheCLIReferenceIsWrittenFromTheContract(t *testing.T) {
	root, err := os.OpenRoot(testlib.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	raw, err := root.ReadFile(cliDoc)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	begin, end := strings.Index(text, cliBegin), strings.Index(text, cliEnd)
	if begin < 0 || end < begin {
		t.Fatalf("%s needs %s and %s", cliDoc, cliBegin, cliEnd)
	}
	want := text[:begin+len(cliBegin)] + "\n" + cliReference(catalog(t)) + text[end:]
	if *updateCLIDocs {
		if err = root.WriteFile(cliDoc, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if text != want {
		t.Errorf("the tables in %s are out of date: run `go test ./kernel/api/faces -run TestTheCLIReferenceIsWrittenFromTheContract -update-cli-docs`", cliDoc)
	}
}
