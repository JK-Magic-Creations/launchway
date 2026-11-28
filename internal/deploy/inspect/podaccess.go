package inspect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/apimachinery/pkg/util/rand"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/client-go/transport/spdy"
)

// TermSize is a terminal's size in characters.
type TermSize struct{ Cols, Rows uint16 }

// StreamIO connects a process in a container to a person.
type StreamIO struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer // nil with a terminal: the terminal has one stream
	TTY    bool
	Resize <-chan TermSize
}

// PodAccess is what a deploy runner does in a pod beyond reading it: run a
// process, add a debug container, open a port. The real implementation
// speaks the Kubernetes API; tests give a fake.
type PodAccess interface {
	// Exec runs cmd in a container and returns when it ends.
	Exec(ctx context.Context, ns, pod, container string, cmd []string, io StreamIO) error
	// Debug adds an ephemeral container running image next to target and
	// attaches to it. It returns the new container's name through started
	// as soon as it exists.
	Debug(ctx context.Context, d DebugSpec, io StreamIO, started func(name string)) error
	// Forward opens a connection to a port of a pod.
	Forward(ctx context.Context, ns, pod string, port int) (net.Conn, error)
}

// DebugSpec says what debug container to add.
type DebugSpec struct {
	Namespace, Pod string
	Target         string // the container whose processes it shares
	Image          string
	Command        []string
	// AsRoot lets the container run as root; by default it must not.
	AsRoot bool
}

// ClientPodAccess is PodAccess through the Kubernetes API.
type ClientPodAccess struct {
	cfg *rest.Config
	cs  kubernetes.Interface
}

// NewClientPodAccess makes a PodAccess from a cluster configuration.
func NewClientPodAccess(cfg *rest.Config) (*ClientPodAccess, error) {
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &ClientPodAccess{cfg: cfg, cs: cs}, nil
}

type sizeQueue <-chan TermSize

func (q sizeQueue) Next() *remotecommand.TerminalSize {
	s, ok := <-q
	if !ok {
		return nil
	}
	return &remotecommand.TerminalSize{Width: s.Cols, Height: s.Rows}
}

func (c *ClientPodAccess) stream(ctx context.Context, sub, ns, pod string, opts runtime.Object, sio StreamIO) error {
	req := c.cs.CoreV1().RESTClient().Post().Resource("pods").Name(pod).Namespace(ns).SubResource(sub)
	req.VersionedParams(opts, scheme.ParameterCodec)
	spdyExec, err := remotecommand.NewSPDYExecutor(c.cfg, http.MethodPost, req.URL())
	if err != nil {
		return err
	}
	exec := remotecommand.Executor(spdyExec)
	if ws, err := remotecommand.NewWebSocketExecutor(c.cfg, http.MethodGet, req.URL().String()); err == nil {
		if fb, err := remotecommand.NewFallbackExecutor(ws, spdyExec, httpstream.IsUpgradeFailure); err == nil {
			exec = fb
		}
	}
	so := remotecommand.StreamOptions{Stdin: sio.Stdin, Stdout: sio.Stdout, Stderr: sio.Stderr, Tty: sio.TTY}
	if sio.TTY && sio.Resize != nil {
		so.TerminalSizeQueue = sizeQueue(sio.Resize)
	}
	return exec.StreamWithContext(ctx, so)
}

// Exec implements PodAccess.
func (c *ClientPodAccess) Exec(ctx context.Context, ns, pod, container string, cmd []string, sio StreamIO) error {
	return c.stream(ctx, "exec", ns, pod, &corev1.PodExecOptions{Container: container, Command: cmd, Stdin: true, Stdout: true, Stderr: !sio.TTY, TTY: sio.TTY}, sio)
}

// Debug implements PodAccess.
func (c *ClientPodAccess) Debug(ctx context.Context, d DebugSpec, sio StreamIO, started func(string)) error {
	pods := c.cs.CoreV1().Pods(d.Namespace)
	pod, err := pods.Get(ctx, d.Pod, metav1.GetOptions{})
	if err != nil {
		return err
	}
	name := "debug-" + rand.String(5)
	f := false
	nonRoot := !d.AsRoot
	pod.Spec.EphemeralContainers = append(pod.Spec.EphemeralContainers, corev1.EphemeralContainer{
		EphemeralContainerCommon: corev1.EphemeralContainerCommon{
			Name: name, Image: d.Image, Command: d.Command, Stdin: true, StdinOnce: true, TTY: sio.TTY, ImagePullPolicy: corev1.PullIfNotPresent,
			SecurityContext: &corev1.SecurityContext{AllowPrivilegeEscalation: &f, RunAsNonRoot: &nonRoot, Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}},
		},
		TargetContainerName: d.Target,
	})
	if _, err := pods.UpdateEphemeralContainers(ctx, d.Pod, pod, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("adding the debug container: %w", err)
	}
	if started != nil {
		started(name)
	}
	if err := waitEphemeralRunning(ctx, c.cs, d.Namespace, d.Pod, name); err != nil {
		return err
	}
	return c.stream(ctx, "attach", d.Namespace, d.Pod, &corev1.PodAttachOptions{Container: name, Stdin: true, Stdout: true, Stderr: !sio.TTY, TTY: sio.TTY}, sio)
}

func waitEphemeralRunning(ctx context.Context, cs kubernetes.Interface, ns, pod, name string) error {
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		p, err := cs.CoreV1().Pods(ns).Get(ctx, pod, metav1.GetOptions{})
		if err != nil {
			return err
		}
		for _, s := range p.Status.EphemeralContainerStatuses {
			if s.Name != name {
				continue
			}
			if s.State.Running != nil {
				return nil
			}
			if w := s.State.Waiting; w != nil && (w.Reason == "ErrImagePull" || w.Reason == "ImagePullBackOff" || w.Reason == "InvalidImageName") {
				return fmt.Errorf("the debug container's image cannot be pulled: %s %s", w.Reason, w.Message)
			}
			if s.State.Terminated != nil {
				return fmt.Errorf("the debug container ended at once: %s", s.State.Terminated.Reason)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(700 * time.Millisecond):
		}
	}
	return errors.New("the debug container did not start within 90 seconds")
}

// Forward implements PodAccess.
func (c *ClientPodAccess) Forward(ctx context.Context, ns, pod string, port int) (net.Conn, error) {
	transport, upgrader, err := spdy.RoundTripperFor(c.cfg)
	if err != nil {
		return nil, err
	}
	u := c.cs.CoreV1().RESTClient().Post().Resource("pods").Namespace(ns).Name(pod).SubResource("portforward").URL()
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, u)
	conn, _, err := dialer.Dial(portforward.PortForwardProtocolV1Name)
	if err != nil {
		return nil, err
	}
	h := http.Header{}
	h.Set(corev1.PortHeader, strconv.Itoa(port))
	h.Set(corev1.PortForwardRequestIDHeader, "0")
	h.Set(corev1.StreamType, corev1.StreamTypeError)
	errStream, err := conn.CreateStream(h)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = errStream.Close()
	h.Set(corev1.StreamType, corev1.StreamTypeData)
	data, err := conn.CreateStream(h)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	sc := &streamConn{data: data, errs: errStream, conn: conn}
	go func() { // what the pod's side says went wrong
		b, _ := io.ReadAll(io.LimitReader(errStream, 4096))
		if len(bytes.TrimSpace(b)) > 0 {
			sc.setErr(fmt.Errorf("the pod refused the connection: %s", bytes.TrimSpace(b)))
			_ = data.Close()
		}
	}()
	return sc, nil
}

type streamConn struct {
	data interface {
		io.ReadWriteCloser
	}
	errs interface{ Close() error }
	conn httpstream.Connection
	bad  error
}

func (s *streamConn) setErr(e error) { s.bad = e }
func (s *streamConn) Read(p []byte) (int, error) {
	n, err := s.data.Read(p)
	if err != nil && s.bad != nil {
		err = s.bad
	}
	return n, err
}
func (s *streamConn) Write(p []byte) (int, error) { return s.data.Write(p) }
func (s *streamConn) Close() error {
	_ = s.data.Close()
	_ = s.errs.Close()
	return s.conn.Close()
}
func (s *streamConn) LocalAddr() net.Addr                { return podAddr("local") }
func (s *streamConn) RemoteAddr() net.Addr               { return podAddr("pod") }
func (s *streamConn) SetDeadline(t time.Time) error      { return nil }
func (s *streamConn) SetReadDeadline(t time.Time) error  { return nil }
func (s *streamConn) SetWriteDeadline(t time.Time) error { return nil }

type podAddr string

func (a podAddr) Network() string { return "pod" }
func (a podAddr) String() string  { return string(a) }
