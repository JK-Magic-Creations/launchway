package kubernetes

import (
	"archive/tar"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	k8stesting "k8s.io/client-go/testing"
	utilexec "k8s.io/client-go/util/exec"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// fakeHost is the exec of a fake cluster's containers. A path a container writes must lie under a volume that the pod's spec mounts in
// that container, as it does in the cluster: the root filesystem is read-only. Each volume is a directory of root: the workspace, the
// launchway volume, the home and the tmp. The step's script is what the test gives, and a signal the executor sends is delivered to it
// on signals. pod gives a pod of the fake cluster by name.
type fakeHost struct {
	root    string
	signals chan string
	script  func(ctx context.Context, stdout, stderr io.Writer) (int, error)
	pod     func(name string) (*corev1.Pod, error)
	// signalStatus is what the command that sends a signal ends with; a signal whose command fails is not delivered.
	signalStatus int

	mu    sync.Mutex
	cmds  [][]string
	sent  []string
	stdin []byte
}

func newFakeHost(t *testing.T) *fakeHost {
	t.Helper()
	h := &fakeHost{root: t.TempDir(), signals: make(chan string, 8)}
	h.script = func(context.Context, io.Writer, io.Writer) (int, error) { return 0, nil }
	for _, d := range []string{"ws", "lw", "home", "tmp"} {
		if err := os.MkdirAll(filepath.Join(h.root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

// mapped is the directory of root that a path of the pod is.
func (h *fakeHost) mapped(p string) string {
	switch {
	case strings.HasPrefix(p, "/workspace"):
		return filepath.Join(h.root, "ws")
	case strings.HasPrefix(p, "/home/launchway"):
		return filepath.Join(h.root, "home")
	default:
		return filepath.Join(h.root, "lw")
	}
}

// dirOf is the directory of root that a path of a container of the pod is. The path must lie under a volume the container mounts; any
// other path is the root filesystem, which the sandbox makes read-only, so writing there is an error as it is in the cluster.
func (h *fakeHost) dirOf(pod, container, p string) (string, error) {
	obj, err := h.pod(pod)
	if err != nil {
		return "", err
	}
	var c *corev1.Container
	for i := range obj.Spec.Containers {
		if obj.Spec.Containers[i].Name == container {
			c = &obj.Spec.Containers[i]
		}
	}
	if c == nil {
		return "", fmt.Errorf("fake: no container %s in pod %s", container, pod)
	}
	best, vol := "", ""
	for _, m := range c.VolumeMounts {
		if (p == m.MountPath || strings.HasPrefix(p, m.MountPath+"/")) && len(m.MountPath) > len(best) {
			best, vol = m.MountPath, m.Name
		}
	}
	if vol == "" {
		return "", fmt.Errorf("fake: read-only file system: %s is not a volume of container %s", p, container)
	}
	return filepath.Join(h.root, volumeDirs[vol]) + p[len(best):], nil
}

// volumeDirs are the directories of root that the volumes of a pod are.
var volumeDirs = map[string]string{"workspace": "ws", "launchway": "lw", "home": "home", "tmp": "tmp"}

// exec is the execFunc of the fake cluster.
func (h *fakeHost) exec(ctx context.Context, pod string, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
	h.mu.Lock()
	h.cmds = append(h.cmds, append([]string{container}, cmd...))
	h.mu.Unlock()
	switch {
	case len(cmd) >= 2 && cmd[0] == "tar" && cmd[1] == "xf":
		dir, err := h.dirOf(pod, container, cmd[len(cmd)-1])
		if err != nil {
			return err
		}
		return h.extract(stdin, dir)
	case len(cmd) >= 2 && cmd[0] == "tar" && cmd[1] == "cf":
		dir, err := h.dirOf(pod, container, workspaceDir)
		if err != nil {
			return err
		}
		return archive(dir, stdout)
	case len(cmd) == 3 && cmd[0] == "sh" && strings.Contains(cmd[2], "{ sh -e "):
		return h.runScript(ctx, stdout, stderr)
	case len(cmd) == 3 && cmd[0] == "sh" && strings.Contains(cmd[2], "kill -"):
		return h.signalled(strings.Contains(cmd[2], "kill -KILL"), stderr)
	}
	return fmt.Errorf("fake: no such command %v", cmd)
}

// signalled is the command that sends a signal, with the status the test gives it.
func (h *fakeHost) signalled(kill bool, stderr io.Writer) error {
	if h.signalStatus == 0 {
		h.signal(kill)
		return nil
	}
	_, err := io.WriteString(stderr, "kill: a refusal")
	return errors.Join(utilexec.CodeExitError{Err: fmt.Errorf("exit %d", h.signalStatus), Code: h.signalStatus}, err)
}

// runScript runs the step's script as the test gives it, and returns an exit error for a status other than zero.
func (h *fakeHost) runScript(ctx context.Context, stdout, stderr io.Writer) error {
	code, err := h.script(ctx, stdout, stderr)
	if err != nil {
		return err
	}
	if code != 0 {
		return utilexec.CodeExitError{Err: fmt.Errorf("exit %d", code), Code: code}
	}
	return nil
}

// signal records a signal the executor sent and delivers it to the script.
func (h *fakeHost) signal(kill bool) {
	sig := "TERM"
	if kill {
		sig = "KILL"
	}
	h.mu.Lock()
	h.sent = append(h.sent, sig)
	h.mu.Unlock()
	select {
	case h.signals <- sig:
	default:
	}
}

// extract writes the tar stream into dir, as the helper's tar does.
func (h *fakeHost) extract(r io.Reader, dir string) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.stdin = append(h.stdin, raw...)
	h.mu.Unlock()
	tr := tar.NewReader(strings.NewReader(string(raw)))
	for {
		hd, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.FromSlash(hd.Name))
		if hd.Typeflag == tar.TypeDir {
			if merr := os.MkdirAll(dst, 0o700); merr != nil {
				return merr
			}
			continue
		}
		if merr := os.MkdirAll(filepath.Dir(dst), 0o700); merr != nil {
			return merr
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			return err
		}
	}
}

// archive writes the tree below dir as a tar stream, as the helper's tar does.
func archive(dir string, w io.Writer) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	tw := tar.NewWriter(w)
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, werr error) error {
		if werr != nil || name == "." {
			return werr
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		hd, herr := tar.FileInfoHeader(info, "")
		if herr != nil {
			return herr
		}
		hd.Name = name
		if terr := tw.WriteHeader(hd); terr != nil {
			return terr
		}
		if info.Mode().IsRegular() {
			f, oerr := root.Open(name)
			if oerr != nil {
				return oerr
			}
			data, rerr := io.ReadAll(f)
			return errors.Join(rerr, f.Close(), writeAll(tw, data))
		}
		return nil
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

// writeAll writes data to w, returning the error of the write.
func writeAll(w io.Writer, data []byte) error {
	_, err := w.Write(data)
	return err
}

// commands returns the commands the executor ran in each container, the container first.
func (h *fakeHost) commands() [][]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([][]string(nil), h.cmds...)
}

// signalsSent returns the signals the executor sent, in order.
func (h *fakeHost) signalsSent() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.sent...)
}

// runningStatus is the status of a pod whose containers run and are ready.
func runningStatus(pod *corev1.Pod) corev1.PodStatus {
	var cs []corev1.ContainerStatus
	for _, c := range pod.Spec.Containers {
		cs = append(cs, corev1.ContainerStatus{Name: c.Name, Image: c.Image, Ready: true,
			State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}})
	}
	return corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: cs}
}

// fakeCluster is a clientset in which every pod made starts with the status the test gives, and gets a UID of its own. A delete that
// names a UID the pod does not have is refused with a conflict, as the API server refuses a delete whose precondition fails.
func fakeCluster(status func(*corev1.Pod) corev1.PodStatus, objects ...runtime.Object) *fake.Clientset {
	c := fake.NewClientset(objects...)
	c.PrependReactor("create", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		pod := createdPod(a)
		pod.Status = status(pod)
		pod.UID = types.UID("uid-" + pod.Name)
		return false, nil, nil
	})
	c.PrependReactor("delete", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		da, ok := a.(k8stesting.DeleteAction)
		if !ok || da.GetDeleteOptions().Preconditions == nil || da.GetDeleteOptions().Preconditions.UID == nil {
			return false, nil, nil
		}
		// A pod the tracker does not hold is left to the default reactor, which answers not found.
		if p := storedPod(c, a.GetNamespace(), da.GetName()); p != nil && p.UID != *da.GetDeleteOptions().Preconditions.UID {
			return true, nil, apierrors.NewConflict(schema.GroupResource{Resource: "pods"}, da.GetName(), nil)
		}
		return false, nil, nil
	})
	return c
}

// testConfig is a configuration that runs steps on a fake clock and a fake rhythm.
func testConfig(clk clock.Clock, pacer wait.Pacer) Config {
	return Config{
		Station: "station-test", Namespace: "launch", MaxTimeout: time.Minute,
		Clock: clk, Pacer: pacer,
	}
}

// testExecutor is an executor over the fake cluster and host, with a short stop grace. The clock is a fake one, set at a fixed time.
func testExecutor(t *testing.T, client kubernetes.Interface, host *fakeHost, mod func(*Config)) (*Executor, *clock.Fake, *wait.FakePacer) {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	pacer := wait.NewFakePacer()
	cfg := testConfig(clk, pacer)
	if mod != nil {
		mod(&cfg)
	}
	cfg, err := withDefaults(cfg)
	if err != nil {
		t.Fatal(err)
	}
	e, err := newExecutor(cfg, client, host.exec)
	if err != nil {
		t.Fatal(err)
	}
	e.stopGrace = 50 * time.Millisecond
	host.pod = func(name string) (*corev1.Pod, error) {
		return client.CoreV1().Pods(cfg.Namespace).Get(context.Background(), name, metav1.GetOptions{})
	}
	return e, clk, pacer
}

// stepOf is a step of the workspace in the test's directory, with a script that is run in the step.
func stepOf(t *testing.T, commands ...string) agent.Step {
	t.Helper()
	ws := filepath.Join(t.TempDir(), "11111111-2222-3333-4444-555555555555")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	return agent.Step{Image: "registry.example.test/app@sha256:" + strings.Repeat("a", 64), Commands: commands,
		Env: []string{"GREETING=hello there", "QUOTE=it's"}, Workspace: ws}
}

// registryServer is a registry of one repository, which needs no login: the manifest of a tag, and a token for the anonymous request.
func registryServer(t *testing.T, manifest []byte, login bool) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, _ *http.Request) {
		if login {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="registry.test"`, srv.URL))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("scope") != "repository:team/app:pull" {
			http.Error(w, "wrong scope", http.StatusForbidden)
			return
		}
		respond(t, w, []byte(`{"token":"anonymous-test-only"}`))
	})
	mux.HandleFunc("/v2/team/app/manifests/", func(w http.ResponseWriter, r *http.Request) {
		if login && r.Header.Get("Authorization") != "Bearer anonymous-test-only" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		respond(t, w, manifest)
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// registryClient is an httpclient that may reach the loopback test server, and trusts the certificate of that server.
func registryClient(t *testing.T, srv *httptest.Server) *httpclient.Client {
	t.Helper()
	roots := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	c, err := httpclient.New(time.Minute,
		httpclient.WithAllowedRange(httpclient.Range{Name: "test", Prefix: netip.MustParsePrefix("127.0.0.0/8")}),
		httpclient.WithExtraRoots(roots))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// testFakeClock is a fake clock at a fixed time, and testFakePacer a fake rhythm, for a test that builds its own configuration.
func testFakeClock() clock.Clock {
	return clock.NewFake(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
}
func testFakePacer() wait.Pacer { return wait.NewFakePacer() }

// respond writes a response body. A write that fails is an error of the test, reported without stopping the handler's goroutine.
func respond(t *testing.T, w io.Writer, body []byte) {
	t.Helper()
	if _, err := w.Write(body); err != nil {
		t.Error(err)
	}
}

// readUnder reads a file below dir, through an os.Root of dir, so that a name cannot lead outside it.
func readUnder(dir, name string) (data []byte, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return root.ReadFile(name)
}

// writeBody writes a body to the current entry of a tar stream.
func writeBody(t *testing.T, tw *tar.Writer, body string) {
	t.Helper()
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
}

// closeTar ends a tar stream, failing the test if the end cannot be written.
func closeTar(t *testing.T, tw *tar.Writer) {
	t.Helper()
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
}

// createdPod is the pod a create action makes, or an empty pod for another action.
func createdPod(a k8stesting.Action) *corev1.Pod {
	if ca, ok := a.(k8stesting.CreateAction); ok {
		if pod, ok := ca.GetObject().(*corev1.Pod); ok {
			return pod
		}
	}
	return &corev1.Pod{}
}

// roomy is a set of copy-back limits no test workspace reaches.
var roomy = copyLimits{archive: 1 << 30, extracted: 1 << 30, entries: 1000}

// ctxClient is a clientset whose pod calls fail once their context has ended, as the API server's calls do. The fake clientset ignores
// contexts, so a test of a deadline wraps it in this.
type ctxClient struct{ kubernetes.Interface }

func (c ctxClient) CoreV1() corev1client.CoreV1Interface {
	return ctxCore{c.Interface.CoreV1()}
}

type ctxCore struct{ corev1client.CoreV1Interface }

func (c ctxCore) Pods(ns string) corev1client.PodInterface {
	return ctxPods{c.CoreV1Interface.Pods(ns)}
}

type ctxPods struct{ corev1client.PodInterface }

func (p ctxPods) Create(ctx context.Context, pod *corev1.Pod, opts metav1.CreateOptions) (*corev1.Pod, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return p.PodInterface.Create(ctx, pod, opts)
}

// recordOOMKill makes the step's container of every pod read back as killed for memory, once oom is set: the state the kubelet records for
// a container the kernel killed.
func recordOOMKill(client *fake.Clientset, oom *atomic.Bool) {
	client.PrependReactor("get", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		if !oom.Load() {
			return false, nil, nil
		}
		stored := storedPod(client, a.GetNamespace(), getName(a))
		if stored == nil {
			return false, nil, nil
		}
		pod := stored.DeepCopy()
		for i := range pod.Status.ContainerStatuses {
			if pod.Status.ContainerStatuses[i].Name == stepContainer {
				pod.Status.ContainerStatuses[i].State = corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}}
			}
		}
		return true, pod, nil
	})
}

// storedPod is the pod the fake cluster holds under the name, or nil when it holds none. It reads the tracker, not the clientset, so that a
// reactor may use it.
func storedPod(c *fake.Clientset, namespace, name string) *corev1.Pod {
	obj, err := c.Tracker().Get(corev1.SchemeGroupVersion.WithResource("pods"), namespace, name)
	if err != nil {
		return nil
	}
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return nil
	}
	return pod
}

// getName is the name of the object a get action names, or empty for another action.
func getName(a k8stesting.Action) string {
	if ga, ok := a.(k8stesting.GetAction); ok {
		return ga.GetName()
	}
	return ""
}
