package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// dashKill matches a kill that names a process group after "--": Debian's dash, which is /bin/sh in the step image, reads the
// group as an option and fails ("kill: Illegal number: -"). The portable form is `kill -KILL -PGID`.
var dashKill = regexp.MustCompile(`\bkill\s+(-\S+\s+)?--\s`)

// shellPortabilityFindings lists the scripts' lines that only some shells run.
func shellPortabilityFindings(name, text string) []string {
	var out []string
	for i, line := range strings.Split(text, "\n") {
		if dashKill.MatchString(line) {
			out = append(out, fmt.Sprintf("%s:%d: `kill ... --` fails under dash (the step image's sh): write kill -KILL -PGID", name, i+1))
		}
	}
	return out
}

func TestScriptsRunUnderDash(t *testing.T) {
	root := testlib.Root(t)
	var out []string
	for _, dir := range []string{"scripts"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".sh") {
				return err
			}
			raw, readErr := os.ReadFile(filepath.Clean(p))
			if readErr != nil {
				return readErr
			}
			rel, _ := filepath.Rel(root, p)
			out = append(out, shellPortabilityFindings(rel, string(raw))...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(out) > 0 {
		t.Fatal(strings.Join(out, "\n"))
	}
}

func TestShellPortabilityRefusesAGroupKillAfterDoubleDash(t *testing.T) {
	for _, bad := range []string{`kill -KILL -- "-$pid"`, `kill -- -$pid`, `if kill -9 -- -1; then :; fi`} {
		if len(shellPortabilityFindings("x.sh", bad+"\n")) == 0 {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, good := range []string{`kill -KILL "-$pid"`, `kill "$pid"`, `echo "--"`} {
		if f := shellPortabilityFindings("x.sh", good+"\n"); len(f) != 0 {
			t.Errorf("refused %q: %v", good, f)
		}
	}
}
