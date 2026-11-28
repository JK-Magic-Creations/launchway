package config

import (
	"os/exec"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Station scaling in the charts: nothing by default; with runner.stationScaling the server's own
// autoscaler (its setting, a Role limited to the scale subresource of the named workloads, the
// service account token); with runner.queueScaling.keda an event-driven autoscaler's ScaledObject.
// Whatever scales the Stations owns the replica count, so the Deployment then does not write it.

func findDoc(docs []map[string]any, kind, nameSuffix string) map[string]any {
	for _, d := range docs {
		meta, _ := d["metadata"].(map[string]any)
		name, _ := meta["name"].(string)
		if d["kind"] == kind && strings.HasSuffix(name, nameSuffix) {
			return d
		}
	}
	return nil
}

func podAutomount(d map[string]any) any {
	spec := d["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	return spec["automountServiceAccountToken"]
}

// runnerEnv is the runner container's environment as name to value, or "from:fieldPath" for the downward API.
func runnerEnv(d map[string]any) map[string]string {
	spec := d["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	out := map[string]string{}
	for _, e := range spec["containers"].([]any)[0].(map[string]any)["env"].([]any) {
		m := e.(map[string]any)
		if v, ok := m["value"].(string); ok {
			out[m["name"].(string)] = v
		} else if vf, ok := m["valueFrom"].(map[string]any); ok && vf["fieldRef"] != nil {
			out[m["name"].(string)] = "from:" + vf["fieldRef"].(map[string]any)["fieldPath"].(string)
		}
	}
	return out
}

func hasReplicas(d map[string]any) bool {
	_, ok := d["spec"].(map[string]any)["replicas"]
	return ok
}

func TestChartStationScalingOffByDefault(t *testing.T) {
	docs := helmTemplate(t, mainChart, "ci", "postgresql: { enabled: true }\n")
	if findDoc(docs, "ScaledObject", "") != nil || findDoc(docs, "Role", "-station-scaling") != nil || findDoc(docs, "RoleBinding", "-station-scaling") != nil {
		t.Fatal("the default render has scaling objects")
	}
	if got := podAutomount(findDoc(docs, "Deployment", "-server")); got != false {
		t.Fatalf("the server pods hold the service account token by default: %v", got)
	}
	if !hasReplicas(findDoc(docs, "Deployment", "-runner")) {
		t.Fatal("the Stations' Deployment has no replica count by default")
	}
	env := runnerEnv(findDoc(docs, "Deployment", "-runner"))
	if env["LAUNCHWAY_SHUTDOWN_GRACE"] != "3570s" {
		t.Fatalf("shutdown grace = %q, want the default 3600s pod grace less 30s", env["LAUNCHWAY_SHUTDOWN_GRACE"])
	}
	if env["LAUNCHWAY_POD_DELETION_COST"] != "" || findDoc(docs, "Role", "-pod-cost") != nil {
		t.Fatal("the Stations mark their pods without anything scaling them")
	}
	files := renderChart(t, "postgresql: { enabled: true }\n")
	if strings.Contains(files["server"], "station_scaling") {
		t.Fatal("the default server configuration names station_scaling")
	}
}

func TestChartStationScalingBuiltIn(t *testing.T) {
	const values = `postgresql: { enabled: true }
runner:
  stationScaling:
    enabled: true
    minReplicas: 3
    maxReplicas: 12
    extraPools:
      - { name: big, kind: StatefulSet, target: big-stations, minReplicas: 0, maxReplicas: 4 }
`
	docs := helmTemplate(t, mainChart, "ci", values)
	role := findDoc(docs, "Role", "-station-scaling")
	if role == nil || findDoc(docs, "RoleBinding", "-station-scaling") == nil {
		t.Fatal("no Role and RoleBinding")
	}
	rules := role["rules"].([]any)
	if len(rules) != 2 {
		t.Fatalf("rules = %v", rules)
	}
	want := map[string]string{"deployments/scale": "t-launchway-runner", "statefulsets/scale": "big-stations"}
	for _, r := range rules {
		rule := r.(map[string]any)
		res := rule["resources"].([]any)
		names := rule["resourceNames"].([]any)
		verbs := rule["verbs"].([]any)
		if len(res) != 1 || len(names) != 1 || len(verbs) != 2 || verbs[0] != "get" || verbs[1] != "update" || want[res[0].(string)] != names[0] {
			t.Fatalf("rule %v: want get and update on one named scale subresource", rule)
		}
	}
	if got := podAutomount(findDoc(docs, "Deployment", "-server")); got != true {
		t.Fatalf("the server pods need the service account token: %v", got)
	}
	if hasReplicas(findDoc(docs, "Deployment", "-runner")) {
		t.Fatal("the Stations' Deployment writes replicas although the autoscaler owns them")
	}
	env := runnerEnv(findDoc(docs, "Deployment", "-runner"))
	if env["LAUNCHWAY_POD_DELETION_COST"] != "true" || env["POD_NAME"] != "from:metadata.name" || env["POD_NAMESPACE"] != "from:metadata.namespace" {
		t.Fatalf("the Station cannot mark its own pod: %v", env)
	}
	pc := findDoc(docs, "Role", "-pod-cost")
	if pc == nil || findDoc(docs, "RoleBinding", "-pod-cost") == nil {
		t.Fatal("no Role for the pod deletion cost")
	}
	if r := pc["rules"].([]any); len(r) != 1 || len(r[0].(map[string]any)["verbs"].([]any)) != 1 || r[0].(map[string]any)["verbs"].([]any)[0] != "patch" {
		t.Fatalf("the pod-cost Role is more than patch on pods: %v", r)
	}
	files := renderChart(t, values)
	var cfg Config
	if err := yaml.Unmarshal([]byte(files["server"]), &cfg); err != nil {
		t.Fatal(err)
	}
	ss := cfg.StationScaling
	if !ss.Enabled || len(ss.Pools) != 2 || ss.Pools[0].Min != 3 || ss.Pools[0].Max != 12 || ss.Pools[1].Kind != "StatefulSet" || ss.Pools[1].Min != 0 {
		t.Fatalf("station_scaling = %+v", ss)
	}
	if err := ss.Check(); err != nil {
		t.Fatal(err)
	}
	if err := loadFile(t, files["server"], false); err != nil {
		t.Fatalf("the server cannot load its own configuration: %v", err)
	}
}

func TestChartQueueScalingKeda(t *testing.T) {
	const keda = `  queueScaling:
    keda:
      enabled: true
      pool: default
      minReplicas: 1
      maxReplicas: 30
      prometheus: { serverAddress: "http://prometheus.monitoring.svc:9090" }
`
	for _, c := range []struct{ chart, values, name string }{
		{mainChart, "postgresql: { enabled: true }\nrunner:\n" + keda, "-runner"},
		{runnerChart, "server: { url: https://launchway.example.com }\ntoken: { existingSecret: tok }\nrunner:\n" + keda, ""},
	} {
		docs := helmTemplate(t, c.chart, "ci", c.values)
		so := findDoc(docs, "ScaledObject", c.name)
		if so == nil || so["apiVersion"] != "keda.sh/v1alpha1" {
			t.Fatalf("%s: no ScaledObject: %v", c.chart, so)
		}
		spec := so["spec"].(map[string]any)
		if spec["minReplicaCount"] != 1 || spec["maxReplicaCount"] != 30 || spec["cooldownPeriod"] != 300 {
			t.Fatalf("%s: spec = %v", c.chart, spec)
		}
		q := spec["triggers"].([]any)[0].(map[string]any)["metadata"].(map[string]any)["query"].(string)
		if !strings.Contains(q, `launchway_queue_depth{pool="default"}`) {
			t.Fatalf("%s: query = %s", c.chart, q)
		}
		if hasReplicas(findDoc(docs, "Deployment", c.name)) {
			t.Fatalf("%s: the Deployment writes replicas", c.chart)
		}
		if findDoc(docs, "Role", "-pod-cost") == nil || runnerEnv(findDoc(docs, "Deployment", c.name))["LAUNCHWAY_POD_DELETION_COST"] != "true" {
			t.Fatalf("%s: busy Stations cannot protect their pods", c.chart)
		}
		if findDoc(docs, "HorizontalPodAutoscaler", "") != nil {
			t.Fatalf("%s: the chart also made an HPA", c.chart)
		}
	}
}

func TestChartScalingRefusals(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("needs helm")
	}
	for name, c := range map[string]struct{ chart, values, want string }{
		"two scalers":   {mainChart, "runner: { autoscaling: { enabled: true }, stationScaling: { enabled: true } }\n", "only one thing may set"},
		"no prometheus": {mainChart, "runner: { queueScaling: { keda: { enabled: true } } }\n", "prometheus.serverAddress is required"},
		"min over max":  {mainChart, "runner: { stationScaling: { enabled: true, minReplicas: 9, maxReplicas: 3 } }\n", "0 <= minReplicas <= maxReplicas"},
		"bad kind": {mainChart, "runner: { stationScaling: { enabled: true, extraPools: [ { name: x, kind: DaemonSet, target: y } ] } }\n",
			"kind is Deployment or StatefulSet"},
		"runner chart, no prometheus": {runnerChart, "server: { url: https://launchway.example.com }\ntoken: { existingSecret: tok }\nrunner: { queueScaling: { keda: { enabled: true } } }\n", "serverAddress is required"},
	} {
		args := []string{"template", "t", c.chart, "-f", writeTemp(t, c.values)}
		if c.chart == mainChart {
			args = append(args, "--set", "externalURL=https://launchway.example.com", "--set", "postgresql.enabled=true")
		}
		out, err := exec.Command("helm", args...).CombinedOutput()
		if err == nil || !strings.Contains(string(out), c.want) {
			t.Errorf("%s: err = %v, output %s", name, err, out)
		}
	}
}
