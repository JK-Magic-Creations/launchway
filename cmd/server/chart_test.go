package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// The renders of deploy/chart read here are in cmd/server/testdata/chart, one for each values file of deploy/chart/ci: `helm template`
// of the chart, committed. The tests read them without helm, so every gate that runs the tests holds the chart to them;
// deploy/chart/check.sh renders the chart again, refuses a render that differs from the committed one, and refuses every values file of
// deploy/chart/refused by the schema and by the templates.

// The objects of a render, as far as the tests read them.
type (
	chartObject struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
		Metadata   struct {
			Name        string            `yaml:"name"`
			Namespace   string            `yaml:"namespace"`
			Labels      map[string]string `yaml:"labels"`
			Annotations map[string]string `yaml:"annotations"`
		} `yaml:"metadata"`
		Data           map[string]string `yaml:"data"`
		AutomountToken *bool             `yaml:"automountServiceAccountToken"`
		Rules          []chartRule       `yaml:"rules"`
		Subjects       []chartSubject    `yaml:"subjects"`
		Spec           chartSpec         `yaml:"spec"`
		file           string
		hasPodTemplate bool
		podLabels      map[string]string
		pod            chartPod
	}
	chartRule struct {
		APIGroups []string `yaml:"apiGroups"`
		Resources []string `yaml:"resources"`
		Verbs     []string `yaml:"verbs"`
	}
	chartSubject struct {
		Kind string `yaml:"kind"`
		Name string `yaml:"name"`
	}
	chartSpec struct {
		Replicas    *int     `yaml:"replicas"`
		ServiceName string   `yaml:"serviceName"`
		ClusterIP   string   `yaml:"clusterIP"`
		AccessModes []string `yaml:"accessModes"`
		Strategy    struct {
			Type string `yaml:"type"`
		} `yaml:"strategy"`
		UpdateStrategy struct {
			Type string `yaml:"type"`
		} `yaml:"updateStrategy"`
		Retention struct {
			WhenDeleted string `yaml:"whenDeleted"`
			WhenScaled  string `yaml:"whenScaled"`
		} `yaml:"persistentVolumeClaimRetentionPolicy"`
		Selector struct {
			MatchLabels map[string]string `yaml:"matchLabels"`
		} `yaml:"selector"`
		Template struct {
			Metadata struct {
				Labels map[string]string `yaml:"labels"`
			} `yaml:"metadata"`
			Spec chartPod `yaml:"spec"`
		} `yaml:"template"`
		ClaimTemplates []struct {
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
			Spec struct {
				AccessModes []string `yaml:"accessModes"`
			} `yaml:"spec"`
		} `yaml:"volumeClaimTemplates"`
		Ports []struct {
			Name       string `yaml:"name"`
			Port       int    `yaml:"port"`
			TargetPort any    `yaml:"targetPort"`
		} `yaml:"ports"`
		PolicyTypes    []string         `yaml:"policyTypes"`
		PodSelector    *chartSelector   `yaml:"podSelector"`
		EndpointSelect *chartSelector   `yaml:"endpointSelector"`
		Ingress        []map[string]any `yaml:"ingress"`
		Egress         []map[string]any `yaml:"egress"`
		TLS            []struct {
			SecretName string `yaml:"secretName"`
		} `yaml:"tls"`
	}
	chartSelector struct {
		MatchLabels map[string]string `yaml:"matchLabels"`
	}
	chartPod struct {
		AutomountToken     *bool  `yaml:"automountServiceAccountToken"`
		ServiceAccountName string `yaml:"serviceAccountName"`
		HostNetwork        bool   `yaml:"hostNetwork"`
		HostPID            bool   `yaml:"hostPID"`
		HostIPC            bool   `yaml:"hostIPC"`
		Grace              int    `yaml:"terminationGracePeriodSeconds"`
		SecurityContext    struct {
			RunAsNonRoot *bool  `yaml:"runAsNonRoot"`
			RunAsUser    int    `yaml:"runAsUser"`
			FsGroup      int    `yaml:"fsGroup"`
			FsGroupPol   string `yaml:"fsGroupChangePolicy"`
			Seccomp      struct {
				Type string `yaml:"type"`
			} `yaml:"seccompProfile"`
		} `yaml:"securityContext"`
		TopologySpread []map[string]any `yaml:"topologySpreadConstraints"`
		InitContainers []chartContainer `yaml:"initContainers"`
		Containers     []chartContainer `yaml:"containers"`
		Volumes        []chartVolume    `yaml:"volumes"`
	}
	chartContainer struct {
		Name            string   `yaml:"name"`
		Image           string   `yaml:"image"`
		Command         []string `yaml:"command"`
		Args            []string `yaml:"args"`
		Env             []any    `yaml:"env"`
		EnvFrom         []any    `yaml:"envFrom"`
		SecurityContext struct {
			Privileged   *bool `yaml:"privileged"`
			Escalation   *bool `yaml:"allowPrivilegeEscalation"`
			ReadOnlyRoot *bool `yaml:"readOnlyRootFilesystem"`
			RunAsNonRoot *bool `yaml:"runAsNonRoot"`
			Capabilities struct {
				Add  []string `yaml:"add"`
				Drop []string `yaml:"drop"`
			} `yaml:"capabilities"`
		} `yaml:"securityContext"`
		Resources struct {
			Requests map[string]any `yaml:"requests"`
			Limits   map[string]any `yaml:"limits"`
		} `yaml:"resources"`
		Mounts []struct {
			Name      string `yaml:"name"`
			MountPath string `yaml:"mountPath"`
			ReadOnly  bool   `yaml:"readOnly"`
			SubPath   string `yaml:"subPath"`
		} `yaml:"volumeMounts"`
		Lifecycle struct {
			PreStop struct {
				Sleep struct {
					Seconds int `yaml:"seconds"`
				} `yaml:"sleep"`
			} `yaml:"preStop"`
		} `yaml:"lifecycle"`
		Readiness *chartProbe `yaml:"readinessProbe"`
		Liveness  *chartProbe `yaml:"livenessProbe"`
		Startup   *chartProbe `yaml:"startupProbe"`
		Ports     []struct {
			Name          string `yaml:"name"`
			ContainerPort int    `yaml:"containerPort"`
		} `yaml:"ports"`
	}
	chartProbe struct {
		HTTPGet struct {
			Path string `yaml:"path"`
			Port string `yaml:"port"`
		} `yaml:"httpGet"`
		PeriodSeconds    int `yaml:"periodSeconds"`
		FailureThreshold int `yaml:"failureThreshold"`
	}
	chartVolume struct {
		Name     string `yaml:"name"`
		HostPath any    `yaml:"hostPath"`
		EmptyDir *struct {
			Medium string `yaml:"medium"`
		} `yaml:"emptyDir"`
		Secret *struct {
			SecretName string `yaml:"secretName"`
		} `yaml:"secret"`
		Projected *struct {
			Sources []struct {
				Secret *struct {
					Name  string `yaml:"name"`
					Items []struct {
						Key  string `yaml:"key"`
						Path string `yaml:"path"`
					} `yaml:"items"`
				} `yaml:"secret"`
			} `yaml:"sources"`
		} `yaml:"projected"`
		PVC *struct {
			ClaimName string `yaml:"claimName"`
		} `yaml:"persistentVolumeClaim"`
		ConfigMap *struct {
			Name string `yaml:"name"`
		} `yaml:"configMap"`
	}
)

// chartRender is one render: its objects, in the order helm wrote them.
type chartRender struct {
	name    string
	objects []chartObject
}

// chartRenders reads every committed render. It fails when there is none, and when a render holds no workload: a gate that reads an
// empty render checks nothing.
func chartRenders(t *testing.T) []chartRender {
	t.Helper()
	root := testlib.Root(t)
	files, err := fs.Glob(os.DirFS(root), "cmd/server/testdata/chart/*.yaml")
	if err != nil || len(files) < 4 {
		t.Fatalf("the committed renders of the chart are missing (run deploy/chart/check.sh update): %v %v", files, err)
	}
	var out []chartRender
	for _, f := range files {
		raw, rerr := os.ReadFile(filepath.Join(root, f))
		if rerr != nil {
			t.Fatal(rerr)
		}
		r := chartRender{name: strings.TrimSuffix(path.Base(f), ".yaml")}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		for {
			var o chartObject
			if derr := dec.Decode(&o); errors.Is(derr, io.EOF) {
				break
			} else if derr != nil {
				t.Fatalf("%s: %v", f, derr)
			}
			if o.Kind == "" {
				continue
			}
			o.file = f
			switch o.Kind {
			case "Deployment", "StatefulSet", "Job":
				o.hasPodTemplate, o.pod, o.podLabels = true, o.Spec.Template.Spec, o.Spec.Template.Metadata.Labels
			}
			r.objects = append(r.objects, o)
		}
		if len(r.pods()) == 0 {
			t.Fatalf("%s holds no workload", f)
		}
		out = append(out, r)
	}
	return out
}

func (r chartRender) pods() []chartObject {
	var out []chartObject
	for _, o := range r.objects {
		if o.hasPodTemplate {
			out = append(out, o)
		}
	}
	return out
}

func (r chartRender) of(kind string) []chartObject {
	var out []chartObject
	for _, o := range r.objects {
		if o.Kind == kind {
			out = append(out, o)
		}
	}
	return out
}

func (o chartObject) component() string { return o.podLabels["app.kubernetes.io/component"] }

func (o chartObject) isMigrate() bool { return strings.HasPrefix(o.component(), "migrate") }

func (o chartObject) label() string { return o.Kind + "/" + o.Metadata.Name }

// containers are the init containers and then the containers of a pod.
func (p chartPod) containers() []chartContainer {
	return append(slices.Clone(p.InitContainers), p.Containers...)
}

func (p chartPod) volume(name string) (chartVolume, bool) {
	for _, v := range p.Volumes {
		if v.Name == name {
			return v, true
		}
	}
	return chartVolume{}, false
}

// secretNames are the Secrets a pod's volumes read.
func (p chartPod) secretNames() []string {
	var out []string
	for _, v := range p.Volumes {
		if v.Secret != nil {
			out = append(out, v.Secret.SecretName)
		}
		if v.Projected != nil {
			for _, s := range v.Projected.Sources {
				if s.Secret != nil {
					out = append(out, s.Secret.Name)
				}
			}
		}
	}
	return out
}

func eachPod(t *testing.T, check func(t *testing.T, r chartRender, o chartObject)) {
	t.Helper()
	for _, r := range chartRenders(t) {
		for _, o := range r.pods() {
			t.Run(r.name+"/"+o.label(), func(t *testing.T) { check(t, r, o) })
		}
	}
}

func TestChartEveryPodRunsLockedDown(t *testing.T) {
	eachPod(t, func(t *testing.T, _ chartRender, o chartObject) {
		p := o.pod
		sc := p.SecurityContext
		if !isTrue(sc.RunAsNonRoot) || sc.RunAsUser == 0 {
			t.Error("the pod may run as root")
		}
		if sc.Seccomp.Type != "RuntimeDefault" {
			t.Errorf("the pod's system calls are not filtered: %q", sc.Seccomp.Type)
		}
		if p.HostNetwork || p.HostPID || p.HostIPC {
			t.Error("the pod shares the host's namespaces")
		}
		for _, v := range p.Volumes {
			if v.HostPath != nil {
				t.Errorf("the volume %s is a path of the host", v.Name)
			}
		}
		for _, c := range p.containers() {
			s := c.SecurityContext
			switch {
			case s.Privileged != nil && *s.Privileged:
				t.Errorf("%s is privileged", c.Name)
			case !isFalse(s.Escalation):
				t.Errorf("%s may gain privileges", c.Name)
			case !isTrue(s.ReadOnlyRoot):
				t.Errorf("%s writes to its image", c.Name)
			case !isTrue(s.RunAsNonRoot):
				t.Errorf("%s does not say it runs as a user that is not root", c.Name)
			case len(s.Capabilities.Add) != 0:
				t.Errorf("%s adds capabilities %v", c.Name, s.Capabilities.Add)
			case strings.Join(s.Capabilities.Drop, ",") != "ALL":
				t.Errorf("%s does not drop every capability", c.Name)
			}
		}
	})
}

func TestChartEveryContainerIsBounded(t *testing.T) {
	eachPod(t, func(t *testing.T, _ chartRender, o chartObject) {
		for _, c := range o.pod.containers() {
			for _, need := range []struct {
				set  map[string]any
				what string
			}{{c.Resources.Requests, "requests.cpu"}, {c.Resources.Requests, "requests.memory"}, {c.Resources.Limits, "limits.cpu"}, {c.Resources.Limits, "limits.memory"}} {
				if need.set[strings.SplitN(need.what, ".", 2)[1]] == nil {
					t.Errorf("%s has no %s", c.Name, need.what)
				}
			}
		}
	})
}

func TestChartEveryImageIsNamedByDigest(t *testing.T) {
	eachPod(t, func(t *testing.T, _ chartRender, o chartObject) {
		for _, c := range o.pod.containers() {
			if !pinned().MatchString(c.Image) || strings.Contains(c.Image, ":latest@") {
				t.Errorf("%s: the image %q is not named by digest", c.Name, c.Image)
			}
		}
	})
}

func TestChartMountsNoServiceAccountTokenWhereItIsNotNeeded(t *testing.T) {
	for _, r := range chartRenders(t) {
		bound := map[string]bool{}
		for _, o := range r.of("RoleBinding") {
			for _, s := range o.Subjects {
				if s.Kind == "ServiceAccount" {
					bound[s.Name] = true
				}
			}
		}
		for _, o := range r.objects {
			switch o.Kind {
			case "ClusterRole", "ClusterRoleBinding":
				t.Errorf("%s: %s: nothing of the chart is cluster-wide", r.name, o.label())
			case "ServiceAccount":
				if isTrue(o.AutomountToken) != bound[o.Metadata.Name] {
					t.Errorf("%s: %s mounts its token: %v, and is bound to a Role: %v", r.name, o.label(), isTrue(o.AutomountToken), bound[o.Metadata.Name])
				}
			case "Role":
				for _, rule := range o.Rules {
					if slices.Contains(rule.Verbs, "*") || slices.Contains(rule.Resources, "*") || slices.Contains(rule.APIGroups, "*") {
						t.Errorf("%s: %s grants a wildcard", r.name, o.label())
					}
				}
			}
		}
		for _, o := range r.pods() {
			if needs := bound[o.pod.ServiceAccountName]; (needs && !isTrue(o.pod.AutomountToken)) || (!needs && !isFalse(o.pod.AutomountToken)) {
				t.Errorf("%s: %s: the token is mounted: %v, and its account is bound to a Role: %v", r.name, o.label(), o.pod.AutomountToken, needs)
			}
		}
	}
}

// The rights of the Station's Kubernetes executor are what the executor does and no more (station/kubernetes): it makes, looks at, lists
// and deletes pods of one namespace, opens the exec stream of its pods, and lists limit ranges and resource quotas.
func TestChartTheExecutorsRightsAreTheOnesItUses(t *testing.T) {
	want := []string{"/limitranges,resourcequotas:list", "/pods/exec:create", "/pods:create,delete,get,list"}
	found := false
	for _, r := range chartRenders(t) {
		for _, o := range r.of("Role") {
			found = true
			var got []string
			for _, rule := range o.Rules {
				verbs := slices.Clone(rule.Verbs)
				slices.Sort(verbs)
				got = append(got, strings.Join(rule.APIGroups, ",")+"/"+strings.Join(rule.Resources, ",")+":"+strings.Join(verbs, ","))
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%s: %s grants %v, the executor uses %v", r.name, o.label(), got, want)
			}
			if o.Metadata.Namespace == "" {
				t.Errorf("%s: %s names no namespace", r.name, o.label())
			}
		}
	}
	if !found {
		t.Fatal("no render holds the executor's Role")
	}
}

// networkPolicies are the policies of a render, standard and Cilium.
func (r chartRender) networkPolicies() []chartObject {
	return append(r.of("NetworkPolicy"), r.of("CiliumNetworkPolicy")...)
}

// selects says whether the policy's selector names only labels the pod has.
func selects(p chartObject, labels map[string]string) bool {
	sel := p.Spec.PodSelector
	if p.Kind == "CiliumNetworkPolicy" {
		sel = p.Spec.EndpointSelect
	}
	if sel == nil || len(sel.MatchLabels) == 0 {
		return false
	}
	for k, v := range sel.MatchLabels {
		if labels[k] != v {
			return false
		}
	}
	return true
}

func TestChartDeniesEverythingAndNamesEachPodsFlows(t *testing.T) {
	for _, r := range chartRenders(t) {
		deny := false
		for _, p := range r.networkPolicies() {
			sel := p.Spec.PodSelector
			if p.Kind == "CiliumNetworkPolicy" {
				sel = p.Spec.EndpointSelect
			}
			if sel != nil && len(sel.MatchLabels) == 0 {
				// A policy of every pod of the namespace: a default deny allows nothing at all.
				deny = true
				if p.Kind == "NetworkPolicy" && (len(p.Spec.Ingress) != 0 || len(p.Spec.Egress) != 0 || !slices.Contains(p.Spec.PolicyTypes, "Ingress") || !slices.Contains(p.Spec.PolicyTypes, "Egress")) {
					t.Errorf("%s: %s is not a default deny of both directions", r.name, p.label())
				}
				if p.Kind == "CiliumNetworkPolicy" && (len(p.Spec.Ingress) != 1 || len(p.Spec.Ingress[0]) != 0 || len(p.Spec.Egress) != 1 || len(p.Spec.Egress[0]) != 0) {
					t.Errorf("%s: %s is not a default deny of both directions", r.name, p.label())
				}
			}
		}
		if !deny {
			t.Errorf("%s: no default deny", r.name)
		}
		for _, o := range r.pods() {
			named := false
			for _, p := range r.networkPolicies() {
				if selects(p, o.podLabels) {
					named = true
				}
			}
			if !named {
				t.Errorf("%s: %s has no policy that names its flows", r.name, o.label())
			}
		}
		for _, p := range r.networkPolicies() {
			if strings.Contains(flatten(p.Spec.Egress)+flatten(p.Spec.Ingress), "0.0.0.0/0") || strings.Contains(flatten(p.Spec.Egress)+flatten(p.Spec.Ingress), "::/0") {
				t.Errorf("%s: %s opens a flow to every address", r.name, p.label())
			}
			if p.Kind == "NetworkPolicy" && p.Spec.PodSelector != nil && len(p.Spec.PodSelector.MatchLabels) != 0 {
				for _, rule := range p.Spec.Ingress {
					if rule["from"] == nil {
						t.Errorf("%s: %s lets every peer in", r.name, p.label())
					}
				}
				for _, rule := range p.Spec.Egress {
					if rule["to"] == nil {
						t.Errorf("%s: %s lets out to every peer", r.name, p.label())
					}
				}
			}
		}
	}
}

// flatten is the text of a rule list, for a search of it.
func flatten(v any) string {
	raw, err := yaml.Marshal(v)
	if err != nil {
		return ""
	}
	return string(raw)
}

func TestChartHoldsTheCiliumAndTheStandardPolicyApart(t *testing.T) {
	kinds := map[string]map[string]bool{}
	for _, r := range chartRenders(t) {
		kinds[r.name] = map[string]bool{}
		for _, p := range r.networkPolicies() {
			kinds[r.name][p.Kind] = true
		}
		if len(kinds[r.name]) != 1 {
			t.Errorf("%s: more than one authority for the traffic rules: %v", r.name, kinds[r.name])
		}
	}
	if !kinds["s3-cilium"]["CiliumNetworkPolicy"] || !kinds["minimal"]["NetworkPolicy"] {
		t.Errorf("the Cilium case has Cilium policies and the minimal case standard ones: %v", kinds)
	}
}

// The login the migrate Jobs hold is theirs alone: no other pod is told its name, mounts the Secret that holds its address, or runs
// the command that uses it. And no migrate Job holds an address the server uses.
func TestChartTheOwnerLoginIsTheMigrateJobsAlone(t *testing.T) {
	for _, r := range chartRenders(t) {
		var ownerSecrets, ownerLogins []string
		var others []string
		for _, o := range r.pods() {
			if o.isMigrate() {
				ownerSecrets = append(ownerSecrets, o.pod.secretNames()...)
				for _, c := range o.pod.Containers {
					for _, a := range c.Args {
						if v, ok := strings.CutPrefix(a, "-owner-login="); ok {
							ownerLogins = append(ownerLogins, v)
						}
					}
				}
			} else {
				others = append(others, o.pod.secretNames()...)
			}
		}
		if len(ownerSecrets) == 0 || len(ownerLogins) == 0 {
			if r.name != "station-standalone" {
				t.Errorf("%s: no migrate Job holds the owner login", r.name)
			}
			ownerLogins = []string{"lw_owner"}
		}
		for _, o := range r.pods() {
			if o.isMigrate() {
				for _, s := range o.pod.secretNames() {
					if slices.Contains(others, s) {
						t.Errorf("%s: %s mounts the Secret %s, which a pod of the server mounts too", r.name, o.label(), s)
					}
				}
				continue
			}
			for _, s := range o.pod.secretNames() {
				if slices.Contains(ownerSecrets, s) {
					t.Errorf("%s: %s mounts the owner's Secret %s", r.name, o.label(), s)
				}
			}
			for _, c := range o.pod.containers() {
				for _, a := range append(slices.Clone(c.Args), c.Command...) {
					if a == "migrate" || strings.Contains(a, "owner") {
						t.Errorf("%s: %s/%s is told of the owner login: %q", r.name, o.label(), c.Name, a)
					}
					for _, l := range ownerLogins {
						if strings.Contains(a, l) {
							t.Errorf("%s: %s/%s names the owner login %s", r.name, o.label(), c.Name, l)
						}
					}
				}
			}
		}
	}
}

func TestChartRendersNoSecretAndLeavesNoSecretInAConfigMap(t *testing.T) {
	shapes := []*regexp.Regexp{
		regexp.MustCompile(`[a-z][a-z0-9+.-]*://[^\s/@:]+:[^\s/@]+@`), // an address with a password in it
		regexp.MustCompile(`-----BEGIN`),                              // a key or a certificate
		regexp.MustCompile(`[0-9a-fA-F]{32,}`),                        // a key in hex
		regexp.MustCompile(`[A-Za-z0-9+/_-]{40,}={0,2}`),              // a key in base 64
	}
	for _, r := range chartRenders(t) {
		for _, o := range r.objects {
			if o.Kind == "Secret" {
				t.Errorf("%s: %s: the chart makes no secret", r.name, o.label())
			}
			for key, value := range o.Data {
				for _, s := range shapes {
					if s.MatchString(value) {
						t.Errorf("%s: %s: %s holds something shaped like a secret (%s)", r.name, o.label(), key, s)
					}
				}
			}
		}
		for _, o := range r.pods() {
			for _, c := range o.pod.containers() {
				if len(c.Env) != 0 || len(c.EnvFrom) != 0 {
					t.Errorf("%s: %s/%s sets an environment: the programs read none", r.name, o.label(), c.Name)
				}
			}
		}
	}
}

// Secrets are mounted only into the step that copies them into memory; every main container sees that memory alone, and no secret
// volume is mounted whole.
func TestChartSecretsReachOnlyTheCopyingStep(t *testing.T) {
	eachPod(t, func(t *testing.T, _ chartRender, o chartObject) {
		secretVolumes := map[string]bool{}
		for _, v := range o.pod.Volumes {
			if v.Secret != nil {
				t.Errorf("the volume %s mounts a whole Secret: name the keys it needs", v.Name)
			}
			if v.Projected != nil {
				secretVolumes[v.Name] = true
				for _, s := range v.Projected.Sources {
					if s.Secret == nil || len(s.Secret.Items) == 0 {
						t.Errorf("the volume %s takes a whole Secret: name the keys it needs", v.Name)
					}
				}
			}
		}
		for _, c := range o.pod.Containers {
			for _, m := range c.Mounts {
				if secretVolumes[m.Name] {
					t.Errorf("%s mounts the secret volume %s, which its group can read", c.Name, m.Name)
				}
			}
		}
		for _, c := range o.pod.InitContainers {
			for _, m := range c.Mounts {
				if secretVolumes[m.Name] && (!m.ReadOnly || !strings.Contains(c.Image, "busybox")) {
					t.Errorf("%s mounts the secret volume %s, and is not the read-only copying step", c.Name, m.Name)
				}
			}
		}
		for _, v := range o.pod.Volumes {
			if (v.Name == "keys" || v.Name == "config" || v.Name == "join") && (v.EmptyDir == nil || v.EmptyDir.Medium != "Memory") {
				t.Errorf("the volume %s holds copied secrets and is not memory", v.Name)
			}
		}
	})
}

func TestChartCommandLinesAreOnesTheServerReads(t *testing.T) {
	seen := map[string]int{}
	for _, r := range chartRenders(t) {
		for _, o := range r.pods() {
			switch {
			case o.isMigrate():
				args := o.pod.Containers[0].Args
				if len(args) == 0 || args[0] != "migrate" {
					t.Fatalf("%s: %s does not migrate: %v", r.name, o.label(), args)
				}
				c, err := parseCommand("migrate", args[1:])
				if err != nil || c.removing != (o.component() == "migrate-removing") {
					t.Errorf("%s: %s: %+v %v", r.name, o.label(), c, err)
				}
				if o.Metadata.Annotations["helm.sh/hook"] == "" {
					t.Errorf("%s: %s is not a hook", r.name, o.label())
				}
				seen["migrate"]++
			case o.component() == "server" || o.component() == "git":
				a, err := configure(o.pod.Containers[0].Args)
				if err != nil {
					t.Errorf("%s: %s: %v", r.name, o.label(), err)
					continue
				}
				if (a.more.git.listen != "") != (o.component() == "git") {
					t.Errorf("%s: %s: the Git transport is on: %q", r.name, o.label(), a.more.git.listen)
				}
				if !strings.HasPrefix(a.origin, "https://") {
					t.Errorf("%s: %s: the public origin %s is not https", r.name, o.label(), a.origin)
				}
				seen[o.component()]++
			}
		}
	}
	for _, kind := range []string{"migrate", "server", "git"} {
		if seen[kind] == 0 {
			t.Errorf("no render holds a %s pod", kind)
		}
	}
}

func TestChartTheServersProbesAndStopMatchWhatItDoes(t *testing.T) {
	eachPod(t, func(t *testing.T, _ chartRender, o chartObject) {
		if o.component() != "server" && o.component() != "git" {
			return
		}
		c := o.pod.Containers[0]
		if c.Readiness == nil || c.Readiness.HTTPGet.Path != "/v1/ready" || c.Liveness == nil || c.Liveness.HTTPGet.Path != "/v1/health" ||
			c.Startup == nil || c.Startup.HTTPGet.Path != "/v1/ready" {
			t.Error("the probes are not readiness (/v1/ready) and health (/v1/health)")
			return
		}
		if seen := time.Duration(c.Readiness.PeriodSeconds*c.Readiness.FailureThreshold)*time.Second + readyCacheFor; seen >= drainDefault {
			t.Errorf("the readiness probe sees the server not ready after up to %s, and the drain is %s", seen, drainDefault)
		}
		wait := c.Lifecycle.PreStop.Sleep.Seconds
		if wait == 0 {
			t.Error("the pod waits for no update of the endpoints before the signal")
		}
		if need := time.Duration(wait)*time.Second + stopBudget(); time.Duration(o.pod.Grace)*time.Second <= need {
			t.Errorf("the pod's grace is %ds; the wait and the stop take up to %s", o.pod.Grace, need)
		}
	})
}

// No Service carries the probe port: it tells the installation's monitoring what a stranger must not learn.
func TestChartNoServiceCarriesTheProbePort(t *testing.T) {
	probe := 0
	for _, r := range chartRenders(t) {
		for _, o := range r.pods() {
			for _, c := range o.pod.Containers {
				for _, p := range c.Ports {
					if p.Name == "probe" {
						probe = p.ContainerPort
					}
				}
			}
		}
		for _, s := range r.of("Service") {
			for _, p := range s.Spec.Ports {
				if p.Name == "probe" || p.TargetPort == "probe" || p.Port == probe || p.TargetPort == probe {
					t.Errorf("%s: %s carries the probe port", r.name, s.label())
				}
			}
		}
	}
	if probe == 0 {
		t.Fatal("no pod has a probe port")
	}
}

// The Git role is one process on one volume: a StatefulSet of one that is replaced, never doubled, whose volume no other pod mounts and
// whose storage root is a directory of its own below the mount, which the program makes 0700 itself.
func TestChartTheGitRoleIsOneProcessOnOneVolume(t *testing.T) {
	found := false
	for _, r := range chartRenders(t) {
		for _, o := range r.pods() {
			mountsGit := false
			for _, c := range o.pod.Containers {
				for _, m := range c.Mounts {
					if m.Name == "git-data" {
						mountsGit = true
					}
				}
			}
			if o.component() != "git" {
				if mountsGit {
					t.Errorf("%s: %s mounts the Git volume", r.name, o.label())
				}
				continue
			}
			found = true
			sp := o.Spec
			if o.Kind != "StatefulSet" || sp.Replicas == nil || *sp.Replicas != 1 || sp.UpdateStrategy.Type != "RollingUpdate" || sp.ServiceName == "" {
				t.Errorf("%s: %s is not a StatefulSet of one", r.name, o.label())
			}
			if sp.Retention.WhenDeleted != "Retain" || sp.Retention.WhenScaled != "Retain" {
				t.Errorf("%s: %s lets the repositories go with the pod", r.name, o.label())
			}
			if len(sp.ClaimTemplates) != 1 || sp.ClaimTemplates[0].Metadata.Name != "git-data" || slices.Contains(sp.ClaimTemplates[0].Spec.AccessModes, "ReadWriteMany") {
				t.Errorf("%s: %s has not one volume that a single node mounts", r.name, o.label())
			}
			if o.pod.SecurityContext.FsGroupPol != "OnRootMismatch" {
				t.Errorf("%s: %s lets the kubelet rewrite the modes of the private storage root at each start", r.name, o.label())
			}
			c := o.pod.Containers[0]
			a, err := configure(c.Args)
			if err != nil {
				t.Fatalf("%s: %v", r.name, err)
			}
			mount := ""
			for _, m := range c.Mounts {
				if m.Name == "git-data" {
					mount = m.MountPath
				}
			}
			if mount == "" || !strings.HasPrefix(a.more.git.root, mount+"/") || a.more.git.root == mount {
				t.Errorf("%s: the Git root %q is not a directory of its own below the mount %q", r.name, a.more.git.root, mount)
			}
		}
		for _, o := range r.of("Deployment") {
			a, err := configure(o.pod.Containers[0].Args)
			if err != nil || a.more.git.listen != "" || a.more.git.root != "" {
				t.Errorf("%s: %s runs the Git transport: %v", r.name, o.label(), err)
			}
		}
	}
	if !found {
		t.Fatal("no render holds the Git role")
	}
}

// What may be scaled: a server on a volume that one node mounts is one pod, replaced and never started beside the old one.
func TestChartScalesOnlyWhatCanBeScaled(t *testing.T) {
	single := 0
	for _, r := range chartRenders(t) {
		claims := map[string][]string{}
		for _, o := range r.of("PersistentVolumeClaim") {
			claims[o.Metadata.Name] = o.Spec.AccessModes
		}
		for _, o := range r.of("Deployment") {
			for _, v := range o.pod.Volumes {
				if v.PVC == nil || slices.Contains(claims[v.PVC.ClaimName], "ReadWriteMany") || claims[v.PVC.ClaimName] == nil {
					continue
				}
				single++
				if o.Spec.Replicas == nil || *o.Spec.Replicas != 1 || o.Spec.Strategy.Type != "Recreate" {
					t.Errorf("%s: %s is on a volume of one node and may run beside itself", r.name, o.label())
				}
			}
		}
	}
	if single == 0 {
		t.Fatal("no render holds a server on a volume of one node")
	}
}

func TestChartGivesThePublicAddressTLSUnlessToldNot(t *testing.T) {
	for _, r := range chartRenders(t) {
		for _, o := range r.of("Ingress") {
			if len(o.Spec.TLS) == 0 && r.name != "dev-single" {
				t.Errorf("%s: %s has no TLS", r.name, o.label())
			}
		}
	}
}

// The Station's files satisfy what the program requires of them. Its secret-stores file is private (no mode for the group or others),
// owned by the Station's user, in a directory the group and others cannot write; so is the ceiling. The rendered step is run, with its
// paths moved to a directory of the test, and the modes it makes are the ones the program's rules accept.
func TestChartTheStationsFilesSatisfyItsRules(t *testing.T) {
	checked := false
	for _, r := range chartRenders(t) {
		for _, o := range r.pods() {
			if o.component() != "station" {
				continue
			}
			p := o.pod
			if p.SecurityContext.FsGroup == 0 || p.SecurityContext.FsGroupPol != "OnRootMismatch" {
				t.Errorf("%s: %s lets the kubelet rewrite the modes of the state directory at each start", r.name, o.label())
			}
			var step chartContainer
			for _, c := range p.InitContainers {
				if c.Name == "config" {
					step = c
				}
			}
			main := p.Containers[0]
			var stateDir, stores, ceiling string
			for _, a := range main.Args {
				switch {
				case strings.HasPrefix(a, "--state-dir="):
					stateDir = strings.TrimPrefix(a, "--state-dir=")
				case strings.HasPrefix(a, "--secret-stores="):
					stores = strings.TrimPrefix(a, "--secret-stores=")
				case strings.HasPrefix(a, "--ceiling="):
					ceiling = strings.TrimPrefix(a, "--ceiling=")
				}
			}
			stateMount := ""
			for _, m := range main.Mounts {
				if m.Name == "state" {
					stateMount = m.MountPath
				}
			}
			if stateDir == "" || stateMount == "" || !strings.HasPrefix(stateDir, stateMount+"/") {
				t.Errorf("%s: the state directory %q is not a directory of its own below the volume %q (the program makes it 0700 itself)", r.name, stateDir, stateMount)
			}
			if (stores == "") != (ceiling == "") {
				t.Errorf("%s: the program needs the store file and the ceiling together", r.name)
			}
			if stores == "" {
				continue
			}
			checked = true
			if step.Name == "" || len(step.Args) != 1 {
				t.Fatalf("%s: no step copies the files", r.name)
			}
			checkStationFiles(t, r.name, step.Args[0], main, stores, ceiling)
		}
	}
	if !checked {
		t.Fatal("no render holds a Station with secret stores")
	}
}

func checkStationFiles(t *testing.T, name, script string, main chartContainer, stores, ceiling string) {
	t.Helper()
	// The files are in a directory of the memory volume that the main container sees read-only, one level below its mount.
	mount := ""
	for _, m := range main.Mounts {
		if m.Name == "config" {
			mount = m.MountPath
			if !m.ReadOnly {
				t.Errorf("%s: the program may write to the volume its files are in", name)
			}
		}
	}
	for _, f := range []string{stores, ceiling} {
		if mount == "" || path.Dir(path.Dir(f)) != mount {
			t.Errorf("%s: %s is not in a directory the step makes below %s", name, f, mount)
		}
	}
	sh := testlib.NeedTool(t, "sh")
	testlib.NeedTool(t, "install")
	dir := t.TempDir()
	// The script's own paths, moved into the test's directory.
	moved := script
	for _, p := range []string{"/run/secrets/station", "/run/ceiling", "/run/station-join", "/run/station"} {
		rel := strings.ReplaceAll(strings.TrimPrefix(p, "/"), "/", "_")
		moved = strings.ReplaceAll(moved, p+"/", dir+"/"+rel+"/")
		moved = strings.ReplaceAll(moved, p+" ", dir+"/"+rel+" ")
	}
	for _, rel := range []string{"run_secrets_station", "run_ceiling", "run_station-join", "run_station"} {
		if err := os.MkdirAll(filepath.Join(dir, rel), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	for file, body := range map[string]string{"run_secrets_station/stores.json": `{"stores":[]}`, "run_secrets_station/join-code": "fake-join-code", "run_ceiling/ceiling.json": `{"rules":[]}`} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o440); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(sh, "-c", moved)
	cmd.Env = testlib.Env(testlib.Root(t))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: the step fails: %v\n%s\n%s", name, err, out, moved)
	}
	cfg := filepath.Join(dir, "run_station", path.Base(path.Dir(stores)))
	info, err := os.Stat(cfg)
	if err != nil || info.Mode().Perm()&0o022 != 0 || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("%s: the directory of the files is not private to its owner: %v %v", name, info, err)
	}
	for _, f := range []string{path.Base(stores), path.Base(ceiling)} {
		fi, ferr := os.Stat(filepath.Join(cfg, f))
		if ferr != nil {
			t.Fatalf("%s: %v", name, ferr)
		}
		if !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 || fi.Mode().Perm()&0o022 != 0 {
			t.Errorf("%s: %s has mode %v: the program refuses a file the group or others can read or write", name, f, fi.Mode())
		}
	}
	if jc, jerr := os.Stat(filepath.Join(dir, "run_station-join", "join-code")); jerr == nil && jc.Mode().Perm()&0o077 != 0 {
		t.Errorf("%s: the join code has mode %v: the program refuses a code others can read", name, jc.Mode().Perm())
	}
}

// The Station reaches the server's address and nothing else in the cluster but DNS (and the API with the executor), and nothing
// reaches it.
func TestChartNothingReachesAStation(t *testing.T) {
	seen := false
	for _, r := range chartRenders(t) {
		for _, p := range r.networkPolicies() {
			if !strings.Contains(p.Metadata.Labels["app.kubernetes.io/component"], "station") {
				continue
			}
			seen = true
			if p.Kind == "NetworkPolicy" && len(p.Spec.Ingress) != 0 {
				t.Errorf("%s: %s lets something reach the Station", r.name, p.label())
			}
			if p.Kind == "CiliumNetworkPolicy" && (len(p.Spec.Ingress) != 1 || len(p.Spec.Ingress[0]) != 0) {
				t.Errorf("%s: %s lets something reach the Station", r.name, p.label())
			}
		}
	}
	if !seen {
		t.Fatal("no render holds the Station's policy")
	}
}

func TestChartDeploymentsHaveADisruptionBudgetAndSpread(t *testing.T) {
	for _, r := range chartRenders(t) {
		budgets := r.of("PodDisruptionBudget")
		for _, o := range r.of("Deployment") {
			covered := false
			for _, b := range budgets {
				if b.Spec.Selector.MatchLabels["app.kubernetes.io/component"] == o.component() {
					covered = true
				}
			}
			if !covered {
				t.Errorf("%s: %s has no PodDisruptionBudget", r.name, o.label())
			}
			if len(o.pod.TopologySpread) == 0 {
				t.Errorf("%s: %s has no topology spread", r.name, o.label())
			}
		}
	}
}
