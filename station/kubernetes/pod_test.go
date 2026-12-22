package kubernetes

import (
	"cmp"
	"fmt"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

// podUnderTest is the pod a step of the test makes, with the executor's default settings.
func podUnderTest(t *testing.T, mod func(*Config)) *corev1.Pod {
	t.Helper()
	e, _, _ := testExecutor(t, nil, newFakeHost(t), mod)
	s := stepOf(t, "echo hi")
	return e.podFor(s, "launchway-abc")
}

func TestThePodSpecIsTheSandbox(t *testing.T) {
	pod := podUnderTest(t, nil)
	spec := pod.Spec
	checkPodLevel(t, spec)
	checkContainers(t, spec.Containers)
}

// checkPodLevel checks the sandbox settings of the pod as a whole.
func checkPodLevel(t *testing.T, spec corev1.PodSpec) {
	t.Helper()
	if spec.RestartPolicy != corev1.RestartPolicyNever {
		t.Errorf("restart policy %q: want Never", spec.RestartPolicy)
	}
	if spec.TerminationGracePeriodSeconds == nil || *spec.TerminationGracePeriodSeconds != 5 {
		t.Errorf("termination grace %v: want 5", spec.TerminationGracePeriodSeconds)
	}
	if spec.HostNetwork || spec.HostPID || spec.HostIPC {
		t.Errorf("host namespaces are shared: network %v, pid %v, ipc %v", spec.HostNetwork, spec.HostPID, spec.HostIPC)
	}
	if spec.AutomountServiceAccountToken == nil || *spec.AutomountServiceAccountToken {
		t.Errorf("automount of the service account token without an account: want an explicit false")
	}
	checkPodSecurity(t, spec.SecurityContext)
}

// checkPodSecurity checks the pod's security context: the user, the seccomp profile and no fsGroup.
func checkPodSecurity(t *testing.T, sc *corev1.PodSecurityContext) {
	t.Helper()
	if sc == nil || sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot ||
		sc.RunAsUser == nil || *sc.RunAsUser != 1000 || sc.RunAsGroup == nil || *sc.RunAsGroup != 1000 {
		t.Errorf("pod security context %+v: want runAsNonRoot with uid and gid 1000", sc)
	}
	if sc.SeccompProfile == nil || sc.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
		t.Errorf("seccomp profile %+v: want RuntimeDefault", sc.SeccompProfile)
	}
	if sc.FSGroup != nil {
		t.Errorf("fsGroup %d: want none, as the old executor left it out", *sc.FSGroup)
	}
}

// checkContainers checks the sandbox settings of each container of the pod: the step and the helper.
func checkContainers(t *testing.T, containers []corev1.Container) {
	t.Helper()
	if len(containers) != 2 {
		t.Fatalf("%d containers: want the step and the helper", len(containers))
	}
	for _, c := range containers {
		sc := c.SecurityContext
		if sc == nil || sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation {
			t.Errorf("container %s: allowPrivilegeEscalation is not false", c.Name)
		}
		if sc.Capabilities == nil || !reflect.DeepEqual(sc.Capabilities.Drop, []corev1.Capability{"ALL"}) || sc.Capabilities.Add != nil {
			t.Errorf("container %s: capabilities %+v: want drop ALL and none added", c.Name, sc.Capabilities)
		}
		if sc.ReadOnlyRootFilesystem == nil || !*sc.ReadOnlyRootFilesystem {
			t.Errorf("container %s: readOnlyRootFilesystem is not true", c.Name)
		}
		if sc.Privileged != nil && *sc.Privileged {
			t.Errorf("container %s: privileged", c.Name)
		}
		if c.ImagePullPolicy != corev1.PullIfNotPresent {
			t.Errorf("container %s: pull policy %q: want IfNotPresent", c.Name, c.ImagePullPolicy)
		}
	}
}

func TestTheStepRunsTheDigestAndTheHelperRunsTheHelperImage(t *testing.T) {
	pod := podUnderTest(t, nil)
	step, helper := pod.Spec.Containers[0], pod.Spec.Containers[1]
	if step.Name != stepContainer || helper.Name != helperContainer {
		t.Fatalf("containers %s and %s: want %s and %s", step.Name, helper.Name, stepContainer, helperContainer)
	}
	if !strings.HasSuffix(step.Image, "@sha256:"+strings.Repeat("a", 64)) {
		t.Errorf("step image %q: want the digest the step was given", step.Image)
	}
	if helper.Image != defaultHelper {
		t.Errorf("helper image %q: want %q", helper.Image, defaultHelper)
	}
}

func TestTheWorkspaceIsNeverMountedFromTheHost(t *testing.T) {
	pod := podUnderTest(t, nil)
	for _, v := range pod.Spec.Volumes {
		if v.HostPath != nil || v.PersistentVolumeClaim != nil {
			t.Errorf("volume %s is a host path or a claim: the workspace must never be mounted", v.Name)
		}
	}
	want := map[string]string{"workspace": "/workspace", "launchway": "/launchway"}
	for _, c := range pod.Spec.Containers {
		for _, m := range c.VolumeMounts {
			if want[m.Name] != "" && m.MountPath != want[m.Name] {
				t.Errorf("container %s mounts %s at %s", c.Name, m.Name, m.MountPath)
			}
		}
	}
}

func TestTheVolumesAreEmptyDirsWithTmpfsWhereTheOldExecutorHadThem(t *testing.T) {
	pod := podUnderTest(t, nil)
	vols := map[string]corev1.Volume{}
	for _, v := range pod.Spec.Volumes {
		vols[v.Name] = v
	}
	for _, name := range []string{"workspace", "launchway", "home", "tmp"} {
		v, ok := vols[name]
		if !ok || v.EmptyDir == nil {
			t.Fatalf("volume %s: want an emptyDir", name)
		}
	}
	if vols["workspace"].EmptyDir.Medium != "" {
		t.Errorf("workspace medium %q: want the default disk", vols["workspace"].EmptyDir.Medium)
	}
	for _, name := range []string{"launchway", "tmp"} {
		if vols[name].EmptyDir.Medium != corev1.StorageMediumMemory {
			t.Errorf("volume %s medium %q: want memory (tmpfs)", name, vols[name].EmptyDir.Medium)
		}
	}
	if got := vols["tmp"].EmptyDir.SizeLimit; got == nil || got.Cmp(resource.MustParse("768Mi")) != 0 {
		t.Errorf("tmp size limit %v: want 768Mi", got)
	}
}

func TestTheStepHasItsHomeAndTmpAndTheHelperHasTheHome(t *testing.T) {
	pod := podUnderTest(t, nil)
	step := pod.Spec.Containers[0]
	have := map[string]string{}
	for _, m := range step.VolumeMounts {
		have[m.MountPath] = m.Name
	}
	if have["/tmp"] != "tmp" || have[homeVolume] != "home" {
		t.Errorf("step mounts %v: want /tmp and %s", have, homeVolume)
	}
	helper := map[string]string{}
	for _, m := range pod.Spec.Containers[1].VolumeMounts {
		helper[m.MountPath] = m.Name
	}
	if helper[homeVolume] != "home" {
		t.Errorf("helper mounts %v: want the home volume at %s, where the step sees it", helper, homeVolume)
	}
	if _, ok := helper["/tmp"]; ok {
		t.Errorf("helper mounts /tmp: want none")
	}
	env := map[string]string{}
	for _, e := range step.Env {
		env[e.Name] = e.Value
	}
	if env["HOME"] != stepHome || env["XDG_CACHE_HOME"] != stepHome+"/.cache" {
		t.Errorf("home environment %v: want HOME in the home directory", env)
	}
}

func TestTheServiceAccountIsMountedOnlyWhenOneIsConfigured(t *testing.T) {
	pod := podUnderTest(t, func(c *Config) { c.ServiceAccount = "builder" })
	if pod.Spec.AutomountServiceAccountToken == nil || !*pod.Spec.AutomountServiceAccountToken {
		t.Error("with an account, the token is not mounted")
	}
	if pod.Spec.ServiceAccountName != "builder" {
		t.Errorf("service account %q: want builder", pod.Spec.ServiceAccountName)
	}
}

func TestThePodCarriesItsPullSecretsNodeSelectorAndPriority(t *testing.T) {
	pod := podUnderTest(t, func(c *Config) {
		c.ImagePullSecrets = []string{"regcred"}
		c.NodeSelector = map[string]string{"pool": "builders"}
		c.PriorityClassName = "build-low"
	})
	if len(pod.Spec.ImagePullSecrets) != 1 || pod.Spec.ImagePullSecrets[0].Name != "regcred" {
		t.Errorf("pull secrets %v: want regcred", pod.Spec.ImagePullSecrets)
	}
	if pod.Spec.NodeSelector["pool"] != "builders" || pod.Spec.PriorityClassName != "build-low" {
		t.Errorf("node selector %v and priority %q: not copied", pod.Spec.NodeSelector, pod.Spec.PriorityClassName)
	}
}

func TestThePodIsLabelledByTheStationRunAndWorkspace(t *testing.T) {
	e, _, _ := testExecutor(t, nil, newFakeHost(t), nil)
	s := stepOf(t, "true")
	pod := e.podFor(s, "launchway-abc")
	want := map[string]string{
		"app.kubernetes.io/managed-by": "Launchway",
		"launchway.dev/run":            "11111111-2222-3333-4444-555555555555",
		"launchway.dev/station":        "station-test",
		"launchway.dev/pod":            "launchway-abc",
		"launchway.station.workspace":  workspaceHash(s.Workspace),
	}
	for k, v := range want {
		if pod.Labels[k] != v {
			t.Errorf("label %s = %q: want %q", k, pod.Labels[k], v)
		}
	}
	if len(pod.Labels["launchway.station.workspace"]) > 63 || strings.ContainsAny(pod.Labels["launchway.station.workspace"], "/:") {
		t.Errorf("workspace label %q is not a label value", pod.Labels["launchway.station.workspace"])
	}
	if pod.Annotations["launchway.dev/image"] != s.Image || pod.Annotations["launchway.dev/workspace"] != s.Workspace {
		t.Errorf("annotations %v: want the image and the workspace", pod.Annotations)
	}
}

func TestACPULimitBelowTheRequestLowersTheRequest(t *testing.T) {
	limited := podUnderTest(t, func(c *Config) { c.CPULimit = "200m"; c.CPU = "500m" })
	c := limited.Spec.Containers[0]
	if got := c.Resources.Limits.Cpu().String(); got != "200m" {
		t.Errorf("cpu limit %s: want 200m when asked", got)
	}
	if got := c.Resources.Requests.Cpu().String(); got != "200m" {
		t.Errorf("cpu request %s: want it lowered to the limit", got)
	}
}

func TestTheEphemeralStorageLimitIsFromConfig(t *testing.T) {
	for want, set := range map[string]string{"20Gi": "", "3Gi": "3Gi"} {
		c := podUnderTest(t, func(c *Config) { c.EphemeralStorage = cmp.Or(set, c.EphemeralStorage) }).Spec.Containers[0]
		if got := c.Resources.Limits.StorageEphemeral().String(); got != want {
			t.Errorf("%s ephemeral storage limit %s: want %s", c.Name, got, want)
		}
	}
}

// A step's container has the sizes of the Config, and the helper keeps small ones of its own whatever a step is given.
func TestAStepsSizeIsNotGivenToItsHelper(t *testing.T) {
	sizes := func(c corev1.Container) string {
		return fmt.Sprintf("%s/%s/%s/%s/%s", c.Resources.Requests.Cpu(), c.Resources.Limits.Cpu(), c.Resources.Requests.Memory(), c.Resources.Limits.Memory(),
			c.Resources.Limits.StorageEphemeral())
	}
	for name, c := range map[string]struct {
		set  func(*Config)
		step string
	}{
		"the defaults": {func(*Config) {}, "250m/2/2Gi/2Gi/20Gi"},
		"set values":   {func(c *Config) { c.Memory, c.CPULimit, c.EphemeralStorage = "8Gi", "4", "40Gi" }, "250m/4/8Gi/8Gi/40Gi"},
	} {
		pod := podUnderTest(t, c.set)
		if got := sizes(pod.Spec.Containers[0]); got != c.step {
			t.Errorf("%s: the step is given %s, want %s", name, got, c.step)
		}
		if got := sizes(pod.Spec.Containers[1]); got != "50m/1/128Mi/128Mi/64Mi" {
			t.Errorf("%s: the helper is given %s", name, got)
		}
	}
}
