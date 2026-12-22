package kubernetes

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

func TestTheTypedErrorsCarryTheirReasonAndCause(t *testing.T) {
	cause := errors.New("the API server said no")
	se := &StartError{Reason: "creating pod p", Err: cause}
	if !errors.Is(se, ErrCannotStart) || !errors.Is(se, cause) {
		t.Errorf("StartError does not wrap its sentinel and its cause: %v", se)
	}
	if se.Reason != "creating pod p" || !errors.Is(se.Err, cause) {
		t.Errorf("StartError has reason %q and cause %v: want the reason and the cause it was given", se.Reason, se.Err)
	}
	if bare := (&StartError{Reason: "only a reason"}); bare.Err != nil || bare.Unwrap() != nil {
		t.Error("a StartError made with no cause has no cause")
	}
	ce := &CapacityError{Code: WaitQuotaFull, Reason: "room", Err: cause}
	// the agent tries a step again by its own name for the same thing
	if !errors.Is(ce, ErrCapacity) || !errors.Is(ce, agent.ErrNoRoom) || !errors.Is(ce, cause) {
		t.Errorf("CapacityError does not wrap its sentinel and its cause")
	}
	if c, ok := AsCapacity(fmt.Errorf("outer: %w", ce)); !ok || c.Code != WaitQuotaFull {
		t.Errorf("AsCapacity did not find a wrapped capacity wait")
	}
	if c, ok := AsCapacity(cause); ok {
		t.Errorf("AsCapacity found a capacity wait (%s) in an unrelated error", c.Code)
	}
}

func TestNewRefusesABadConfigurationBeforeItConnects(t *testing.T) {
	if _, err := New(Config{}); !errors.Is(err, ErrConfig) {
		t.Errorf("err %v: want ErrConfig for an empty configuration", err)
	}
}

func TestNewConnectsToTheClusterItsKubeconfigNames(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	kubeconfig := filepath.Join(t.TempDir(), "config")
	body := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: test
  cluster:
    server: %s
contexts:
- name: test
  context:
    cluster: test
    user: test
current-context: test
users:
- name: test
  user:
    token: test-only-not-a-secret
`, srv.URL)
	if err := os.WriteFile(kubeconfig, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(testFakeClock(), testFakePacer())
	cfg.Kubeconfig = kubeconfig
	cfg.Context = "test"
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if e.client == nil || e.exec == nil || e.registry == nil {
		t.Error("New did not build the client, the exec and the registry client")
	}
}

func TestConnectRefusesAKubeconfigThatIsNotThere(t *testing.T) {
	cfg := testConfig(testFakeClock(), testFakePacer())
	cfg.Kubeconfig = filepath.Join(t.TempDir(), "missing")
	if _, err := connect(cfg); !errors.Is(err, ErrConfig) {
		t.Errorf("err %v: want ErrConfig for a missing kubeconfig", err)
	}
}

func TestRealExecSendsTheExecRequestToTheCluster(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		http.Error(w, "not here", http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	rc := &rest.Config{Host: srv.URL}
	client, err := kubernetes.NewForConfig(rc)
	if err != nil {
		t.Fatal(err)
	}
	ex := realExec(rc, client, "launch")
	if err := ex(t.Context(), "p", "step", []string{"true"}, nil, io.Discard, io.Discard); err == nil {
		t.Fatal("an exec the cluster refused reported no error")
	}
	if !strings.Contains(path, "/namespaces/launch/pods/p/exec") {
		t.Errorf("the request went to %q: want the pod's exec subresource", path)
	}
}

func TestOnlyTheRecordedOOMReasonIsOutOfMemory(t *testing.T) {
	recorded := func(state corev1.ContainerState) *corev1.Pod {
		return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "launch"},
			Spec:   corev1.PodSpec{Containers: []corev1.Container{{Name: stepContainer}}},
			Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: stepContainer, State: state}}}}
	}
	cases := []struct {
		name  string
		state corev1.ContainerState
		want  bool
	}{
		{"recorded as OOMKilled", corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}}, true},
		{"exit 137 with another reason", corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Error", ExitCode: 137}}, false},
		{"OOMKilled only in the last run", corev1.ContainerState{}, false},
		{"still running", corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}, false},
	}
	for _, c := range cases {
		e, _, _ := testExecutor(t, fakeCluster(nil, recorded(c.state)), newFakeHost(t), nil)
		got, _ := e.killedForMemory(context.Background(), "p")
		if got != c.want {
			t.Errorf("%s: out of memory %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTheMemoryNoteNamesTheLimitWhenThereIsOne(t *testing.T) {
	limited := &corev1.Container{Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("64Mi")}}}
	if note := memoryNote(limited); !strings.Contains(note, "64Mi") {
		t.Errorf("note %q: want the limit", note)
	}
	if note := memoryNote(nil); note == "" {
		t.Error("a container with no spec still has a note")
	}
}

func TestAPodsRemovalAgeIsItsLastContainersEnd(t *testing.T) {
	created := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	ended := created.Add(time.Hour)
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(created)},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{
			Terminated: &corev1.ContainerStateTerminated{FinishedAt: metav1.NewTime(ended)}}}}}}
	if got := finishedAt(p); !got.Equal(ended) {
		t.Errorf("finished at %v: want the container's end %v", got, ended)
	}
	if got := finishedAt(&corev1.Pod{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(created)}}); !got.Equal(created) {
		t.Errorf("a pod with no ended container finished at %v: want its creation", got)
	}
}

func TestAForbiddenQuotaRefusalIsTheQuotaRefusal(t *testing.T) {
	quota := &apierrors.StatusError{ErrStatus: metav1.Status{Status: metav1.StatusFailure, Code: http.StatusForbidden,
		Reason: metav1.StatusReasonForbidden, Message: "pods \"p\" is forbidden: exceeded quota: steps"}}
	if !isQuotaRefusal(quota) {
		t.Error("a forbidden refusal for the quota was not recognised")
	}
	denied := apierrors.NewForbidden(corev1.Resource("pods"), "p", errors.New("no access"))
	if isQuotaRefusal(denied) {
		t.Error("a refusal for access was read as the quota")
	}
}

func TestALimitRangeHoldsThePodAsAWholeToItsMaximum(t *testing.T) {
	lr := corev1.LimitRange{ObjectMeta: metav1.ObjectMeta{Name: "pod-max", Namespace: "launch"},
		Spec: corev1.LimitRangeSpec{Limits: []corev1.LimitRangeItem{{
			Type: corev1.LimitTypePod,
			Max:  corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("80m")},
		}}}}
	asks := []podAsk{
		{name: "step", res: corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("50m")}}},
		{name: "workspace", res: corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("50m")}}},
	}
	err := checkLimitRanges("launch", []corev1.LimitRange{lr}, asks)
	var se *StartError
	if !errors.As(err, &se) || !strings.Contains(se.Reason, "pod") {
		t.Errorf("err %v: want the pod's total refused against the LimitRange", err)
	}
	if err := checkLimitRanges("launch", []corev1.LimitRange{lr}, asks[:1]); err != nil {
		t.Errorf("one container at 50m is under the pod's 80m: %v", err)
	}
}

func TestAnImageReferenceSplitsIntoNameAndTag(t *testing.T) {
	cases := map[string][2]string{
		"alpine":                                {"alpine", "latest"},
		"alpine:3.20":                           {"alpine", "3.20"},
		"registry.test:5000/team/app":           {"registry.test:5000/team/app", "latest"},
		"registry.test:5000/team/app:v1":        {"registry.test:5000/team/app", "v1"},
		"app@sha256:" + strings.Repeat("e", 64): {"app", "sha256:" + strings.Repeat("e", 64)},
	}
	for image, want := range cases {
		name, ref, err := splitImage(image)
		if err != nil || name != want[0] || ref != want[1] {
			t.Errorf("%s: got %s %s (%v), want %s %s", image, name, ref, err, want[0], want[1])
		}
	}
	if _, _, err := splitImage("has space"); !errors.Is(err, ErrPull) {
		t.Errorf("a reference with a space: err %v, want ErrPull", err)
	}
}

func TestARegistryThatRefusesOrFailsIsAPullError(t *testing.T) {
	manifest := []byte(`{"schemaVersion":2}`)
	gone := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Error(w, "no such tag", http.StatusNotFound)
	}))
	t.Cleanup(gone.Close)
	if _, err := pullFrom(t, gone).Pull(t.Context(), "registry.test/team/app:missing"); !errors.Is(err, ErrPull) {
		t.Errorf("a missing tag: err %v, want ErrPull", err)
	}
	broken := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	if _, err := pullFrom(t, broken).Pull(t.Context(), "registry.test/team/app:1.0"); !errors.Is(err, ErrPull) {
		t.Errorf("a registry that is down: err %v, want ErrPull", err)
	}
	refused := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="registry.test"`, "https://"+r.Host))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/token" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		respond(t, w, manifest)
	}))
	t.Cleanup(refused.Close)
	if _, err := pullFrom(t, refused).Pull(t.Context(), "registry.test/team/app:1.0"); !errors.Is(err, ErrPull) {
		t.Errorf("a token the registry refuses: err %v, want ErrPull", err)
	}
}

func TestAnArchiveThatIsNotAWorkspaceLeavesTheWorkspaceAsItWas(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ws")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyBackOf(root, strings.NewReader("this is not a tar archive at all, just text padding to fill a block"), roomy); err == nil {
		t.Fatal("a stream that is not a tar archive was accepted")
	}
	if got, err := readUnder(root, "keep"); err != nil || string(got) != "kept" {
		t.Errorf("the workspace changed after a failed copy: %q (%v)", got, err)
	}
}

func TestAnEntryOfAnUnsupportedTypeOrThroughAFileIsRefused(t *testing.T) {
	var hard bytes.Buffer
	tw := tar.NewWriter(&hard)
	if err := tw.WriteHeader(&tar.Header{Name: "link", Typeflag: tar.TypeLink, Linkname: "other"}); err != nil {
		t.Fatal(err)
	}
	closeTar(t, tw)
	if err := extractTar(t.Context(), t.TempDir(), &hard, roomy); err == nil {
		t.Error("a hard link was accepted")
	}
	var through bytes.Buffer
	tw = tar.NewWriter(&through)
	if err := tw.WriteHeader(&tar.Header{Name: "file", Typeflag: tar.TypeReg, Size: 1, Mode: 0o600}); err != nil {
		t.Fatal(err)
	}
	writeBody(t, tw, "x")
	if err := tw.WriteHeader(&tar.Header{Name: "file/inside", Typeflag: tar.TypeReg, Size: 1, Mode: 0o600}); err != nil {
		t.Fatal(err)
	}
	writeBody(t, tw, "y")
	closeTar(t, tw)
	if err := extractTar(t.Context(), t.TempDir(), &through, roomy); err == nil {
		t.Error("a file written beneath a file was accepted")
	}
}

func TestACopyThatFailsOnTheHelperIsAnErrorOfTheRun(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	e.exec = func(ctx context.Context, pod, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
		if len(cmd) > 1 && cmd[1] == "xf" {
			return errors.New("the helper has no tar")
		}
		return host.exec(ctx, pod, container, cmd, stdin, stdout, stderr)
	}
	if _, err := e.Run(t.Context(), io.Discard, io.Discard, stepOf(t, "true")); err == nil {
		t.Error("a step whose files could not be copied in reported no error")
	}
}

func TestACopyBackThatFailsIsAnErrorOnlyForASuccessfulStep(t *testing.T) {
	for _, code := range []int{0, 2} {
		host := newFakeHost(t)
		e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
		host.script = func(context.Context, io.Writer, io.Writer) (int, error) { return code, nil }
		e.exec = func(ctx context.Context, pod, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
			if len(cmd) > 1 && cmd[1] == "cf" {
				return errors.New("the helper could not archive")
			}
			return host.exec(ctx, pod, container, cmd, stdin, stdout, stderr)
		}
		var stderr syncBuf
		out, err := e.Run(t.Context(), io.Discard, &stderr, stepOf(t, "true"))
		if code == 0 && err == nil {
			t.Errorf("a step that succeeded but could not hand back its workspace reported no error (%+v)", out)
		}
		if code != 0 && (err != nil || !strings.Contains(stderr.String(), "could not be copied back")) {
			t.Errorf("a failed step that could not hand back its workspace: err %v, output %q", err, stderr.String())
		}
	}
}

// A step that ended with 0 after it was stopped is not a success, so a workspace that cannot be copied back is a note, and it keeps its status.
func TestACopyBackThatFailsLeavesAStoppedStepCanceled(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	stop := make(chan struct{})
	host.script = func(ctx context.Context, _, _ io.Writer) (int, error) {
		close(stop)
		select {
		case <-host.signals:
			return 0, nil
		case <-ctx.Done():
			return -1, ctx.Err()
		}
	}
	e.exec = func(ctx context.Context, pod, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
		if len(cmd) > 1 && cmd[1] == "cf" {
			return errors.New("the helper could not archive")
		}
		return host.exec(ctx, pod, container, cmd, stdin, stdout, stderr)
	}
	s := stepOf(t, "sleep 100")
	s.Stop = stop
	var stderr syncBuf
	out, err := e.Run(t.Context(), io.Discard, &stderr, s)
	if err != nil || out != (agent.Outcome{Canceled: true}) || !strings.Contains(stderr.String(), "could not be copied back") {
		t.Errorf("outcome %+v, %v, output %q: want canceled with 0 and a note", out, err, stderr.String())
	}
}

func TestTheReaperRunsUntilItsContextEnds(t *testing.T) {
	client := fakeCluster(runningStatus)
	e, _, pacer := testExecutor(t, client, newFakeHost(t), nil)
	ctx, cancel := context.WithCancel(t.Context())
	task := e.StartReaper(ctx)
	for pacer.Beats() == 0 {
		runtime.Gosched()
	}
	cancel()
	if err := task.Wait(t.Context()); !errors.Is(err, context.Canceled) {
		t.Errorf("the reaper ended with %v: want the context's end", err)
	}
}

func TestADeleteThatFailsIsReportedByTheReaper(t *testing.T) {
	old := reapPod("old", "station-test", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), corev1.PodRunning)
	client := fakeCluster(runningStatus, old)
	client.PrependReactor("delete", "pods", func(k8stesting.Action) (bool, kruntime.Object, error) {
		return true, nil, apierrors.NewForbidden(corev1.Resource("pods"), "old", errors.New("no"))
	})
	e, clk, _ := testExecutor(t, client, newFakeHost(t), nil)
	clk.Set(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	if err := e.Reap(t.Context()); err == nil {
		t.Error("a pod the reaper could not remove was reported as removed")
	}
}

// A step's timeout is the time its script has: a pod that takes longer than that to start is waited for, up to the start wait, and then
// cannot start. It is not a step that ran too long.
func TestAPodThatDoesNotStartIsNotAStepThatTimedOut(t *testing.T) {
	pending := func(*corev1.Pod) corev1.PodStatus { return corev1.PodStatus{Phase: corev1.PodPending} }
	client := fakeCluster(pending)
	e, clk, _ := testExecutor(t, client, newFakeHost(t), nil)
	client.PrependReactor("get", "pods", func(k8stesting.Action) (bool, kruntime.Object, error) {
		clk.Advance(11 * time.Minute)
		return false, nil, nil
	})
	s := stepOf(t, "true")
	s.Timeout = time.Nanosecond
	out, err := e.Run(t.Context(), io.Discard, io.Discard, s)
	if !errors.Is(err, ErrCannotStart) || errors.Is(err, agent.ErrNoRoom) || out.TimedOut {
		t.Errorf("outcome %+v (%v): want a pod that cannot start", out, err)
	}
}

func TestTheWorkspaceLabelIsASafeHashOfThePath(t *testing.T) {
	h := workspaceHash("/var/station/work/abc")
	if len(h) != 40 || h != workspaceHash("/var/station/work/abc") || h == workspaceHash("/var/station/work/abd") {
		t.Errorf("workspace hash %q: want 40 characters, stable, and different for another path", h)
	}
}

func TestTheConfigReadsItsDefaultsAndRefusesAnUnreadableQuantity(t *testing.T) {
	cfg, err := withDefaults(testConfig(testFakeClock(), testFakePacer()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HelperImage != defaultHelper || cfg.CPU != "250m" || cfg.CPULimit != "2" || cfg.Memory != "2Gi" || cfg.MaxPodAge != 24*time.Hour || cfg.ReapEvery != time.Minute {
		t.Errorf("defaults %+v", cfg)
	}
	if cfg.EphemeralStorage != "20Gi" || cfg.MaxArchiveBytes != 10<<30 || cfg.MaxExtractedBytes != 10<<30 || cfg.MaxEntries != 1_000_000 {
		t.Errorf("copy-back and storage defaults %+v", cfg)
	}
	bad := cfg
	bad.Memory = "lots"
	if _, err := newExecutor(bad, nil, nil); !errors.Is(err, ErrConfig) {
		t.Errorf("err %v: want ErrConfig for a memory that is not a quantity", err)
	}
	bad = cfg
	bad.CPULimit = "lots"
	if _, err := newExecutor(bad, nil, nil); !errors.Is(err, ErrConfig) {
		t.Errorf("err %v: want ErrConfig for a CPU limit that is not a quantity", err)
	}
}
