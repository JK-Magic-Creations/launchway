package e2e_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// callsProgram makes system calls that a command in the sandbox must not make, and prints how each ended. Each would
// succeed in an ordinary process of the user.
const callsProgram = `package main

import (
	"fmt"
	"syscall"
)

func main() {
	for _, c := range []struct {
		name       string
		nr, a1, a2 uintptr
	}{
		{"keyctl", syscall.SYS_KEYCTL, 0, ^uintptr(2)}, // the id of the session keyring
		{"ptrace", syscall.SYS_PTRACE, 0, 0},           // be traced by the parent
	} {
		_, _, errno := syscall.RawSyscall(c.nr, c.a1, c.a2, 0)
		fmt.Printf("%s %d\n", c.name, errno)
	}
}
`

// The sandbox loads a filter of system calls: those a gate never needs and that would reach past the sandbox (tracing
// another process, the kernel's keyrings, mounts, namespaces, loading programs into the kernel) fail with EPERM.
func TestSandboxFilterDeniesSystemCalls(t *testing.T) {
	dir := testlib.WriteTree(t, map[string]string{"go.mod": "module calls\n\ngo 1.20\n", "main.go": callsProgram})
	env := append(testlib.Env(testlib.Root(t)), "CGO_ENABLED=0", "GOFLAGS=-mod=mod", "GOWORK=off")
	res, err := proc.Run(t.Context(), proc.Command{Program: "go", Args: []string{"build", "-o", "calls", "."}, Dir: dir, Env: env, Timeout: proc.MaxTimeout})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("the program does not build: %v\n%s", err, res.Stderr)
	}
	got := inSandbox(t, sandbox.Spec{Program: "/calls/calls", Mounts: []sandbox.Mount{{Source: dir, Target: "/calls", Access: sandbox.ReadOnly}}})
	want := "keyctl 1\nptrace 1\n" // EPERM
	if got.ExitCode != 0 || string(got.Stdout) != want {
		t.Fatalf("got %q (exit %d, %s), want %q", got.Stdout, got.ExitCode, strings.TrimSpace(string(got.Stderr)), want)
	}
}
