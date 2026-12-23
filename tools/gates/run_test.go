// Package gates holds the self-tests of the gates that run outside tools: each gate script is run on a
// fixture that breaks its rule, and must refuse it. A gate that cannot fail is not a gate.
package gates

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// result is what a script printed and whether it succeeded.
type result struct {
	output string
	ok     bool
	code   int
}

// programs holds one place for each program a test may have running.
var programs = make(chan struct{}, min(max(runtime.NumCPU()/4, 4), 8))

// command runs a program in a directory and returns what it printed and whether it succeeded. The program and
// its arguments travel in the environment of a fixed shell command, so the program that starts is always the
// same one; arguments must not contain spaces.
func command(t *testing.T, dir string, extraEnv []string, name string, args ...string) result {
	t.Helper()
	root := testlib.Root(t)
	// The tests run side by side; the programs they start are bounded, for the memory of the machine.
	programs <- struct{}{}
	defer func() { <-programs }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", `exec "$GATE_COMMAND" $GATE_ARGUMENTS`)
	cmd.Dir = dir
	cmd.Env = append(append(testlib.Env(root), extraEnv...), "GATE_COMMAND="+name, "GATE_ARGUMENTS="+strings.Join(args, " "))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	}
	return result{output: out.String(), ok: err == nil, code: code}
}

// runScript runs one of the repository's scripts, with the pinned tools first on the path.
func runScript(t *testing.T, dir string, extraEnv []string, script string, args ...string) result {
	t.Helper()
	path := filepath.Join(testlib.Root(t), filepath.FromSlash(script))
	// A temporary directory of its own: golangci-lint takes a lock there and refuses to run beside another that shares it.
	return command(t, dir, append([]string{"TMPDIR=" + t.TempDir()}, extraEnv...), "sh", append([]string{path}, args...)...)
}

// runIn runs a command in a directory (to prepare a fixture) and fails the test if it fails.
func runIn(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	if r := command(t, dir, nil, name, args...); !r.ok {
		t.Fatalf("%s %v failed:\n%s", name, args, r.output)
	}
}

// needTools fails the test unless every tool is installed.
func needTools(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		testlib.NeedTool(t, name)
	}
}

// refuses fails the test unless the script failed and its output mentions what it should.
func refuses(t *testing.T, r result, mention string) {
	t.Helper()
	if r.ok {
		t.Fatalf("the gate passed a violating fixture:\n%s", r.output)
	}
	if mention != "" && !bytes.Contains([]byte(r.output), []byte(mention)) {
		t.Fatalf("the gate failed, but not for the expected reason (%q):\n%s", mention, r.output)
	}
}

// accepts fails the test unless the script succeeded: the control that shows a refusal is not an accident.
func accepts(t *testing.T, r result) {
	t.Helper()
	if !r.ok {
		t.Fatalf("the gate refused a compliant fixture:\n%s", r.output)
	}
}

// repoFile returns the text of a file of the repository.
func repoFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(filepath.Join(testlib.Root(t), filepath.FromSlash(rel))))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
