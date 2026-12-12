// Command judge decides whether a change may merge: the gates of the branch it targets, run over the base's
// protected files and the change's other files, never the change's own gates.
//
//	judge [flags] BASE_REF                       BASE_REF is refs/heads/main or refs/remotes/<remote>/main
//	judge [flags] --protected-changed BASE_REF   prints changed or unchanged, and exits 0
//
// It has the contract of scripts/ci/judge.sh (exit statuses 0, 1, 3 and 4, the same verdict rules, the same
// protected set), and three trusted operations only: export trees from Git (package export), run one gate in a
// fresh sandbox (packages sandbox and gate), and compare the protected files (package verdict, through
// tools/protect/check). Nothing of a judged tree is read outside a sandbox except by plain file reads of the files
// the judge expects there.
//
// It writes, as its last action, bin/judge-summary.json and, when a protected path changed, bin/judge-owner-view.diff:
// the diff of the protected files only, computed from Git objects before any code of the change ran.
package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns the exit status of the contract.
func run(_ []string, _, stderr io.Writer) int {
	if _, err := fmt.Fprintln(stderr, "judge: not built yet"); err != nil {
		return 1
	}
	return 1
}
