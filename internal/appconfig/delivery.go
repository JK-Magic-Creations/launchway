package appconfig

import (
	"fmt"
	"strings"
)

// The runtimes settings are delivered to.
const (
	RuntimeKubernetes = "kubernetes"
	RuntimeVM         = "vm"
	RuntimeBootc      = "bootc"
	RuntimeServerless = "serverless"
)

// Runtimes lists them.
var Runtimes = []string{RuntimeKubernetes, RuntimeVM, RuntimeBootc, RuntimeServerless}

// How an application picks up a changed ConfigMap.
const (
	// ReloadFile: the ConfigMap is mounted and the application reads the file
	// again by itself (kubelet updates a mounted file within about a minute).
	ReloadFile = "file"
	// ReloadRestart: the workload is rolled: its pod template carries the hash
	// of the settings, so new settings make a rolling restart through the
	// workload's own strategy (for a Rollout, its canary or blue-green steps).
	ReloadRestart = "restart"
	// ReloadNone: only the ConfigMap is written; the next restart reads it.
	ReloadNone = "none"
)

// KubeSpec is where on Kubernetes the settings go.
type KubeSpec struct {
	Namespace string `json:"namespace"`
	// ConfigMap is its name; "<application>-config" when empty.
	ConfigMap string `json:"config_map,omitempty"`
	Reload    string `json:"reload,omitempty"`
	// WorkloadKind and WorkloadName say what is rolled for the restart
	// strategy: a Deployment, StatefulSet, DaemonSet or Rollout (Argo Rollouts).
	WorkloadKind string `json:"workload_kind,omitempty"`
	WorkloadName string `json:"workload_name,omitempty"`
}

// HostSpec is where on a machine (a virtual machine, or a host built from an
// image) the settings go.
type HostSpec struct {
	Path          string `json:"path"`
	Format        string `json:"format,omitempty"`
	ReloadCommand string `json:"reload_command,omitempty"`
}

// ServerlessSpec names the function whose environment the settings belong to.
type ServerlessSpec struct {
	Provider string `json:"provider"`
	Function string `json:"function"`
}

// DeliverySpec says how one place receives its static settings.
type DeliverySpec struct {
	Runtime    string          `json:"runtime"`
	Kubernetes *KubeSpec       `json:"kubernetes,omitempty"`
	Host       *HostSpec       `json:"host,omitempty"`
	Serverless *ServerlessSpec `json:"serverless,omitempty"`
}

// Check fills defaults and refuses a spec that cannot work.
func (d *DeliverySpec) Check(service string) error {
	switch d.Runtime {
	case RuntimeKubernetes:
		k := d.Kubernetes
		if k == nil || k.Namespace == "" {
			return fmt.Errorf("a Kubernetes delivery names the namespace")
		}
		if k.ConfigMap == "" {
			k.ConfigMap = service + "-config"
		}
		if k.Reload == "" {
			k.Reload = ReloadFile
		}
		switch k.Reload {
		case ReloadFile, ReloadNone:
		case ReloadRestart:
			if k.WorkloadName == "" {
				return fmt.Errorf("a restart needs the workload to roll")
			}
			if k.WorkloadKind == "" {
				k.WorkloadKind = "Deployment"
			}
			switch k.WorkloadKind {
			case "Deployment", "StatefulSet", "DaemonSet", "Rollout":
			default:
				return fmt.Errorf("the workload is a Deployment, StatefulSet, DaemonSet or Rollout")
			}
		default:
			return fmt.Errorf("reload is file, restart or none")
		}
	case RuntimeVM, RuntimeBootc:
		h := d.Host
		if h == nil || !strings.HasPrefix(h.Path, "/") {
			return fmt.Errorf("a machine delivery names the absolute path of the file")
		}
		if h.Format == "" {
			h.Format = FormatEnv
		}
		ok := false
		for _, f := range Formats {
			ok = ok || f == h.Format
		}
		if !ok {
			return fmt.Errorf("format is one of %s", strings.Join(Formats, ", "))
		}
	case RuntimeServerless:
		sl := d.Serverless
		if sl == nil || sl.Provider == "" || sl.Function == "" {
			return fmt.Errorf("a serverless delivery names the provider and the function")
		}
	default:
		return fmt.Errorf("runtime is one of %s", strings.Join(Runtimes, ", "))
	}
	return nil
}

// Job is a delivery handed to a runner: what to write where, and what to roll.
type Job struct {
	Project     string            `json:"project"`
	Service     string            `json:"service"`
	Environment string            `json:"environment"`
	Zone        string            `json:"zone,omitempty"`
	Target      string            `json:"target"`
	Spec        DeliverySpec      `json:"spec"`
	Texts       map[string]string `json:"texts"`
	Hash        string            `json:"hash"`
	Until       int64             `json:"until"`
	// Observe says the runner is only to look at what the cluster holds and
	// report it, writing nothing (the drift check).
	Observe bool `json:"observe,omitempty"`
}

// Report is what a runner says after a delivery: whether it worked and what it
// found in the cluster.
type Report struct {
	Project     string            `json:"project"`
	Service     string            `json:"service"`
	Environment string            `json:"environment"`
	Zone        string            `json:"zone,omitempty"`
	Hash        string            `json:"hash"`
	OK          bool              `json:"ok"`
	Result      string            `json:"result,omitempty"`
	Observed    map[string]string `json:"observed,omitempty"`
	// ObservedHash is Hash of Observed: the server refuses a report whose hash does not match.
	ObservedHash string `json:"observed_hash,omitempty"`
	// Observe says this is the answer to an observation, not a delivery.
	Observe bool `json:"observe,omitempty"`
}

// ManagedLabel marks what Launchway owns in a cluster, and LabelConfig names
// the application it holds settings for ("<project>.<service>").
const (
	ManagedLabel = "app.kubernetes.io/managed-by"
	ManagedValue = "launchway"
	LabelConfig  = "launchway.dev/config"
	// HashAnnotation holds the settings' hash on the ConfigMap and, for the
	// restart strategy, on the workload's pod template.
	HashAnnotation = "launchway.dev/config-hash"
)
