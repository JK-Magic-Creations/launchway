package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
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
	floorMiB                       uint64
	cpus                           float64
	memoryMaxMiB, servicesMiB      int
	cpusMax                        float64
	maxStep                        time.Duration
	namespace, kubeconfig, kubectx string
	helperImage                    string
	// blockMetadata is --block-metadata; guardProgram is what it came to for a container Station.
	blockMetadata, guardProgram string
	reportFiles                 int
	reportFileMiB, reportsMiB   int
	// strictSteps is --strict-steps; sandboxProgram is the Station's own program, for --executor container.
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
	fs.IntVar(&f.memoryMaxMiB, "step-memory-max-mib", 0, "the most memory a step may ask for with resources in the pipeline's file, in MiB (default: --step-memory-mib)")
	fs.Float64Var(&f.cpusMax, "step-cpus-max", 0, "the most CPUs a step may ask for with resources in the pipeline's file (default: --step-cpus)")
	fs.IntVar(&f.servicesMiB, "services-memory-mib", defaultServicesMiB, "the memory all the services of one step may have together, in MiB; 0 runs no step that has services")
	fs.IntVar(&f.diskMiB, "step-disk-mib", 0, "the temporary disk of one step's pod in MiB, for --executor kubernetes (default 20480)")
	fs.Uint64Var(&f.floorMiB, "disk-floor-mib", 1024, "the free disk --executor container keeps: when less is left, the step that uses the most is ended; 0 keeps none")
	fs.DurationVar(&f.maxStep, "max-step", 6*time.Hour, "the longest a step may run, whatever the pipeline asks (at most 24h)")
	fs.StringVar(&f.namespace, "namespace", "", "the namespace steps run in, for --executor kubernetes")
	fs.StringVar(&f.kubeconfig, "kubeconfig", "", "the kubeconfig file, for --executor kubernetes (default: the pod's own account, or the usual rules)")
	fs.StringVar(&f.kubectx, "context", "", "the context of the kubeconfig, for --executor kubernetes")
	fs.StringVar(&f.blockMetadata, "block-metadata", "auto", "keep the steps of --executor container from the cloud metadata service: auto or on (the Station does not start where this runtime cannot do it), or off")
	fs.BoolVar(&f.strictSteps, "strict-steps", false, "give no step anything of root, so none can install packages (default: a step is root in its container or pod where that root is nobody privileged outside it: rootless Podman or Docker, or a cluster that gives a pod users of its own)")
	fs.StringVar(&f.helperImage, "helper-image", "", "the image that copies a step's workspace into its pod, for --executor kubernetes (required there: it has no default)")
	most := flight.DefaultReportLimits()
	fs.IntVar(&f.reportFiles, "reports-files", most.Files, "the most files of test results read for one attempt of a step")
	fs.IntVar(&f.reportFileMiB, "reports-file-mib", int(most.FileBytes>>20), fmt.Sprintf("the most of one file of test results that is read, in MiB; reading one takes up to %d MiB of memory and %d for each of these, for one step at a time", readerMiB, readerTimes))
	fs.IntVar(&f.reportsMiB, "reports-total-mib", int(most.TotalBytes>>20), "the most of all files of test results of one attempt of a step that is read, in MiB")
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
	return f.reportFault()
}

// reportFault says what is wrong with the limits of the reading of test results.
func (f flightFlags) reportFault() string {
	switch {
	case f.reportFiles < 1 || f.reportFiles > 100000:
		return "--reports-files is from 1 to 100000"
	case f.reportFileMiB < 1 || f.reportFileMiB > 1024 || f.reportsMiB < f.reportFileMiB || f.reportsMiB > 16384:
		return "--reports-file-mib is from 1 to 1024, and --reports-total-mib from that to 16384"
	}
	return ""
}

// A test report is read in a process that may have readerMiB of memory, and readerTimes the most of one file: the file, the reader's own form of it
// and the tests in it.
const (
	readerMiB   = 48
	readerTimes = 4
)

// readerMemory is the memory of the process that reads a report of up to fileMiB.
func readerMemory(fileMiB int) int64 { return int64(readerMiB+readerTimes*fileMiB) << 20 }

// readReports has the step handler read test reports within the operator's limits, each in a process of this program. Only Linux can hold such a
// process: elsewhere the Station reads them itself.
func (f flightFlags) readReports(steps *flight.StepHandler) error {
	steps.Reports = flight.ReportLimits{Files: f.reportFiles, FileBytes: int64(f.reportFileMiB) << 20, TotalBytes: int64(f.reportsMiB) << 20}
	if runtime.GOOS != "linux" {
		return nil
	}
	program, err := os.Executable()
	if err != nil {
		return fmt.Errorf("the Station's own program, which reads test reports: %w", err)
	}
	steps.ReadReport = flight.ReportProcess{Run: reportRunner{program}.run, MemoryBytes: readerMemory(f.reportFileMiB)}.Read
	return nil
}

// registerFlight makes the executor and the Git client the flags name and registers the plan and step handlers with the agent.
func registerFlight(ctx context.Context, a *agent.Agent, f flightFlags, station string, log *slog.Logger, clk clock.Clock, layer *secrets.Layer) error {
	workspaces := filepath.Join(f.workDir, "workspaces")
	if f.executor == "container" {
		if cerr := f.checkEngine(ctx, station, log, clk); cerr != nil {
			return cerr
		}
		var gerr error
		if f.guardProgram, gerr = guardProgram(ctx, f.blockMetadata, cloudIdentity(layer, clk), f.tryGuard(station, workspaces, log, clk), log); gerr != nil {
			return fmt.Errorf("--block-metadata: %w", gerr)
		}
	}
	if f.executor == "container" {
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
	f.tryInstalls(ctx, exec, log)
	scratch := filepath.Join(f.workDir, "git")
	gc, err := git.New(ctx, git.Config{Runner: gitRunner{}, Program: f.gitProgram, Scratch: scratch, Secrets: layer, CAFile: f.caFile})
	if err != nil {
		return fmt.Errorf("the git client: %w", err)
	}
	a.Register(kindPlan, &flight.PlanHandler{Git: gc, Log: log})
	sweep(ctx, exec, workspaces, log)
	steps := flight.NewStepHandler(exec, gc, nil, workspaces, filepath.Join(f.workDir, "logs"))
	steps.Log = log
	if err = f.readReports(steps); err != nil {
		return err
	}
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

// containers is the executor of a container Station.
func (f flightFlags) containers(station string, log *slog.Logger, clk clock.Clock) (*container.Executor, error) {
	exec, err := f.executorFor(station, log, clk)
	if err != nil {
		return nil, err
	}
	containers, ok := exec.(*container.Executor)
	if !ok {
		return nil, fmt.Errorf("--executor %s runs no containers", f.executor)
	}
	return containers, nil
}

// checkEngine refuses to start where Podman answers for Docker. A runtime that does not answer yet is told and no more, as in sweep.
func (f flightFlags) checkEngine(ctx context.Context, station string, log *slog.Logger, clk clock.Clock) error {
	containers, err := f.containers(station, log, clk)
	if err != nil {
		return err
	}
	within, cancel := context.WithTimeout(ctx, sweepTime)
	defer cancel()
	err = containers.CheckEngine(within)
	if err != nil && !errors.Is(err, container.ErrPodman) {
		log.Warn("the container runtime could not be asked what it is", "error", err)
		return nil
	}
	return err
}

// tryGuard makes and removes one holder with the program, under a limit.
func (f flightFlags) tryGuard(station, workspaces string, log *slog.Logger, clk clock.Clock) func(context.Context, string) error {
	return func(ctx context.Context, program string) error {
		f.guardProgram = program
		containers, err := f.containers(station, log, clk)
		if err != nil {
			return err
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
	// defaultServicesMiB is the memory of a step's services together when the operator says nothing.
	defaultServicesMiB = agent.ServicesMemory >> 20
)

// tryInstalls asks the cluster, before any step, whether a pod may have users of its own, without which every step runs strict.
func (f flightFlags) tryInstalls(ctx context.Context, exec agent.Executor, log *slog.Logger) {
	cluster, ok := exec.(*kubernetes.Executor)
	if !ok || f.strictSteps {
		return
	}
	if why := cluster.TryInstalls(ctx); why != "" {
		log.Warn("steps run strict and cannot install packages", "why", why)
	}
}

// strictWhy is what a failed step is told on a Station that gives no step anything of root.
func (f flightFlags) strictWhy() string {
	if f.strictSteps {
		return "this Station is set to strict steps. To allow installs, start it without --strict-steps"
	}
	return ""
}

// checkMost refuses a most that is below what every step is given, and services with no number that can be one.
func (f flightFlags) checkMost() error {
	switch {
	case f.memoryMaxMiB != 0 && (f.memoryMaxMiB < f.memoryMiB || f.memoryMaxMiB > maxStepMiB):
		return flagError{"--step-memory-max-mib", fmt.Sprintf("is from --step-memory-mib (%d) to %d", f.memoryMiB, maxStepMiB)}
	case f.cpusMax != 0 && !(f.cpusMax >= f.cpus && f.cpusMax <= 1024):
		return flagError{"--step-cpus-max", fmt.Sprintf("is from --step-cpus (%v) to 1024", f.cpus)}
	case f.servicesMiB < 0 || f.servicesMiB > maxStepMiB:
		return flagError{"--services-memory-mib", fmt.Sprintf("is from 0 to %d", maxStepMiB)}
	}
	return nil
}

// servicesBytes is the memory for services as an executor takes it, where less than zero is none.
func (f flightFlags) servicesBytes() int64 {
	if f.servicesMiB == 0 {
		return -1
	}
	return int64(f.servicesMiB) << 20
}

// executorFor makes the executor the flags name.
func (f flightFlags) executorFor(station string, log *slog.Logger, clk clock.Clock) (agent.Executor, error) {
	if err := f.checkMost(); err != nil {
		return nil, err
	}
	switch f.executor {
	case "container":
		if f.memoryMiB < 6 || f.memoryMiB > maxStepMiB {
			return nil, flagError{"--step-memory-mib", "is at least 6"}
		}
		if f.diskMiB != 0 {
			return nil, flagError{"--step-disk-mib", "is for --executor kubernetes: a container runtime here has no limit of a step's disk"}
		}
		return container.New(container.Config{Runtime: f.runtime, Socket: f.socket, MemoryBytes: int64(f.memoryMiB) << 20, CPUs: f.cpus, MaxTimeout: f.maxStep, Log: log, GuardProgram: f.guardProgram,
			SandboxProgram: f.sandboxProgram, Strict: f.strictSteps, StrictWhy: f.strictWhy(), DiskFloorBytes: f.floorMiB << 20,
			MaxMemoryBytes: int64(f.memoryMaxMiB) << 20, MaxCPUs: f.cpusMax, ServicesMemoryBytes: f.servicesBytes()})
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
		MaxMemoryBytes: int64(f.memoryMaxMiB) << 20, MaxCPUMillis: int64(f.cpusMax * 1000), ServicesMemoryBytes: f.servicesBytes(),
		StrictWhy: f.strictWhy(),
	}, nil
}
