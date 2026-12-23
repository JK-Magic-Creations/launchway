//go:build runtime

package main

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// registryClients is two servers on one database and one store, each behind a proxy that ends TLS, as it does where it is installed (a password
// in Basic form is refused over plain HTTP), and a home for the programs that push to them and pull from them.
type registryClients struct {
	t        *testing.T
	home     string
	env      []string
	one, two string // the addresses of the servers
	token    string // an Owner's
}

func newRegistryClients(t *testing.T) *registryClients {
	t.Helper()
	w := newGitTokenWorldWith(t, publicGitURL, "-trusted-proxies", "127.0.0.0/8")
	var secondLogs lockedBuffer
	second := w.ordinaryServer(t, wiring{}, &secondLogs)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the second server's log:\n%s", secondLogs.String())
		}
	})
	home := t.TempDir()
	return &registryClients{t: t, home: home, one: behindTLS(t, w.base), two: behindTLS(t, second.base), token: w.mint(t, w.acme, access.RoleOwner).Text,
		env: append(os.Environ(), "DOCKER_CONFIG="+filepath.Join(home, "docker"), "REGISTRY_AUTH_FILE="+filepath.Join(home, "auth.json"),
			"HELM_REGISTRY_CONFIG="+filepath.Join(home, "helm.json"), "HELM_CACHE_HOME="+filepath.Join(home, "cache"),
			"HELM_CONFIG_HOME="+filepath.Join(home, "config"), "HELM_DATA_HOME="+filepath.Join(home, "data"))}
}

// run runs a program with the input given, and returns what it wrote.
func (c *registryClients) run(input string, program string, args ...string) string {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env, cmd.Stdin, cmd.Dir = c.env, strings.NewReader(input), c.home
	out, err := cmd.CombinedOutput()
	if err != nil {
		c.t.Fatalf("%s %s: %v\n%s", filepath.Base(program), strings.Join(args, " "), err, out)
	}
	return string(out)
}

// archive makes the files of an image: enough to tell one from another.
func (c *registryClients) archive(name string) string {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.home, name), []byte("the content of "+name+"\n"), 0o644); err != nil {
		c.t.Fatal(err)
	}
	c.run("", "tar", "-cf", name+".tar", name)
	return name + ".tar"
}

// docker pushes an image to one server and pulls it from the other. A docker daemon takes a certificate it cannot check only for the
// addresses its own configuration names, so a daemon that does not name the loopback fails the test with what to set. A machine that has no docker
// at all has nothing to ask: these tests need rootless Podman or Docker, not both.
func TestRealDockerPushesAndPullsAcrossTwoServers(t *testing.T) {
	docker, err := exec.LookPath("docker")
	if errors.Is(err, exec.ErrNotFound) {
		t.Log("docker is not installed on this machine: only podman is asked")
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	c := newRegistryClients(t)
	if trusted := c.run("", docker, "info", "--format", "{{json .RegistryConfig.InsecureRegistryCIDRs}}"); !strings.Contains(trusted, `"127.0.0.0/8"`) {
		t.Fatalf(`this machine's docker daemon does not take the test's certificate from the loopback (it names %s): add "127.0.0.0/8" to "insecure-registries" in /etc/docker/daemon.json and restart the daemon`,
			strings.TrimSpace(trusted))
	}
	for _, host := range []string{c.one, c.two} {
		c.run(c.token, docker, "login", "--username", "token", "--password-stdin", host)
	}
	docked, fetched := c.one+"/acme/docked:v1", c.two+"/acme/docked:v1"
	t.Cleanup(func() { _ = exec.Command(docker, "rmi", "--force", docked, fetched).Run() })
	c.run("", docker, "import", c.archive("docked"), docked)
	c.run("", docker, "push", docked)
	c.run("", docker, "rmi", "--force", docked)
	c.run("", docker, "pull", fetched)
}

// What people and pipelines use against the registry besides docker: podman, crane and helm, each as it is, against two servers. What is
// pushed to one is pulled from the other.
func TestRealClientsPushAndPullAcrossTwoServers(t *testing.T) {
	podman, crane, helm := testlib.NeedTool(t, "podman"), testlib.NeedTool(t, "crane"), testlib.NeedTool(t, "helm")
	c := newRegistryClients(t)
	one, two, home, run := c.one, c.two, c.home, c.run
	for _, host := range []string{one, two} {
		run(c.token, podman, "login", "--tls-verify=false", "--username", "token", "--password-stdin", host)
		run(c.token, crane, "auth", "login", "--username", "token", "--password-stdin", host)
		run(c.token, helm, "registry", "login", "--insecure", "--username", "token", "--password-stdin", host)
	}

	// podman pushes to each server and pulls from the other.
	for name, at := range map[string][2]string{"imaged": {one, two}, "podded": {two, one}} {
		pushed, back := at[0]+"/acme/"+name+":v1", at[1]+"/acme/"+name+":v1"
		t.Cleanup(func() { _ = exec.Command(podman, "rmi", "--force", pushed, back).Run() })
		run("", podman, "import", c.archive(name), pushed)
		run("", podman, "push", "--tls-verify=false", pushed)
		run("", podman, "rmi", "--force", pushed)
		run("", podman, "pull", "--tls-verify=false", back)
	}

	// crane reads what podman pushed, copies one to a repository of another name, and moves it between the servers.
	run("", crane, "copy", "--insecure", two+"/acme/imaged:v1", one+"/acme/copied:v1")
	want := run("", crane, "digest", "--insecure", one+"/acme/imaged:v1")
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
	run("", helm, "push", "sample-1.2.3.tgz", "oci://"+one+"/acme/charts", "--insecure-skip-tls-verify")
	if err := os.Mkdir(filepath.Join(home, "pulled"), 0o755); err != nil {
		t.Fatal(err)
	}
	run("", helm, "pull", "oci://"+two+"/acme/charts/sample", "--version", "1.2.3", "--insecure-skip-tls-verify", "--destination", "pulled")
	sent, got := readFile(t, filepath.Join(home, "sample-1.2.3.tgz")), readFile(t, filepath.Join(home, "pulled", "sample-1.2.3.tgz"))
	if sent != got {
		t.Error("the chart pulled is not the chart pushed")
	}
}

// behindTLS puts a server that ends TLS in front of the server at base and returns its address. It passes each request on with the
// platform's own client, so within that client's limits, and tells the server, as a trusted proxy does, that it came over HTTPS.
func behindTLS(t *testing.T, base string) string {
	t.Helper()
	client, err := httpclient.New(2*time.Minute, httpclient.WithMaxRedirects(0),
		httpclient.WithAllowedRange(httpclient.Range{Name: "loopback", Prefix: netip.MustParsePrefix("127.0.0.0/8")}))
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, in *http.Request) {
		out, err := http.NewRequestWithContext(in.Context(), in.Method, base+in.URL.RequestURI(), in.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		out.Header, out.Host, out.ContentLength = in.Header.Clone(), in.Host, in.ContentLength
		if in.ContentLength == 0 {
			out.Body = http.NoBody
		}
		out.Header.Set("X-Forwarded-Proto", "https")
		res, err := client.Do(in.Context(), out)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = res.Body.Close() }()
		maps.Copy(w.Header(), res.Header)
		w.WriteHeader(res.StatusCode)
		if _, err := io.Copy(w, res.Body); err != nil {
			t.Log("the proxy could not pass an answer on:", err)
		}
	}))
	t.Cleanup(front.Close)
	return front.Listener.Addr().String()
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
