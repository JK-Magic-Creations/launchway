package config

import (
	"strings"
	"testing"
)

// A Station's tools: known names only, and never on an executor that cannot keep a step's processes inside
// the step.
func TestRunnerFileTools(t *testing.T) {
	load := func(body string) error {
		_, err := LoadRunner(writeTemp(t, "server: http://s.example\n"+body))
		return err
	}
	if err := load("executor: podman\ntools: [launchway-db]\n"); err != nil {
		t.Errorf("a good setting: %v", err)
	}
	if err := load("executor: podman\n"); err != nil {
		t.Errorf("no tools: %v", err)
	}
	for body, want := range map[string]string{
		"executor: podman\ntools: [launchway-nope]\n":                                  "not a tool",
		"executor: podman\ntools: [launchway-db, launchway-db]\n":                      "twice",
		"executor: host\ntools: [launchway-db]\n":                                      "host executor",
		"executor: kubernetes\nkubernetes: { pod: per-run }\ntools: [launchway-db]\n":  "per-step",
		"executor: kubernetes\nkubernetes: { pod: per-step }\ntools: [launchway-db]\n": "",
	} {
		err := load(body)
		switch {
		case want == "" && err != nil:
			t.Errorf("%q: %v", body, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// tools reaches the Station's file from both charts, loads, and is absent when unset.
func TestChartsPassTools(t *testing.T) {
	file := func(docs []map[string]any) string {
		for _, d := range docs {
			if d["kind"] != "ConfigMap" {
				continue
			}
			labels := d["metadata"].(map[string]any)["labels"].(map[string]any)
			if c, _ := labels["app.kubernetes.io/component"].(string); c == "runner" {
				return d["data"].(map[string]any)["runner.yaml"].(string)
			}
		}
		t.Fatal("no runner.yaml rendered")
		return ""
	}
	const base = "runner:\n  kubernetes: { namespace: lw-steps }\n%s"
	for _, c := range []struct{ chart, values string }{
		{mainChart, "postgresql: { enabled: true }\n" + base},
		{runnerChart, "server: { url: \"http://t-launchway.lw.svc:8080\" }\ntoken: { existingSecret: t-launchway-runner-token }\n" + base},
	} {
		got := file(helmTemplate(t, c.chart, "lw", strings.Replace(c.values, "%s", "  tools: [launchway-db]\n", 1)))
		if !strings.Contains(got, "tools:") || !strings.Contains(got, "- launchway-db") {
			t.Errorf("%s: tools is not in the file:\n%s", c.chart, got)
		}
		if _, err := LoadRunner(writeTemp(t, got)); err != nil {
			t.Errorf("%s: the file does not load: %v", c.chart, err)
		}
		if without := file(helmTemplate(t, c.chart, "lw", strings.Replace(c.values, "%s", "", 1))); strings.Contains(without, "tools") {
			t.Errorf("%s: tools appears when unset:\n%s", c.chart, without)
		}
	}
}
