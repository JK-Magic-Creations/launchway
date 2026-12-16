package kubernetes

import (
	"context"
	"fmt"
	"io"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/streaming/pkg/httpstream"
)

// execFunc runs a command in a container of a pod, with its input and output, and returns when the command ends. An exit status is an
// error of type k8s.io/client-go/util/exec.ExitError. It is the seam of the executor's pod access: the real one is an exec stream of the
// API server, and a test supplies its own.
type execFunc func(ctx context.Context, pod, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error

// connect returns the configuration of the cluster. The configuration names a kubeconfig, a context, or neither: with neither, a
// Station that runs in a pod uses that pod's own account, and otherwise the default kubeconfig rules apply.
func connect(cfg Config) (*rest.Config, error) {
	if cfg.Kubeconfig == "" && cfg.Context == "" {
		if rc, err := rest.InClusterConfig(); err == nil {
			return rc, nil
		}
	}
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if cfg.Kubeconfig != "" {
		rules.ExplicitPath = cfg.Kubeconfig
	}
	cc := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: cfg.Context})
	rc, err := cc.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("%w: connecting to the cluster: %w", ErrConfig, err)
	}
	return rc, nil
}

// realExec is the execFunc of a cluster: an exec stream of the pod, over SPDY, or over a WebSocket where the proxy refuses the upgrade.
func realExec(rc *rest.Config, client kubernetes.Interface, namespace string) execFunc {
	return func(ctx context.Context, pod, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
		req := client.CoreV1().RESTClient().Post().Resource("pods").Name(pod).Namespace(namespace).SubResource("exec").
			VersionedParams(&corev1.PodExecOptions{
				Container: container, Command: cmd,
				Stdin: stdin != nil, Stdout: stdout != nil, Stderr: stderr != nil,
			}, scheme.ParameterCodec)
		spdy, err := remotecommand.NewSPDYExecutor(rc, "POST", req.URL())
		if err != nil {
			return err
		}
		ws, err := remotecommand.NewWebSocketExecutor(rc, "GET", req.URL().String())
		if err != nil {
			return err
		}
		ex, err := remotecommand.NewFallbackExecutor(ws, spdy, func(err error) bool {
			return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
		})
		if err != nil {
			return err
		}
		return ex.StreamWithContext(ctx, remotecommand.StreamOptions{Stdin: stdin, Stdout: stdout, Stderr: stderr})
	}
}
