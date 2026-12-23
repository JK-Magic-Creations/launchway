package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// besideBytes bounds what is read of a check's output and of a service's last lines.
const besideBytes = 64 << 10

// isService says whether a container of a step's pod runs a service.
func isService(container string) bool { return strings.HasPrefix(container, serviceContainer) }

// serviceContainers are the containers of a step's services. A pod's containers share its network, so the step reaches them on localhost. They
// are held as the step is, but that they may write to their own file system, which a database needs and which goes with the pod. They run
// as the pod's user, and mount nothing: neither the workspace nor the step's files. Their environment is what the author wrote in the
// pipeline's file, never a secret, and it is in the pod's spec. cpus is the share of each, and disk what each may write.
func serviceContainers(services []agent.Service, cpus []int64, disk resource.Quantity) []corev1.Container {
	out := make([]corev1.Container, 0, len(services))
	for i, v := range services {
		c := corev1.Container{
			Name: serviceContainer + v.Name, Image: v.Image, ImagePullPolicy: corev1.PullIfNotPresent,
			Resources: serviceResources(v, cpus[i], disk),
			SecurityContext: &corev1.SecurityContext{
				AllowPrivilegeEscalation: ptr(false),
				Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
			},
		}
		for _, arg := range v.Command {
			c.Args = append(c.Args, literal(arg))
		}
		for _, kv := range v.Env {
			name, value, _ := strings.Cut(kv, "=")
			c.Env = append(c.Env, corev1.EnvVar{Name: name, Value: literal(value)})
		}
		out = append(out, c)
	}
	return out
}

// literal is a text of a container's spec that means itself: Kubernetes puts the value of a variable in place of $(NAME), and reads $$ as $.
func literal(s string) string { return strings.ReplaceAll(s, "$", "$$") }

// serviceResources is what a service's container asks: the memory it says, or that of a service that says none, as request and limit, and
// the CPU it says. One that says no CPU is promised little and may use its share.
func serviceResources(v agent.Service, share int64, disk resource.Quantity) corev1.ResourceRequirements {
	memory := *resource.NewQuantity(v.Memory(), resource.BinarySI)
	cpu, most := resource.MustParse("100m"), *resource.NewMilliQuantity(share, resource.DecimalSI)
	if v.CPUMillis > 0 {
		cpu = *resource.NewMilliQuantity(int64(v.CPUMillis), resource.DecimalSI)
	}
	if cpu.Cmp(most) > 0 {
		cpu = most.DeepCopy()
	}
	return corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceMemory: memory, corev1.ResourceCPU: cpu},
		Limits:   corev1.ResourceList{corev1.ResourceMemory: memory.DeepCopy(), corev1.ResourceCPU: most, corev1.ResourceEphemeralStorage: disk.DeepCopy()},
	}
}

// serviceDisk is the most a service may write, where the step's disk allows it.
const serviceDisk = 4 << 30

// disks is how the operator's disk of a step is divided.
type disks struct{ step, service resource.Quantity }

// diskOf divides the disk of a step between it and its services: each service has serviceDisk, or less when all of them would have more than half.
// The limits of the containers add up to the operator's, and Kubernetes holds the whole pod to that sum, the workspace and the caches included.
func diskOf(all resource.Quantity, services int) disks {
	if services == 0 {
		return disks{step: all.DeepCopy()}
	}
	each := min(serviceDisk, all.Value()/2/int64(services))
	return disks{step: *resource.NewQuantity(all.Value()-each*int64(services), resource.BinarySI), service: *resource.NewQuantity(each, resource.BinarySI)}
}

// beside is the services in a step's pod.
type beside struct {
	e   *Executor
	pod string
}

// Check runs a command in the service's container, or in the helper's, which has the programs a check of the network needs and is on the
// same network.
func (b beside) Check(ctx context.Context, service string, inside bool, command []string) (exit int, said string, err error) {
	container := helperContainer
	if inside {
		container = serviceContainer + service
	}
	out := &firstBytes{left: besideBytes}
	exit, err = exitStatus(b.e.exec(ctx, b.pod, container, command, nil, out, out))
	return exit, out.String(), err
}

// firstBytes keeps the first bytes written to it and drops the rest. Both streams of a command are written to it at once.
type firstBytes struct {
	mu   sync.Mutex
	kept []byte
	left int
}

// Write keeps what there is room for and never fails.
func (f *firstBytes) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	keep := p[:min(len(p), f.left)]
	f.left -= len(keep)
	f.kept = append(f.kept, keep...)
	return len(p), nil
}

// String is what was kept.
func (f *firstBytes) String() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return string(f.kept)
}

// Ended says whether the service's container has ended.
func (b beside) Ended(ctx context.Context, service string) (over bool, how string, err error) {
	pod, err := b.e.client.CoreV1().Pods(b.e.cfg.Namespace).Get(ctx, b.pod, metav1.GetOptions{})
	if err != nil {
		return false, "", fmt.Errorf("kubernetes: looking up pod %s: %w", b.pod, err)
	}
	for _, st := range pod.Status.ContainerStatuses {
		if t := st.State.Terminated; st.Name == serviceContainer+service && t != nil {
			how = fmt.Sprintf("exit %d", t.ExitCode)
			if t.Reason == oomReason {
				how += ", out of memory: give it more with memory:"
			}
			return true, how, nil
		}
	}
	return false, "", nil
}

// Tail is the last lines the service wrote, from the pod's log: the one thing the executor reads there.
func (b beside) Tail(ctx context.Context, service string, lines int) (string, error) {
	rc, err := b.e.client.CoreV1().Pods(b.e.cfg.Namespace).GetLogs(b.pod, &corev1.PodLogOptions{
		Container: serviceContainer + service, TailLines: ptr(int64(lines)), LimitBytes: ptr(int64(besideBytes)),
	}).Stream(ctx)
	if err != nil {
		return "", fmt.Errorf("reading the log of the pod (the Station's role needs get on pods/log): %w", err)
	}
	out, err := io.ReadAll(io.LimitReader(rc, besideBytes))
	return string(out), errors.Join(err, rc.Close())
}
