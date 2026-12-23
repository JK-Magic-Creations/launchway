// Package kubernetes is the Station's Kubernetes executor. It runs a step's image as a pod of its own in a namespace of a cluster, and
// implements the agent's Executor. A step attempt is one pod: the step's container, and a helper container that holds the workspace,
// sharing emptyDir volumes. The host workspace is never mounted into the pod. It is copied in through the helper before the step runs,
// and the workspace the step left is copied back through it when the step ends. The step's output comes from the exec stream, never
// from the pod's log, and the step's environment is written into the pod as a file, so no value reaches the API server.
//
// The sandbox of a step: no privileges, no capabilities, no privilege escalation, the RuntimeDefault seccomp profile, a user of 1000 for
// the pod, a read-only root filesystem in each container with private /tmp and /launchway volumes, no service account token unless one is
// configured, and the sizes of the Config. The pod is deleted when its step ends, however it ends.
//
// The package starts no process and reads no environment: its configuration is given to New, and every call is a request to the API
// server or, for the output and the workspace, an exec stream of the API server.
package kubernetes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// StartError is the error for a step whose pod could not start. Reason says why in plain words: an image that cannot be pulled names
// ImagePullBackOff, a limit names the LimitRange or ResourceQuota that refused it. Err is the API server's error, when there is one.
type StartError struct {
	Reason string
	Err    error
}

func (e *StartError) Error() string {
	if e.Err != nil {
		return e.Reason + ": " + e.Err.Error()
	}
	return e.Reason
}

// Is says a StartError is an ErrCannotStart.
func (*StartError) Is(target error) bool { return target == ErrCannotStart }
func (e *StartError) Unwrap() error      { return e.Err }

// cannotStart is the StartError of a reason given as a format and its arguments, none of which is an error.
func cannotStart(format string, args ...any) error {
	return &StartError{Reason: fmt.Sprintf(format, args...)}
}

// ErrConfig is returned by New for a configuration that cannot run steps. ErrStep is returned by Run and the cleanups for a step that is
// not well formed. ErrCannotStart is returned by Run for a step whose pod could not start: an image that cannot be pulled, a pod that
// stopped, or a pod the API server refused. ErrCancelled is returned by Run for a step cancelled before its pod was running.
var (
	ErrConfig      = errors.New("kubernetes: a bad configuration")
	ErrStep        = errors.New("kubernetes: a bad step")
	ErrCannotStart = errors.New("kubernetes: the step's pod could not be started")
	ErrCancelled   = errors.New("kubernetes: the step was cancelled before it started")
	ErrPull        = errors.New("kubernetes: an image's digest could not be resolved")
	// ErrWorkspaceTooLarge is returned by Run for a step whose workspace is larger than the copy back allows.
	ErrWorkspaceTooLarge = errors.New("kubernetes: the workspace is larger than the copy back allows")
)

// Config is what the executor runs with. Station labels the pods the Station makes, so that the reaper of this Station leaves other
// Stations' pods alone; it is required. Namespace is the namespace the pods are made in, and is required too.
//
// Kubeconfig and Context name the kubeconfig and its context. With neither set, a Station that runs in a pod uses that pod's own
// account, and any other Station uses the default kubeconfig rules.
//
// HelperImage holds the workspace and needs sh and tar; empty means busybox 1.37. ServiceAccount is the account the pods run as, and
// its token is mounted only when it is set. ImagePullSecrets are the names of secrets the pods pull with, NodeSelector and
// PriorityClassName are copied into each pod's spec.
//
// CPU, Memory, CPULimit and EphemeralStorage size the step's container. CPU is its CPU request (empty means 250m), Memory its memory
// request and limit (empty means 2Gi), which /tmp is part of, CPULimit its CPU limit (empty means 2), and EphemeralStorage its ephemeral
// storage limit (empty means 20Gi), which bounds the files a step writes. The helper container has small fixed sizes of its own.
//
// MaxMemoryBytes and MaxCPUMillis are the most a step may ask for with a size of its own; zero is Memory and CPULimit, so that by default
// no step is given more than the operator chose. ServicesMemoryBytes is the memory all the services of one step may have together: zero is
// 2 GiB, and less than zero refuses services.
//
// The copy back of a step's workspace is bounded by three limits, so that a step cannot fill the Station: MaxArchiveBytes is the bytes of
// the archive, MaxExtractedBytes the bytes of its files, and MaxEntries its number of entries. Zero means 10 GiB, 10 GiB and 1,000,000. A
// step whose workspace passes one of them fails, and the workspace the Station had is kept.
//
// MaxTimeout is the longest a step runs, whatever its own timeout says: more than zero and at most a day. KeepFailed is how long a
// finished pod that the reaper finds stays before it is removed (zero removes it at once). MaxPodAge is the longest any pod of this
// Station may live (zero means 24h). ReapEvery is how often the reaper runs (zero means a minute).
//
// TokenServices are the token services a registry may send the Station to, besides the registry's own host, each as the registry's host
// and the token service's host. Docker Hub's registry and its token service are always allowed, and any other token service must be
// named here. A registry is always reached over https, and so is its token service.
//
// Clock and Pacer are the time and the rhythm of the waits, and are required: the program chooses the machine's, once, where it is
// wired. Log receives what the reaper reports; nil logs nothing.
type Config struct {
	Station           string
	Namespace         string
	Kubeconfig        string
	Context           string
	HelperImage       string
	ServiceAccount    string
	ImagePullSecrets  []string
	NodeSelector      map[string]string
	PriorityClassName string
	CPU               string
	Memory            string
	CPULimit          string
	EphemeralStorage  string
	MaxMemoryBytes    int64
	MaxCPUMillis      int64
	// ServicesMemoryBytes is for all the services of a step together.
	ServicesMemoryBytes int64
	// StrictWhy is what a failed step is told where the operator set every step strict; TryInstalls is then not called.
	StrictWhy         string
	TokenServices     []TokenService
	MaxArchiveBytes   int64
	MaxExtractedBytes int64
	MaxEntries        int
	MaxTimeout        time.Duration
	KeepFailed        time.Duration
	MaxPodAge         time.Duration
	ReapEvery         time.Duration
	Clock             clock.Clock
	Pacer             wait.Pacer
	Log               *slog.Logger
}

const (
	defaultHelper    = "docker.io/library/busybox:1.37"
	defaultCPU       = "250m"
	defaultCPULimit  = "2"
	defaultMemory    = "2Gi"
	defaultEphem     = "20Gi"
	defaultArchive   = 10 << 30
	defaultExtracted = 10 << 30
	defaultEntries   = 1_000_000
	defaultMaxAge    = 24 * time.Hour
	defaultReap      = time.Minute
	maxStep          = 24 * time.Hour
	// probeWait is the longest the check of the cluster's user namespaces is waited for.
	probeWait = 2 * time.Minute
	// probeAgain is the least time until a check that found out nothing is made again.
	probeAgain = 2 * time.Minute
	// registryTimeout bounds each request to a registry.
	registryTimeout = 2 * time.Minute
	// stepDir is where the step's files are in the pod: the environment, the script and the pid of the running shell.
	stepDir = "/launchway/step"
	// workspaceDir is the workspace in both containers, and stepHome the step's home directory, which the pod's HOME points into.
	workspaceDir = "/workspace"
	homeVolume   = "/home/launchway"
	stepHome     = homeVolume + "/user"
	// stepContainer runs the step and helperContainer holds the workspace.
	stepContainer   = "step"
	helperContainer = "workspace"
	// serviceContainer begins the name of each container that runs a service of the step.
	serviceContainer = "service-"
	// labelManaged marks every pod this executor makes, so the reaper and the cleanups select them.
	labelManaged   = "app.kubernetes.io/managed-by"
	labelRun       = "launchway.dev/run"
	labelStation   = "launchway.dev/station"
	labelPod       = "launchway.dev/pod"
	labelWorkspace = "launchway.station.workspace"
	annoImage      = "launchway.dev/image"
	annoWorkspace  = "launchway.dev/workspace"
	managedBy      = "Launchway"
	// uid is the user the pod's containers run as: runAsNonRoot, and the same user for the step and its helper.
	uid = 1000
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// TokenService is a token service a registry may name: the registry's host, and the host of its token service.
type TokenService struct {
	Registry string
	AuthHost string
}

// builtinTokenServices are the token services the Station trusts without configuration: Docker Hub's registry and its token service.
func builtinTokenServices() []TokenService {
	return []TokenService{{Registry: "registry-1.docker.io", AuthHost: "auth.docker.io"}}
}

// Executor runs steps in pods. It is made with New and is safe for concurrent use by the agent's items.
type Executor struct {
	cfg      Config
	clk      clock.Clock
	pacer    wait.Pacer
	log      *slog.Logger
	client   kubernetes.Interface
	exec     execFunc
	registry *httpclient.Client
	// registryBase is the address of an image's registry, from its host: https at the host. A test replaces it.
	registryBase func(host string) string
	cpu          resource.Quantity
	memory       resource.Quantity
	ephemeral    resource.Quantity
	cpuLimit     resource.Quantity
	most         agent.Most
	stopGrace    time.Duration
	startWait    time.Duration
	// installs says the cluster gave a pod users of its own (TryInstalls); strictWhy is why steps run strict where it did not. mu
	// guards both.
	installs  bool
	strictWhy string
	askUsers  bool
	askedAt   time.Time

	mu      sync.Mutex
	running map[*stepRun]struct{}
}

// stepRun is a step while it runs: the cancel of its own context, which ends at the step's deadline or a Cancel, the reason Cancel
// gave (empty when it was not cancelled), and the pod the step runs in. A step is registered before its pod is made, so a Cancel that
// comes first is not missed.
type stepRun struct {
	cancel    context.CancelFunc
	cancelled string
	pod       string
	// installer says the step's pod has users of its own, and the step is root in them.
	installer bool
}

// New returns an executor for the configuration, connected to the cluster the configuration names. It makes no request to the cluster
// beyond building the client: a cluster that does not answer is an error of the first step, not of New.
func New(cfg Config) (*Executor, error) {
	cfg, err := withDefaults(cfg)
	if err != nil {
		return nil, err
	}
	rc, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	client, err := kubernetes.NewForConfig(rc)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	return newExecutor(cfg, client, realExec(rc, client, cfg.Namespace))
}

// withDefaults fills in the settings that were left out, and refuses a configuration that cannot run steps.
func withDefaults(cfg Config) (Config, error) {
	if err := checkConfig(cfg); err != nil {
		return cfg, err
	}
	err := applyDefaults(&cfg)
	return cfg, err
}

// checkConfig refuses a configuration that cannot run steps, before any default is filled in.
func checkConfig(cfg Config) error {
	switch {
	case cfg.Station == "" || len(validation.IsValidLabelValue(cfg.Station)) > 0:
		return fmt.Errorf("%w: the Station's id is a label value, and is required", ErrConfig)
	case cfg.Namespace == "":
		return fmt.Errorf("%w: the namespace is required", ErrConfig)
	case cfg.MaxTimeout <= 0 || cfg.MaxTimeout > maxStep:
		return fmt.Errorf("%w: the longest step is more than zero and at most %s", ErrConfig, maxStep)
	case cfg.KeepFailed < 0:
		return fmt.Errorf("%w: keep_failed is not negative", ErrConfig)
	case cfg.MaxPodAge < 0 || cfg.ReapEvery < 0:
		return fmt.Errorf("%w: the reaper's times are not negative", ErrConfig)
	case cfg.MaxArchiveBytes < 0 || cfg.MaxExtractedBytes < 0 || cfg.MaxEntries < 0:
		return fmt.Errorf("%w: the copy back's limits are not negative", ErrConfig)
	}
	for _, ts := range cfg.TokenServices {
		if ts.Registry == "" || ts.AuthHost == "" {
			return fmt.Errorf("%w: a token service names its registry and its token host", ErrConfig)
		}
	}
	return nil
}

// applyDefaults fills in the settings that were left out, and refuses a configuration that has no clock or pacer.
func applyDefaults(cfg *Config) error {
	if cfg.HelperImage == "" {
		cfg.HelperImage = defaultHelper
	}
	if cfg.CPU == "" {
		cfg.CPU = defaultCPU
	}
	if cfg.Memory == "" {
		cfg.Memory = defaultMemory
	}
	if cfg.CPULimit == "" {
		cfg.CPULimit = defaultCPULimit
	}
	if cfg.EphemeralStorage == "" {
		cfg.EphemeralStorage = defaultEphem
	}
	if cfg.MaxArchiveBytes == 0 {
		cfg.MaxArchiveBytes = defaultArchive
	}
	if cfg.MaxExtractedBytes == 0 {
		cfg.MaxExtractedBytes = defaultExtracted
	}
	if cfg.MaxEntries == 0 {
		cfg.MaxEntries = defaultEntries
	}
	if cfg.MaxPodAge == 0 {
		cfg.MaxPodAge = defaultMaxAge
	}
	if cfg.ReapEvery == 0 {
		cfg.ReapEvery = defaultReap
	}
	if cfg.Clock == nil || cfg.Pacer == nil {
		return fmt.Errorf("%w: the clock and the pacer are required", ErrConfig)
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	return nil
}

// newExecutor builds the executor over a client and its exec function. The configuration is the one withDefaults returned.
func newExecutor(cfg Config, client kubernetes.Interface, ex execFunc) (*Executor, error) {
	cpu, err := resource.ParseQuantity(cfg.CPU)
	if err != nil {
		return nil, fmt.Errorf("%w: cpu %q is not a quantity", ErrConfig, cfg.CPU)
	}
	memory, err := resource.ParseQuantity(cfg.Memory)
	if err != nil {
		return nil, fmt.Errorf("%w: memory %q is not a quantity", ErrConfig, cfg.Memory)
	}
	ephemeral, err := resource.ParseQuantity(cfg.EphemeralStorage)
	if err != nil {
		return nil, fmt.Errorf("%w: ephemeral storage %q is not a quantity", ErrConfig, cfg.EphemeralStorage)
	}
	e := &Executor{
		cfg: cfg, clk: cfg.Clock, pacer: cfg.Pacer, log: cfg.Log, client: client, exec: ex,
		cpu: cpu, memory: memory, ephemeral: ephemeral, stopGrace: 10 * time.Second, startWait: 10 * time.Minute,
		running:      map[*stepRun]struct{}{},
		strictWhy:    cfg.StrictWhy,
		registryBase: func(host string) string { return "https://" + host },
	}
	reg, err := httpclient.New(registryTimeout)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	e.registry = reg
	if e.cpuLimit, err = resource.ParseQuantity(cfg.CPULimit); err != nil {
		return nil, fmt.Errorf("%w: cpu_limit %q is not a quantity", ErrConfig, cfg.CPULimit)
	}
	e.most = agent.Most{
		MemoryBytes: max(cfg.MaxMemoryBytes, e.memory.Value()), CPUMillis: max(cfg.MaxCPUMillis, e.cpuLimit.MilliValue()),
		ServicesMemoryBytes: cmp.Or(cfg.ServicesMemoryBytes, int64(agent.ServicesMemory)),
	}
	return e, nil
}

// checkStep refuses a step the executor cannot run: no image or commands, a workspace that is not an absolute path, a workspace whose
// base name is not a label value (the run label is taken from it), a negative timeout, and an environment entry that is not NAME=value
// with a name a shell can export.
func checkStep(s agent.Step) error {
	switch {
	case s.Image == "" || strings.ContainsAny(s.Image, " \t\n"):
		return fmt.Errorf("%w: the image is a reference", ErrStep)
	case len(s.Commands) == 0:
		return fmt.Errorf("%w: a step has no commands", ErrStep)
	case len(s.Files) > 0:
		return fmt.Errorf("%w: a step's pod cannot be given files yet (a secret of an ecr store): run it on a container Station", ErrStep)
	case !filepath.IsAbs(s.Workspace):
		return fmt.Errorf("%w: the workspace is an absolute path", ErrStep)
	case len(validation.IsValidLabelValue(filepath.Base(s.Workspace))) > 0:
		return fmt.Errorf("%w: the workspace's name is a label value", ErrStep)
	case s.Timeout < 0:
		return fmt.Errorf("%w: the timeout is negative", ErrStep)
	}
	for _, kv := range s.Env {
		name, _, ok := strings.Cut(kv, "=")
		if !ok || !envName.MatchString(name) {
			return fmt.Errorf("%w: an environment entry is not NAME=value", ErrStep)
		}
	}
	return nil
}

// labels are the labels of a step's pod: managed by Launchway, the run and the Station that made it, the pod's own name, and the hash of
// the workspace, which Cleanup selects by. A label value cannot hold a slash or a colon, so the workspace's absolute path is hashed.
func (e *Executor) labels(s agent.Step, pod string) map[string]string {
	return map[string]string{
		labelManaged:   managedBy,
		labelRun:       filepath.Base(s.Workspace),
		labelStation:   e.cfg.Station,
		labelPod:       pod,
		labelWorkspace: workspaceHash(s.Workspace),
	}
}

// Cancel stops every step that is running: each step's context ends, so its Run stops the step and returns, with the reason kept for the
// step. A cancelled step is not reported as timed out or out of memory.
func (e *Executor) Cancel(reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for st := range e.running {
		st.cancelled = reason
		st.cancel()
	}
}

// watchStop cancels one step when its Stop closes. The caller defers what it returns.
func (e *Executor) watchStop(ctx context.Context, s agent.Step, st *stepRun) (end func()) {
	return agent.OnStop(ctx, filepath.Base(s.Workspace), s.Stop, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		st.cancelled = "the server asked for the step to be stopped"
		st.cancel()
	})
}

// track registers a step for Cancel and the reaper; untrack removes it when Run ends.
func (e *Executor) track(cancel context.CancelFunc, pod string) *stepRun {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := &stepRun{cancel: cancel, pod: pod}
	e.running[st] = struct{}{}
	return st
}

func (e *Executor) untrack(st *stepRun) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.running, st)
}

// cancelled returns the reason a step was cancelled, or empty.
func (e *Executor) cancelled(st *stepRun) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return st.cancelled
}

// active says whether a step of this process runs in the pod.
func (e *Executor) active(pod string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for st := range e.running {
		if st.pod == pod {
			return true
		}
	}
	return false
}

// Cleanup removes the pods made for the step's workspace, with grace zero. Run removes its own pod before it returns, so what is left is
// a pod Run could not remove because its context had ended; Cleanup removes it under the caller's context.
func (e *Executor) Cleanup(ctx context.Context, s agent.Step) error {
	return e.deletePodsOf(ctx, s)
}

// ForceCleanup ends the step's pods and removes them, under ctx: a pod deleted with grace zero is killed at once, and then removed. A pod
// already gone, or already being removed, is not an error.
func (e *Executor) ForceCleanup(ctx context.Context, s agent.Step) error {
	return e.deletePodsOf(ctx, s)
}

// stationSelector selects the pods this Station made: managed by Launchway, and labelled with this Station. A pod of another Station, or one
// that is not managed here, is never selected, whatever its other labels.
func (e *Executor) stationSelector() string {
	return labelManaged + "=" + managedBy + "," + labelStation + "=" + e.cfg.Station
}

// deletePodsOf deletes, with grace zero, every pod of this Station labelled with the step's workspace.
func (e *Executor) deletePodsOf(ctx context.Context, s agent.Step) error {
	if !filepath.IsAbs(s.Workspace) {
		return fmt.Errorf("%w: a workspace is needed to find the step's pods", ErrStep)
	}
	return e.deleteSelected(ctx, e.stationSelector()+","+labelWorkspace+"="+workspaceHash(s.Workspace))
}

// EndLeft ends and removes every pod of a step of this Station, whatever its workspace: a Station's name is its own, so an earlier run of its
// program made them. It is called before this process runs any step.
func (e *Executor) EndLeft(ctx context.Context, _ string) error {
	return e.deleteSelected(ctx, e.stationSelector()+","+labelWorkspace)
}

// deleteSelected deletes, with grace zero, the pods a selector gives.
func (e *Executor) deleteSelected(ctx context.Context, selector string) error {
	list, err := e.client.CoreV1().Pods(e.cfg.Namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return err
	}
	var errs []error
	for _, p := range list.Items {
		if err := e.deletePod(ctx, p.Name, p.UID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// workspaceHash is the value of the workspace label: the first 40 hex digits of the SHA-256 of the workspace's absolute path, a value a
// label can hold.
func workspaceHash(path string) string {
	return sha256Hex(path)[:40]
}

// isGone reports whether an error from the API server is one a delete may ignore: the pod is already gone or already being removed.
func isGone(err error) bool {
	return apierrors.IsNotFound(err) || apierrors.IsConflict(err)
}

// lockedWriter serializes writes to a writer. The two streams of a step share one mutex, so the output of both reaches the step's writers
// one write at a time.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
