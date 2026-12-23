//go:build runtime

package main

import (
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
)

// What people and pipelines use against the registry: docker, podman, crane and helm, each as it is, against two servers on one
// database and one store. What is pushed to one is pulled from the other.
func TestRealClientsPushAndPullAcrossTwoServers(t *testing.T) {
	docker, podman := testlib.NeedTool(t, "docker"), testlib.NeedTool(t, "podman")
	crane, helm := testlib.NeedTool(t, "crane"), testlib.NeedTool(t, "helm")
	w := newGitTokenWorld(t)
	var secondLogs lockedBuffer
	second := w.ordinaryServer(t, wiring{}, &secondLogs)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the second server's log:\n%s", secondLogs.String())
		}
	})
	one, two := hostOf(t, w.base), hostOf(t, second.base)
	token := w.mint(t, w.acme, access.RoleOwner).Text
	home := t.TempDir()
	dockerConfig, authFile := filepath.Join(home, "docker"), filepath.Join(home, "auth.json")

	run := func(input string, program string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Env = append(os.Environ(), "DOCKER_CONFIG="+dockerConfig, "REGISTRY_AUTH_FILE="+authFile,
			"HELM_REGISTRY_CONFIG="+filepath.Join(home, "helm.json"), "HELM_CACHE_HOME="+filepath.Join(home, "cache"),
			"HELM_CONFIG_HOME="+filepath.Join(home, "config"), "HELM_DATA_HOME="+filepath.Join(home, "data"))
		cmd.Stdin, cmd.Dir = strings.NewReader(input), home
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", filepath.Base(program), strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	// Files of an image each: enough to tell one from another.
	archive := func(name string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, name), []byte("the content of "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("", "tar", "-cf", name+".tar", name)
		return name + ".tar"
	}

	for _, host := range []string{one, two} {
		run(token, docker, "login", "--username", "token", "--password-stdin", host)
		run(token, podman, "login", "--tls-verify=false", "--username", "token", "--password-stdin", host)
		run(token, crane, "auth", "login", "--username", "token", "--password-stdin", host)
		run(token, helm, "registry", "login", "--plain-http", "--username", "token", "--password-stdin", host)
	}

	// docker pushes to the first server and pulls from the second.
	docked, fetched := one+"/acme/docked:v1", two+"/acme/docked:v1"
	t.Cleanup(func() { _ = exec.Command(docker, "rmi", "--force", docked, fetched).Run() })
	run("", docker, "import", archive("docked"), docked)
	run("", docker, "push", docked)
	run("", docker, "rmi", "--force", docked)
	run("", docker, "pull", fetched)

	// podman the other way round.
	podded, back := two+"/acme/podded:v1", one+"/acme/podded:v1"
	t.Cleanup(func() { _ = exec.Command(podman, "rmi", "--force", podded, back).Run() })
	run("", podman, "import", archive("podded"), podded)
	run("", podman, "push", "--tls-verify=false", podded)
	run("", podman, "rmi", "--force", podded)
	run("", podman, "pull", "--tls-verify=false", back)

	// crane reads what both pushed, copies one to a repository of another name, and moves it between the servers.
	run("", crane, "copy", "--insecure", two+"/acme/docked:v1", one+"/acme/copied:v1")
	want := run("", crane, "digest", "--insecure", one+"/acme/docked:v1")
	if got := run("", crane, "digest", "--insecure", two+"/acme/copied:v1"); got != want {
		t.Errorf("the copy reads %q on the other server, the original %q", got, want)
	}
	run("", crane, "pull", "--insecure", two+"/acme/podded:v1", "podded-again.tar")
	run("", crane, "push", "--insecure", "podded-again.tar", one+"/acme/pushed:v1")
	if tags := run("", crane, "ls", "--insecure", two+"/acme/pushed"); strings.TrimSpace(tags) != "v1" {
		t.Errorf("the tags of what crane pushed: %q", tags)
	}

	// A Helm chart, pushed to one and pulled from the other.
	run("", helm, "create", "sample")
	run("", helm, "package", "sample", "--version", "1.2.3")
	run("", helm, "push", "sample-1.2.3.tgz", "oci://"+one+"/acme/charts", "--plain-http")
	run("", helm, "pull", "oci://"+two+"/acme/charts/sample", "--version", "1.2.3", "--plain-http", "--destination", "pulled")
	sent, got := readFile(t, filepath.Join(home, "sample-1.2.3.tgz")), readFile(t, filepath.Join(home, "pulled", "sample-1.2.3.tgz"))
	if sent != got {
		t.Error("the chart pulled is not the chart pushed")
	}
}

func hostOf(t *testing.T, base string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
