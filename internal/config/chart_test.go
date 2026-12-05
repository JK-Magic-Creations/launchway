package config

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	hsource "github.com/jk-magic-creations/launchway/internal/verify/source"
)

// renderChart renders the Helm chart with values and returns its ConfigMaps'
// files by ConfigMap name suffix (server, runner, deploy-runner).
func renderChart(t *testing.T, values string) map[string]string {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("needs helm")
	}
	vf := filepath.Join(t.TempDir(), "values.yaml")
	os.WriteFile(vf, []byte(values), 0o644)
	out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none", "-f", vf).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}
	files := map[string]string{}
	dec := yaml.NewDecoder(strings.NewReader(string(out)))
	for {
		var doc struct {
			Kind     string
			Metadata struct{ Name string }
			Data     map[string]string
		}
		if err := dec.Decode(&doc); err != nil {
			break
		}
		if doc.Kind == "ConfigMap" {
			for _, v := range doc.Data {
				files[strings.TrimPrefix(doc.Metadata.Name, "t-launchway-")] = v
			}
		}
	}
	return files
}

func loadFile(t *testing.T, body string, runner bool) error {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte(body), 0o644)
	if runner {
		_, err := LoadRunner(p)
		return err
	}
	_, err := Load(p)
	return err
}

// With the chart's default values, the configuration has none of the
// delivery settings (so a release that does not know them can read it);
// with them set, every rendered file loads.
func TestChartDeliverySettings(t *testing.T) {
	def := renderChart(t, "postgresql: { enabled: true }\n")
	for _, key := range []string{"environments", "runner_pools", "deploy:"} {
		for name, f := range def {
			if strings.Contains(f, key) {
				t.Errorf("the default %s configuration has %s:\n%s", name, key, f)
			}
		}
	}
	files := renderChart(t, `postgresql: { enabled: true }
delivery:
  environments:
    - { name: prod, target: cluster-a, projects: [shop] }
  deployRunner:
    enabled: true
    target: cluster-a
    applications: [ { projects: [shop], names: [shop] } ]
    rolloutNamespaces: [shop]
    repos:
      gitops:
        url: http://git.example/gitops.git
        paths: [ { projects: [shop], files: ["apps/shop/**"] } ]
`)
	t.Setenv("LAUNCHWAY_DEPLOY_POOL_TOKEN", strings.Repeat("x", 48))
	if err := loadFile(t, files["server"], false); err != nil {
		t.Fatalf("server: %v\n%s", err, files["server"])
	}
	c, _ := Load(writeTemp(t, files["server"]))
	if pools, err := c.Pools("shared"); err != nil || len(pools) != 1 || pools[0].Name != "deploy-cluster-a" {
		t.Fatalf("pools: %+v %v", pools, err)
	}
	if err := loadFile(t, files["deploy-runner"], true); err != nil {
		t.Fatalf("deploy runner: %v\n%s", err, files["deploy-runner"])
	}
	if err := loadFile(t, files["runner"], true); err != nil {
		t.Fatalf("runner: %v", err)
	}
}

// delivery.deployRunner.accept reaches the deploy runner's file, loads, and
// is absent when unset (a release before it reads the file unchanged).
func TestChartDeployRunnerAccept(t *testing.T) {
	const base = `postgresql: { enabled: true }
delivery:
  environments:
    - { name: dev, target: cluster-a, projects: [shop] }
  deployRunner:
    enabled: true
    target: cluster-a
    applications: [ { projects: [shop], names: [shop] } ]
    repos:
      gitops:
        url: http://git.example/gitops.git
        paths: [ { projects: [shop], files: ["apps/shop/**"] } ]
`
	if f := renderChart(t, base)["deploy-runner"]; strings.Contains(f, "accept:") {
		t.Errorf("accept is written when unset:\n%s", f)
	}
	f := renderChart(t, base+"    accept: { projects: [shop], environments: [dev], executors: [deploy] }\n")["deploy-runner"]
	if !strings.Contains(f, "accept:") {
		t.Fatalf("accept missing:\n%s", f)
	}
	if err := loadFile(t, f, true); err != nil {
		t.Fatalf("deploy runner with accept: %v\n%s", err, f)
	}
	c, err := LoadRunner(writeTemp(t, f))
	if err != nil || len(c.Accept.Projects) != 1 || c.Accept.Environments[0] != "dev" {
		t.Fatalf("accept not loaded: %v %+v", err, c)
	}
}

func writeTemp(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte(body), 0o644)
	return p
}

// Rollout control in the chart: nothing by default (no status patch right,
// no policy, and no new setting in any configuration file); with
// rbac.controlRollouts, a status-only patch right on exactly the named
// rollouts, and the admission policy holding the patch to the fields that
// promote, abort and retry set.
func TestChartRolloutControl(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("needs helm")
	}
	render := func(values string) string {
		vf := filepath.Join(t.TempDir(), "values.yaml")
		os.WriteFile(vf, []byte(values), 0o644)
		out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none", "-f", vf).CombinedOutput()
		if err != nil {
			t.Fatalf("helm template: %v\n%s", err, out)
		}
		return string(out)
	}
	base := `postgresql: { enabled: true }
delivery:
  environments:
    - { name: prod, target: cluster-a, projects: [shop] }
  deployRunner:
    enabled: true
    target: cluster-a
    applications: [ { projects: [shop], names: [shop] } ]
    rolloutNamespaces: [shop]
    repos:
      gitops:
        url: http://git.example/gitops.git
        paths: [ { projects: [shop], files: ["apps/shop/**"] } ]
`
	for _, out := range []string{render("postgresql: { enabled: true }\n"), render(base)} {
		if strings.Contains(out, "rollouts/status") || strings.Contains(out, "protected") {
			t.Fatalf("rendered rollout control without being asked:\n%s", out)
		}
	}
	out := render(base + "    rbac: { controlRollouts: { shop: [shop] } }\n")
	if !strings.Contains(out, "resources: [rollouts/status]\n    resourceNames: [\"shop\"]\n    verbs: [patch]") {
		t.Fatalf("no status patch right:\n%s", out)
	}
	for _, field := range []string{"stableRS", "currentPodHash", "canary", "phase"} {
		if !strings.Contains(out, "object.status."+field+" == oldObject.status."+field) {
			t.Errorf("the policy does not hold status.%s", field)
		}
	}
	for _, field := range []string{"pauseConditions", "promoteFull", "abort =="} {
		if strings.Contains(out, "object.status."+field+" ==") {
			t.Errorf("the policy holds status.%s, which commands set", field)
		}
	}
	vf := filepath.Join(t.TempDir(), "values.yaml")
	os.WriteFile(vf, []byte(base+"    rbac: { controlRollouts: { other: [x] } }\n"), 0o644)
	if out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none", "-f", vf).CombinedOutput(); err == nil ||
		!strings.Contains(string(out), "not in delivery.deployRunner.rolloutNamespaces") {
		t.Fatalf("a namespace outside rolloutNamespaces: %v %s", err, out)
	}
}

// Image steps in the chart: nothing in any configuration file by default (so
// the release before can read it); with builders set, the runners' file has
// an images section that loads, the TLS and signing Secrets are mounted, and
// a TCP builder without a TLS Secret is refused.
func TestChartImageSettings(t *testing.T) {
	for name, f := range renderChart(t, "postgresql: { enabled: true }\n") {
		if strings.Contains(f, "images:") {
			t.Errorf("the default %s configuration has images:\n%s", name, f)
		}
	}
	values := `postgresql: { enabled: true }
runner:
  secretStores:
    vault: { type: vault, address: https://vault.example:8200, role: launchway }
  images:
    builders:
      - { name: shared, address: tcp://buildkitd.launchway-build.svc:1234, serverName: buildkitd.launchway-build.svc, platforms: [linux/amd64], projects: [shop] }
    tlsSecret: buildkit-client
    registries:
      harbor:
        host: harbor.example.com
        credentials: { username: robot$ci, password: { store: vault, key: ci/harbor, field: password } }
        pullCredentials: { usernameFrom: { store: vault, key: ci/harbor-ro, field: user }, password: { store: vault, key: ci/harbor-ro, field: password } }
        pullProjects: [shop]
        push: [ { projects: [shop], repositories: ["team/**"] } ]
    signingSecret: launchway-cosign
    scanner: { dbRepository: harbor.example.com/mirror/trivy-db }
    maxImageMiB: 4096
`
	files := renderChart(t, values)
	c, err := LoadRunner(writeTemp(t, files["runner"]))
	if err != nil {
		t.Fatalf("runner: %v\n%s", err, files["runner"])
	}
	im := c.Images
	if im == nil || len(im.Builders) != 1 || im.Builders[0].CAFile != "/var/run/launchway/buildkit/ca.crt" ||
		im.Builders[0].ServerName != "buildkitd.launchway-build.svc" || im.Registries["harbor"].PullCredentials.UsernameFrom.Key != "ci/harbor-ro" ||
		!im.Registries["harbor"].MayPush("shop", "team/shop") || im.Registries["harbor"].MayPull("other") || im.Signing.KeyFile != "/var/run/launchway/signing/cosign.key" ||
		im.Scanner.DBRepository != "harbor.example.com/mirror/trivy-db" || im.MaxImageMiB != 4096 {
		t.Fatalf("images: %+v", im)
	}
	out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none", "-f", writeTemp(t, values)).CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"secretName: buildkit-client", "mountPath: /var/run/launchway/buildkit", "secretName: launchway-cosign"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("the runner Deployment has no %q", want)
		}
	}
	bad := strings.Replace(values, "    tlsSecret: buildkit-client\n", "", 1)
	if out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none", "-f", writeTemp(t, bad)).CombinedOutput(); err == nil ||
		!strings.Contains(string(out), "needs mutual TLS") {
		t.Fatalf("a TCP builder without TLS: %v %s", err, out)
	}
}

// Policies in the chart: the default render writes no new key (so the
// version before can read it), and set values render to a file that loads,
// with the policies checked.
func TestChartPolicySettings(t *testing.T) {
	def := renderChart(t, "postgresql: { enabled: true }\n")
	for name, f := range def {
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(f), &doc); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"policy", "policies"} {
			if _, ok := doc[key]; ok {
				t.Errorf("the default %s configuration has %s:\n%s", name, key, f)
			}
		}
	}
	files := renderChart(t, `postgresql: { enabled: true }
config:
  extraConfig:
    libraries: [ { name: org-policies, repo: "https://git.example.com/org/policies.git" } ]
  policy:
    waivers: { allow: operator, maxDays: 14 }
    sources:
      - { name: org, library: org-policies, version: v3, staleAfter: 2h }
    policies:
      - name: prod-evidence
        mode: enforce
        scope: { environments: [prod] }
        rules: { tests: { min: 1 } }
`)
	p := writeTemp(t, files["server"])
	c, err := Load(p)
	if err != nil {
		t.Fatalf("%v\n%s", err, files["server"])
	}
	o, err := c.PolicyOptions()
	if err != nil || len(o.Inline) != 1 || len(o.Sources) != 1 || o.Sources[0].StaleAfter.String() != "2h0m0s" || o.MaxWaiverDays != 14 {
		t.Fatalf("%+v %v", o, err)
	}
	if r, _ := c.WaiverRole(); r.String() != "operator" {
		t.Fatal(r)
	}
}

// The database store (schema 17). The chart's default render writes none
// of its settings, so a server of the release before reads the file: with
// nothing set, the store is chosen by the engine. Set, they load.
func TestChartDatabaseStoreSettings(t *testing.T) {
	// With the bundled database the chart writes ONE setting, the artifact cap derived from the
	// volume (at least 1 under the 1Gi default); with a database of your own it writes none.
	for _, values := range []string{"postgresql: { enabled: true }\n", "database: { url: \"postgres://u@db/launchway\" }\n"} {
		def := strings.ReplaceAll(renderChart(t, values)["server"], "artifacts:\n  database:\n    max_blob_mib: 512\n    max_total_gib: 1\n", "")
		if strings.Contains(values, "postgresql") && def == renderChart(t, values)["server"] {
			t.Errorf("the bundled database's default configuration has no derived artifact cap:\n%s", def)
		}
		for _, key := range []string{"database:", "max_total_gib", "max_blob_mib", "store:", "artifacts:"} {
			if strings.Contains(def, "  "+key) || strings.Contains(def, "\n"+key) {
				t.Errorf("the default server configuration (%s) has %s:\n%s", strings.TrimSpace(values), key, def)
			}
		}
	}
	srv := renderChart(t, `postgresql: { enabled: true, persistence: { size: 100Gi } }
config:
  artifacts:
    store: database
    database: { maxTotalGiB: 20, maxBlobMiB: 1024 }
`)["server"]
	c, err := Load(writeTemp(t, srv))
	if err != nil {
		t.Fatalf("server: %v\n%s", err, srv)
	}
	o, err := c.ArtifactLimits()
	if err != nil || o.Choice != engine.StoreDatabase || o.DatabaseLimits.MaxBytes != 20<<30 || o.DatabaseLimits.MaxObjectBytes != 1<<30 {
		t.Fatalf("rendered: %+v %v\n%s", o, err, srv)
	}
	// The limits alone, store unset: allowed (they apply when the database is chosen).
	srv = renderChart(t, "postgresql: { enabled: true, persistence: { size: 8Gi } }\nconfig: { artifacts: { database: { maxTotalGiB: 5 } } }\n")["server"]
	if c, err = Load(writeTemp(t, srv)); err != nil {
		t.Fatalf("server: %v\n%s", err, srv)
	}
	if o, err := c.ArtifactLimits(); err != nil || o.Choice != engine.StoreAuto || o.DatabaseLimits.MaxBytes != 5<<30 {
		t.Fatalf("limits alone: %+v %v", o, err)
	}
}

// Test attachments, coverage and HTML reports in the chart: nothing in the
// server's file by default (so the release before can read it); with the
// values set, a reports section that loads.
func TestChartReportSettings(t *testing.T) {
	def := renderChart(t, "postgresql: { enabled: true }\n")
	var top map[string]any
	if err := yaml.Unmarshal([]byte(def["server"]), &top); err != nil {
		t.Fatal(err)
	}
	if _, ok := top["reports"]; ok {
		t.Fatalf("the default server configuration has reports:\n%s", def["server"])
	}
	files := renderChart(t, `postgresql: { enabled: true }
config:
  reports:
    maxAttachmentFiles: 500
    maxHtmlMiB: 64
    maxCoverageFilesPerRun: 1000
    origin: https://reports.ci.example.com
`)
	c, err := Load(writeTemp(t, files["server"]))
	if err != nil {
		t.Fatalf("server: %v\n%s", err, files["server"])
	}
	o, err := c.ReportOptions()
	if err != nil || o.AttachmentFiles != 500 || o.HTMLBytes != 64<<20 || o.CoverageFilesPerRun != 1000 || o.HTMLFiles != 0 {
		t.Fatalf("options %+v %v", o, err)
	}
	if origin, err := c.ReportsOrigin(); err != nil || origin != "https://reports.ci.example.com" {
		t.Fatalf("origin %q %v", origin, err)
	}
	if out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none", "-f",
		writeTemp(t, "postgresql: { enabled: true }\nconfig: { extraConfig: { reports: { origin: x } } }\n")).CombinedOutput(); err == nil ||
		!strings.Contains(string(out), "use config.reports") {
		t.Fatalf("reports in extraConfig: %v %s", err, out)
	}
}

func TestReportsOrigin(t *testing.T) {
	for in, want := range map[string]string{
		"":                                "",
		"https://reports.example.com":     "https://reports.example.com",
		"https://reports.example.com/":    "https://reports.example.com",
		"http://reports.example.com:8080": "http://reports.example.com:8080",
	} {
		c := &Config{Reports: ServerReportsConfig{Origin: in}}
		if got, err := c.ReportsOrigin(); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"reports.example.com", "ftp://x", "https://x/path", "https://user@x", "https://x?q=1"} {
		c := &Config{Reports: ServerReportsConfig{Origin: bad}}
		if _, err := c.ReportsOrigin(); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	c := &Config{Reports: ServerReportsConfig{MaxAttachmentFiles: -1}}
	if _, err := c.ReportOptions(); err == nil {
		t.Error("a negative limit was accepted")
	}
}

// The MCP endpoint in the chart: nothing in any configuration file by
// default (so the release before can read it, and the endpoint is on), and
// with values set, a file the server loads with them.
func TestChartMCPSettings(t *testing.T) {
	def := renderChart(t, "postgresql: { enabled: true }\n")
	for name, f := range def {
		if strings.Contains(f, "mcp") {
			t.Errorf("the default %s configuration has mcp:\n%s", name, f)
		}
	}
	if c, err := Load(writeTemp(t, def["server"])); err != nil || !c.MCP.On() {
		t.Fatalf("the endpoint is not on by default: %v", err)
	}
	files := renderChart(t, `postgresql: { enabled: true }
config:
  mcp:
    enabled: false
    allowedOrigins: [https://tools.example.com]
    requestsPerMinute: 60
    concurrent: 2
    total: 16
`)
	c, err := Load(writeTemp(t, files["server"]))
	if err != nil {
		t.Fatalf("server: %v\n%s", err, files["server"])
	}
	if c.MCP.On() || c.MCP.RequestsPerMinute != 60 || c.MCP.Concurrent != 2 || c.MCP.Total != 16 || len(c.MCP.AllowedOrigins) != 1 {
		t.Fatalf("mcp: %+v", c.MCP)
	}
}

// The default render, with either way of reaching PostgreSQL, writes none
// of the keys that policy gates (16), the database store (17), reports
// (18), the MCP endpoint, verification (19) and runner identities and
// pools (20, 21) brought, in any configuration file, so a
// server of the release before them reads it.
func TestChartDefaultWritesNoNewKeys(t *testing.T) {
	for _, values := range []string{"postgresql: { enabled: true }\n", "database: { url: \"postgres://u@db/launchway\" }\n"} {
		for name, f := range renderChart(t, values) {
			var doc map[string]any
			if err := yaml.Unmarshal([]byte(f), &doc); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"policy", "policies", "reports", "mcp", "verification", "health_sources", "ai", "runner_pools", "runner_admin", "labels", "accept"} {
				if _, ok := doc[key]; ok {
					t.Errorf("the default %s configuration (%s) has %s:\n%s", name, strings.TrimSpace(values), key, f)
				}
			}
			if a, ok := doc["artifacts"].(map[string]any); ok {
				for _, key := range []string{"store", "database"} {
					// The bundled database's derived cap (and, on a small volume, the largest file that fits under it) are the allowed settings.
					if d, isMap := a[key].(map[string]any); key == "database" && isMap && len(d) <= 2 && d["max_total_gib"] != nil && strings.Contains(values, "postgresql") {
						continue
					}
					if _, ok := a[key]; ok {
						t.Errorf("the default %s configuration (%s) has artifacts.%s:\n%s", name, strings.TrimSpace(values), key, f)
					}
				}
			}
		}
	}
}

// chartVerificationAI sets health sources, the model registry and the
// runners' ai switches, as values.yaml's examples do.
const chartVerificationAI = `postgresql: { enabled: true }
runner:
  ai: true
  secretStores:
    vault: { type: vault, address: https://vault.example:8200, role: launchway }
ai:
  models:
    - name: local
      provider: openai
      endpoint: http://ollama.ai.svc:11434/v1
      model: "qwen3:8b"
      projects: ["*"]
      schema_mode: json_object
    - name: claude
      provider: anthropic
      model: claude-sonnet-5-5
      key: { store: vault, key: ai/anthropic, field: key }
      projects: [shop]
      max_tokens: 8192
      tokens_per_day: 2000000
  serverSecretStores:
    vault: { type: vault, address: https://vault.example:8200, role: launchway-server }
delivery:
  environments:
    - { name: prod, target: cluster-a, projects: [shop] }
  verification:
    sources:
      - name: prometheus
        type: prometheus
        url: http://prometheus-operated.monitoring.svc:9090
        projects: ["*"]
      - name: loki
        type: loki
        url: http://loki-gateway.monitoring.svc
        projects: [shop]
        headers: { X-Scope-OrgID: cluster-a }
        limits: { maxLines: 2000 }
      - name: clickhouse
        type: clickhouse
        url: http://clickhouse.analytics.svc:8123
        projects: [shop]
        auth: { user: launchway, secret: { store: vault, key: ci/clickhouse, field: password } }
        timeout: 20s
        caFile: /etc/launchway-ca/ca.crt
        statements:
          checkout_errors:
            kind: metric
            sql: >-
              SELECT toStartOfMinute(ts) AS t, countIf(status >= 500) / count() AS value
              FROM requests WHERE service = {service:String}
              AND ts BETWEEN {start:DateTime64(3)} AND {end:DateTime64(3)} GROUP BY t ORDER BY t
            params: { service: String }
  deployRunner:
    enabled: true
    ai: true
    target: cluster-a
    applications: [ { projects: [shop], names: [shop] } ]
    rolloutNamespaces: [shop]
    secretStores:
      vault: { type: vault, address: https://vault.example:8200, role: launchway-deploy }
    repos:
      gitops:
        url: http://git.example/gitops.git
        paths: [ { projects: [shop], files: ["apps/shop/**"] } ]
`

// Health sources and models in the chart: nothing in any configuration file
// by default, nor with delivery set but these left out (so the release
// before can read it); with them set, the servers get the names and the
// registry, the deploy runner the sources' connections, and every file
// loads.
func TestChartVerificationAndAI(t *testing.T) {
	plain := `postgresql: { enabled: true }
delivery:
  environments:
    - { name: prod, target: cluster-a, projects: [shop] }
  deployRunner:
    enabled: true
    target: cluster-a
    applications: [ { projects: [shop], names: [shop] } ]
    rolloutNamespaces: [shop]
    repos:
      gitops:
        url: http://git.example/gitops.git
        paths: [ { projects: [shop], files: ["apps/shop/**"] } ]
`
	for _, values := range []string{"postgresql: { enabled: true }\n", plain} {
		for name, f := range renderChart(t, values) {
			for _, key := range []string{"verification", "health_sources", "ai:", "models"} {
				if strings.Contains(f, key) {
					t.Errorf("the default %s configuration has %s:\n%s", name, key, f)
				}
			}
		}
	}

	files := renderChart(t, chartVerificationAI)
	t.Setenv("LAUNCHWAY_DEPLOY_POOL_TOKEN", strings.Repeat("x", 48))
	c, err := Load(writeTemp(t, files["server"]))
	if err != nil {
		t.Fatalf("server: %v\n%s", err, files["server"])
	}
	hs := c.EngineHealthSources()
	if len(hs) != 3 || hs[0].Name != "prometheus" || hs[1].Type != "loki" || hs[2].Name != "clickhouse" || hs[2].Projects[0] != "shop" {
		t.Fatalf("verification.sources: %+v", hs)
	}
	reg, err := c.Models()
	if err != nil || reg == nil {
		t.Fatalf("models: %v", err)
	}
	if m, ok := reg.Get("claude"); !ok || m.Key == nil || m.Key.Key != "ai/anthropic" || m.MaxTokens != 8192 || m.TokensPerDay != 2000000 {
		t.Fatalf("claude: %+v", m)
	}
	if m, ok := reg.Get("local"); !ok || m.Endpoint != "http://ollama.ai.svc:11434/v1" || m.SchemaMode != "json_object" {
		t.Fatalf("local: %+v", m)
	}
	if _, ok := c.AI.Secrets["vault"]; !ok {
		t.Fatalf("ai.secrets: %+v", c.AI.Secrets)
	}
	if strings.Contains(files["server"], "url:") || strings.Contains(files["server"], "ci/clickhouse") {
		t.Fatalf("the servers' file has a source's connection:\n%s", files["server"])
	}

	d, err := LoadRunner(writeTemp(t, files["deploy-runner"]))
	if err != nil {
		t.Fatalf("deploy runner: %v\n%s", err, files["deploy-runner"])
	}
	if !d.AIEnabled() || len(d.HealthSources) != 3 {
		t.Fatalf("deploy runner: ai %v, %d health sources", d.AIEnabled(), len(d.HealthSources))
	}
	ch := d.HealthSources["clickhouse"]
	if ch.Type != "clickhouse" || ch.URL != "http://clickhouse.analytics.svc:8123" || ch.Auth == nil || ch.Auth.User != "launchway" ||
		ch.Auth.Secret.Store != "vault" || ch.Auth.Secret.Field != "password" || ch.Timeout != "20s" || ch.CAFile != "/etc/launchway-ca/ca.crt" ||
		ch.Statements["checkout_errors"].Params["service"] != "String" || !strings.Contains(ch.Statements["checkout_errors"].SQL, "{start:DateTime64(3)}") {
		t.Fatalf("clickhouse: %+v", ch)
	}
	if l := d.HealthSources["loki"]; l.Headers["X-Scope-OrgID"] != "cluster-a" || l.Limits.MaxLines != 2000 {
		t.Fatalf("loki: %+v", l)
	}
	ch.CAFile = "" // the file is mounted in the pod, not here
	d.HealthSources["clickhouse"] = ch
	lookup := func(context.Context, string, pipeline.SecretRef) (string, error) { return "", nil }
	if _, err := hsource.Open(d.HealthSources, lookup); err != nil {
		t.Fatalf("the deploy runner's health sources do not open: %v", err)
	}

	r, err := LoadRunner(writeTemp(t, files["runner"]))
	if err != nil {
		t.Fatalf("runner: %v\n%s", err, files["runner"])
	}
	if !r.AIEnabled() || len(r.HealthSources) != 0 {
		t.Fatalf("runner: ai %v, health sources %v", r.AIEnabled(), r.HealthSources)
	}
}

// The chart refuses health source and model values that cannot work.
func TestChartVerificationAIRefused(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("needs helm")
	}
	for _, tc := range []struct{ name, from, to, want string }{
		{"sources without a deploy runner", "    enabled: true\n    ai: true\n", "    enabled: false\n",
			"health sources are read by the deploy runner; enable delivery.deployRunner"},
		{"a source named twice", "      - name: loki\n", "      - name: prometheus\n", "prometheus is listed twice"},
		{"a source without projects", "        projects: [\"*\"]\n", "        projects: []\n", "/delivery/verification/sources/0/projects"},
		{"a source secret in an unknown store", "secret: { store: vault, key: ci/clickhouse", "secret: { store: other, key: ci/clickhouse",
			`auth.secret.store "other" is not in delivery.deployRunner.secretStores`},
		{"an unknown source type", "        type: loki\n", "        type: mysql\n", "/delivery/verification/sources/1/type"},
		{"a model with an unknown provider", "      provider: openai\n", "      provider: other\n", "/ai/models/0/provider"},
		{"an openai model without an endpoint", "      endpoint: http://ollama.ai.svc:11434/v1\n", "", "endpoint is required for provider openai"},
		{"a hosted model without a key", "      key: { store: vault, key: ai/anthropic, field: key }\n", "", "key is required for the hosted API"},
		{"a model named twice", "    - name: claude\n", "    - name: local\n", "local is listed twice"},
		{"verification in extraConfig", "postgresql: { enabled: true }\n", "postgresql: { enabled: true }\nconfig: { extraConfig: { verification: {} } }\n",
			"config.extraConfig.verification is not allowed"},
	} {
		values := strings.Replace(chartVerificationAI, tc.from, tc.to, 1)
		if values == chartVerificationAI {
			t.Fatalf("%s: the values did not change", tc.name)
		}
		out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none", "-f", writeTemp(t, values)).CombinedOutput()
		if err == nil || !strings.Contains(string(out), tc.want) {
			t.Errorf("%s: %v %s", tc.name, err, out)
		}
	}
	noModels := `postgresql: { enabled: true }
runner: { ai: true }
`
	if out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none", "-f", writeTemp(t, noModels)).CombinedOutput(); err == nil ||
		!strings.Contains(string(out), "runner.ai is true, but ai.models is empty") {
		t.Errorf("runner.ai without models: %v %s", err, out)
	}
}

// Runner identities and pools in the chart: nothing new in any file by
// default; when set, the server's runner_pools and runner_admin, and the
// runners' labels and accept:, all of which load, and runner pods that
// enrol with a join token from a Secret instead of the shared token.
func TestChartRunnerIdentitySettings(t *testing.T) {
	def := renderChart(t, "postgresql: { enabled: true }\n")
	for _, key := range []string{"runner_pools", "runner_admin", "labels:", "accept:", "require_identity"} {
		for name, f := range def {
			if strings.Contains(f, key) {
				t.Errorf("the default %s configuration has %s:\n%s", name, key, f)
			}
		}
	}
	files := renderChart(t, `postgresql: { enabled: true }
config:
  runnerAdmin: operator
  runnerPools:
    - { name: web, kind: build, projects: ["web-*"] }
runner:
  labels: [arm64]
  accept: { projects: ["web-*"], pull_requests: false, max_timeout: 2h }
  join: { existingSecret: lw-join }
`)
	c, err := Load(writeTemp(t, files["server"]))
	if err != nil {
		t.Fatalf("server: %v\n%s", err, files["server"])
	}
	if pools, err := c.Pools("shared"); err != nil || len(pools) != 1 || pools[0].Kind != "build" || c.RunnerAdmin != "operator" {
		t.Fatalf("%+v %v", pools, err)
	}
	f, err := LoadRunner(writeTemp(t, files["runner"]))
	if err != nil || f.Labels[0] != "arm64" || f.Accept == nil || f.Accept.Projects[0] != "web-*" {
		t.Fatalf("runner: %+v %v\n%s", f, err, files["runner"])
	}
	vf := filepath.Join(t.TempDir(), "values.yaml")
	os.WriteFile(vf, []byte("postgresql: { enabled: true }\nrunner: { join: { existingSecret: lw-join } }\n"), 0o644)
	out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none", "-f", vf).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "LAUNCHWAY_JOIN") || strings.Contains(string(out), "name: LAUNCHWAY_RUNNER_TOKEN\n              valueFrom:\n                secretKeyRef:\n                  name: lw-join") {
		t.Fatalf("join: %v", err)
	}
}

// Since schema 23 the file is bootstrap only: the chart's default render
// holds nothing an administrator manages (those settings are imported into
// the database once and ignored after), only what a server needs before it
// can read the database.
func TestChartDefaultWritesBootstrapKeysOnly(t *testing.T) {
	bootstrap := map[string]bool{"encryption": true, "listen": true, "data": true, "database": true, "database_wait": true, "user": true, "server": true, "auth": true, "runner": true}
	for _, values := range []string{"postgresql: { enabled: true }\n", "database: { url: \"postgres://u@db/launchway\" }\n"} {
		f := renderChart(t, values)["server"]
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(f), &doc); err != nil {
			t.Fatal(err)
		}
		for key := range doc {
			if key == "artifacts" && strings.Contains(values, "postgresql") {
				continue // the cap derived from the bundled database's volume, imported once
			}
			if !bootstrap[key] {
				t.Errorf("the default server configuration (%s) has %s, which is kept in the database since schema 23:\n%s", strings.TrimSpace(values), key, f)
			}
		}
	}
	// What the values do set is still written, to be imported once.
	f := renderChart(t, "postgresql: { enabled: true }\nconfig:\n  projects:\n    - { name: shop, repo: https://git.example.test/shop.git }\n")["server"]
	if !strings.Contains(f, "name: shop") {
		t.Errorf("a project in the values is not in the file the first server imports:\n%s", f)
	}
}

// helmDocs renders the chart and returns its manifests by "Kind/name".
func helmDocs(t *testing.T, args ...string) map[string]string {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("needs helm")
	}
	out, err := exec.Command("helm", append([]string{"template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com", "--set", "config.extraConfig.auth.mode=none"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}
	docs := map[string]string{}
	for _, d := range strings.Split(string(out), "\n---\n") {
		var m struct {
			Kind     string
			Metadata struct{ Name string }
		}
		if yaml.Unmarshal([]byte(d), &m) == nil && m.Kind != "" {
			docs[m.Kind+"/"+m.Metadata.Name] = d
		}
	}
	return docs
}

// With a migration Secret the owner's credential is read by the hook Job that runs `launchway migrate`, and by nothing else:
// the servers are told not to migrate and do not mount it. Without it nothing changes: no Job, and the servers migrate.
func TestChartMigratesWithAJobAndServesWithoutTheOwnerSecret(t *testing.T) {
	with := helmDocs(t, "--set", "database.existingSecret=app-db", "--set", "database.migration.existingSecret=owner-db")
	job := with["Job/t-launchway-migrate"]
	if job == "" {
		t.Fatalf("no migration Job rendered")
	}
	for _, want := range []string{"owner-db", "LAUNCHWAY_MIGRATION_DATABASE", `args: ["migrate"`, `"helm.sh/hook": pre-install,pre-upgrade`} {
		if !strings.Contains(job, want) {
			t.Errorf("the Job lacks %q:\n%s", want, job)
		}
	}
	if strings.Contains(job, "app-db") {
		t.Errorf("the Job holds the application's Secret:\n%s", job)
	}
	for name, doc := range with {
		if strings.Contains(doc, "owner-db") && name != "Job/t-launchway-migrate" {
			t.Errorf("%s mentions the owner's Secret", name)
		}
	}
	server := with["Deployment/t-launchway-server"]
	if server == "" || strings.Contains(server, "owner-db") || strings.Contains(server, "LAUNCHWAY_MIGRATION_DATABASE") {
		t.Errorf("the servers' Deployment holds the owner's credential, or is missing:\n%s", server)
	}
	if cm := with["ConfigMap/t-launchway-server"]; !strings.Contains(cm, "migrate: never") {
		t.Errorf("the servers' file does not say server.migrate: never:\n%s", cm)
	}

	without := helmDocs(t, "--set", "database.existingSecret=app-db")
	if _, ok := without["Job/t-launchway-migrate"]; ok {
		t.Error("a migration Job is rendered without a migration Secret")
	}
	if cm := without["ConfigMap/t-launchway-server"]; strings.Contains(cm, "migrate:") {
		t.Errorf("the servers' file changed without a migration Secret:\n%s", cm)
	}
}

// The bundled database does not exist when the hook runs, so a migration Secret with it is refused.
func TestChartRefusesAMigrationSecretWithTheBundledDatabase(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("needs helm")
	}
	out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com",
		"--set", "config.extraConfig.auth.mode=none", "--set", "database.migration.existingSecret=owner-db").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "database.migration.existingSecret needs your own database") {
		t.Fatalf("not refused: %v\n%s", err, out)
	}
}

// The owner's address must never reach the servers' ConfigMap through the free-form settings.
func TestChartRefusesTheOwnerURLInExtraConfig(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("needs helm")
	}
	out, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway", "--set", "externalURL=https://launchway.example.com",
		"--set", "config.extraConfig.auth.mode=none", "--set", "database.existingSecret=app-db",
		"--set", "config.extraConfig.database_migration_url=postgres://owner:pw@db/x").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "database.migration.existingSecret") || strings.Contains(string(out), "owner:pw") && !strings.Contains(string(out), "not allowed") {
		t.Fatalf("the owner's URL in extraConfig was not refused: %v\n%s", err, out)
	}
}
