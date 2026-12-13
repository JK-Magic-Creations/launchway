package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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
		Volumes        []struct {
			Name     string         `yaml:"name"`
			HostPath map[string]any `yaml:"hostPath"`
		} `yaml:"volumes"`
	}
	container struct {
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
		Readiness *probe `yaml:"readinessProbe"`
		Liveness  *probe `yaml:"livenessProbe"`
		Startup   *probe `yaml:"startupProbe"`
	}
	probe struct {
		HTTPGet struct{ Path string } `yaml:"httpGet"`
	}
)

func readManifests(t *testing.T) map[string]manifest {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(testlib.Root(t), "deploy", "kubernetes", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no manifests: %v", err)
	}
	out := map[string]manifest{}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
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
	sc := p.SecurityContext
	if p.AutomountToken == nil || *p.AutomountToken || p.HostNetwork || sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot || sc.RunAsUser == 0 || sc.Seccomp.Type != "RuntimeDefault" {
		t.Errorf("%s: the pod is not locked down", name)
	}
	for _, v := range p.Volumes {
		if v.HostPath != nil {
			t.Errorf("%s: the volume %s is a path of the node", name, v.Name)
		}
	}
	for _, c := range append(append([]container{}, p.InitContainers...), p.Containers...) {
		s := c.SecurityContext
		if s.Escalation == nil || *s.Escalation || s.ReadOnlyRoot == nil || !*s.ReadOnlyRoot || strings.Join(s.Capabilities.Drop, ",") != "ALL" {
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
	files, err := filepath.Glob(filepath.Join(testlib.Root(t), "deploy", "images", "*", "Containerfile"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no image definitions: %v", err)
	}
	arg := regexp.MustCompile(`^ARG ([A-Z_]+)=(\S+)$`)
	from := regexp.MustCompile(`^FROM (\S+)(?: AS (\S+))?$`)
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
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
