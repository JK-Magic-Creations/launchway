package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// The manifests of deploy/kubernetes, as far as the test reads them.
type (
	manifest struct {
		Kind     string                `yaml:"kind"`
		Metadata struct{ Name string } `yaml:"metadata"`
		Data     map[string]string     `yaml:"data"`
		Spec     struct {
			Template struct {
				Spec podSpec `yaml:"spec"`
			} `yaml:"template"`
		} `yaml:"spec"`
	}
	podSpec struct {
		AutomountToken  *bool `yaml:"automountServiceAccountToken"`
		Grace           int   `yaml:"terminationGracePeriodSeconds"`
		HostNetwork     bool  `yaml:"hostNetwork"`
		SecurityContext struct {
			RunAsNonRoot *bool `yaml:"runAsNonRoot"`
			RunAsUser    int   `yaml:"runAsUser"`
			Seccomp      struct {
				Type string `yaml:"type"`
			} `yaml:"seccompProfile"`
		} `yaml:"securityContext"`
		InitContainers []container `yaml:"initContainers"`
		Containers     []container `yaml:"containers"`
		Volumes        []volume    `yaml:"volumes"`
	}
	volume struct {
		Name     string         `yaml:"name"`
		HostPath map[string]any `yaml:"hostPath"`
		Secret   *struct {
			SecretName string `yaml:"secretName"`
			Items      []struct {
				Key string `yaml:"key"`
			} `yaml:"items"`
		} `yaml:"secret"`
	}
	container struct {
		Lifecycle struct {
			PreStop struct {
				Sleep struct {
					Seconds int `yaml:"seconds"`
				} `yaml:"sleep"`
			} `yaml:"preStop"`
		} `yaml:"lifecycle"`
		Name  string   `yaml:"name"`
		Image string   `yaml:"image"`
		Args  []string `yaml:"args"`
		Env   []struct {
			Name      string `yaml:"name"`
			ValueFrom struct {
				ConfigMap struct{ Name, Key string } `yaml:"configMapKeyRef"`
			} `yaml:"valueFrom"`
		} `yaml:"env"`
		SecurityContext struct {
			Escalation   *bool `yaml:"allowPrivilegeEscalation"`
			ReadOnlyRoot *bool `yaml:"readOnlyRootFilesystem"`
			Capabilities struct {
				Drop []string `yaml:"drop"`
			} `yaml:"capabilities"`
		} `yaml:"securityContext"`
		Resources struct {
			Requests map[string]string `yaml:"requests"`
			Limits   map[string]string `yaml:"limits"`
		} `yaml:"resources"`
		Mounts []struct {
			Name string `yaml:"name"`
		} `yaml:"volumeMounts"`
		Readiness *probe `yaml:"readinessProbe"`
		Liveness  *probe `yaml:"livenessProbe"`
		Startup   *probe `yaml:"startupProbe"`
	}
	probe struct {
		HTTPGet          struct{ Path string } `yaml:"httpGet"`
		PeriodSeconds    int                   `yaml:"periodSeconds"`
		FailureThreshold int                   `yaml:"failureThreshold"`
	}
)

func readManifests(t *testing.T) map[string]manifest {
	t.Helper()
	files, err := fs.Glob(os.DirFS(testlib.Root(t)), "deploy/kubernetes/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no manifests: %v", err)
	}
	out := map[string]manifest{}
	for _, f := range files {
		text := repoFile(t, f)
		dec := yaml.NewDecoder(bytes.NewReader(text))
		dec.KnownFields(false)
		for {
			var m manifest
			if err = dec.Decode(&m); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			out[m.Kind+"/"+m.Metadata.Name] = m
		}
	}
	return out
}

// pinned is an image named by its digest.
func pinned() *regexp.Regexp {
	return regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?/[a-z0-9._/-]+(:[A-Za-z0-9._-]+)?@sha256:[0-9a-f]{64}$`)
}

func TestTheManifestsRunTheServerLockedDown(t *testing.T) {
	ms := readManifests(t)
	for _, want := range []string{"ConfigMap/launchway-server", "Deployment/launchway-server", "Service/launchway-server", "Job/launchway-migrate", "Job/launchway-migrate-removing"} {
		if _, ok := ms[want]; !ok {
			t.Errorf("no %s", want)
		}
	}
	for name, m := range ms {
		switch m.Kind {
		case "Ingress", "Route", "Gateway", "HTTPRoute":
			t.Errorf("%s: the manifests hold no way in from outside", name)
		case "Deployment", "Job":
			checkPod(t, name, m.Spec.Template.Spec)
		}
	}
}

func checkPod(t *testing.T, name string, p podSpec) {
	t.Helper()
	if !podLocked(p) {
		t.Errorf("%s: the pod is not locked down", name)
	}
	for _, c := range append(append([]container{}, p.InitContainers...), p.Containers...) {
		if !containerLocked(c) {
			t.Errorf("%s/%s: the container is not locked down", name, c.Name)
		}
		if c.Resources.Requests["cpu"] == "" || c.Resources.Requests["memory"] == "" || c.Resources.Limits["memory"] == "" {
			t.Errorf("%s/%s: no requests or memory limit", name, c.Name)
		}
		if !pinned().MatchString(c.Image) {
			t.Errorf("%s/%s: the image %s is not named by digest", name, c.Name, c.Image)
		}
	}
}

// podLocked says the pod has no service account token, no host network or path, runs as a user that is not root and filters
// system calls.
func podLocked(p podSpec) bool {
	sc := p.SecurityContext
	for _, v := range p.Volumes {
		if v.HostPath != nil {
			return false
		}
	}
	return isFalse(p.AutomountToken) && !p.HostNetwork && isTrue(sc.RunAsNonRoot) && sc.RunAsUser != 0 && sc.Seccomp.Type == "RuntimeDefault"
}

// containerLocked says the container cannot gain privileges, writes nothing to its image, and has no capability.
func containerLocked(c container) bool {
	s := c.SecurityContext
	return isFalse(s.Escalation) && isTrue(s.ReadOnlyRoot) && strings.Join(s.Capabilities.Drop, ",") == "ALL"
}

func isTrue(b *bool) bool  { return b != nil && *b }
func isFalse(b *bool) bool { return b != nil && !*b }

// expand fills in the $(NAME) of a container's arguments from the config map, as Kubernetes does.
func expand(t *testing.T, ms map[string]manifest, c container) []string {
	t.Helper()
	values := map[string]string{}
	for _, e := range c.Env {
		cm, ok := ms["ConfigMap/"+e.ValueFrom.ConfigMap.Name]
		if !ok || cm.Data[e.ValueFrom.ConfigMap.Key] == "" {
			t.Fatalf("%s: %s names no value of a config map", c.Name, e.Name)
		}
		values[e.Name] = cm.Data[e.ValueFrom.ConfigMap.Key]
	}
	out := make([]string, 0, len(c.Args))
	for _, a := range c.Args {
		out = append(out, regexp.MustCompile(`\$\(([A-Z_]+)\)`).ReplaceAllStringFunc(a, func(ref string) string {
			v, ok := values[ref[2:len(ref)-1]]
			if !ok {
				t.Errorf("%s: %s is not set", c.Name, ref)
			}
			return v
		}))
	}
	return out
}

func TestTheManifestsGiveTheServerAndTheJobsCommandLinesTheyRead(t *testing.T) {
	ms := readManifests(t)
	server := ms["Deployment/launchway-server"].Spec.Template.Spec.Containers[0]
	if _, err := configure(expand(t, ms, server)); err != nil {
		t.Errorf("the server's arguments: %v", err)
	}
	if server.Readiness == nil || server.Readiness.HTTPGet.Path != "/v1/ready" || server.Liveness == nil || server.Liveness.HTTPGet.Path != "/v1/health" ||
		server.Startup == nil || server.Startup.HTTPGet.Path != "/v1/ready" {
		t.Error("the server's probes are not readiness and health")
	}
	for job, removing := range map[string]bool{"Job/launchway-migrate": false, "Job/launchway-migrate-removing": true} {
		args := expand(t, ms, ms[job].Spec.Template.Spec.Containers[0])
		if len(args) == 0 || args[0] != "migrate" {
			t.Fatalf("%s does not migrate: %v", job, args)
		}
		c, err := parseCommand("migrate", args[1:])
		if err != nil || c.removing != removing {
			t.Errorf("%s: %+v %v", job, c, err)
		}
	}
}

func TestEveryImageIsBuiltFromBasesNamedByDigest(t *testing.T) {
	files, err := fs.Glob(os.DirFS(testlib.Root(t)), "deploy/images/*/Containerfile")
	if err != nil || len(files) == 0 {
		t.Fatalf("no image definitions: %v", err)
	}
	arg := regexp.MustCompile(`^ARG ([A-Z_]+)=(\S+)$`)
	from := regexp.MustCompile(`^FROM (\S+)(?: AS (\S+))?$`)
	for _, f := range files {
		text := repoFile(t, f)
		args, stages := map[string]string{}, map[string]bool{"scratch": true}
		lines := bufio.NewScanner(bytes.NewReader(text))
		for lines.Scan() {
			line := strings.TrimSpace(lines.Text())
			if m := arg.FindStringSubmatch(line); m != nil {
				args[m[1]] = m[2]
			}
			m := from.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			image := m[1]
			if strings.HasPrefix(image, "${") {
				image = args[strings.Trim(image, "${}")]
			}
			if !stages[image] && !pinned().MatchString(image) {
				t.Errorf("%s: %s is not named by digest", f, line)
			}
			stages[m[2]] = true
		}
	}
}

func TestTheServerImageRunsAsAUserThatIsNotRoot(t *testing.T) {
	text := string(repoFile(t, "deploy/images/server/Containerfile"))
	last := text[strings.LastIndex(text, "\nFROM "):]
	if !regexp.MustCompile(`\nUSER [1-9][0-9]*:[1-9][0-9]*\n`).MatchString(last) {
		t.Error("the last stage does not run as a numbered user that is not root")
	}
}

// secretKeys are the keys of the secrets a pod's volumes hold, by volume name.
func secretKeys(p podSpec) map[string][]string {
	out := map[string][]string{}
	for _, v := range p.Volumes {
		if v.Secret == nil {
			continue
		}
		keys := []string{}
		for _, it := range v.Secret.Items {
			keys = append(keys, v.Secret.SecretName+"/"+it.Key)
		}
		out[v.Name] = keys
	}
	return out
}

func TestOnlyTheCopyingStepSeesASecretAndOnlyTheKeysItNeeds(t *testing.T) {
	ms := readManifests(t)
	want := map[string][]string{
		"Deployment/launchway-server":    {"launchway-server/database-url", "launchway-server/erase-database-url", "launchway-server/cursor-key", "launchway-server/keyring"},
		"Job/launchway-migrate":          {"launchway-migrate/owner-database-url"},
		"Job/launchway-migrate-removing": {"launchway-migrate/owner-database-url"},
	}
	for name, keys := range want {
		pod := ms[name].Spec.Template.Spec
		secrets := secretKeys(pod)
		var all []string
		for _, k := range secrets {
			if len(k) == 0 {
				t.Errorf("%s mounts a whole secret: name the items it needs", name)
			}
			all = append(all, k...)
		}
		if strings.Join(all, ",") != strings.Join(keys, ",") {
			t.Errorf("%s holds the secret keys %v, it needs %v", name, all, keys)
		}
		for _, c := range pod.Containers {
			for _, m := range c.Mounts {
				if _, ok := secrets[m.Name]; ok {
					t.Errorf("%s/%s mounts a secret volume, which its group can read: only the step that copies it owner-only may", name, c.Name)
				}
			}
		}
	}
}

func TestThePathsTheDeploymentFilesNameExist(t *testing.T) {
	root := testlib.Root(t)
	path := regexp.MustCompile(`\b(?:docs|deploy|web|cmd|kernel|scripts|api)/[A-Za-z0-9_./-]*[A-Za-z0-9_-]\.(?:md|yaml|json|go|sh|ts|sql)\b`)
	found := 0
	err := fs.WalkDir(os.DirFS(root), "deploy", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		for _, p := range path.FindAllString(string(repoFile(t, name)), -1) {
			found++
			if _, err := fs.Stat(os.DirFS(root), p); err != nil {
				t.Errorf("%s names %s, which does not exist", name, p)
			}
		}
		return nil
	})
	if err != nil || found == 0 {
		t.Fatalf("no paths read: %v", err)
	}
}

func TestTheServerImageIsBuiltFromTheCommittedTreeAlone(t *testing.T) {
	target := regexp.MustCompile(`(?m)^server-image:\n((?:\t.*\n)+)`).FindStringSubmatch(string(repoFile(t, "Makefile")))
	if target == nil {
		t.Fatal("the Makefile has no server-image target")
	}
	recipe := target[1]
	if !strings.Contains(recipe, "git archive --format=tar HEAD") || !strings.Contains(recipe, "deploy/images/server/Containerfile") ||
		strings.Contains(recipe, "Containerfile -t $(SERVER_IMAGE) .") || !strings.HasSuffix(strings.TrimSpace(recipe), "bin/server-image") {
		t.Errorf("the server image is not built from the export of HEAD:\n%s", recipe)
	}
	root := os.DirFS(testlib.Root(t))
	for _, src := range copiedPaths(string(repoFile(t, "deploy/images/server/Containerfile"))) {
		if strings.HasPrefix(src, "bin/") || strings.Contains(src, "node_modules") || src == "." {
			t.Errorf("the server image copies %s", src)
		}
		if _, err := fs.Stat(root, src); err != nil {
			t.Errorf("the server image copies %s, which does not exist", src)
		}
	}
}

// copiedPaths are the sources of an image definition's COPY lines that read the build context.
func copiedPaths(containerfile string) []string {
	var out []string
	for _, l := range strings.Split(containerfile, "\n") {
		fields := strings.Fields(l)
		if len(fields) >= 3 && fields[0] == "COPY" && !strings.HasPrefix(fields[1], "--from=") {
			out = append(out, fields[1:len(fields)-1]...)
		}
	}
	return out
}

// The pod waits before the signal, then the server's stop runs every step to its bound: the grace Kubernetes gives covers both.
func TestTheServersPodGivesItsStopTheTimeItTakes(t *testing.T) {
	pod := readManifests(t)["Deployment/launchway-server"].Spec.Template.Spec
	wait := pod.Containers[0].Lifecycle.PreStop.Sleep.Seconds
	if wait == 0 {
		t.Error("the server waits for no update of the endpoints before the signal")
	}
	if need := time.Duration(wait)*time.Second + stopBudget(); time.Duration(pod.Grace)*time.Second <= need {
		t.Errorf("the pod's grace is %ds; the wait and the stop take up to %s", pod.Grace, need)
	}
}

// Told to stop, the server keeps serving, not ready, until the readiness probe has seen it: the drain outlasts the probe's period
// times its failure threshold, plus the time the server keeps a readiness answer.
func TestTheDrainOutlastsTheTimeTheReadinessProbeTakesToSeeIt(t *testing.T) {
	ready := readManifests(t)["Deployment/launchway-server"].Spec.Template.Spec.Containers[0].Readiness
	if ready == nil || ready.PeriodSeconds == 0 || ready.FailureThreshold == 0 {
		t.Fatal("the server has no readiness probe with a period and a failure threshold")
	}
	if seen := time.Duration(ready.PeriodSeconds*ready.FailureThreshold)*time.Second + readyCacheFor; seen >= drainDefault {
		t.Errorf("the probe sees the server not ready after up to %s, and the drain is %s", seen, drainDefault)
	}
}
