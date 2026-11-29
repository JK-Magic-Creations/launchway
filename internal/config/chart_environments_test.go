package config

import (
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// A rule of the deploy runner's applications or repository paths may name the
// environments it holds for. Both charts hand the rules to the runner's
// file as written, and the runner's file loads them.

const envRules = `
  applications: [ { projects: [shop], names: [shop-prod], environments: [shop-prod] }, { projects: [shop], names: [shop-sandbox] } ]
  rolloutNamespaces: [shop]
  repos:
    gitops:
      url: http://git.example/gitops.git
      paths:
        - { projects: [shop], files: ["shop-prod/**"], environments: [shop-prod] }
        - { projects: [shop], files: ["shop-sandbox/**"] }
`

func checkEnvironmentRules(t *testing.T, file string) {
	t.Helper()
	if !strings.Contains(file, "environments:") {
		t.Fatalf("the key is not in the deploy runner's file:\n%s", file)
	}
	c, err := LoadRunner(writeTemp(t, file))
	if err != nil {
		t.Fatalf("the file does not load: %v\n%s", err, file)
	}
	tg := c.Deploy.Targets["cluster-a"]
	if len(tg.Applications) != 2 || !reflect.DeepEqual(tg.Applications[0].Environments, []string{"shop-prod"}) || tg.Applications[1].Environments != nil {
		t.Errorf("applications: %+v", tg.Applications)
	}
	paths := c.Deploy.Repos["gitops"].Paths
	if len(paths) != 2 || !reflect.DeepEqual(paths[0].Environments, []string{"shop-prod"}) || paths[1].Environments != nil {
		t.Errorf("paths: %+v", paths)
	}
	if c.Deploy.Repos["gitops"].FileAllowedIn("shop", "shop-sandbox", "shop-prod/values.yaml") {
		t.Error("the loaded rule lets a sandbox step change a production file")
	}
}

func TestMainChartPassesEnvironmentRules(t *testing.T) {
	files := renderChart(t, `postgresql: { enabled: true }
delivery:
  environments:
    - { name: shop-prod, target: cluster-a, projects: [shop] }
  deployRunner:
    enabled: true
    target: cluster-a`+strings.ReplaceAll(envRules, "\n  ", "\n    "))
	checkEnvironmentRules(t, files["deploy-runner"])
}

func TestRunnerChartPassesEnvironmentRules(t *testing.T) {
	docs := helmTemplate(t, runnerChart, "lw", `server: { url: https://launchway.example.com }
runner: { enabled: false }
deployRunner:
  enabled: true
  target: cluster-a
  token: { existingSecret: pool }`+envRules)
	var file string
	for _, d := range docs {
		if d["kind"] == "ConfigMap" {
			if f, ok := d["data"].(map[string]any)["runner.yaml"].(string); ok && strings.Contains(f, "deploy:") {
				file = f
			}
		}
	}
	checkEnvironmentRules(t, file)
}

// The schemas know the key, and the runner chart's, which is closed, still
// refuses a key it does not know (a misspelt environments would otherwise
// leave the rule open for every environment).
func TestChartSchemasAndEnvironmentRules(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("needs helm")
	}
	base := "server: { url: https://x }\nrunner: { enabled: false }\ndeployRunner:\n  enabled: true\n  target: cluster-a\n  token: { existingSecret: pool }\n  repos: { gitops: { url: http://git.example/gitops.git, paths: [ { projects: [shop], files: [\"**\"] } ] } }\n"
	rule := func(r string) string {
		return base + "  applications: [ { projects: [shop], names: [shop], " + r + " } ]\n"
	}
	run := func(v string) (string, error) {
		out, err := exec.Command("helm", "template", "t", runnerChart, "-f", writeTemp(t, v)).CombinedOutput()
		return string(out), err
	}
	if out, err := run(rule("environments: [shop-prod]")); err != nil {
		t.Errorf("the schema refuses environments: %v\n%s", err, out)
	}
	for _, bad := range []string{"environment: [shop-prod]", "environments: shop-prod", `environments: [""]`} {
		if out, err := run(rule(bad)); err == nil {
			t.Errorf("%s was accepted\n%s", bad, out)
		}
	}
	// The main chart's schema accepts the key and checks its type.
	main := func(r string) error {
		out, err := exec.Command("helm", "template", "t", mainChart, "--set", "externalURL=https://launchway.example.com", "-f", writeTemp(t, "delivery:\n  environments: [ { name: shop-prod, target: cluster-a, projects: [shop] } ]\n  deployRunner:\n    enabled: true\n    target: cluster-a\n    repos: { gitops: { url: http://git.example/gitops.git, paths: [ { projects: [shop], files: [\"**\"] } ] } }\n    applications: [ { projects: [shop], names: [shop], "+r+" } ]\n")).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v: %s", err, out)
		}
		return nil
	}
	if err := main("environments: [shop-prod]"); err != nil {
		t.Errorf("the main chart refuses environments: %v", err)
	}
	if err := main("environments: shop-prod"); err == nil {
		t.Error("the main chart accepts environments that is not a list")
	}
}
