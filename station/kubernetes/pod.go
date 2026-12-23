package kubernetes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// keepAlive is the command of each container of a step's pod: the container stays up, and the step's script is run in it by an exec, so
// that the step's exit status and output come from the exec stream. The image needs sh and sleep, as the step needs sh.
func keepAlive() []string {
	return []string{"sh", "-c", "trap 'exit 0' TERM INT; while true; do sleep 3600 & wait $!; done"}
}

// homeEnv is set in the step container: the step's home directory and the caches under it, which stay writable when the root filesystem is
// read-only. The step's own environment is exported when it starts, so it wins over these.
func homeEnv() []corev1.EnvVar {
	return []corev1.EnvVar{
		{Name: "HOME", Value: stepHome},
		{Name: "XDG_CACHE_HOME", Value: stepHome + "/.cache"},
		{Name: "XDG_CONFIG_HOME", Value: stepHome + "/.config"},
		{Name: "XDG_DATA_HOME", Value: stepHome + "/.local/share"},
		{Name: "PIP_CACHE_DIR", Value: stepHome + "/.cache/pip"},
		{Name: "npm_config_cache", Value: stepHome + "/.npm"},
		{Name: "GOCACHE", Value: stepHome + "/.cache/go-build"},
	}
}

// newPodName is the name of one step attempt's pod: "launchway-" and ten random hex digits, a valid DNS label that no other attempt uses.
func newPodName() (string, error) {
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("kubernetes: a pod name: %w", err)
	}
	return "launchway-" + hex.EncodeToString(b[:]), nil
}

// podFor is the pod of a step attempt: the step's container with the step's image, the helper container with the workspace, and the
// volumes both share, with users of its own where the step may install packages.
func (e *Executor) podFor(s agent.Step, name string) *corev1.Pod {
	sandbox := &corev1.SecurityContext{
		AllowPrivilegeEscalation: ptr(false),
		Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		ReadOnlyRootFilesystem:   ptr(true),
	}
	shared := []corev1.VolumeMount{{Name: "workspace", MountPath: workspaceDir}, {Name: "launchway", MountPath: "/launchway"}}
	// The helper writes the step's home directory during the copy in, so the home volume is mounted in both containers, at one path.
	home := corev1.VolumeMount{Name: "home", MountPath: homeVolume}
	stepMounts := append(append([]corev1.VolumeMount{}, shared...), home, corev1.VolumeMount{Name: "tmp", MountPath: "/tmp"})
	helperMounts := append(append([]corev1.VolumeMount{}, shared...), home)

	share, disk := e.most.Share(s, e.cpuLimit.MilliValue()), diskOf(e.ephemeral, len(s.Services))
	step := corev1.Container{
		Name: stepContainer, Image: s.Image, ImagePullPolicy: corev1.PullIfNotPresent,
		Command: keepAlive(), WorkingDir: workspaceDir, Env: homeEnv(),
		Resources: e.resources(s, share.Step, disk.step), SecurityContext: sandbox, VolumeMounts: stepMounts,
	}
	helper := corev1.Container{
		Name: helperContainer, Image: e.cfg.HelperImage, ImagePullPolicy: corev1.PullIfNotPresent,
		Command: keepAlive(), WorkingDir: workspaceDir,
		Resources: helperResources(), SecurityContext: sandbox, VolumeMounts: helperMounts,
	}
	memory := func(size string) *resource.Quantity { q := resource.MustParse(size); return &q }
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: e.labels(s, name),
			Annotations: map[string]string{
				annoImage:     s.Image,
				annoWorkspace: s.Workspace,
			},
		},
		Spec: corev1.PodSpec{
			RestartPolicy:                 corev1.RestartPolicyNever,
			TerminationGracePeriodSeconds: ptr(int64(5)),
			AutomountServiceAccountToken:  ptr(e.cfg.ServiceAccount != ""),
			ServiceAccountName:            e.cfg.ServiceAccount,
			NodeSelector:                  e.cfg.NodeSelector,
			PriorityClassName:             e.cfg.PriorityClassName,
			SecurityContext: &corev1.PodSecurityContext{
				RunAsNonRoot: ptr(true),
				RunAsUser:    ptr(int64(uid)),
				RunAsGroup:   ptr(int64(uid)),
				// No FSGroup: with one, Kubernetes sets the set-group-id bit on every volume's root, and every directory a step makes
				// under it inherits that bit. An emptyDir is writable by every user without it.
				SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
			},
			Containers: append([]corev1.Container{step, helper}, serviceContainers(s.Services, share.Services, disk.service)...),
			Volumes: []corev1.Volume{
				{Name: "workspace", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
				{Name: "launchway", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory, SizeLimit: memory("16Mi")}}},
				{Name: "home", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
				{Name: "tmp", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory, SizeLimit: memory("768Mi")}}},
			},
		},
	}
	for _, secret := range e.cfg.ImagePullSecrets {
		pod.Spec.ImagePullSecrets = append(pod.Spec.ImagePullSecrets, corev1.LocalObjectReference{Name: secret})
	}
	if installs, _ := e.users(); installs && s.Strict == "" {
		e.asInstaller(pod)
	}
	return pod
}

// resources is what the step's container asks of the cluster: the CPU and memory it is promised and the most it may use, and its ephemeral
// storage limit. What the step does not say is the operator's: the CPU request, and the memory, which is both request and limit. Its share of the
// CPUs and of the disk is what its services leave it. A request is never above its limit.
func (e *Executor) resources(s agent.Step, share int64, disk resource.Quantity) corev1.ResourceRequirements {
	z := s.Size
	cpu, cpuLimit := e.cpu.DeepCopy(), *resource.NewMilliQuantity(share, resource.DecimalSI)
	if z.CPUMillis > 0 {
		cpu = *resource.NewMilliQuantity(int64(z.CPUMillis), resource.DecimalSI)
	}
	memory, memoryLimit := e.memory.DeepCopy(), e.memory.DeepCopy()
	if z.MemoryBytes > 0 {
		memory = *resource.NewQuantity(z.MemoryBytes, resource.BinarySI)
	}
	if m := z.MemoryLimit(); m > 0 {
		memoryLimit = *resource.NewQuantity(m, resource.BinarySI)
	}
	if cpu.Cmp(cpuLimit) > 0 {
		cpu = cpuLimit.DeepCopy()
	}
	if memory.Cmp(memoryLimit) > 0 {
		memory = memoryLimit.DeepCopy()
	}
	return corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceMemory: memory, corev1.ResourceCPU: cpu},
		Limits:   corev1.ResourceList{corev1.ResourceMemory: memoryLimit, corev1.ResourceEphemeralStorage: disk, corev1.ResourceCPU: cpuLimit},
	}
}

// helperResources is what the helper container asks: enough to stream a workspace in and out, whatever a step is given. Its memory holds
// the pages of the files it writes only until they reach the disk. Its ephemeral storage is its own logs; the workspace is a volume the
// pod's limits bound together.
func helperResources() corev1.ResourceRequirements {
	q := resource.MustParse
	return corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceMemory: q("128Mi"), corev1.ResourceCPU: q("50m")},
		Limits:   corev1.ResourceList{corev1.ResourceMemory: q("128Mi"), corev1.ResourceCPU: q("1"), corev1.ResourceEphemeralStorage: q("64Mi")},
	}
}

// create makes the pod and returns it as the API server stored it. A quota the API server refuses is the capacity wait, and anything else is
// a pod that cannot start.
func (e *Executor) create(ctx context.Context, pod *corev1.Pod) (*corev1.Pod, error) {
	made, err := e.client.CoreV1().Pods(e.cfg.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	if err == nil {
		return made, nil
	}
	if isQuotaRefusal(err) {
		return nil, &CapacityError{Code: WaitQuotaFull, Reason: "waiting for room in the namespace: its quota refused pod " + pod.Name, Err: err}
	}
	return nil, &StartError{Reason: "creating pod " + pod.Name, Err: err}
}

// deletePod deletes a pod with grace zero, which ends its containers at once. The delete carries the UID of the pod the caller listed or
// made, so a pod that has been replaced under the same name is not deleted: the API server refuses it with a conflict. A pod already gone,
// or replaced, is not an error.
func (e *Executor) deletePod(ctx context.Context, name string, uid types.UID) error {
	err := e.client.CoreV1().Pods(e.cfg.Namespace).Delete(ctx, name, metav1.DeleteOptions{
		GracePeriodSeconds: ptr(int64(0)),
		Preconditions:      &metav1.Preconditions{UID: &uid},
	})
	if err != nil && !isGone(err) {
		return fmt.Errorf("kubernetes: deleting pod %s: %w", name, err)
	}
	return nil
}

// sha256Hex is the lower-case hex SHA-256 of a text.
func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// ptr returns a pointer to a copy of v.
func ptr[T any](v T) *T { return &v }
