package gates

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

func TestShellGateRefusesUnsafeScripts(t *testing.T) {
	t.Parallel()
	needTools(t, "shellcheck")
	good := testlib.WriteTree(t, map[string]string{"a.sh": "#!/bin/sh\nset -eu\necho \"$1\"\n"})
	accepts(t, runScript(t, good, nil, "scripts/quality/lint-shell.sh", good+"/a.sh"))
	bad := testlib.WriteTree(t, map[string]string{"a.sh": "#!/bin/sh\nrm -f $1/*\n"})
	refuses(t, runScript(t, bad, nil, "scripts/quality/lint-shell.sh", bad+"/a.sh"), "SC2086")
}

// A configuration file next to a script is never discovered.
func TestShellGateIgnoresConfigurationFiles(t *testing.T) {
	t.Parallel()
	needTools(t, "shellcheck")
	bad := testlib.WriteTree(t, map[string]string{"a.sh": "#!/bin/sh\nrm -f $1/*\n", ".shellcheckrc": "disable=SC2086,SC2115\n"})
	// The control: with discovery, the file silences the finding.
	accepts(t, command(t, bad, nil, "shellcheck", "-x", "-S", "style", "a.sh"))
	refuses(t, runScript(t, bad, nil, "scripts/quality/lint-shell.sh", bad+"/a.sh"), "SC2086")
}

func TestShellGateCoversEveryScriptOfTheRepository(t *testing.T) {
	t.Parallel()
	needTools(t, "shellcheck")
	accepts(t, runScript(t, t.TempDir(), nil, "scripts/quality/lint-shell.sh"))
}

func TestSpellingGateRefusesMisspellings(t *testing.T) {
	t.Parallel()
	needTools(t, "misspell")
	good := testlib.WriteTree(t, map[string]string{"a.md": "# Title\n\nPlain words.\n"})
	accepts(t, runScript(t, good, nil, "scripts/quality/spell.sh", good))
	bad := testlib.WriteTree(t, map[string]string{"a.md": "# Title\n\nWe will rec" + "ieve it.\n"})
	refuses(t, runScript(t, bad, nil, "scripts/quality/spell.sh", bad), "receive")
	refuses(t, runScript(t, t.TempDir(), nil, "scripts/quality/spell.sh", t.TempDir()), "no Markdown files")
}
