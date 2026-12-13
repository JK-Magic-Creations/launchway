// Package sandbox runs one command of a judged change in a place of its own: a new user, process, IPC, UTS and
// network namespace, a root file system that holds only the host's system directories (read-only) and what the
// caller mounts, a clean environment, and nothing left running when the command ends.
//
// Sandbox is the interface the judge uses; Bwrap is its one real implementation, built on bubblewrap. A judge
// that cannot run Bwrap.Probe successfully refuses to judge: there is no path that runs a gate without the
// sandbox.
//
// What a Spec guarantees, whatever the command does:
//   - the command and everything it starts live in a process namespace whose first process is bubblewrap's; when
//     the command exits, or the judge kills bubblewrap, or the judge itself dies, the kernel ends every process of
//     that namespace (Bwrap passes --unshare-pid and --die-with-parent);
//   - the command sees only the environment the Spec names, and PWD, its working directory;
//   - with Network false the command has a network namespace of its own with a loopback interface and nothing
//     else;
//   - the command can write only the mounts the Spec marks writable and the upper directory of each overlay.
//     There is no shared temporary directory: a command has the one its Spec mounts and names in TMPDIR;
//   - the command and everything it starts are held to the Spec's Limits of memory, processes and disk: past one,
//     every process of the sandbox is ended at once and the Result names the breach.
package sandbox

import (
	"context"
	"time"
)

// Access says what a command may do with a mounted directory.
type Access int

const (
	// ReadOnly mounts the source so that nothing under it can be changed from inside.
	ReadOnly Access = iota
	// Writable mounts the source so that the command can change it.
	Writable
)

// Mount puts a directory or a file of the host at a path inside the sandbox.
type Mount struct {
	// Source is the host path; it must exist.
	Source string
	// Target is the absolute path inside the sandbox.
	Target string
	// Access is ReadOnly or Writable.
	Access Access
}

// Overlay shows Lower read-only at Target with every write going to Upper: the command sees a writable copy of
// Lower, and Lower itself never changes. Upper and Work are empty directories on the same file system.
type Overlay struct {
	Lower  string
	Upper  string
	Work   string
	Target string
}

// Spec is one command to run in a fresh sandbox.
type Spec struct {
	// Program is the program to run inside the sandbox: an absolute path there, or a name found on the PATH of Env.
	Program string
	// Args are its arguments, one per element.
	Args []string
	// Env is the whole environment of the command, as KEY=value entries.
	Env []string
	// Dir is the working directory inside the sandbox.
	Dir string
	// Mounts and Overlays are applied after the system directories, a parent before what is mounted inside it. A
	// mount inside another one gets its mount point made in the parent's host directory first.
	Mounts   []Mount
	Overlays []Overlay
	// Network gives the command the host's network. Only the gates of the judge's network table have it.
	Network bool
	// System, when set, is a directory that holds another system's files (an image's root file system): the system
	// directories are bound from it instead of the host's, so the command runs on that system's programs and
	// libraries. The judge runs the pinned database server so.
	System string
	// User is the user and group id the command has inside the sandbox (a user of System's /etc/passwd); 0 keeps the
	// judge's own. It maps to the judge's own user outside: it gives no privilege.
	User int
	// Timeout is how long the command may run before every process of the sandbox is killed.
	Timeout time.Duration
	// Limits bound the memory (what is written included) and the processes of the sandbox; both must be set.
	Limits Limits
}

// Result is what the command printed and how it ended.
type Result struct {
	Stdout []byte
	Stderr []byte
	// ExitCode is the command's exit status. A command that was killed has a negative code.
	ExitCode int
	// Breach names the limit the command went past (BreachMemory, BreachProcesses or BreachInodes), or is "". A
	// command with a breach was ended, and failed whatever its exit status.
	Breach string
}

// Sandbox runs a Spec. An error means the sandbox could not run the command to its end (it could not start, or it
// was killed at its timeout); a command that ran and exited with a non-zero status is not an error.
type Sandbox interface {
	Run(ctx context.Context, spec Spec) (Result, error)
}
