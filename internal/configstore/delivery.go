package configstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/appconfig"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// How a runtime is given the static settings of an application.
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
	// again by itself (kubelet updates the mounted file within about a minute).
	ReloadFile = "file"
	// ReloadRestart: the workload is rolled (its pod template carries the
	// hash of the settings, so a new hash makes a rolling restart).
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
	// Workload is rolled for the restart strategy: Deployment, StatefulSet,
	// DaemonSet or Rollout (Argo Rollouts).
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
			return invalid("a Kubernetes delivery names the namespace")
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
				return invalid("a restart needs the workload to roll")
			}
			if k.WorkloadKind == "" {
				k.WorkloadKind = "Deployment"
			}
			switch k.WorkloadKind {
			case "Deployment", "StatefulSet", "DaemonSet", "Rollout":
			default:
				return invalid("the workload is a Deployment, StatefulSet, DaemonSet or Rollout")
			}
		default:
			return invalid("reload is file, restart or none")
		}
	case RuntimeVM, RuntimeBootc:
		h := d.Host
		if h == nil || !strings.HasPrefix(h.Path, "/") {
			return invalid("a machine delivery names the absolute path of the file")
		}
		if h.Format == "" {
			h.Format = appconfig.FormatEnv
		}
		if !contains(appconfig.Formats, h.Format) {
			return invalid("format is one of %s", strings.Join(appconfig.Formats, ", "))
		}
	case RuntimeServerless:
		sl := d.Serverless
		if sl == nil || sl.Provider == "" || sl.Function == "" {
			return invalid("a serverless delivery names the provider and the function")
		}
	default:
		return invalid("runtime is one of %s", strings.Join(Runtimes, ", "))
	}
	return nil
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// Delivered is the state of one place's delivery, as shown.
type Delivered struct {
	Place
	Spec DeliverySpec `json:"spec"`
	// State is idle, pending (a runner has not made it yet), taken, done or
	// failed; a runtime with no runner channel stays manual.
	State  string `json:"state"`
	Result string `json:"result,omitempty"`
	// Channel says who delivers: "runner" or "manual" (a file to download and a step to run).
	Channel       string            `json:"channel"`
	Hash          string            `json:"hash"`
	DeliveredHash string            `json:"delivered_hash,omitempty"`
	DeliveredAt   int64             `json:"delivered_at,omitempty"`
	ObservedAt    int64             `json:"observed_at,omitempty"`
	Behind        bool              `json:"behind"`
	Drifted       bool              `json:"drifted"`
	Drift         []appconfig.Drift `json:"drift,omitempty"`
}

func placeOf(d store.ConfigDelivery) Place {
	return Place{Project: d.Project, Service: d.Service, Environment: d.Environment, Zone: d.Zone}
}

func deliveredOf(d store.ConfigDelivery) (Delivered, error) {
	out := Delivered{Place: placeOf(d), State: d.State, Result: d.Result, Hash: d.Hash, DeliveredHash: d.DeliveredHash, DeliveredAt: d.DeliveredAt, ObservedAt: d.ObservedAt}
	if err := json.Unmarshal([]byte(d.Spec), &out.Spec); err != nil {
		return out, err
	}
	out.Channel = "manual"
	if out.Spec.Runtime == RuntimeKubernetes && d.Target != "" {
		out.Channel = "runner"
	}
	out.Behind = d.DeliveredHash != d.Hash && out.Channel == "runner"
	if out.Channel == "runner" && d.ObservedAt > 0 && d.Observed != "" {
		var want, seen struct {
			Texts map[string]string `json:"texts"`
		}
		_ = json.Unmarshal([]byte(d.Desired), &want)
		_ = json.Unmarshal([]byte(d.Observed), &seen)
		if d.State == "done" && d.DeliveredHash == d.Hash {
			out.Drift = hideSecrets(appconfig.FindDrift(want.Texts, seen.Texts))
			out.Drifted = len(out.Drift) > 0
		}
	}
	return out, nil
}

// Drift values are shown, except those of a name that looks like a secret: a
// ConfigMap Launchway owns can be edited by anyone with access to the cluster.
func hideSecrets(ds []appconfig.Drift) []appconfig.Drift {
	for i := range ds {
		if appconfig.LooksSecret(ds[i].Name) {
			if ds[i].Held != "" {
				ds[i].Held = "(hidden)"
			}
			if ds[i].Observed != "" {
				ds[i].Observed = "(hidden)"
			}
		}
	}
	return ds
}

// Configure says how a place receives its static settings and makes the first
// delivery. Calling it again changes the way (the old one is replaced).
func (s *Service) Configure(ctx context.Context, who Actor, p Place, spec DeliverySpec) (*Delivered, error) {
	if err := p.check(true); err != nil {
		return nil, err
	}
	env := s.d.Environment(p.Environment)
	if !env.Known {
		return nil, invalid("%s is not an environment of this installation", p.Environment)
	}
	if err := spec.Check(p.Service); err != nil {
		return nil, err
	}
	if err := s.put(ctx, p, spec, env.Target); err != nil {
		return nil, err
	}
	return s.DeliveryOf(ctx, p)
}

func (s *Service) put(ctx context.Context, p Place, spec DeliverySpec, target string) error {
	vals, err := s.Static(ctx, p)
	if err != nil {
		return err
	}
	texts := vals.Texts()
	desired, _ := json.Marshal(map[string]any{"texts": texts, "reload_hash": appconfig.Hash(texts)})
	sb, _ := json.Marshal(spec)
	if spec.Runtime != RuntimeKubernetes {
		target = "" // no runner delivers to a machine or a function yet
	}
	return s.d.Store.PutDelivery(s.sc(), store.ConfigDelivery{Project: p.Project, Service: p.Service, Environment: p.Environment, Zone: p.Zone,
		Runtime: spec.Runtime, Target: target, Spec: string(sb), Desired: string(desired), Hash: appconfig.Hash(texts), UpdatedAt: s.now()})
}

// refreshAll recomputes what each configured delivery should hold. An empty
// service means every application of the Repository; an empty environment,
// every environment.
func (s *Service) refreshDeliveries(ctx context.Context, project, service, env string) error {
	ds, err := s.d.Store.Deliveries(s.sc(), project, service)
	if err != nil {
		return err
	}
	for _, d := range ds {
		if env != "" && d.Environment != env {
			continue
		}
		var spec DeliverySpec
		if json.Unmarshal([]byte(d.Spec), &spec) != nil {
			continue
		}
		if err := s.put(ctx, placeOf(d), spec, s.d.Environment(d.Environment).Target); err != nil {
			return err
		}
	}
	return nil
}

// DeliveryOf returns the delivery of a place, or a not found error.
func (s *Service) DeliveryOf(ctx context.Context, p Place) (*Delivered, error) {
	d, err := s.d.Store.Delivery(s.sc(), p.Project, p.Service, p.Environment, p.Zone)
	if err != nil {
		return nil, notFound("%s is not configured for delivery in %s", p.Service, placeText(p.Environment, p.Zone))
	}
	out, err := deliveredOf(*d)
	return &out, err
}

// Deliveries lists the deliveries of an application, or of every application of
// a Repository when the service is empty.
func (s *Service) Deliveries(ctx context.Context, project, service string) ([]Delivered, error) {
	ds, err := s.d.Store.Deliveries(s.sc(), project, service)
	if err != nil {
		return nil, err
	}
	out := make([]Delivered, 0, len(ds))
	for _, d := range ds {
		v, err := deliveredOf(d)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// ---- what a runner does ----

// Job is a delivery handed to a runner: what to write where, and what to roll.
type Job struct {
	Place
	Spec  DeliverySpec      `json:"spec"`
	Texts map[string]string `json:"texts"`
	Hash  string            `json:"hash"`
	Until int64             `json:"until"`
}

// Take gives a deploy runner the next delivery for its targets.
func (s *Service) Take(ctx context.Context, targets []string) (*Job, error) {
	now := s.d.Now()
	d, err := s.d.Store.TakeDelivery(s.sc(), targets, now.UnixMilli(), now.Add(2*time.Minute).UnixMilli())
	if err != nil || d == nil {
		return nil, err
	}
	j := &Job{Place: placeOf(*d), Hash: d.Hash, Until: d.TakenUntil}
	_ = json.Unmarshal([]byte(d.Spec), &j.Spec)
	var want struct {
		Texts map[string]string `json:"texts"`
	}
	_ = json.Unmarshal([]byte(d.Desired), &want)
	j.Texts = want.Texts
	return j, nil
}

// Report is what a runner says after a delivery: whether it worked and what
// it found in the cluster.
type Report struct {
	Place
	Hash     string            `json:"hash"`
	OK       bool              `json:"ok"`
	Result   string            `json:"result,omitempty"`
	Observed map[string]string `json:"observed,omitempty"`
}

// Finish records a runner's report. A delivery that moved on meanwhile (its
// hash changed) is left pending, so the newer settings are delivered next.
func (s *Service) Finish(ctx context.Context, r Report) error {
	obs, _ := json.Marshal(map[string]any{"texts": r.Observed})
	oh := ""
	if r.Observed != nil {
		oh = appconfig.Hash(r.Observed)
	}
	err := s.d.Store.FinishDelivery(s.sc(), r.Project, r.Service, r.Environment, r.Zone, r.Hash, r.OK, clip(r.Result, 1000), string(obs), oh, s.now())
	return mapErr(err)
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ---- for places a runner does not reach ----

// Rendered is a file for a machine, and the step that puts it there.
type Rendered struct {
	Format string `json:"format"`
	Path   string `json:"path,omitempty"`
	Hash   string `json:"hash"`
	Body   string `json:"body"`
	// Step is a template of a step that fetches this file and reloads the
	// service: to adapt, not a promise that a runner does it for you.
	Step string `json:"step"`
}

// Render writes an application's static settings in a place as a file, with a
// step template for the runtime. It is how a virtual machine, a host built
// from an image or a function is given settings until a runner reaches it.
func (s *Service) Render(ctx context.Context, p Place, format string) (*Rendered, error) {
	vals, err := s.Static(ctx, p)
	if err != nil {
		return nil, err
	}
	path, runtime := "", ""
	if d, err := s.d.Store.Delivery(s.sc(), p.Project, p.Service, p.Environment, p.Zone); err == nil {
		var spec DeliverySpec
		_ = json.Unmarshal([]byte(d.Spec), &spec)
		runtime = spec.Runtime
		if spec.Host != nil {
			path = spec.Host.Path
			if format == "" {
				format = spec.Host.Format
			}
		}
	}
	if format == "" {
		format = appconfig.FormatEnv
	}
	body, err := appconfig.Render(vals, format)
	if err != nil {
		return nil, invalid("%v", err)
	}
	return &Rendered{Format: format, Path: path, Hash: appconfig.Hash(vals.Texts()), Body: string(body), Step: appconfig.StepTemplate(runtime, appconfig.StepInput{
		Project: p.Project, Service: p.Service, Environment: p.Environment, Zone: p.Zone, Format: format, Path: path})}, nil
}

var _ = fmt.Sprintf
