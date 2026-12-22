package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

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
	memoryMiB                      int
	cpus                           float64
	maxStep                        time.Duration
	namespace, kubeconfig, kubectx string
	helperImage                    string
	workDir, gitProgram            string
	// caFile is the bundle of certificate authorities Git verifies HTTPS servers with, made from --git-ca-file; empty when none was given.
	caFile string
}

// addFlightFlags registers the flags of pipeline work on fs.
func addFlightFlags(fs *flag.FlagSet, f *flightFlags) {
	fs.StringVar(&f.executor, "executor", "", "where steps run: container (Podman or Docker on this machine) or kubernetes (a pod in a cluster) (required)")
	fs.StringVar(&f.runtime, "runtime", "", "the container runtime of --executor container: podman or docker")
	fs.StringVar(&f.socket, "socket", "", "the absolute path of the container runtime's API socket, for --executor container")
	fs.IntVar(&f.memoryMiB, "step-memory-mib", 2048, "the memory of one step's container in MiB, for --executor container")
	fs.Float64Var(&f.cpus, "step-cpus", 2, "the CPUs of one step's container, for --executor container")
	fs.DurationVar(&f.maxStep, "max-step", 6*time.Hour, "the longest a step may run, whatever the pipeline asks (at most 24h)")
	fs.StringVar(&f.namespace, "namespace", "", "the namespace steps run in, for --executor kubernetes")
	fs.StringVar(&f.kubeconfig, "kubeconfig", "", "the kubeconfig file, for --executor kubernetes (default: the pod's own account, or the usual rules)")
	fs.StringVar(&f.kubectx, "context", "", "the context of the kubeconfig, for --executor kubernetes")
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
	case f.executor == "container" && (f.runtime == "" || f.socket == ""):
		return "--executor container needs --runtime and --socket"
	case f.executor == "kubernetes" && (f.namespace == "" || f.helperImage == ""):
		return "--executor kubernetes needs --namespace and --helper-image"
	}
	return ""
}

// registerFlight makes the executor and the Git client the flags name and registers the plan and step handlers with the agent.
func registerFlight(ctx context.Context, a *agent.Agent, f flightFlags, station string, log *slog.Logger, clk clock.Clock, layer *secrets.Layer) error {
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
	steps := flight.NewStepHandler(exec, gc, nil, filepath.Join(f.workDir, "workspaces"), filepath.Join(f.workDir, "logs"))
	steps.Log = log
	a.Register(kindStep, steps)
	return nil
}

// executorFor makes the executor the flags name.
func (f flightFlags) executorFor(station string, log *slog.Logger, clk clock.Clock) (agent.Executor, error) {
	switch f.executor {
	case "container":
		if f.memoryMiB < 6 || f.memoryMiB > 1<<20 {
			return nil, errors.New("--step-memory-mib is at least 6")
		}
		return container.New(container.Config{Runtime: f.runtime, Socket: f.socket, MemoryBytes: int64(f.memoryMiB) << 20, CPUs: f.cpus, MaxTimeout: f.maxStep})
	default:
		return kubernetes.New(kubernetes.Config{
			Station: station, Namespace: f.namespace, Kubeconfig: f.kubeconfig, Context: f.kubectx, HelperImage: f.helperImage,
			MaxTimeout: f.maxStep, Clock: clk, Pacer: wait.Real(), Log: log,
		})
	}
}
