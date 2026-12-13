// Package gate runs the gates of one run of the judge, each in a fresh sandbox over a fresh export of the tree, and
// checks what the judge trusts after each one.
//
// A run is the verdict run (the base's gates over the base's protected files and the change's other files) or the
// change's own run. For every gate of the list:
//
//  1. the tree is exported from Git into a new directory (never the working directory, never a tree an earlier gate
//     used), and new, empty directories are made for the gate's home, temporary files, bin directory and cache
//     overlays;
//  2. `make GATE` runs in the sandbox with no network, a clean environment (Env), the source read-only except bin/
//     and a fresh copy of each directory of SourceWrites,
//     the gate tools and the Go toolchain read-only, and the build and module caches as overlays over the caches
//     the trusted step filled: the gate writes its own copy and the judge's caches never change;
//  3. the judge reads its exit status, then checks, with plain file reads of the gate's tree, that every protected
//     file still has the base's content and mode and that nothing was added under a protected directory
//     (Intact); then it runs `go mod verify` in another fresh sandbox, over go.mod and go.sum exported again from
//     Git and the module cache as the gate left it. The first difference ends the run as an integrity failure.
//
// The trusted steps (Trusted) run before any code of the change: the base's `make tools`, `make gates` and
// `make warm`, and the download and verification of the modules, each in the sandbox, over an export of the base,
// with the network and writable outputs, so that nothing they produce can come from the change.
package gate

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// The paths a gate sees inside the sandbox. They are the same for every gate, so nothing a gate prints depends on
// where the judge keeps its directories.
const (
	SourceDir  = "/judge/src"
	HomeDir    = "/judge/home"
	TempDir    = "/judge/tmp"
	GoRoot     = "/judge/go"
	BuildCache = "/judge/gocache"
	ModCache   = "/judge/gomod"
	ModFileDir = "/judge/modfile"
	ObjectsDir = "/judge/objects"
	ProxyDir   = "/judge/proxy"
	DatabaseIn = "/judge/db"
)

// Limits are the limits of every gate and trusted step (Layout.Limits replaces them): 8 GiB of memory, which holds
// what the gate writes too (its directories are on a tmpfs), 8192 tasks, and 1,048,576 inodes of the tmpfs (the
// database server's files, made while the gate runs, count among them).
func Limits() sandbox.Limits {
	return sandbox.Limits{Memory: 8 << 30, Processes: 8192, Inodes: 1 << 20}
}

// SourceWrites are the directories of the source that the work of a gate writes into: the web application, where every
// web gate generates the API contract code and links its packages. Each gate and each trusted step gets a fresh copy
// of each, over the export; the rest of the source is read-only. After each gate of the verdict run, what it wrote
// there at a protected path ends the run as an integrity failure.
func SourceWrites() []string { return []string{"web"} }

// Tree writes a fresh export of a revision into an empty directory.
type Tree func(ctx context.Context, dir string) error

// Result is the outcome of one gate.
type Result struct {
	Gate string
	// Status is the exit status of `make GATE` as the sandbox reported it.
	Status int
	// Output is what the gate printed (standard output, then standard error).
	Output []byte
	// Touched names the first protected path the gate changed, or is empty.
	Touched string
	// Modules is the output of a `go mod verify` that failed after the gate, or is empty.
	Modules string
	// Other is any other integrity finding of the checks after the gate (Runner.After), or is empty.
	Other string
	// Breach names the limit the gate went past (sandbox.Breach...), or is empty; such a gate was ended.
	Breach string
}

// Failed says whether the gate failed: its exit status, or a limit it went past.
func (r Result) Failed() bool { return r.Status != 0 || r.Breach != "" }

// Integrity says whether the gate changed something the judge trusts.
func (r Result) Integrity() bool { return r.Touched != "" || r.Modules != "" || r.Other != "" }

// Runner runs the gates of one run. Its fields are filled by the judge's command.
type Runner struct {
	Sandbox sandbox.Sandbox
	// Tree exports the run's tree; ModFiles exports go.mod and go.sum only, from the same revision.
	Tree     Tree
	ModFiles Tree
	// Work is a directory of the judge where each gate gets new directories.
	Work string
	// Layout holds the host directories the gates read.
	Layout Layout
	// Env is added to the fixed environment of every gate (the commit under test, the database address).
	Env []string
	// Expected is the protected files of the base, as the judge holds them, Reference the judge's export of their
	// content, and Protected the protected list.
	Expected  []Expected
	Reference string
	Protected []string
	// OwnTools gives the gates a writable copy of the tools (an overlay), for the change's own run.
	OwnTools bool
	// After runs after every gate and its checks, and names anything else that changed which the judge trusts (the
	// toolchain, the tool store), or returns "".
	After func(ctx context.Context) string
}

// limits are the layout's limits, or the gates' own.
func (l Layout) limits() sandbox.Limits {
	if l.Limits != (sandbox.Limits{}) {
		return l.Limits
	}
	return Limits()
}

// Layout is where the trusted inputs of a gate are on the host.
type Layout struct {
	GoRoot    string
	Tools     string
	BuildWarm string
	Modules   string
	Objects   string
	Proxy     string
	// Database is the run's server socket directory, read-only to every gate (a socket is reached over a read-only
	// mount): a gate can leave nothing there for a later one.
	Database string
	// NetworkEnv is added to the environment of the gates that have the network: the proxy and certificate variables
	// the judge was given (NetworkVars). A gate with no network has no use for them.
	NetworkEnv []string
	// Limits replace the gates' Limits when set (a test sets small ones).
	Limits sandbox.Limits
}

// Expected is one protected file as the base has it: its path and mode. Its content is in the judge's reference
// export.
type Expected struct {
	Path string
	Mode string
}
