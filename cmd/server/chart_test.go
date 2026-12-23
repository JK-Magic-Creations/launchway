package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// The renders of deploy/chart read here are in cmd/server/testdata/chart, one for each values file of deploy/chart/ci: `helm template`
// of the chart, committed. The tests read them without helm, so every gate that runs the tests holds the chart to them;
// deploy/chart-tests/check.sh renders the chart again, refuses a render that differs from the committed one, and refuses every values file of
// deploy/chart-tests/refused by the schema and by the templates.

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
		Kind      string `yaml:"kind"`
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	}
	chartSpec struct {
		Replicas    *int   `yaml:"replicas"`
		ServiceName string `yaml:"serviceName"`
		// PodManagement is the policy of a StatefulSet; MinAvailable and MaxUnavailable are those of a PodDisruptionBudget.
		PodManagement  string `yaml:"podManagementPolicy"`
		MinAvailable   *int   `yaml:"minAvailable"`
		MaxUnavailable *int   `yaml:"maxUnavailable"`
		ClusterIP      string `yaml:"clusterIP"`
		Type           string `yaml:"type"`
		// The settings of a LoadBalancer Service: what the cluster's address pool reads.
		LoadBalancerClass             string   `yaml:"loadBalancerClass"`
		LoadBalancerIP                string   `yaml:"loadBalancerIP"`
		AllocateLoadBalancerNodePorts *bool    `yaml:"allocateLoadBalancerNodePorts"`
		ExternalTrafficPolicy         string   `yaml:"externalTrafficPolicy"`
		LoadBalancerSourceRanges      []string `yaml:"loadBalancerSourceRanges"`
		AccessModes                   []string `yaml:"accessModes"`
		Strategy                      struct {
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
		// A CronJob's Job, and how it is scheduled.
		JobTemplate struct {
			Spec struct {
				BackoffLimit *int `yaml:"backoffLimit"`
				Template     struct {
					Metadata struct {
						Labels map[string]string `yaml:"labels"`
					} `yaml:"metadata"`
					Spec chartPod `yaml:"spec"`
				} `yaml:"template"`
			} `yaml:"spec"`
		} `yaml:"jobTemplate"`
		Schedule          string `yaml:"schedule"`
		ConcurrencyPolicy string `yaml:"concurrencyPolicy"`
		TimeZone          string `yaml:"timeZone"`
		ClaimTemplates    []struct {
			Metadata struct {
				Name        string            `yaml:"name"`
				Annotations map[string]string `yaml:"annotations"`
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
		RestartPolicy      string `yaml:"restartPolicy"`
		HostNetwork        bool   `yaml:"hostNetwork"`
		HostPID            bool   `yaml:"hostPID"`
		HostIPC            bool   `yaml:"hostIPC"`
		Grace              int    `yaml:"terminationGracePeriodSeconds"`
		SecurityContext    struct {
			RunAsNonRoot *bool  `yaml:"runAsNonRoot"`
			RunAsUser    int    `yaml:"runAsUser"`
			RunAsGroup   int    `yaml:"runAsGroup"`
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
		TimeoutSeconds   int `yaml:"timeoutSeconds"`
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
			ReadOnly  bool   `yaml:"readOnly"`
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
		t.Fatalf("the committed renders of the chart are missing (run deploy/chart-tests/check.sh update): %v %v", files, err)
	}
	var out []chartRender
	for _, f := range files {
		raw, rerr := fs.ReadFile(os.DirFS(root), f)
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
			case "CronJob":
				jt := o.Spec.JobTemplate.Spec.Template
				o.hasPodTemplate, o.pod, o.podLabels = true, jt.Spec, jt.Metadata.Labels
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

// holdsTheServerOrItsMigrations says whether a render has a server workload or a migrate Job. A render of the Station chart alone has
// neither, and holds no owner login; a render that has the server must hold the migrate Job, whatever the render is named.
func (r chartRender) holdsTheServerOrItsMigrations() bool {
	for _, o := range r.pods() {
		if o.component() == "server" || o.isMigrate() {
			return true
		}
	}
	return false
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

// memoryLimit is the one thing the server's environment may hold: the Go runtime's soft limit on memory, which the runtime reads
// and the program does not. It is a plain number of MiB.
var memoryLimit = regexp.MustCompile(`^map\[name:GOMEMLIMIT value:[1-9][0-9]*MiB\]$`)

// environmentProblems are what a container's environment may not be: the programs read none (the Go runtime's memory limit of the
// server is not the program's), except the backup scripts, which are set by plain values (paths, counts, the names of files in memory); no value of theirs comes from a Secret or a ConfigMap, and
// nothing is taken whole.
func environmentProblems(o chartObject, c chartContainer) []string {
	if !isBackup(o) {
		limit := c.Name == "server" && len(c.Env) == 1 && memoryLimit.MatchString(fmt.Sprint(c.Env[0]))
		if (len(c.Env) != 0 && !limit) || len(c.EnvFrom) != 0 {
			return []string{o.label() + "/" + c.Name + " sets an environment: the programs read none"}
		}
		return nil
	}
	var out []string
	for _, e := range c.Env {
		if m, ok := e.(map[string]any); !ok || len(m) != 2 || m["name"] == nil || m["value"] == nil {
			out = append(out, o.label()+"/"+c.Name+" sets an environment entry that is not a name and a plain value")
		}
	}
	if len(c.EnvFrom) != 0 {
		out = append(out, o.label()+"/"+c.Name+" takes a whole ConfigMap or Secret into its environment")
	}
	return out
}

func isBackup(o chartObject) bool { return strings.HasPrefix(o.component(), "backup") }

func (o chartObject) isMigrate() bool { return strings.HasPrefix(o.component(), "migrate") }

func (o chartObject) label() string { return o.Kind + "/" + o.Metadata.Name }

// containers are the init containers and then the containers of a pod.
func (p chartPod) containers() []chartContainer {
	return append(slices.Clone(p.InitContainers), p.Containers...)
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

// failAll fails the test once for each problem a check found.
func failAll(t *testing.T, problems []string) {
	t.Helper()
	for _, p := range problems {
		t.Error(p)
	}
}

// eachPod runs a check of every workload of every render, each as a subtest of its own.
func eachPod(t *testing.T, check func(r chartRender, o chartObject) []string) {
	t.Helper()
	for _, r := range chartRenders(t) {
		for _, o := range r.pods() {
			t.Run(r.name+"/"+o.label(), func(t *testing.T) { failAll(t, check(r, o)) })
		}
	}
}

// eachRender runs a check of every render, each as a subtest of its own.
func eachRender(t *testing.T, check func(r chartRender) []string) {
	t.Helper()
	for _, r := range chartRenders(t) {
		t.Run(r.name, func(t *testing.T) { failAll(t, check(r)) })
	}
}

func podLockedProblems(p chartPod) []string {
	var out []string
	sc := p.SecurityContext
	if !isTrue(sc.RunAsNonRoot) || sc.RunAsUser == 0 {
		out = append(out, "the pod may run as root")
	}
	if sc.Seccomp.Type != "RuntimeDefault" {
		out = append(out, "the pod's system calls are not filtered: "+sc.Seccomp.Type)
	}
	if p.HostNetwork || p.HostPID || p.HostIPC {
		out = append(out, "the pod shares the host's namespaces")
	}
	for _, v := range p.Volumes {
		if v.HostPath != nil {
			out = append(out, "the volume "+v.Name+" is a path of the host")
		}
	}
	return out
}

func containerLockedProblems(c chartContainer) []string {
	s := c.SecurityContext
	var out []string
	for _, bad := range []struct {
		wrong bool
		what  string
	}{
		{s.Privileged != nil && *s.Privileged, "is privileged"},
		{!isFalse(s.Escalation), "may gain privileges"},
		{!isTrue(s.ReadOnlyRoot), "writes to its image"},
		{!isTrue(s.RunAsNonRoot), "does not say it runs as a user that is not root"},
		{len(s.Capabilities.Add) != 0, "adds capabilities"},
		{strings.Join(s.Capabilities.Drop, ",") != "ALL", "does not drop every capability"},
	} {
		if bad.wrong {
			out = append(out, c.Name+" "+bad.what)
		}
	}
	return out
}

func TestChartEveryPodRunsLockedDown(t *testing.T) {
	eachPod(t, func(_ chartRender, o chartObject) []string {
		out := podLockedProblems(o.pod)
		for _, c := range o.pod.containers() {
			out = append(out, containerLockedProblems(c)...)
		}
		return out
	})
}

func TestChartEveryContainerIsBounded(t *testing.T) {
	eachPod(t, func(_ chartRender, o chartObject) []string {
		var out []string
		for _, c := range o.pod.containers() {
			for _, need := range []string{"cpu", "memory"} {
				if c.Resources.Requests[need] == nil {
					out = append(out, c.Name+" has no requests."+need)
				}
				if c.Resources.Limits[need] == nil {
					out = append(out, c.Name+" has no limits."+need)
				}
			}
		}
		return out
	})
}

func TestChartEveryImageIsNamedByDigest(t *testing.T) {
	eachPod(t, func(_ chartRender, o chartObject) []string {
		var out []string
		for _, c := range o.pod.containers() {
			if !pinned().MatchString(c.Image) || strings.Contains(c.Image, ":latest@") {
				out = append(out, c.Name+": the image "+c.Image+" is not named by digest")
			}
		}
		return out
	})
}

// roleProblems are what the chart's Roles and accounts must not be: cluster-wide, a wildcard, or a token mounted for an account no
// Role is bound to.
func roleProblems(r chartRender, bound map[string]bool) []string {
	var out []string
	for _, o := range r.objects {
		switch o.Kind {
		case "ClusterRole", "ClusterRoleBinding":
			out = append(out, o.label()+": nothing of the chart is cluster-wide")
		case "ServiceAccount":
			if isTrue(o.AutomountToken) != bound[o.Metadata.Name] {
				out = append(out, o.label()+" mounts its token or is bound to a Role, and not both")
			}
		case "Role":
			for _, rule := range o.Rules {
				if slices.Contains(rule.Verbs, "*") || slices.Contains(rule.Resources, "*") || slices.Contains(rule.APIGroups, "*") {
					out = append(out, o.label()+" grants a wildcard")
				}
			}
		}
	}
	return out
}

func TestChartMountsNoServiceAccountTokenWhereItIsNotNeeded(t *testing.T) {
	eachRender(t, func(r chartRender) []string {
		bound := map[string]bool{}
		for _, o := range r.of("RoleBinding") {
			for _, s := range o.Subjects {
				if s.Kind == "ServiceAccount" {
					bound[s.Name] = true
				}
			}
		}
		out := roleProblems(r, bound)
		for _, o := range r.pods() {
			if needs := bound[o.pod.ServiceAccountName]; (needs && !isTrue(o.pod.AutomountToken)) || (!needs && !isFalse(o.pod.AutomountToken)) {
				out = append(out, o.label()+": the token is mounted or not, against whether its account is bound to a Role")
			}
		}
		return out
	})
}

// The rights of the Station's Kubernetes executor are what the executor does and no more (station/kubernetes): it makes, looks at, lists
// and deletes pods of one namespace, opens the exec stream of its pods (a WebSocket opens with GET, the older stream with POST:
// station/kubernetes/connect.go), and lists limit ranges and resource quotas.
func TestChartTheExecutorsRightsAreTheOnesItUses(t *testing.T) {
	want := []string{"/limitranges,resourcequotas:list", "/pods/exec:create,get", "/pods/log:get", "/pods:create,delete,get,list"}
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
			if o.Metadata.Namespace == "" || o.Metadata.Namespace == releaseNamespace {
				t.Errorf("%s: %s is in %q: it must be the step namespace, never the release's own", r.name, o.label(), o.Metadata.Namespace)
			}
		}
	}
	if !found {
		t.Fatal("no render holds the executor's Role")
	}
}

// The Station makes step pods in the namespace its Role is in: a different one would be refused by the cluster at the first step.
func TestChartTheStationRunsStepsWhereItsRoleIs(t *testing.T) {
	checked := 0
	for _, r := range chartRenders(t) {
		roles := r.of("Role")
		for _, o := range r.of("StatefulSet") {
			if o.component() != "station" {
				continue
			}
			checked++
			ns := ""
			for _, a := range o.pod.Containers[0].Args {
				if v, ok := strings.CutPrefix(a, "--namespace="); ok {
					ns = v
				}
			}
			if len(roles) != 1 || ns == "" || roles[0].Metadata.Namespace != ns {
				t.Errorf("%s: the Station's --namespace is %q, its Role is in %v", r.name, ns, roles)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no render holds a Station")
	}
}

// Cilium does not match the API server, the host or the nodes with a CIDR rule unless the cluster runs with policy-cidr-match-mode=nodes,
// so the Station's Cilium policy must also name the kube-apiserver entity, on the API's ports.
func TestChartTheStationsCiliumPolicyNamesTheAPIServerEntity(t *testing.T) {
	checked := 0
	for _, r := range chartRenders(t) {
		for _, p := range r.of("CiliumNetworkPolicy") {
			sel := p.selector()
			if sel == nil || sel.MatchLabels["app.kubernetes.io/component"] != "station" {
				continue
			}
			checked++
			found := false
			for _, e := range p.Spec.Egress {
				if fmt.Sprint(e["toEntities"]) == "[kube-apiserver]" {
					found = fmt.Sprint(e["toPorts"]) == "[map[ports:[map[port:443 protocol:TCP] map[port:6443 protocol:TCP]]]]"
				}
			}
			if !found {
				t.Errorf("%s: %s has no rule to the kube-apiserver entity on ports 443 and 6443 (TCP)", r.name, p.label())
			}
		}
	}
	if checked == 0 {
		t.Fatal("no render holds a Cilium policy of a Station")
	}
}

// releaseNamespace is the namespace deploy/chart-tests/check.sh renders the chart for: an object that names another namespace is in
// the step namespace.
const releaseNamespace = "launchway"

// networkPolicies are the policies of a render, standard and Cilium. The step namespace's are not among them: those are in stepPolicies.
func (r chartRender) networkPolicies() []chartObject {
	var out []chartObject
	for _, p := range append(r.of("NetworkPolicy"), r.of("CiliumNetworkPolicy")...) {
		if p.Metadata.Namespace == "" {
			out = append(out, p)
		}
	}
	return out
}

// stepPolicies are the policies a render makes in another namespace than the release's.
func (r chartRender) stepPolicies() []chartObject {
	var out []chartObject
	for _, p := range append(r.of("NetworkPolicy"), r.of("CiliumNetworkPolicy")...) {
		if p.Metadata.Namespace != "" {
			out = append(out, p)
		}
	}
	return out
}

// selector is the pod selector of a policy of either kind.
func (o chartObject) selector() *chartSelector {
	if o.Kind == "CiliumNetworkPolicy" {
		return o.Spec.EndpointSelect
	}
	return o.Spec.PodSelector
}

// selects says whether the policy's selector names only labels the pod has.
func selects(p chartObject, labels map[string]string) bool {
	sel := p.selector()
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

// emptyRules says a Cilium rule list is the one empty rule, which denies everything and allows nothing.
func emptyRules(rules []map[string]any) bool { return len(rules) == 1 && len(rules[0]) == 0 }

// denyProblems check the namespace's default deny: a policy of every pod that allows nothing in either direction.
func denyProblems(r chartRender) []string {
	deny := false
	var out []string
	for _, p := range r.networkPolicies() {
		if sel := p.selector(); sel == nil || len(sel.MatchLabels) != 0 {
			continue
		}
		deny = true
		sp := p.Spec
		standard := p.Kind == "NetworkPolicy" && len(sp.Ingress) == 0 && len(sp.Egress) == 0 && slices.Contains(sp.PolicyTypes, "Ingress") && slices.Contains(sp.PolicyTypes, "Egress")
		cilium := p.Kind == "CiliumNetworkPolicy" && emptyRules(sp.Ingress) && emptyRules(sp.Egress)
		if !standard && !cilium {
			out = append(out, p.label()+" is not a default deny of both directions")
		}
	}
	if !deny {
		out = append(out, "no default deny")
	}
	return out
}

// flowProblems check the flows of the policies of the pods: each pod is named by one, none opens a flow to every address, and a rule of
// a standard policy always names its peers.
func flowProblems(r chartRender) []string {
	var out []string
	for _, o := range r.pods() {
		named := false
		for _, p := range r.networkPolicies() {
			named = named || selects(p, o.podLabels)
		}
		if !named {
			out = append(out, o.label()+" has no policy that names its flows")
		}
	}
	for _, p := range r.networkPolicies() {
		text := flatten(p.Spec.Egress) + flatten(p.Spec.Ingress)
		if strings.Contains(text, "0.0.0.0/0") || strings.Contains(text, "::/0") {
			out = append(out, p.label()+" opens a flow to every address")
		}
		if p.Kind != "NetworkPolicy" || p.Spec.PodSelector == nil || len(p.Spec.PodSelector.MatchLabels) == 0 {
			continue
		}
		for _, rule := range p.Spec.Ingress {
			if rule["from"] == nil {
				out = append(out, p.label()+" lets every peer in")
			}
		}
		for _, rule := range p.Spec.Egress {
			if rule["to"] == nil {
				out = append(out, p.label()+" lets out to every peer")
			}
		}
	}
	return out
}

// flatten is the text of a rule list, for a search of it.
func flatten(v any) string {
	raw, err := yaml.Marshal(v)
	if err != nil {
		return ""
	}
	return string(raw)
}

func TestChartDeniesEverythingAndNamesEachPodsFlows(t *testing.T) {
	eachRender(t, func(r chartRender) []string { return append(denyProblems(r), flowProblems(r)...) })
}

func TestChartHoldsTheCiliumAndTheStandardPolicyApart(t *testing.T) {
	kinds := map[string]map[string]bool{}
	eachRender(t, func(r chartRender) []string {
		kinds[r.name] = map[string]bool{}
		for _, p := range r.networkPolicies() {
			kinds[r.name][p.Kind] = true
		}
		if len(kinds[r.name]) != 1 {
			return []string{"more than one authority for the traffic rules"}
		}
		return nil
	})
	if !kinds["s3-cilium"]["CiliumNetworkPolicy"] || !kinds["minimal"]["NetworkPolicy"] {
		t.Errorf("the Cilium case has Cilium policies and the minimal case standard ones: %v", kinds)
	}
}

// ownerHolders are the Secrets and the login name the migrate Jobs hold, and the Secrets every other pod mounts.
func ownerHolders(r chartRender) (ownerSecrets, ownerLogins, others []string) {
	for _, o := range r.pods() {
		if !o.isMigrate() {
			others = append(others, o.pod.secretNames()...)
			continue
		}
		ownerSecrets = append(ownerSecrets, o.pod.secretNames()...)
		for _, a := range o.pod.Containers[0].Args {
			if v, ok := strings.CutPrefix(a, "-owner-login="); ok {
				ownerLogins = append(ownerLogins, v)
			}
		}
	}
	return ownerSecrets, ownerLogins, others
}

// mentionsOwner says an argument of a container tells it of the owner login.
func mentionsOwner(arg string, logins []string) bool {
	if arg == "migrate" || strings.Contains(arg, "owner") {
		return true
	}
	return slices.ContainsFunc(logins, func(l string) bool { return strings.Contains(arg, l) })
}

// The login the migrate Jobs hold is theirs alone: no other pod is told its name, mounts the Secret that holds its address, or runs
// the command that uses it. And no migrate Job holds an address the server uses.
func TestChartTheOwnerLoginIsTheMigrateJobsAlone(t *testing.T) {
	eachRender(t, func(r chartRender) []string {
		ownerSecrets, ownerLogins, others := ownerHolders(r)
		var out []string
		if (len(ownerSecrets) == 0 || len(ownerLogins) == 0) && r.holdsTheServerOrItsMigrations() {
			out = append(out, "no migrate Job holds the owner login")
		}
		for _, o := range r.pods() {
			if o.isMigrate() {
				for _, s := range o.pod.secretNames() {
					if slices.Contains(others, s) {
						out = append(out, o.label()+" mounts the Secret "+s+", which a pod of the server mounts too")
					}
				}
				continue
			}
			for _, s := range o.pod.secretNames() {
				if slices.Contains(ownerSecrets, s) {
					out = append(out, o.label()+" mounts the owner's Secret "+s)
				}
			}
			for _, c := range o.pod.containers() {
				for _, a := range append(slices.Clone(c.Args), c.Command...) {
					if mentionsOwner(a, append(ownerLogins, "lw_owner")) {
						out = append(out, o.label()+"/"+c.Name+" is told of the owner login: "+a)
					}
				}
			}
		}
		return out
	})
}

func TestChartRendersNoSecretAndLeavesNoSecretInAConfigMap(t *testing.T) {
	shapes := []*regexp.Regexp{
		regexp.MustCompile(`[a-z][a-z0-9+.-]*://[^\s/@:]+:[^\s/@]+@`), // an address with a password in it
		regexp.MustCompile(`-----BEGIN`),                              // a key or a certificate
		regexp.MustCompile(`[0-9a-fA-F]{32,}`),                        // a key in hex
		regexp.MustCompile(`[A-Za-z0-9+/_-]{40,}={0,2}`),              // a key in base 64
	}
	eachRender(t, func(r chartRender) []string {
		var out []string
		for _, o := range r.objects {
			if o.Kind == "Secret" {
				out = append(out, o.label()+": the chart makes no secret")
			}
			for key, value := range o.Data {
				for _, s := range shapes {
					if s.MatchString(value) {
						out = append(out, o.label()+": "+key+" holds something shaped like a secret ("+s.String()+")")
					}
				}
			}
		}
		for _, o := range r.pods() {
			for _, c := range o.pod.containers() {
				out = append(out, environmentProblems(o, c)...)
			}
		}
		return out
	})
}

// secretVolumes are the volumes of a pod that hold a Secret, and the problems of how they are named.
func secretVolumes(p chartPod) (map[string]bool, []string) {
	names := map[string]bool{}
	var out []string
	for _, v := range p.Volumes {
		if v.Secret != nil {
			out = append(out, "the volume "+v.Name+" mounts a whole Secret: name the keys it needs")
		}
		if v.Projected == nil {
			continue
		}
		names[v.Name] = true
		for _, s := range v.Projected.Sources {
			if s.Secret == nil || len(s.Secret.Items) == 0 {
				out = append(out, "the volume "+v.Name+" takes a whole Secret: name the keys it needs")
			}
		}
	}
	return names, out
}

// Secrets are mounted only into the step that copies them into memory; every main container sees that memory alone, and no secret
// volume is mounted whole.
func TestChartSecretsReachOnlyTheCopyingStep(t *testing.T) {
	eachPod(t, func(_ chartRender, o chartObject) []string {
		secrets, out := secretVolumes(o.pod)
		for _, c := range o.pod.Containers {
			for _, m := range c.Mounts {
				// The edge proxy reads its own certificate and the client authority from the live mount, to take up a changed one
				// with no restart (TestChartTheEdgeProxyAsksForAClientCertificate holds the rest).
				if secrets[m.Name] && o.component() != "edge" {
					out = append(out, c.Name+" mounts the secret volume "+m.Name+", which its group can read")
				}
			}
		}
		for _, c := range o.pod.InitContainers {
			for _, m := range c.Mounts {
				if secrets[m.Name] && !m.ReadOnly {
					out = append(out, c.Name+" mounts the secret volume "+m.Name+", and is not the read-only copying step")
				}
			}
		}
		for _, v := range o.pod.Volumes {
			if (v.Name == "keys" || v.Name == "config" || v.Name == "join") && (v.EmptyDir == nil || v.EmptyDir.Medium != "Memory") {
				out = append(out, "the volume "+v.Name+" holds copied secrets and is not memory")
			}
		}
		return out
	})
}

func migrateProblems(o chartObject) []string {
	args := o.pod.Containers[0].Args
	if len(args) == 0 || args[0] != "migrate" {
		return []string{o.label() + " does not migrate"}
	}
	var out []string
	if c, err := parseCommand("migrate", args[1:]); err != nil {
		out = append(out, o.label()+" is a command the server does not read")
	} else if c.removing != (o.component() == "migrate-removing") {
		out = append(out, o.label()+" removes, or does not, against its name")
	}
	if o.Metadata.Annotations["helm.sh/hook"] == "" {
		out = append(out, o.label()+" is not a hook")
	}
	return out
}

func serveProblems(o chartObject) []string {
	a, err := configure(o.pod.Containers[0].Args)
	if err != nil {
		return []string{o.label() + " has a command line the server does not read"}
	}
	var out []string
	if (a.more.git.listen != "") != (o.component() == "git") {
		out = append(out, o.label()+": the Git transport is on: "+a.more.git.listen)
	}
	if !strings.HasPrefix(a.origin, "https://") {
		out = append(out, o.label()+": the public origin "+a.origin+" is not https")
	}
	return out
}

func TestChartCommandLinesAreOnesTheServerReads(t *testing.T) {
	seen := map[string]int{}
	eachPod(t, func(_ chartRender, o chartObject) []string {
		switch {
		case o.isMigrate():
			seen["migrate"]++
			return migrateProblems(o)
		case o.component() == "server" || o.component() == "git":
			seen[o.component()]++
			return serveProblems(o)
		}
		return nil
	})
	for _, kind := range []string{"migrate", "server", "git"} {
		if seen[kind] == 0 {
			t.Errorf("no render holds a %s pod", kind)
		}
	}
}

func TestChartTheServersProbesAndStopMatchWhatItDoes(t *testing.T) {
	eachPod(t, func(_ chartRender, o chartObject) []string {
		if o.component() != "server" && o.component() != "git" {
			return nil
		}
		c := o.pod.Containers[0]
		if c.Readiness == nil || c.Readiness.HTTPGet.Path != "/v1/ready" || c.Liveness == nil || c.Liveness.HTTPGet.Path != "/v1/health" ||
			c.Startup == nil || c.Startup.HTTPGet.Path != "/v1/ready" {
			return []string{"the probes are not readiness (/v1/ready) and health (/v1/health)"}
		}
		var out []string
		if seen := time.Duration(c.Readiness.PeriodSeconds*c.Readiness.FailureThreshold+c.Readiness.TimeoutSeconds)*time.Second + readyCacheFor; seen >= drainDefault {
			out = append(out, fmt.Sprintf("the readiness probe sees the server not ready after up to %s, and the drain is %s", seen, drainDefault))
		}
		wait := c.Lifecycle.PreStop.Sleep.Seconds
		if wait == 0 {
			out = append(out, "the pod waits for no update of the endpoints before the signal")
		}
		if need := time.Duration(wait)*time.Second + stopBudget(); time.Duration(o.pod.Grace)*time.Second <= need {
			out = append(out, fmt.Sprintf("the pod's grace is %ds; the wait and the stop take up to %s", o.pod.Grace, need))
		}
		return out
	})
}

// No Service carries the probe port: it tells the installation's monitoring what a stranger must not learn.
func TestChartNoServiceCarriesTheProbePort(t *testing.T) {
	probe := 0
	eachRender(t, func(r chartRender) []string {
		for _, o := range r.pods() {
			for _, c := range o.pod.Containers {
				for _, p := range c.Ports {
					if p.Name == "probe" {
						probe = p.ContainerPort
					}
				}
			}
		}
		var out []string
		for _, s := range r.of("Service") {
			for _, p := range s.Spec.Ports {
				if p.Name == "probe" || p.TargetPort == "probe" || p.Port == probe || p.TargetPort == probe {
					out = append(out, s.label()+" carries the probe port")
				}
			}
		}
		return out
	})
	if probe == 0 {
		t.Fatal("no pod has a probe port")
	}
}

// gitRoleProblems check the Git role: a StatefulSet of one that is replaced, never doubled, whose volume is one a single node mounts and
// whose storage root is a directory of its own below the mount, which the program makes 0700 itself.
func gitRoleProblems(o chartObject) []string {
	sp := o.Spec
	var out []string
	if o.Kind != "StatefulSet" || sp.Replicas == nil || *sp.Replicas != 1 || sp.UpdateStrategy.Type != "RollingUpdate" || sp.ServiceName == "" {
		out = append(out, o.label()+" is not a StatefulSet of one")
	}
	if sp.Retention.WhenDeleted != "Retain" || sp.Retention.WhenScaled != "Retain" {
		out = append(out, o.label()+" lets the repositories go with the pod")
	}
	if len(sp.ClaimTemplates) != 1 || sp.ClaimTemplates[0].Metadata.Name != "git-data" || len(sp.ClaimTemplates[0].Spec.AccessModes) != 1 ||
		!slices.Contains([]string{"ReadWriteOnce", "ReadWriteOncePod"}, sp.ClaimTemplates[0].Spec.AccessModes[0]) {
		out = append(out, o.label()+" has not one volume that one pod mounts")
	}
	out = append(out, storageOwnerProblems(o)...)
	if o.pod.SecurityContext.FsGroupPol != "OnRootMismatch" {
		out = append(out, o.label()+" lets the kubelet rewrite the modes of the private storage root at each start")
	}
	return append(out, gitRootProblems(o.pod.Containers[0])...)
}

// storageOwnerProblems check that the volume claim names the user and group the volume was given to at install, which Kubernetes does
// not let an upgrade change: a change of the pod's ids (which would have Kubernetes rewrite the modes of every file of the volume)
// then fails the upgrade, and the ids of the claim are the ids of the pod.
func storageOwnerProblems(o chartObject) []string {
	if len(o.Spec.ClaimTemplates) != 1 {
		return nil
	}
	want := fmt.Sprintf("%d:%d", o.pod.SecurityContext.RunAsUser, o.pod.SecurityContext.FsGroup)
	if got := o.Spec.ClaimTemplates[0].Metadata.Annotations["launchway/storage-owner"]; got != want {
		return []string{fmt.Sprintf("%s: the volume claim says the volume is given to %q, and the pod runs as %q", o.label(), got, want)}
	}
	return nil
}

// gitRootProblems check the storage root of the Git role: a directory of its own below the volume's mount.
func gitRootProblems(c chartContainer) []string {
	a, err := configure(c.Args)
	if err != nil {
		return []string{"the Git role has a command line the server does not read"}
	}
	mount := ""
	for _, m := range c.Mounts {
		if m.Name == "git-data" {
			mount = m.MountPath
		}
	}
	if mount == "" || !strings.HasPrefix(a.more.git.root, mount+"/") {
		return []string{fmt.Sprintf("the Git root %q is not a directory of its own below the mount %q", a.more.git.root, mount)}
	}
	return nil
}

func TestChartTheGitRoleIsOneProcessOnOneVolume(t *testing.T) {
	found := 0
	eachPod(t, func(_ chartRender, o chartObject) []string {
		mountsGit := false
		for _, c := range o.pod.Containers {
			for _, m := range c.Mounts {
				mountsGit = mountsGit || m.Name == "git-data"
			}
		}
		switch {
		case o.component() == "git":
			found++
			return gitRoleProblems(o)
		case mountsGit:
			return []string{o.label() + " mounts the Git volume"}
		case o.Kind == "Deployment" && o.component() != "edge":
			if a, err := configure(o.pod.Containers[0].Args); err != nil || a.more.git.listen != "" || a.more.git.root != "" {
				return []string{o.label() + " runs the Git transport"}
			}
		}
		return nil
	})
	if found == 0 {
		t.Fatal("no render holds the Git role")
	}
}

// The Git role answers at the path its route sends: the chart passes git.pathPrefix as -git-address-prefix, and no other pod gets it.
func TestChartTheGitRoleAnswersAtThePathItsRouteSends(t *testing.T) {
	found := 0
	eachPod(t, func(_ chartRender, o chartObject) []string {
		if c := o.component(); c != "git" && c != "server" {
			return nil
		}
		a, err := configure(o.pod.Containers[0].Args)
		if err != nil {
			t.Error(err)
			return []string{o.label() + ": its arguments are not accepted by the server"}
		}
		got := a.more.git.addressPrefixes()
		if o.component() != "git" {
			if len(got) > 1 {
				return []string{o.label() + " is not the Git role and has an address prefix"}
			}
			return nil
		}
		found++
		if !slices.Equal(got, []string{"", "/git"}) {
			return []string{fmt.Sprintf("%s accepts the prefixes %q, want the bare form and /git", o.label(), got)}
		}
		return nil
	})
	if found == 0 {
		t.Fatal("no render holds the Git role")
	}
}

// What may be scaled: a server on a volume that one node mounts is one pod, replaced and never started beside the old one.
func TestChartScalesOnlyWhatCanBeScaled(t *testing.T) {
	single := 0
	eachRender(t, func(r chartRender) []string {
		claims := map[string][]string{}
		for _, o := range r.of("PersistentVolumeClaim") {
			claims[o.Metadata.Name] = o.Spec.AccessModes
		}
		var out []string
		for _, o := range r.of("Deployment") {
			for _, v := range o.pod.Volumes {
				if v.PVC == nil || claims[v.PVC.ClaimName] == nil || slices.Contains(claims[v.PVC.ClaimName], "ReadWriteMany") {
					continue
				}
				single++
				if o.Spec.Replicas == nil || *o.Spec.Replicas != 1 || o.Spec.Strategy.Type != "Recreate" {
					out = append(out, o.label()+" is on a volume of one node and may run beside itself")
				}
			}
		}
		return out
	})
	if single == 0 {
		t.Fatal("no render holds a server on a volume of one node")
	}
}

func TestChartGivesThePublicAddressTLSUnlessToldNot(t *testing.T) {
	eachRender(t, func(r chartRender) []string {
		var out []string
		for _, o := range r.of("Ingress") {
			if len(o.Spec.TLS) == 0 && r.name != "dev-single" {
				out = append(out, o.label()+" has no TLS")
			}
		}
		return out
	})
}

// stationFlags are the paths the Station's main container is given.
type stationFlags struct{ state, stores, ceiling, gitCA string }

func readStationFlags(main chartContainer) stationFlags {
	var f stationFlags
	for _, a := range main.Args {
		switch {
		case strings.HasPrefix(a, "--state-dir="):
			f.state = strings.TrimPrefix(a, "--state-dir=")
		case strings.HasPrefix(a, "--secret-stores="):
			f.stores = strings.TrimPrefix(a, "--secret-stores=")
		case strings.HasPrefix(a, "--git-ca-file="):
			f.gitCA = strings.TrimPrefix(a, "--git-ca-file=")
		case strings.HasPrefix(a, "--ceiling="):
			f.ceiling = strings.TrimPrefix(a, "--ceiling=")
		}
	}
	return f
}

func mountOf(c chartContainer, volume string) (where string, readOnly bool) {
	for _, m := range c.Mounts {
		if m.Name == volume {
			return m.MountPath, m.ReadOnly
		}
	}
	return "", false
}

// stationRunFlagProblems check the flags `station run` refuses to start without (cmd/station): an executor, a work directory on a
// volume of its own and not the identity's, the absolute path of git, and either the secret files or --no-secrets.
func stationRunFlagProblems(main chartContainer) (out []string) {
	have := map[string]string{}
	for _, a := range main.Args {
		k, v, _ := strings.Cut(a, "=")
		have[k] = v
	}
	for _, k := range []string{"--executor", "--namespace", "--helper-image", "--work-dir", "--git"} {
		if have[k] == "" {
			out = append(out, "the Station's run container is not given "+k+", which the program requires")
		}
	}
	if _, no := have["--no-secrets"]; no == (have["--secret-stores"] != "") {
		out = append(out, "the Station's run container needs --secret-stores and --ceiling, or --no-secrets, and not both")
	}
	if _, ca := have["--ca-file"]; ca != (have["--git-ca-file"] != "") {
		out = append(out, "--ca-file and --git-ca-file come together or not at all: the server's authority and Git's are one")
	}
	if !pinned().MatchString(have["--helper-image"]) {
		out = append(out, "--helper-image is not named by digest")
	}
	if !strings.HasPrefix(have["--git"], "/") {
		out = append(out, "--git is not an absolute path")
	}
	if where, _ := mountOf(main, "work"); where == "" || where != have["--work-dir"] {
		out = append(out, "--work-dir is not the mount of the work volume")
	}
	if where, _ := mountOf(main, "state"); strings.HasPrefix(have["--work-dir"], where+"/") || have["--work-dir"] == where {
		out = append(out, "--work-dir is on the identity volume")
	}
	return out
}

// stationProblems check what the Station program requires of its files: a state directory the program makes 0700 itself below its
// volume, that the kubelet never rewrites, and a store file and a ceiling in a directory one level below a memory volume the program
// mounts read-only.
func stationProblems(o chartObject) (flags stationFlags, step chartContainer, out []string) {
	p := o.pod
	if p.SecurityContext.FsGroup == 0 || p.SecurityContext.FsGroupPol != "OnRootMismatch" {
		out = append(out, o.label()+" lets the kubelet rewrite the modes of the state directory at each start")
	}
	out = append(out, storageOwnerProblems(o)...)
	for _, c := range p.InitContainers {
		if c.Name == "config" {
			step = c
		}
	}
	main := p.Containers[0]
	flags = readStationFlags(main)
	if stateMount, _ := mountOf(main, "state"); flags.state == "" || stateMount == "" || !strings.HasPrefix(flags.state, stateMount+"/") {
		out = append(out, fmt.Sprintf("the state directory %q is not a directory of its own below the volume %q (the program makes it 0700 itself)", flags.state, stateMount))
	}
	if (flags.stores == "") != (flags.ceiling == "") {
		out = append(out, "the program needs the store file and the ceiling together")
	}
	out = append(out, stationRunFlagProblems(main)...)
	mount, readOnly := mountOf(main, "config")
	for _, f := range []string{flags.stores, flags.ceiling} {
		if f != "" && (path.Dir(path.Dir(f)) != mount || !readOnly) {
			out = append(out, f+" is not in a directory one level below the read-only memory volume at "+mount)
		}
	}
	return flags, step, out
}

// The Station's files satisfy what the program requires of them. Its secret-stores file is private (no mode for the group or others),
// owned by the Station's user, in a directory the group and others cannot write; so is the ceiling. The rendered step is run, with its
// paths moved to a directory of the test, and the modes it makes are the ones the program's rules accept.
func TestChartTheStationsFilesSatisfyItsRules(t *testing.T) {
	checked := 0
	eachPod(t, func(_ chartRender, o chartObject) []string {
		if o.component() != "station" {
			return nil
		}
		flags, step, out := stationProblems(o)
		if flags.stores == "" && flags.gitCA == "" {
			return out
		}
		checked++
		if step.Name == "" || len(step.Args) != 1 {
			return append(out, "no step copies the files")
		}
		return append(out, runStationStep(t, step.Args[0], flags)...)
	})
	if checked == 0 {
		t.Fatal("no render holds a Station with secret stores")
	}
}

// installLines are the commands of the step's script, each a call of install, split into words; the script has no other command.
func installLines(script string) ([][]string, []string) {
	var out [][]string
	var problems []string
	for _, line := range strings.Split(script, "\n") {
		line = strings.TrimSpace(line)
		switch fields := strings.Fields(line); {
		case line == "" || line == "set -eu" || strings.HasPrefix(line, "#"):
		case fields[0] == "install":
			out = append(out, fields[1:])
		default:
			problems = append(problems, "the step runs something besides install: "+line)
		}
	}
	return out, problems
}

// moveInto changes the absolute paths of the Station's step into paths below dir.
func moveInto(dir, arg string) string {
	for _, p := range []string{"/run/secrets/station", "/run/ceiling", "/run/station-join", "/run/ca-src", "/run/station"} {
		rel := strings.ReplaceAll(strings.TrimPrefix(p, "/"), "/", "_")
		if arg == p || strings.HasPrefix(arg, p+"/") {
			return filepath.Join(dir, rel) + strings.TrimPrefix(arg, p)
		}
	}
	return arg
}

// runStationStep runs the commands of the Station's copying step with their paths moved into a directory of the test, and returns the
// problems with the modes it made.
func runStationStep(t *testing.T, script string, flags stationFlags) []string {
	t.Helper()
	install := testlib.NeedTool(t, "install")
	commands, out := installLines(script)
	dir := t.TempDir()
	for _, rel := range []string{"run_secrets_station", "run_ceiling", "run_station-join", "run_ca-src", "run_station"} {
		if err := os.MkdirAll(filepath.Join(dir, rel), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	// Each file the step copies exists first, as a Kubernetes secret volume holds it: a file of the volume.
	for _, words := range commands {
		if len(words) >= 2 && !slices.Contains(words, "-d") {
			if err := os.WriteFile(moveInto(dir, words[len(words)-2]), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, words := range commands {
		args := make([]string, len(words))
		for i, w := range words {
			args[i] = moveInto(dir, w)
		}
		if res, err := proc.Run(t.Context(), proc.Command{Program: install, Args: args, Env: testlib.Env(testlib.Root(t)), Dir: dir, Timeout: time.Minute}); err != nil {
			t.Fatalf("install %v: %v\n%s%s", args, err, res.Stdout, res.Stderr)
		}
	}
	cfg := filepath.Join(dir, "run_station", "cfg")
	return append(out, modeProblems(dir, cfg, flags)...)
}

// modeProblems says what is wrong with the modes of the files the step made: the program refuses a file the group or others can read or
// write, and a directory they can write.
func modeProblems(dir, cfg string, flags stationFlags) []string {
	var out []string
	info, err := os.Stat(cfg)
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		return append(out, "the directory of the files is missing or not private to its owner")
	}
	for _, f := range []string{flags.stores, flags.ceiling} {
		if f == "" {
			continue
		}
		f = path.Base(f)
		fi, ferr := os.Stat(filepath.Join(cfg, f))
		if ferr != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
			out = append(out, f+" is missing, or is not a regular file private to its owner")
		}
	}
	if flags.gitCA != "" {
		if fi, ferr := os.Stat(filepath.Join(cfg, path.Base(flags.gitCA))); ferr != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 || path.Dir(flags.gitCA) != "/run/station/cfg" {
			out = append(out, "the authority of Git is missing, not private to its owner, or not beside the other private files")
		}
	}
	if jc, jerr := os.Stat(filepath.Join(dir, "run_station-join", "join-code")); jerr == nil && jc.Mode().Perm()&0o077 != 0 {
		out = append(out, "the join code has a mode the program refuses")
	}
	return out
}

// The Station reaches the server's address and nothing else in the cluster but DNS (and the API with the executor), and nothing
// reaches it.
func TestChartNothingReachesAStation(t *testing.T) {
	seen := 0
	eachRender(t, func(r chartRender) []string {
		var out []string
		for _, p := range r.networkPolicies() {
			if !strings.Contains(p.Metadata.Labels["app.kubernetes.io/component"], "station") {
				continue
			}
			seen++
			if (p.Kind == "NetworkPolicy" && len(p.Spec.Ingress) != 0) || (p.Kind == "CiliumNetworkPolicy" && !emptyRules(p.Spec.Ingress)) {
				out = append(out, p.label()+" lets something reach the Station")
			}
		}
		return out
	})
	if seen == 0 {
		t.Fatal("no render holds the Station's policy")
	}
}

func TestChartDeploymentsHaveADisruptionBudgetAndSpread(t *testing.T) {
	eachRender(t, func(r chartRender) []string {
		var out []string
		for _, o := range r.of("Deployment") {
			covered := false
			for _, b := range r.of("PodDisruptionBudget") {
				covered = covered || b.Spec.Selector.MatchLabels["app.kubernetes.io/component"] == o.component()
			}
			if !covered {
				out = append(out, o.label()+" has no PodDisruptionBudget")
			}
			if len(o.pod.TopologySpread) == 0 {
				out = append(out, o.label()+" has no topology spread")
			}
		}
		return out
	})
}

// everyAddress says a rule of a policy names a network of every address (/0), and whether it carries an except list.
func everyAddress(rules []map[string]any) (found, allExcept bool) {
	allExcept = true
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if cidr, ok := x["cidr"].(string); ok && strings.HasSuffix(cidr, "/0") {
				found = true
				if ex, isList := x["except"].([]any); !isList || len(ex) == 0 {
					allExcept = false
				}
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case []map[string]any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(rules)
	return found, allExcept
}

// stepPolicyProblems check the rules of the step namespace: everything is denied for every pod there, nothing reaches them, DNS is
// the first place they may reach, and a network of every address is allowed only with the networks of the cluster in except.
func stepPolicyProblems(p chartObject) []string {
	var out []string
	if sel := p.selector(); sel == nil || len(sel.MatchLabels) != 0 {
		out = append(out, p.label()+" does not apply to every pod of the step namespace")
	}
	if (p.Kind == "NetworkPolicy" && len(p.Spec.Ingress) != 0) || (p.Kind == "CiliumNetworkPolicy" && !emptyRules(p.Spec.Ingress)) {
		out = append(out, p.label()+" lets something reach a step")
	}
	if p.Kind == "NetworkPolicy" && (!slices.Contains(p.Spec.PolicyTypes, "Ingress") || !slices.Contains(p.Spec.PolicyTypes, "Egress")) {
		out = append(out, p.label()+" does not deny both directions")
	}
	if len(p.Spec.Egress) == 0 || !strings.Contains(flatten(p.Spec.Egress[0]), "kube-dns") {
		out = append(out, p.label()+" does not start with the rule for DNS: a step that cannot resolve a name is not what was asked")
	}
	if found, allExcept := everyAddress(p.Spec.Egress); found && !allExcept {
		out = append(out, p.label()+" lets a step reach every address, the cluster's included")
	}
	return append(out, metadataProblems(p)...)
}

// metadataProblems check that no rule of the step namespace reaches the link-local addresses (the cloud's metadata service): a network
// that contains them has them in its except, whatever the operator wrote, and none is inside them.
func metadataProblems(p chartObject) []string {
	var out []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if cidr, ok := x["cidr"].(string); ok {
				out = append(out, linkLocalProblems(p.label(), cidr, x["except"])...)
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case []map[string]any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(p.Spec.Egress)
	return out
}

// metadataRanges are the addresses a step must never reach: the cloud metadata services and the link-local ranges.
var metadataRanges = []netip.Prefix{
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("168.63.129.16/32"), netip.MustParsePrefix("100.100.100.200/32"),
	netip.MustParsePrefix("fd00:ec2::254/128"), netip.MustParsePrefix("fd00:ec2::23/128"), netip.MustParsePrefix("fd20:ce::254/128"), netip.MustParsePrefix("fe80::/10"),
}

// linkLocalProblems check one network of a rule against every metadata range: a network strictly wider than one has it in its except,
// and no network is equal to or inside one (Kubernetes rejects an except that equals its network only at apply). A network is read the
// way every reader does: canonical text, and an IPv4-mapped form counts as the IPv4 network it maps.
func linkLocalProblems(label, cidr string, except any) []string {
	list, isList := except.([]any)
	net, err := netip.ParsePrefix(cidr)
	if err != nil || net.String() != cidr {
		return []string{label + " has a network that is not canonical: " + cidr}
	}
	if net.Addr().Is4In6() {
		return []string{label + " has an IPv4-mapped network: " + cidr}
	}
	var out []string
	for _, m := range metadataRanges {
		if net.Addr().Is4() != m.Addr().Is4() {
			continue
		}
		switch {
		case net.Bits() < m.Bits() && net.Contains(m.Addr()):
			if !isList || !slices.Contains(list, any(m.String())) {
				out = append(out, label+" lets a step reach "+m.String()+" through "+cidr)
			}
		case net.Bits() >= m.Bits() && m.Contains(net.Addr()):
			out = append(out, label+" names a network equal to or inside "+m.String()+": "+cidr)
		}
	}
	return out
}

// stepObjectProblems check what a render puts in a namespace other than the release's: only the Station's Role and binding and the
// namespace's rules, never in the release's own, and bound to an account of the release's namespace. seen counts those objects.
func stepObjectProblems(r chartRender, seen *int) []string {
	var out []string
	for _, o := range r.objects {
		if o.Metadata.Namespace == "" {
			continue
		}
		*seen++
		if o.Metadata.Namespace == releaseNamespace {
			out = append(out, o.label()+" names the release's own namespace as the step namespace")
		}
		if !slices.Contains([]string{"Role", "RoleBinding", "NetworkPolicy", "CiliumNetworkPolicy"}, o.Kind) {
			out = append(out, o.label()+" is in the step namespace, which holds the steps alone")
		}
		for _, sub := range o.Subjects {
			if sub.Namespace != "" && sub.Namespace == o.Metadata.Namespace {
				out = append(out, o.label()+" binds an account of the step namespace")
			}
		}
	}
	return out
}

// Step pods never run in the platform's namespace: where the Station's Role and its binding are, no workload and no Service is, and the
// namespace has its own rules, of the same kind as the release's, that deny what a step must not reach: the database, the server's
// internal ports, the Kubernetes API, another step.
func TestChartStepsNeverRunWhereThePlatformRuns(t *testing.T) {
	seen := 0
	eachRender(t, func(r chartRender) []string {
		out := stepObjectProblems(r, &seen)
		kinds := map[string]bool{}
		for _, p := range r.stepPolicies() {
			out = append(out, stepPolicyProblems(p)...)
			kinds[p.Kind] = true
		}
		if len(r.of("Role")) > 0 && len(r.stepPolicies()) == 0 {
			out = append(out, "the step namespace has no rules of its own")
		}
		for _, p := range r.networkPolicies() {
			if len(kinds) > 0 && !kinds[p.Kind] {
				out = append(out, p.label()+" is not of the kind of the step namespace's rules: one authority for traffic rules")
			}
		}
		return out
	})
	if seen == 0 {
		t.Fatal("no render holds a step namespace")
	}
}

// hookOf reads what a hook of a render says: its phases, and its weight (the order of hooks of a phase: the lowest first).
func hookOf(o chartObject) (phases []string, weight int) {
	phases = strings.Split(o.Metadata.Annotations["helm.sh/hook"], ",")
	if w := o.Metadata.Annotations["helm.sh/hook-weight"]; w != "" {
		var err error
		if weight, err = strconv.Atoi(w); err != nil {
			weight = math.MaxInt // not a number: Helm reads it as 0, and a test that compares weights must not pass on it
		}
	}
	return phases, weight
}

// The migrate Jobs are hooks and run before the release's own resources exist, so the rules that let them reach DNS and the database
// are hooks of the same phase with a lower weight, and are never deleted by the hook: on a first install in a namespace that denies
// everything the Job can start, and a rule that only allows, kept, opens nothing.
func TestChartMigratePoliciesComeBeforeTheJobs(t *testing.T) {
	jobs := 0
	eachRender(t, func(r chartRender) []string {
		var out []string
		for _, job := range r.of("Job") {
			jobs++
			jp, jw := hookOf(job)
			found := false
			for _, p := range r.networkPolicies() {
				if p.Metadata.Labels["app.kubernetes.io/component"] != job.component() {
					continue
				}
				found = true
				pp, pw := hookOf(p)
				if !slices.Equal(pp, jp) || pw >= jw {
					out = append(out, p.label()+" is not a hook of the phases of "+job.label()+" with a lower weight, so the Job may start before its rules exist")
				}
				if strings.Contains(p.Metadata.Annotations["helm.sh/hook-delete-policy"], "failed") {
					out = append(out, p.label()+" is deleted by the hook when the Job fails")
				}
			}
			if !found && len(r.networkPolicies()) > 0 {
				out = append(out, job.label()+" has no policy of its own, so a namespace that denies everything stops it")
			}
		}
		return out
	})
	if jobs == 0 {
		t.Fatal("no render holds a migrate Job")
	}
}

// The run that removes uses the build the API runs: the guard of the values (rolledOutImage equals images.server) is the operator's
// word, and the render holds the Job to the Deployment's image.
func TestChartMigrateJobsRunTheBuildTheServerRuns(t *testing.T) {
	eachRender(t, func(r chartRender) []string {
		var api string
		for _, o := range r.of("Deployment") {
			if o.component() == "server" {
				api = o.pod.Containers[0].Image
			}
		}
		var out []string
		for _, job := range r.of("Job") {
			if job.pod.Containers[0].Image != api {
				out = append(out, job.label()+" runs "+job.pod.Containers[0].Image+", and the server runs "+api)
			}
		}
		return out
	})
}

// chartHash is the hash of every file of deploy/chart and deploy/chart-tests that deploy/chart-tests/check.sh writes beside the renders: the
// sha256 of the lines "<sha256 of the file>  <path>" of all files, in byte order of the paths (relative to deploy).
func chartHash(t *testing.T) string {
	t.Helper()
	deploy := os.DirFS(filepath.Join(testlib.Root(t), "deploy"))
	var paths []string
	for _, dir := range []string{"chart", "chart-tests"} {
		err := fs.WalkDir(deploy, dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				paths = append(paths, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(paths)
	var lines []string
	for _, rel := range paths {
		raw, rerr := fs.ReadFile(deploy, rel)
		if rerr != nil {
			t.Fatal(rerr)
		}
		lines = append(lines, fmt.Sprintf("%x  %s\n", sha256.Sum256(raw), rel))
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "")))
	return hex.EncodeToString(sum[:])
}

// The renders the tests read are the renders of the chart as it is: a change to a template, a value or the schema that was not
// rendered again fails here, in make check, which has no helm.
func TestChartRendersAreOfTheChartAsItIs(t *testing.T) {
	raw, err := fs.ReadFile(os.DirFS(testlib.Root(t)), "cmd/server/testdata/chart/chart.sha256")
	if err != nil {
		t.Fatal("the hash of the chart is missing: run deploy/chart-tests/check.sh update")
	}
	if got, want := chartHash(t), strings.TrimSpace(string(raw)); got != want {
		t.Fatal("deploy/chart or deploy/chart-tests changed since the renders were made: run deploy/chart-tests/check.sh update, and read the renders' diff")
	}
}

// backup.gitBundles.timeout is the server's -git-bundle-timeout, passed only when it is set: the server has its own default.
func TestTheChartPassesTheLimitOfABundle(t *testing.T) {
	render := func(name string) string { return string(repoFile(t, "cmd/server/testdata/chart/"+name+".yaml")) }
	if !strings.Contains(render("full"), "- \"-git-bundle-timeout=6h\"") {
		t.Error("the render that sets the limit does not pass it")
	}
	if strings.Contains(render("minimal"), "-git-bundle-timeout") {
		t.Error("the render that sets no limit passes one")
	}
}

// The schema refuses a limit of a bundle the server would refuse at its start: under a minute or over a day.
func TestTheChartSchemaBoundsTheLimitOfABundleAsTheServerDoes(t *testing.T) {
	var schema struct {
		Properties struct {
			Backup struct {
				Properties struct {
					GitBundles struct {
						Properties struct {
							Timeout struct{ Pattern string }
						}
					} `json:"gitBundles"`
				}
			}
		}
	}
	if err := json.Unmarshal(repoFile(t, "deploy/chart/values.schema.json"), &schema); err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(schema.Properties.Backup.Properties.GitBundles.Properties.Timeout.Pattern)
	for _, value := range []string{"", "1m", "59m", "999m", "1000m", "1399m", "1439m", "1440m", "1h", "9h", "19h", "20h", "24h", "25h", "30h",
		"100h", "1441m", "1500m", "2000m", "10000m", "0m", "0h"} {
		d, err := time.ParseDuration(value)
		b := bundleArgs{dir: "/b", every: time.Hour, timeout: d}
		want := value == "" || (err == nil && d > 0 && b.validate("127.0.0.1:0") == nil)
		if got := pattern.MatchString(value); got != want {
			t.Errorf("%q: the schema accepts %v, the server %v", value, got, want)
		}
	}
}

// No image has a default in the chart's values: a default would be pulled from a registry the installation did not choose, which
// for the chart's own images means a public one.
func TestChartNamesNoDefaultImage(t *testing.T) {
	root := testlib.Root(t)
	for _, f := range []string{"deploy/chart/values.yaml", "deploy/chart/charts/station/values.yaml"} {
		raw, err := fs.ReadFile(os.DirFS(root), f)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Images      map[string]string `yaml:"images"`
			Image       string            `yaml:"image"`
			HelperImage string            `yaml:"helperImage"`
		}
		if uerr := yaml.Unmarshal(raw, &v); uerr != nil {
			t.Fatalf("%s does not parse", f)
		}
		all := []string{v.Image, v.HelperImage}
		for _, image := range v.Images {
			all = append(all, image)
		}
		for _, image := range all {
			if image != "" {
				t.Errorf("%s names the default image %q: every image is the installation's to name", f, image)
			}
		}
	}
}

// secretKeysOf are the Secret keys a pod's volumes read, as "secret/key", sorted. A whole Secret shows as "secret/*".
func secretKeysOf(p chartPod) []string {
	var out []string
	for _, v := range p.Volumes {
		if v.Secret != nil {
			out = append(out, v.Secret.SecretName+"/*")
		}
		if v.Projected == nil {
			continue
		}
		for _, src := range v.Projected.Sources {
			if src.Secret == nil {
				continue
			}
			if len(src.Secret.Items) == 0 {
				out = append(out, src.Secret.Name+"/*")
			}
			for _, it := range src.Secret.Items {
				out = append(out, src.Secret.Name+"/"+it.Key)
			}
		}
	}
	slices.Sort(out)
	return out
}

// Each workload holds exactly the Secret keys it needs, pinned here by render and workload: a new mount, a key moved to another pod or a
// whole Secret fails the test, and whoever adds one says why. The API and the Git role hold the application and erase logins (the Git role
// is the same program, which refuses to start without both), the cursor key, the keyring and, with an object store, its credentials; the
// Git role holds the host key of its SSH listener, too. The
// owner login is in the migrate Jobs alone, and the read login in no pod. A Station holds its join code and its secret stores file.
func TestChartEachWorkloadHoldsExactlyItsSecretKeys(t *testing.T) {
	server := []string{"launchway-app/database-url", "launchway-erase/database-url", "launchway-keys/cursor-key", "launchway-keys/keyring"}
	withStore := append(slices.Clone(server), "launchway-blobs/credentials")
	owner := []string{"launchway-owner/database-url"}
	// The backup job holds the passphrase and its own database login; the drill holds the passphrase alone.
	backup := []string{"launchway-backup/backup-key", "launchway-backup/pg_service.conf"}
	drill := []string{"launchway-backup/backup-key"}
	want := map[string][]string{
		"minimal/server":                 server,
		"minimal/migrate":                owner,
		"dev-single/server":              server,
		"dev-single/migrate":             owner,
		"full/server":                    withStore,
		"full/git":                       append(slices.Clone(withStore), "launchway-ssh/ssh-host-key"), // the Git role alone holds the host key of the SSH listener
		"full/migrate":                   owner,
		"full/migrate-removing":          owner,
		"full/station":                   {"station-join/join-code", "station-stores/stores.json"},
		"s3-cilium/server":               withStore,
		"s3-cilium/git":                  withStore,
		"s3-cilium/migrate":              owner,
		"s3-cilium/station":              nil,
		"station-standalone/station":     {"station-join/join-code"},
		"station-ca-no-stores/station":   nil,
		"station-stores-no-join/station": {"station-stores/stores.json"},
		"minimal/backup":                 backup,
		"minimal/backup-drill":           drill,
		"dev-single/backup":              backup,
		"dev-single/backup-drill":        drill,
		"full/backup":                    backup,
		"full/backup-drill":              drill,
		"edge/server":                    server,
		"edge/migrate":                   owner,
		"edge/backup":                    backup,
		"edge/backup-drill":              drill,
		"edge/edge":                      {"launchway-edge-tls/tls.crt", "launchway-edge-tls/tls.key", "launchway-edge-clients/ca.crt"},
	}
	seen := map[string]bool{}
	eachPod(t, func(r chartRender, o chartObject) []string {
		key := r.name + "/" + o.component()
		seen[key] = true
		wantKeys, known := want[key]
		if !known {
			return []string{key + " is a workload this test does not know: pin its Secret keys"}
		}
		got := secretKeysOf(o.pod)
		sorted := slices.Clone(wantKeys)
		slices.Sort(sorted)
		if !slices.Equal(got, sorted) {
			return []string{fmt.Sprintf("%s holds the Secret keys %v, and is pinned to %v", key, got, sorted)}
		}
		return nil
	})
	for key := range want {
		if !seen[key] {
			t.Errorf("%s is pinned and no render holds it", key)
		}
	}
}

// Git over SSH: the Service for it takes what a cluster's address pool reads (class, address, labels, annotations), forwards its
// port to the container port the server listens on, and only the Git role holds the host key and is told to listen.
func TestChartTheSSHServiceAndListenerAreWiredTogether(t *testing.T) {
	seen := 0
	eachRender(t, func(r chartRender) []string {
		var service *chartObject
		for _, s := range r.of("Service") {
			if strings.HasSuffix(s.Metadata.Name, "-git-ssh") {
				service = &s
			}
		}
		out := sshListenerProblems(r, service != nil)
		if service == nil {
			return out
		}
		seen++
		return append(out, sshServiceProblems(r, *service)...)
	})
	if seen == 0 {
		t.Fatal("no render has the SSH Service")
	}
}

// sshListenerProblems checks that the Git role, and no other pod, listens for SSH exactly when there is a Service for it, and that it
// reads its host key from a file it is given and does not make its own.
func sshListenerProblems(r chartRender, hasService bool) []string {
	var out []string
	for _, o := range r.pods() {
		a, err := configure(o.pod.Containers[0].Args)
		if err != nil {
			continue
		}
		listens := a.more.git.ssh.listen != ""
		if listens != (o.component() == "git" && hasService) {
			out = append(out, o.label()+" listens for SSH, or does not, against the Service")
		}
		if listens && (a.more.git.ssh.hostKeyFile == "" || a.more.git.ssh.generate) {
			out = append(out, o.label()+" has no host key file, or makes its own")
		}
	}
	return out
}

// sshServiceProblems checks the Service forwards to the SSH port of a pod and, in the render that sets them, carries what the address pool reads.
func sshServiceProblems(r chartRender, service chartObject) []string {
	var out []string
	ssh := 0
	for _, o := range r.pods() {
		for _, c := range o.pod.Containers {
			for _, p := range c.Ports {
				if p.Name == "ssh" {
					ssh = p.ContainerPort
				}
			}
		}
	}
	if len(service.Spec.Ports) != 1 || service.Spec.Ports[0].TargetPort != "ssh" || ssh == 0 {
		out = append(out, service.label()+" does not forward to the SSH port of the Git role")
	}
	if service.Spec.Type == "LoadBalancer" && r.name == "full" && !poolSettingsHeld(service) {
		out = append(out, service.label()+" leaves out a setting the address pool reads")
	}
	out = append(out, sshTrafficPolicyProblems(service)...)
	return out
}

// sshTrafficPolicyProblems checks a Service with node ports keeps the address of the client, which the server limits and bans by, unless the
// values say otherwise, and that one without node ports sets no policy.
func sshTrafficPolicyProblems(service chartObject) []string {
	var out []string
	if (service.Spec.Type == "LoadBalancer" || service.Spec.Type == "NodePort") && service.Spec.ExternalTrafficPolicy != "Local" {
		out = append(out, service.label()+" does not keep the address of the client (externalTrafficPolicy is not Local)")
	}
	if service.Spec.Type == "ClusterIP" && service.Spec.ExternalTrafficPolicy != "" {
		out = append(out, service.label()+" sets an external traffic policy on a Service that has no node ports")
	}
	return out
}

// poolSettingsHeld says the Service of the render "full" carries every setting the cluster's address pool reads: the class, the address, the
// label the pool selects on, the annotation that names the address, no node ports, and the source ranges.
func poolSettingsHeld(service chartObject) bool {
	sp := service.Spec
	noNodePorts := sp.AllocateLoadBalancerNodePorts != nil && !*sp.AllocateLoadBalancerNodePorts
	named := service.Metadata.Labels["lan-pool"] == "true" && service.Metadata.Annotations["io.cilium/lb-ipam-ips"] == "192.0.2.42"
	return sp.LoadBalancerClass == "io.cilium/l2-announcer" && sp.LoadBalancerIP == "192.0.2.42" && noNodePorts && named && len(sp.LoadBalancerSourceRanges) == 1
}

// The exemption of a Station-only render from the owner-login check rests on what the render holds, not on its name.
func TestChartOnlyARenderWithNeitherServerNorMigrationsIsExemptFromTheOwnerLogin(t *testing.T) {
	pod := func(component string) chartObject {
		return chartObject{hasPodTemplate: true, podLabels: map[string]string{"app.kubernetes.io/component": component}}
	}
	for name, c := range map[string]struct {
		objects []chartObject
		held    bool
	}{
		"a Station alone":            {[]chartObject{pod("station")}, false},
		"the server alone":           {[]chartObject{pod("server")}, true},
		"the server and a Station":   {[]chartObject{pod("server"), pod("station")}, true},
		"a migrate Job alone":        {[]chartObject{pod("migrate")}, true},
		"station-named but a server": {[]chartObject{pod("server")}, true},
	} {
		if got := (chartRender{name: "station-" + name, objects: c.objects}).holdsTheServerOrItsMigrations(); got != c.held {
			t.Errorf("%s: held %v, want %v", name, got, c.held)
		}
	}
}

// A pod that crash-loops on the old revision must be replaced by a fixed one without a hand: under OrderedReady the controller never
// replaces a pod that is not Ready (the 25 minutes of outage), under Parallel it does. This reads the rendered manifest; the chart
// has no cluster lane, so the controller's behaviour itself is not run here (the guide names the check to make on a real cluster).
func TestChartTheGitRoleReplacesACrashLoopingPodWithoutAHand(t *testing.T) {
	seen := 0
	eachRender(t, func(r chartRender) []string {
		var out []string
		for _, o := range r.of("StatefulSet") {
			if o.component() != "git" {
				continue
			}
			seen++
			if o.Spec.PodManagement != "Parallel" {
				out = append(out, o.label()+" has podManagementPolicy "+o.Spec.PodManagement+": a pod that is not Ready on the old revision is never replaced")
			}
			if o.Spec.UpdateStrategy.Type != "RollingUpdate" {
				out = append(out, o.label()+" does not roll its update")
			}
			c := o.pod.Containers[0]
			if c.Readiness == nil || c.Liveness == nil || c.Readiness.HTTPGet.Path == c.Liveness.HTTPGet.Path {
				out = append(out, o.label()+": readiness and liveness are not two different checks")
			}
		}
		return out
	})
	if seen == 0 {
		t.Fatal("no render has a Git role")
	}
}

// The Git role has a budget that keeps a node drain from taking its one pod, and it selects the Git pods and no others; the server's
// budget selects the server's.
func TestChartTheGitRoleAndTheServerEachHaveABudgetThatSelectsThem(t *testing.T) {
	seen := 0
	eachRender(t, func(r chartRender) []string {
		out := budgetsSelectEachOnce(r)
		for _, b := range r.of("PodDisruptionBudget") {
			if budgetPicks(r, b)["git"] {
				seen++
				if b.Spec.MinAvailable == nil || *b.Spec.MinAvailable != 1 {
					out = append(out, b.label()+": the Git role's budget is not minAvailable 1 by default")
				}
			}
		}
		return out
	})
	if seen == 0 {
		t.Fatal("no render has a Git role")
	}
}

// budgetPicks are the components whose pods the budget's selector picks.
func budgetPicks(r chartRender, b chartObject) map[string]bool {
	picks := map[string]bool{}
	for _, o := range r.pods() {
		if selects(chartObject{Spec: chartSpec{PodSelector: &chartSelector{MatchLabels: b.Spec.Selector.MatchLabels}}}, o.podLabels) {
			picks[o.component()] = true
		}
	}
	return picks
}

// budgetsSelectEachOnce says which workload has no budget, and which budget picks the pods of both the server and the Git role.
func budgetsSelectEachOnce(r chartRender) []string {
	var out []string
	has := map[string]bool{}
	for _, b := range r.of("PodDisruptionBudget") {
		picks := budgetPicks(r, b)
		if picks["server"] && picks["git"] {
			out = append(out, b.label()+" selects both the server and the Git role")
		}
		for c := range picks {
			has[c] = true
		}
	}
	for _, o := range r.pods() {
		if (o.component() == "server" || o.component() == "git") && !has[o.component()] {
			out = append(out, r.name+": the "+o.component()+" has no PodDisruptionBudget")
		}
	}
	return out
}

// backupJobs are the CronJobs of the backup and the restore drill of a render.
func backupJobs(r chartRender) []chartObject {
	return slices.Clone(r.of("CronJob"))
}

// A backup is one at a time and never retried on top of itself: a second run beside a running one would copy and prune the same
// volume, and a retry hides that the night's run failed.
func TestChartTheBackupJobsRunOneAtATimeAndAreNotRetried(t *testing.T) {
	eachRender(t, func(r chartRender) []string {
		jobs := backupJobs(r)
		var out []string
		if want := map[string]int{"minimal": 2, "dev-single": 2, "edge": 2, "full": 2, "s3-cilium": 0, "station-standalone": 0}[r.name]; len(jobs) != want {
			out = append(out, fmt.Sprintf("%d backup CronJobs, and %d are expected", len(jobs), want))
		}
		for _, o := range jobs {
			if o.Spec.ConcurrencyPolicy != "Forbid" {
				out = append(out, o.label()+" may run beside a run of itself")
			}
			if b := o.Spec.JobTemplate.Spec.BackoffLimit; b == nil || *b != 0 {
				out = append(out, o.label()+" is retried")
			}
			if o.Spec.Schedule == "" || o.Spec.TimeZone != "Etc/UTC" {
				out = append(out, o.label()+" has no schedule, or one that is not in UTC")
			}
			if o.pod.RestartPolicy != "Never" {
				out = append(out, o.label()+" restarts its pod")
			}
		}
		return out
	})
}

// The backup reads the blob volume and the volume of the Git bundles and writes nothing to either; the drill is given neither, and no
// job holds the Git role's disk.
func TestChartTheBackupReadsTheBlobsAndTheDrillTouchesNoLiveData(t *testing.T) {
	eachRender(t, func(r chartRender) []string {
		var out []string
		for _, o := range backupJobs(r) {
			drill := o.component() == "backup-drill"
			out = append(out, jobVolumeProblems(o, drill)...)
			out = append(out, jobMountProblems(o, drill)...)
		}
		return out
	})
}

// jobVolumeProblems are what is wrong with the volumes a backup job or a drill is given.
func jobVolumeProblems(o chartObject, drill bool) []string {
	var out []string
	for _, v := range o.pod.Volumes {
		if drill && v.Name == "backup" && (v.PVC == nil || !v.PVC.ReadOnly) {
			out = append(out, o.label()+" is given the volume of the sets for writing: it only reads it")
		}
		switch {
		case v.PVC != nil && !drill && v.Name == "blobs":
			if !v.PVC.ReadOnly {
				out = append(out, o.label()+" mounts the blob volume for writing")
			}
		case v.PVC != nil && !drill && v.Name == "git-bundles":
			out = append(out, bundleClaimProblems(o, v.PVC.ReadOnly, v.PVC.ClaimName)...)
		case v.PVC != nil && v.Name != "backup":
			out = append(out, o.label()+" is given the volume "+v.Name+", which is not the backups'")
		}
	}
	return out
}

// bundleClaimProblems are what is wrong with the claim of the Git bundles a backup job is given.
func bundleClaimProblems(o chartObject, readOnly bool, claim string) []string {
	if !readOnly || !strings.HasSuffix(claim, "-git-bundles") {
		return []string{o.label() + " is given the bundles for writing, or by the name of another claim"}
	}
	return nil
}

// jobMountProblems are what is wrong with the mounts of the containers of a backup job or a drill.
func jobMountProblems(o chartObject, drill bool) []string {
	var out []string
	for _, c := range o.pod.Containers {
		for _, m := range c.Mounts {
			if drill && m.Name == "backup" && !m.ReadOnly {
				out = append(out, o.label()+" mounts the volume of the sets for writing")
			}
			if m.Name == "blobs" && !m.ReadOnly {
				out = append(out, o.label()+" writes to the blob store")
			}
			if m.Name == "git-bundles" && (drill || !m.ReadOnly) {
				out = append(out, o.label()+" writes to the Git bundles, or is a drill that mounts them")
			}
			if drill && m.Name == "blobs" {
				out = append(out, o.label()+" mounts the live blob store")
			}
		}
	}
	return out
}

// The drill has no route to the database or anywhere else but the cluster's DNS; the backup reaches the database alone.
func TestChartTheDrillHasNoRouteOutAndTheBackupReachesTheDatabaseAlone(t *testing.T) {
	eachRender(t, func(r chartRender) []string {
		var out []string
		for _, o := range backupJobs(r) {
			var egress string
			rules := 0
			for _, p := range r.networkPolicies() {
				if selects(p, o.podLabels) {
					egress += flatten(p.Spec.Egress)
					rules += len(p.Spec.Egress)
				}
			}
			holdsDatabase := strings.Contains(egress, "192.0.2.10")
			switch {
			case o.component() == "backup-drill" && (holdsDatabase || strings.Contains(egress, "cidr") || strings.Contains(egress, "ipBlock")):
				out = append(out, o.label()+" has a route to an address")
			case o.component() == "backup-drill" && (rules != 1 || !strings.Contains(egress, "kube-dns")):
				out = append(out, fmt.Sprintf("%s has %d egress rules, and the one it may have is the cluster's DNS", o.label(), rules))
			case o.component() == "backup" && !holdsDatabase:
				out = append(out, o.label()+" has no route to the database")
			}
		}
		return out
	})
}

// The jobs mount the live blob volume. Kubernetes gives a mounted volume to the pod's fsGroup, so a job with a group of its own would
// take the server's files from it, and could not read the objects the store writes for its group alone.
func TestChartTheBackupJobsRunInTheServersGroup(t *testing.T) {
	seen := 0
	eachRender(t, func(r chartRender) []string {
		server := 0
		for _, o := range r.pods() {
			if o.component() == "server" {
				server = o.pod.SecurityContext.FsGroup
			}
		}
		var out []string
		for _, o := range backupJobs(r) {
			seen++
			if s := o.pod.SecurityContext; server == 0 || s.FsGroup != server || s.RunAsGroup != server {
				out = append(out, o.label()+" does not run in the server's group")
			}
		}
		return out
	})
	if seen == 0 {
		t.Fatal("no render has a backup job")
	}
}

// wroteBundles says whether a render has a Git role, and whether that role is told to write its bundles.
func wroteBundles(r chartRender) (git, writes bool) {
	for _, o := range r.pods() {
		if o.component() != "git" {
			continue
		}
		git = true
		for _, c := range o.pod.Containers {
			writes = writes || slices.Contains(c.Args, "-git-bundle-dir=/var/lib/launchway/git-bundles")
		}
	}
	return git, writes
}

// gitOfBackup is what is wrong with what a backup job is told of Git.
func gitOfBackup(o chartObject, git, writes bool) []string {
	var out []string
	env := fmt.Sprint(o.pod.Containers[0].Env)
	reads := false
	for _, m := range o.pod.Containers[0].Mounts {
		reads = reads || m.MountPath == "/var/lib/launchway/git-bundles" && m.ReadOnly
		if m.Name == "git-data" {
			out = append(out, o.label()+" mounts the disk of the Git role")
		}
	}
	if git && (!writes || !reads || !strings.Contains(env, "BACKUP_GIT_BUNDLE_DIR")) {
		out = append(out, o.label()+" runs with a Git role and does not read its bundles")
	}
	if !git && !strings.Contains(env, "name:BACKUP_GIT value:off") {
		out = append(out, o.label()+" runs with no Git role and is not told so")
	}
	return out
}

// The Git role writes its bundles to a volume of its own, and the backup job reads that volume and nothing of the role's disk. A
// job that is not given one is told there is no Git, so a chart that forgot the mount cannot leave the repositories out quietly.
func TestChartTheBackupReadsTheBundlesOfTheGitRoleAndNotItsDisk(t *testing.T) {
	eachRender(t, func(r chartRender) []string {
		git, writes := wroteBundles(r)
		var out []string
		for _, o := range backupJobs(r) {
			if o.component() == "backup" {
				out = append(out, gitOfBackup(o, git, writes)...)
			}
		}
		return out
	})
}

// The edge proxy refuses a connection with no client certificate of the named authority, has no admin port, and holds two
// replicas with a disruption budget.
func TestChartTheEdgeProxyAsksForAClientCertificate(t *testing.T) {
	text := string(repoFile(t, "cmd/server/testdata/chart/edge.yaml"))
	for _, want := range []string{"require_client_certificate: true", "replicas: 2", "kind: PodDisruptionBudget", "tls_minimum_protocol_version: TLSv1_2"} {
		if !strings.Contains(text, want) {
			t.Errorf("the render with the edge proxy lacks %q", want)
		}
	}
	for _, bad := range []string{"admin:", "require_client_certificate: false"} {
		if strings.Contains(text, bad) {
			t.Errorf("the render with the edge proxy holds %q", bad)
		}
	}
}
