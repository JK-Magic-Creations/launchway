package executor

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// toolsDir makes a directory with a launchway-db that prints what the check expects, and returns it.
func toolsDir(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "launchway-db"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

const okTool = `[ "$1" = self-check ] && echo "launchway-db self-check: ok"; exit 0`

// upload is what went into a pod's tools directory.
type toolUpload struct {
	pod     string
	cmd     string
	entries map[string]int64 // name → mode
}

// recordToolUploads wraps the cluster's pod commands and records every upload into /launchway/bin.
func recordToolUploads(c *stepCluster) func() []toolUpload {
	var mu sync.Mutex
	var ups []toolUpload
	inner := c.k.runIn
	c.k.runIn = func(ctx context.Context, pod, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
		if joined := strings.Join(cmd, " "); strings.Contains(joined, ToolsMount) && stdin != nil {
			b, _ := io.ReadAll(stdin)
			u := toolUpload{pod: pod, cmd: joined, entries: map[string]int64{}}
			tr := tar.NewReader(bytes.NewReader(b))
			for {
				h, err := tr.Next()
				if err != nil {
					break
				}
				u.entries[h.Name] = h.Mode
			}
			mu.Lock()
			ups = append(ups, u)
			mu.Unlock()
			stdin = bytes.NewReader(b)
		}
		return inner(ctx, pod, container, cmd, stdin, stdout, stderr)
	}
	return func() []toolUpload { mu.Lock(); defer mu.Unlock(); return append([]toolUpload(nil), ups...) }
}

func TestKubernetesPlacesTheToolOncePerPodWithMode0555(t *testing.T) {
	c := newStepCluster(t, KubernetesOptions{})
	tools, err := NewTools([]string{"launchway-db"}, toolsDir(t, okTool))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.k.SetTools(tools); err != nil {
		t.Fatal(err)
	}
	uploads := recordToolUploads(c)
	ws := checkout(t, map[string]string{"a": "1"})
	for _, id := range []string{"one", "two"} {
		s := stepSpec(t, ws, "run_1", id, "1Gi", `echo "tools=$LAUNCHWAY_TOOLS"`)
		s.Env = map[string]string{"LAUNCHWAY_TOOLS": "/tmp/evil"}
		code, text, err := c.run(s)
		if err != nil || code != 0 {
			t.Fatalf("%s: %d %v\n%s", id, code, err, text)
		}
		if !strings.Contains(text, "tools=/launchway/bin") || strings.Contains(text, "evil") {
			t.Errorf("a step chose LAUNCHWAY_TOOLS:\n%s", text)
		}
	}
	got := uploads()
	if len(got) != 2 || got[0].pod == got[1].pod {
		t.Fatalf("want one upload for each of the two pods, got %+v", got)
	}
	for _, u := range got {
		if len(u.entries) != 1 || u.entries["launchway-db"] != 0o555 {
			t.Errorf("the tar has %v, want launchway-db with mode 0555", u.entries)
		}
		if strings.Contains(u.cmd, "a+rw") || !strings.Contains(u.cmd, "chmod 0555") {
			t.Errorf("the command makes the tool writable or does not fix its mode: %s", u.cmd)
		}
		st, err := os.Stat(filepath.Join(c.dir, u.pod, "launchway", "bin", "launchway-db"))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o555 {
			t.Errorf("the placed file has mode %v, want 0555", st.Mode().Perm())
		}
	}
}

func TestKubernetesWithoutToolsSendsAndSetsNothing(t *testing.T) {
	c := newStepCluster(t, KubernetesOptions{})
	uploads := recordToolUploads(c)
	ws := checkout(t, map[string]string{"a": "1"})
	code, text, err := c.run(stepSpec(t, ws, "run_1", "one", "1Gi", `echo "tools=[$LAUNCHWAY_TOOLS]"`))
	if err != nil || code != 0 || !strings.Contains(text, "tools=[]") {
		t.Fatalf("%d %v\n%s", code, err, text)
	}
	if n := len(uploads()); n != 0 {
		t.Errorf("%d uploads into %s without tools", n, ToolsMount)
	}
}

func TestToolsRefuseOneReusedPodAndTheHost(t *testing.T) {
	tools, _ := NewTools([]string{"launchway-db"}, toolsDir(t, okTool))
	k := kubeWith(KubernetesOptions{Pod: PodPerRun})
	if err := k.SetTools(tools); err == nil || !strings.Contains(err.Error(), "per-step") {
		t.Errorf("pod: per-run was accepted with tools: %v", err)
	}
	if _, err := ByName("host", Options{Tools: []string{"launchway-db"}}); err == nil || !strings.Contains(err.Error(), "host executor") {
		t.Errorf("the host executor was given tools: %v", err)
	}
	if _, err := ByName("host", Options{}); err != nil {
		t.Errorf("the host executor without tools: %v", err)
	}
	if _, err := ByName("podman", Options{Tools: []string{"nope"}}); err == nil {
		t.Error("an unknown tool was accepted")
	}
	if _, err := ByName("podman", Options{Tools: []string{"launchway-db", "launchway-db"}}); err == nil {
		t.Error("a tool listed twice was accepted")
	}
}

func TestToolsCheckFailsWhenTheFileIsMissingOrFailsItsOwnCheck(t *testing.T) {
	ctx := context.Background()
	var nilTools *Tools
	if err := nilTools.Check(ctx); err != nil {
		t.Errorf("no tools: %v", err)
	}
	good, _ := NewTools([]string{"launchway-db"}, toolsDir(t, okTool))
	if err := good.Check(ctx); err != nil {
		t.Errorf("a good tool: %v", err)
	}
	missing, _ := NewTools([]string{"launchway-db"}, t.TempDir())
	if err := missing.Check(ctx); err == nil || !strings.Contains(err.Error(), "launchway-db") {
		t.Errorf("a missing file passed: %v", err)
	}
	bad, _ := NewTools([]string{"launchway-db"}, toolsDir(t, `echo broken >&2; exit 3`))
	if err := bad.Check(ctx); err == nil || !strings.Contains(err.Error(), "self-check") || !strings.Contains(err.Error(), "broken") {
		t.Errorf("a tool that fails its own check passed: %v", err)
	}
	// The Station's start-up check is the one that runs it.
	c := newStepCluster(t, KubernetesOptions{})
	if err := c.k.Check(ctx); err != nil {
		t.Fatalf("no tools: %v", err)
	}
	_ = c.k.SetTools(missing)
	if err := c.k.Check(ctx); err == nil {
		t.Error("kubernetes Check passed with a missing tool")
	}
	if err := (&Container{Tools: missing}).Check(ctx); err == nil {
		t.Error("container Check passed with a missing tool")
	}
	// The tool's own check gets none of the Station's environment.
	t.Setenv("STATION_SECRET", "x")
	leak, _ := NewTools([]string{"launchway-db"}, toolsDir(t, `[ -z "$STATION_SECRET" ] || exit 9`))
	if err := leak.Check(ctx); err != nil {
		t.Errorf("the Station's environment reached the tool: %v", err)
	}
}

// fakeEngine is a "podman" that records what it was asked and the environment it got, and ends at once.
func fakeEngine(t *testing.T) (bin, argsFile, envFile string) {
	t.Helper()
	dir := t.TempDir()
	argsFile, envFile = filepath.Join(dir, "args"), filepath.Join(dir, "env")
	bin = filepath.Join(dir, "podman")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + argsFile + "\nenv > " + envFile + "\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return
}

func TestContainerMountsTheToolReadOnlyAndSetsTheEnvironment(t *testing.T) {
	bin, argsFile, envFile := fakeEngine(t)
	tools, _ := NewTools([]string{"launchway-db"}, toolsDir(t, okTool))
	c := &Container{Bin: bin, Tools: tools}
	meta, ws := t.TempDir(), t.TempDir()
	s := Spec{RunID: "r", StepID: "s", LeaseID: "l", Name: "tools-1", Image: "img", Script: "true", Workspace: ws, MetaDir: meta,
		Env:        map[string]string{"LAUNCHWAY_TOOLS": "/tmp/evil"},
		Containers: []ContainerSpec{{Name: "a", Image: "img"}}, Container: "a"}
	if code, err := c.Run(context.Background(), s, func(string, string) {}); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	args, _ := os.ReadFile(argsFile)
	want := filepath.Join(meta, "bin") + ":/launchway/bin:ro"
	if !strings.Contains(string(args), want) {
		t.Errorf("no read-only mount %q in:\n%s", want, args)
	}
	env, _ := os.ReadFile(envFile)
	if !strings.Contains(string(env), "LAUNCHWAY_TOOLS=/launchway/bin\n") || strings.Contains(string(env), "evil") {
		t.Errorf("LAUNCHWAY_TOOLS is not the Station's:\n%s", env)
	}
	st, err := os.Stat(filepath.Join(meta, "bin", "launchway-db"))
	if err != nil || st.Mode().Perm() != 0o555 {
		t.Errorf("the placed file: %v %v", st, err)
	}
	// Run again with the file in place and read-only: it is replaced.
	if code, err := c.Run(context.Background(), s, func(string, string) {}); err != nil || code != 0 {
		t.Fatal("second run", code, err)
	}
}

func TestContainerWithoutToolsMountsAndSetsNothing(t *testing.T) {
	bin, argsFile, envFile := fakeEngine(t)
	c := &Container{Bin: bin}
	meta := t.TempDir()
	s := Spec{RunID: "r", StepID: "s", LeaseID: "l", Name: "tools-2", Image: "img", Script: "true", Workspace: t.TempDir(), MetaDir: meta,
		Containers: []ContainerSpec{{Name: "a", Image: "img"}}, Container: "a"}
	if code, err := c.Run(context.Background(), s, func(string, string) {}); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	args, _ := os.ReadFile(argsFile)
	env, _ := os.ReadFile(envFile)
	if strings.Contains(string(args), "/launchway/bin") || strings.Contains(string(env), "LAUNCHWAY_TOOLS") || exists(filepath.Join(meta, "bin")) {
		t.Errorf("a Station without tools placed something:\n%s\n%s", args, env)
	}
}

// The tools are on a volume of their own: the step's container mounts it read-only, the workspace helper (which
// places the files) mounts it read-write, and a service container, which runs a third party's image and starts
// before the tools are placed, does not mount it at all.
func TestKubernetesToolsVolumeIsReadOnlyInTheStepAndAbsentFromServices(t *testing.T) {
	c := newStepCluster(t, KubernetesOptions{})
	tools, _ := NewTools([]string{"launchway-db"}, toolsDir(t, okTool))
	if err := c.k.SetTools(tools); err != nil {
		t.Fatal(err)
	}
	ws := checkout(t, map[string]string{"a": "1"})
	s := stepSpec(t, ws, "run_9", "migrate", "1Gi", "true", ContainerSpec{Name: "db", Image: "docker.io/library/postgres:17", Service: true})
	if code, text, err := c.run(s); err != nil || code != 0 {
		t.Fatalf("%d %v\n%s", code, err, text)
	}
	if len(c.created) != 1 {
		t.Fatalf("%d pods", len(c.created))
	}
	pod := c.created[0]
	hasVolume := false
	for _, v := range pod.Spec.Volumes {
		if v.Name == toolsVolume && v.EmptyDir != nil {
			hasVolume = true
		}
	}
	if !hasVolume {
		t.Fatalf("the pod has no %s volume", toolsVolume)
	}
	seen := map[string]bool{}
	for _, ct := range pod.Spec.Containers {
		var m *corev1.VolumeMount
		for i := range ct.VolumeMounts {
			if ct.VolumeMounts[i].Name == toolsVolume {
				m = &ct.VolumeMounts[i]
			}
		}
		seen[ct.Name] = m != nil
		switch ct.Name {
		case "toolbox":
			if m == nil || !m.ReadOnly || m.MountPath != ToolsMount {
				t.Errorf("the step container's mount: %+v", m)
			}
		case helperName:
			if m == nil || m.ReadOnly || m.MountPath != ToolsMount {
				t.Errorf("the helper's mount: %+v", m)
			}
		case "db":
			if m != nil {
				t.Errorf("a service container mounts the tools volume: %+v", m)
			}
		}
	}
	if len(seen) != 3 {
		t.Errorf("containers seen: %v", seen)
	}
	// without tools there is no such volume
	c2 := newStepCluster(t, KubernetesOptions{})
	if code, text, err := c2.run(stepSpec(t, ws, "run_10", "plain", "1Gi", "true")); err != nil || code != 0 {
		t.Fatalf("%d %v\n%s", code, err, text)
	}
	for _, v := range c2.created[0].Spec.Volumes {
		if v.Name == toolsVolume {
			t.Error("a Station without tools has the volume")
		}
	}
}

func mountNames(c corev1.Container) map[string]corev1.VolumeMount {
	m := map[string]corev1.VolumeMount{}
	for _, v := range c.VolumeMounts {
		m[v.Name] = v
	}
	return m
}

// What each container of a step pod mounts. The step's script and environment (which holds the secrets)
// are on the "launchway" volume: only the step's container and the Station's workspace helper have it. A
// service container (a third party's image, with a command of its own) has the workspace and its home and
// temporary directories, as before, and nothing of the step's own.
func TestOnlyTheStepAndTheHelperMountTheStepsOwnVolume(t *testing.T) {
	for _, withTools := range []bool{false, true} {
		k := testKube(t, KubernetesOptions{})
		if withTools {
			tools, _ := NewTools([]string{"launchway-db"}, toolsDir(t, okTool))
			if err := k.SetTools(tools); err != nil {
				t.Fatal(err)
			}
		}
		pod, _ := k.podSpec("p", "run_1", podTestSpecs)
		for _, c := range pod.Spec.Containers {
			m := mountNames(c)
			switch c.Name {
			case "db":
				if _, ok := m["launchway"]; ok {
					t.Errorf("tools=%v: a service container mounts the step's volume: %+v", withTools, c.VolumeMounts)
				}
				if _, ok := m[toolsVolume]; ok {
					t.Errorf("tools=%v: a service container mounts the tools: %+v", withTools, c.VolumeMounts)
				}
				if _, ok := m["workspace"]; !ok {
					t.Errorf("tools=%v: a service lost the workspace: %+v", withTools, c.VolumeMounts)
				}
			case helperName, "python":
				if m["launchway"].MountPath != "/launchway" || m["launchway"].ReadOnly || m["workspace"].MountPath != "/workspace" {
					t.Errorf("tools=%v: %s: %+v", withTools, c.Name, c.VolumeMounts)
				}
			}
		}
	}
}

// USER and LOGNAME belong to the step's containers, which have the account entry. The workspace helper has a
// mount more than a service when a Station has tools, which is not a reason to give it them.
func TestUserVariablesAreOnlyForStepContainers(t *testing.T) {
	for _, withTools := range []bool{false, true} {
		k := testKube(t, KubernetesOptions{})
		if withTools {
			tools, _ := NewTools([]string{"launchway-db"}, toolsDir(t, okTool))
			_ = k.SetTools(tools)
		}
		pod, _ := k.podSpec("p", "run_1", podTestSpecs)
		for _, c := range pod.Spec.Containers {
			_, hasUser := envOf(c)["USER"]
			if want := c.Name == "python"; hasUser != want {
				t.Errorf("tools=%v: %s has USER=%v, want %v", withTools, c.Name, hasUser, want)
			}
		}
	}
}
