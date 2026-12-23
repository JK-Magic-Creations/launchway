package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/kubernetes"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// The kinds of item the pipelines module queues for a Station.
const (
	kindPlan = "pipelines.plan"
	kindStep = "pipelines.step"
)

// flightFlags are the flags of `station run` that say how pipeline work is run: where, in what, and with which Git.
type flightFlags struct {
	executor, runtime, socket      string
	memoryMiB, diskMiB             int
	cpus                           float64
	maxStep                        time.Duration
	namespace, kubeconfig, kubectx string
	helperImage                    string
	// blockMetadata is --block-metadata; guardProgram is what it came to for a container Station.
	blockMetadata, guardProgram string
	// strictSteps is --strict-steps; sandboxProgram is the Station's own program where steps may install packages.
	strictSteps         bool
	sandboxProgram      string
	workDir, gitProgram string
	// caFile is the bundle of certificate authorities Git verifies HTTPS servers with, made from --git-ca-file; empty when none was given.
	caFile string
}

// addFlightFlags registers the flags of pipeline work on fs.
func addFlightFlags(fs *flag.FlagSet, f *flightFlags) {
	fs.StringVar(&f.executor, "executor", "", "where steps run: container (Podman or Docker on this machine) or kubernetes (a pod in a cluster) (required)")
	fs.StringVar(&f.runtime, "runtime", "", "the container runtime of --executor container: podman or docker")
	fs.StringVar(&f.socket, "socket", "", "the absolute path of the container runtime's API socket, for --executor container")
	fs.IntVar(&f.memoryMiB, "step-memory-mib", 2048, "the memory of one step's container in MiB; /tmp is in that memory")
	fs.Float64Var(&f.cpus, "step-cpus", 2, "the CPU limit of one step's container")
	fs.IntVar(&f.diskMiB, "step-disk-mib", 0, "the temporary disk of one step's pod in MiB, for --executor kubernetes (default 20480)")
	fs.DurationVar(&f.maxStep, "max-step", 6*time.Hour, "the longest a step may run, whatever the pipeline asks (at most 24h)")
	fs.StringVar(&f.namespace, "namespace", "", "the namespace steps run in, for --executor kubernetes")
	fs.StringVar(&f.kubeconfig, "kubeconfig", "", "the kubeconfig file, for --executor kubernetes (default: the pod's own account, or the usual rules)")
	fs.StringVar(&f.kubectx, "context", "", "the context of the kubeconfig, for --executor kubernetes")
	fs.StringVar(&f.blockMetadata, "block-metadata", "auto", "keep the steps of --executor container from the cloud metadata service: auto (on, unless this runtime cannot do it and the Station has no cloud identity), on or off")
	fs.BoolVar(&f.strictSteps, "strict-steps", false, "give no step of --executor container anything of root, so none can install packages (default: a step is root in its container where that root is only this Station's own user, as with rootless Podman or Docker)")
	fs.StringVar(&f.helperImage, "helper-image", "", "the image that copies a step's workspace into its pod, for --executor kubernetes (required there: it has no default)")
	fs.StringVar(&f.workDir, "work-dir", "", "the directory the Station makes workspaces and Git's scratch space in (required)")
	fs.StringVar(&f.gitProgram, "git", "", "the absolute path of the git program (required)")
}

// fault says what is wrong with the flags of pipeline work, or "" when nothing is.
func (f flightFlags) fault() string {
	switch {
	case f.executor != "container" && f.executor != "kubernetes":
		return "--executor is container or kubernetes"
	case f.workDir == "" || !filepath.IsAbs(f.workDir):
		return "--work-dir is an absolute path"
	case f.gitProgram == "" || !filepath.IsAbs(f.gitProgram):
		return "--git is the absolute path of the git program"
	case !slices.Contains([]string{"", "auto", "on", "off"}, f.blockMetadata):
		return "--block-metadata is auto, on or off"
	case f.executor == "container" && (f.runtime == "" || f.socket == ""):
		return "--executor container needs --runtime and --socket"
	case f.executor == "kubernetes" && (f.namespace == "" || f.helperImage == ""):
		return "--executor kubernetes needs --namespace and --helper-image"
	}
	return ""
}

// registerFlight makes the executor and the Git client the flags name and registers the plan and step handlers with the agent.
func registerFlight(ctx context.Context, a *agent.Agent, f flightFlags, station string, log *slog.Logger, clk clock.Clock, layer *secrets.Layer) error {
	workspaces := filepath.Join(f.workDir, "workspaces")
	if f.executor == "container" {
		var gerr error
		if f.guardProgram, gerr = guardProgram(ctx, f.blockMetadata, cloudIdentity(layer, clk), f.tryGuard(station, workspaces, log, clk), log); gerr != nil {
			return fmt.Errorf("--block-metadata: %w", gerr)
		}
	}
	if f.executor == "container" && !f.strictSteps {
		program, perr := os.Executable()
		if perr != nil {
			return perr
		}
		f.sandboxProgram = program
	}
	exec, err := f.executorFor(station, log, clk)
	if err != nil {
		return err
	}
	scratch := filepath.Join(f.workDir, "git")
	gc, err := git.New(ctx, git.Config{Runner: gitRunner{}, Program: f.gitProgram, Scratch: scratch, Secrets: layer, CAFile: f.caFile})
	if err != nil {
		return fmt.Errorf("the git client: %w", err)
	}
	a.Register(kindPlan, &flight.PlanHandler{Git: gc, Log: log})
	sweep(ctx, exec, workspaces, log)
	steps := flight.NewStepHandler(exec, gc, nil, workspaces, filepath.Join(f.workDir, "logs"))
	steps.Log = log
	a.Register(kindStep, steps)
	return nil
}

// sweep removes what a Station that ended without cleaning up left running. A runtime that does not answer yet is told and no more: the
// steps will say the same.
func sweep(ctx context.Context, exec agent.Executor, workspaces string, log *slog.Logger) {
	containers, ok := exec.(*container.Executor)
	if !ok {
		return // the Kubernetes executor reaps its own pods
	}
	within, cancel := context.WithTimeout(ctx, sweepTime)
	defer cancel()
	removed, err := containers.Sweep(within, workspaces)
	if err != nil {
		log.Warn("removing the containers an earlier run left", "removed", removed, "error", err)
	} else if removed > 0 {
		log.Info("removed the containers an earlier run left", "removed", removed)
	}
}

// tryGuard makes and removes one holder with the program, under a limit.
func (f flightFlags) tryGuard(station, workspaces string, log *slog.Logger, clk clock.Clock) func(context.Context, string) error {
	return func(ctx context.Context, program string) error {
		f.guardProgram = program
		exec, err := f.executorFor(station, log, clk)
		if err != nil {
			return err
		}
		containers, ok := exec.(*container.Executor)
		if !ok {
			return nil
		}
		within, cancel := context.WithTimeout(ctx, sweepTime)
		defer cancel()
		return containers.TryGuard(within, workspaces)
	}
}

// cloudIdentity says the Station is set to use a cloud identity of its own: a store that signs with a role, or the variables AWS sets
// to hand a pod one.
func cloudIdentity(layer *secrets.Layer, clk clock.Clock) bool {
	cfg := awsauth.Env(func(name string) string { v, _ := lookupEnv(name); return v }, clk)
	return cfg.WebIdentityTokenFile != "" || cfg.ContainerURI != "" || layer != nil && layer.UsesCloudIdentity()
}

// sweepTime bounds the removal of what an earlier run left.
const sweepTime = time.Minute

// flagError is the refusal of a flag's value: which flag, and why.
type flagError struct{ flag, reason string }

func (e flagError) Error() string { return e.flag + " " + e.reason }

// The least a step of a pod may be given: under these a shell and a copy of the workspace do not run reliably, and the CPU limit is not
// below the request every step asks for. defaultDiskMiB is the temporary disk when none is named.
const (
	minPodMemoryMiB = 128
	minPodCPUs      = 0.25
	minDiskMiB      = 1024
	defaultDiskMiB  = 20480
	maxStepMiB      = 1 << 20
)

// strictWhy is what a failed step is told on a Station that gives no step anything of root.
func (f flightFlags) strictWhy() string {
	if f.strictSteps {
		return "this Station is set to strict steps. To allow installs, start it without --strict-steps"
	}
	return ""
}

// executorFor makes the executor the flags name.
func (f flightFlags) executorFor(station string, log *slog.Logger, clk clock.Clock) (agent.Executor, error) {
	switch f.executor {
	case "container":
		if f.memoryMiB < 6 || f.memoryMiB > maxStepMiB {
			return nil, flagError{"--step-memory-mib", "is at least 6"}
		}
		if f.diskMiB != 0 {
			return nil, flagError{"--step-disk-mib", "is for --executor kubernetes: a container runtime here has no limit of a step's disk"}
		}
		return container.New(container.Config{Runtime: f.runtime, Socket: f.socket, MemoryBytes: int64(f.memoryMiB) << 20, CPUs: f.cpus, MaxTimeout: f.maxStep, Log: log, GuardProgram: f.guardProgram, SandboxProgram: f.sandboxProgram, StrictWhy: f.strictWhy()})
	default:
		cfg, err := f.podConfig()
		if err != nil {
			return nil, err
		}
		cfg.Station, cfg.Log, cfg.Clock, cfg.Pacer = station, log, clk, wait.Real()
		return kubernetes.New(cfg)
	}
}

// podConfig is the Kubernetes executor's configuration from the flags, with the size of a step refused below its floor. What a namespace
// allows at most is its own LimitRanges and ResourceQuotas, which the executor holds each pod to before it makes it.
func (f flightFlags) podConfig() (kubernetes.Config, error) {
	disk := f.diskMiB
	if disk == 0 {
		disk = defaultDiskMiB
	}
	switch {
	case f.memoryMiB < minPodMemoryMiB || f.memoryMiB > maxStepMiB:
		return kubernetes.Config{}, flagError{"--step-memory-mib", fmt.Sprintf("is from %d to %d for --executor kubernetes", minPodMemoryMiB, maxStepMiB)}
	case !(f.cpus >= minPodCPUs && f.cpus <= 1024):
		return kubernetes.Config{}, flagError{"--step-cpus", fmt.Sprintf("is from %v to 1024 for --executor kubernetes: a step asks for %v of a CPU", minPodCPUs, minPodCPUs)}
	case disk < minDiskMiB || disk > 16*maxStepMiB:
		return kubernetes.Config{}, flagError{"--step-disk-mib", fmt.Sprintf("is from %d to %d: the temporary disk holds the workspace and the step's caches", minDiskMiB, 16*maxStepMiB)}
	}
	return kubernetes.Config{
		Namespace: f.namespace, Kubeconfig: f.kubeconfig, Context: f.kubectx, HelperImage: f.helperImage, MaxTimeout: f.maxStep,
		Memory: fmt.Sprintf("%dMi", f.memoryMiB), CPULimit: fmt.Sprintf("%dm", int64(f.cpus*1000)), EphemeralStorage: fmt.Sprintf("%dMi", disk),
	}, nil
}
